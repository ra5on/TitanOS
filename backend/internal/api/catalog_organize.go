package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/files"
	"github.com/ra5on/TitanOS/backend/internal/thumbs"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// 1.75 (PLAN §150, owner: "Fotos nach Jahr sortieren, dann Ordner anlegen
// mit 2026, alle Fotos aus 2026 da rein verschieben"): files_organize sorts
// the files of a folder into year (or year/month) folders by the date the
// photo was taken (EXIF) or last changed. The model only picks the rule;
// TitanOS works out every move, shows the counts on the card and, once
// approved, works them out again and moves – never replacing anything.

// organizeMax bounds the files one card sorts.
const organizeMax = 20000

// photoExtensions are the extensions "images" stands for (as files_search).
const photoExtensions = "jpg,jpeg,png,gif,webp,heic,heif,avif,tif,tiff,bmp,dng,cr2,cr3,nef,arw,orf,rw2,raf,pef"

type organizeRequest struct {
	Root      string `json:"root"`
	Path      string `json:"path"`
	Extension string `json:"extension"`
	By        string `json:"by"`
	Date      string `json:"date"`
	Target    string `json:"target"`
	// Planned is the number of moves the card showed (set by the plan).
	Planned int `json:"planned,omitempty"`
}

type organizeMove struct{ From, To string }

type organizePlan struct {
	Moves    []organizeMove
	Folders  map[string]int
	Taken    int // dated by EXIF
	Modified int // dated by the change time
	Clashes  []string
	Already  int
	Scanned  int
	Partial  bool
}

func (req *organizeRequest) normalize() error {
	req.Path = strings.Trim(path.Clean("/"+strings.TrimSpace(req.Path)), "/")
	if req.Path == "." {
		req.Path = ""
	}
	req.Target = strings.Trim(path.Clean("/"+strings.TrimSpace(req.Target)), "/")
	if req.Target == "." {
		req.Target = ""
	}
	if strings.TrimSpace(req.Target) == "" {
		req.Target = req.Path
	}
	switch req.By {
	case "", "year":
		req.By = "year"
	case "month":
	default:
		return toolcatalog.Errorf("by must be year or month")
	}
	switch req.Date {
	case "", "taken":
		req.Date = "taken"
	case "modified":
	default:
		return toolcatalog.Errorf("date must be taken (EXIF, else the change time) or modified")
	}
	ext := strings.ToLower(strings.TrimSpace(req.Extension))
	if ext == "" || ext == "images" || ext == "photos" {
		ext = photoExtensions
	}
	req.Extension = ext
	if hiddenPath(req.Path) || hiddenPath(req.Target) {
		return toolcatalog.Errorf("this folder is not shown to the agent")
	}
	return nil
}

// organizeWhen is the date a file sorts by: EXIF DateTimeOriginal of a
// photo that has one (with date "taken"), else its change time.
func (s *Server) organizeWhen(root files.Root, p string, modified time.Time, taken bool) (time.Time, bool) {
	if !taken {
		return modified, false
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".jpg", ".jpeg", ".tif", ".tiff", ".dng", ".nef", ".arw", ".cr2", ".orf", ".rw2", ".pef":
	default:
		return modified, false
	}
	f, _, err := s.toolEnv().files.Open(root, p)
	if err != nil {
		return modified, false
	}
	defer f.Close()
	photo := thumbs.ReadPhoto(io.LimitReader(f, 512<<10))
	if photo.Taken.IsZero() || photo.Taken.Year() < 1900 || photo.Taken.After(time.Now().AddDate(1, 0, 0)) {
		return modified, false
	}
	return photo.Taken, true
}

// organize works out the moves of a request.
func (s *Server) organize(ctx context.Context, root files.Root, req organizeRequest) (organizePlan, error) {
	env := s.toolEnv()
	plan := organizePlan{Folders: map[string]int{}}
	result, err := env.files.Search(ctx, root, files.SearchOptions{Path: req.Path, Extensions: strings.Split(req.Extension, ",")})
	if err != nil {
		return plan, catalogFileError(err)
	}
	plan.Scanned, plan.Partial = result.Scanned, result.Truncated
	locked, _ := ctx.Value(agentFolderLockKey{}).(agentFolderLock)
	targets := map[string]bool{}
	for _, e := range result.Entries {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		if e.Dir || hiddenPath(e.Path) || locked != nil && locked(root.ID, e.Path) {
			continue
		}
		when, exif := s.organizeWhen(root, e.Path, e.Modified, req.Date == "taken")
		folder := fmt.Sprintf("%04d", when.Year())
		if req.By == "month" {
			folder = fmt.Sprintf("%04d/%02d", when.Year(), int(when.Month()))
		}
		dir := path.Join(req.Target, folder)
		to := path.Join(dir, path.Base(e.Path))
		if path.Dir(e.Path) == dir {
			plan.Already++
			continue
		}
		// Never replace: a name that is taken at the target, or twice in
		// this plan, stays where it is and is named on the card.
		if targets[strings.ToLower(to)] {
			plan.Clashes = append(plan.Clashes, e.Path)
			continue
		}
		if f, _, err := env.files.Open(root, to); err == nil {
			f.Close()
			plan.Clashes = append(plan.Clashes, e.Path)
			continue
		}
		targets[strings.ToLower(to)] = true
		if len(plan.Moves) == organizeMax {
			plan.Partial = true
			break
		}
		plan.Moves = append(plan.Moves, organizeMove{From: e.Path, To: to})
		plan.Folders[folder]++
		if exif {
			plan.Taken++
		} else {
			plan.Modified++
		}
	}
	return plan, nil
}

func (s *Server) planOrganize(user auth.User) plan {
	return func(ctx context.Context, args json.RawMessage) (*toolcatalog.Action, error) {
		var req organizeRequest
		if err := toolcatalog.DecodeArgs(args, &req); err != nil {
			return nil, err
		}
		if err := req.normalize(); err != nil {
			return nil, err
		}
		root, err := s.catalogRoot(user, req.Root)
		if err != nil {
			return nil, err
		}
		if !root.Writable {
			return nil, toolcatalog.Errorf("this account may not write in %s", root.Name)
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		p, err := s.organize(ctx, root, req)
		if err != nil {
			return nil, err
		}
		if len(p.Moves) == 0 {
			return nil, toolcatalog.Errorf("nothing to sort: %d files already in their folder, %d name clashes, %d scanned", p.Already, len(p.Clashes), p.Scanned)
		}
		req.Planned = len(p.Moves)
		names := make([]string, 0, len(p.Folders))
		for name := range p.Folders {
			names = append(names, name)
		}
		slices.Sort(names)
		var lines []string
		for _, name := range names {
			if len(lines) == 40 {
				lines = append(lines, fmt.Sprintf("… (%d more folders)", len(names)-40))
				break
			}
			lines = append(lines, fmt.Sprintf("%s: %d", path.Join(req.Target, name), p.Folders[name]))
		}
		for i, m := range p.Moves {
			if i == 3 {
				break
			}
			lines = append(lines, m.From+" → "+m.To)
		}
		params := map[string]string{"root": req.Root, "count": fmt.Sprint(len(p.Moves)), "folders": fmt.Sprint(len(p.Folders)),
			"taken": fmt.Sprint(p.Taken), "modified": fmt.Sprint(p.Modified), "clashes": fmt.Sprint(len(p.Clashes)),
			"already": fmt.Sprint(p.Already), "preview": strings.Join(lines, "\n")}
		if p.Partial {
			params["partial"] = "true"
		}
		return card("files.organize", params, "POST", "/files/organize", req), nil
	}
}

// handleOrganize carries out an approved files_organize: it works the
// moves out again (what changed since stays as it is) and moves them,
// making the folders. It stops at the first failure and says how far it got.
func (s *Server) handleOrganize(w http.ResponseWriter, r *http.Request) {
	env := s.toolEnv()
	var req organizeRequest
	if !readJSON(w, r, &req) {
		return
	}
	if err := req.normalize(); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	root, ok := env.fileRoot(w, r, req.Root)
	if !ok {
		return
	}
	if !root.Writable {
		writeFileError(w, files.ErrReadOnly)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	p, err := s.organize(ctx, root, req)
	if err != nil {
		writeError(w, http.StatusConflict, "organize_failed", err.Error())
		return
	}
	// The card showed a number; far more now (new files arrived) waits for
	// a new card instead of moving what nobody saw.
	if req.Planned > 0 && len(p.Moves) > req.Planned+req.Planned/10+20 {
		writeError(w, http.StatusConflict, "organize_changed", fmt.Sprintf("%d files to sort now, %d on the card; ask again", len(p.Moves), req.Planned))
		return
	}
	user := currentUser(r)
	made := map[string]bool{}
	done := 0
	for _, m := range p.Moves {
		if err := ctx.Err(); err != nil {
			writeError(w, http.StatusConflict, "organize_failed", fmt.Sprintf("%d of %d moved; stopped: %v", done, len(p.Moves), err))
			return
		}
		dir := path.Dir(m.To)
		if !made[dir] {
			parts := strings.Split(dir, "/")
			for i := range parts {
				if err := env.files.Mkdir(root, strings.Join(parts[:i+1], "/"), user.UID); err != nil && !errors.Is(err, files.ErrExists) {
					writeError(w, http.StatusConflict, "organize_failed", fmt.Sprintf("%d of %d moved; %s: %v", done, len(p.Moves), dir, err))
					return
				}
			}
			made[dir] = true
		}
		if err := env.files.Rename(root, m.From, m.To); err != nil {
			if errors.Is(err, files.ErrExists) {
				p.Clashes = append(p.Clashes, m.From)
				continue
			}
			writeError(w, http.StatusConflict, "organize_failed", fmt.Sprintf("%d of %d moved; %s → %s: %v", done, len(p.Moves), m.From, m.To, err))
			return
		}
		done++
	}
	clashes := p.Clashes
	if len(clashes) > 20 {
		clashes = clashes[:20]
	}
	slog.Info("files organized", "root", root.ID, "path", req.Path, "by", req.By, "moved", done, "clashes", len(p.Clashes), "user", user.Name, "ip", remoteIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"moved": done, "folders": len(p.Folders), "clashes": len(p.Clashes), "clashNames": clashes, "alreadySorted": p.Already, "partial": p.Partial})
}
