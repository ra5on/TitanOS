package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/files"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.91: what the Agent may do in each file root of the account. The account's
// own rights stay the limit (a read-only share stays read-only); these levels
// only narrow them. Checked on the server for every call of a file tool, in a
// chat, in a run and from Kyce on the phone.
const (
	shareNone   = "none"   // not shown, not searched
	shareRead   = "read"   // search, open, summarise (default)
	shareCreate = "create" // read, and add new files without asking
	shareEdit   = "edit"   // read, add new files, change files (always a card)
)

var shareLevels = map[string]int{shareNone: 0, shareRead: 1, shareCreate: 2, shareEdit: 3}

// errShareDenied words a refusal so that the model can pass it on and Kyce
// can offer the settings ("Was darf Kyce auf TitanOS?").
type errShareDenied struct{ root, need string }

func (e errShareDenied) Error() string {
	name := strings.TrimPrefix(strings.TrimPrefix(e.root, "share/"), "volume/")
	if e.need == shareRead {
		return "the Agent may not use the share " + name + " (KI-Agent › Einstellungen › Speicher)"
	}
	return "the Agent may only read in the share " + name + "; changing it is switched off (KI-Agent › Einstellungen › Speicher)"
}

func (e errShareDenied) Is(target error) bool { return target == errPersonalDenied }

// personalShareLevel is the level of one root for these settings.
func personalShareLevel(v pa.Settings, root string) string {
	if l, ok := v.Shares[root]; ok {
		if _, valid := shareLevels[l]; valid {
			return l
		}
	}
	return shareRead
}

// personalDocFolder is where new documents go: the chosen folder, else
// "Kyce" in the first share the account may write to.
func (s *Server) personalDocFolder(u auth.User, v pa.Settings) (root, dir string) {
	if r, d, ok := strings.Cut(v.DocFolder, ":"); ok && r != "" {
		return r, strings.Trim(path.Clean("/"+d), "/")
	}
	for _, r := range s.toolEnv().fileRoots(u) {
		if r.Kind == "share" && r.Writable && personalShareLevel(v, r.ID) != shareNone {
			return r.ID, "Kyce"
		}
	}
	return "", ""
}

// fileToolRoots are the roots a call of a file tool touches, the first one
// being the one it writes to for a change.
func fileToolRoots(tool string, args json.RawMessage) (roots []string, p string) {
	var a struct {
		Root   string `json:"root"`
		ToRoot string `json:"toRoot"`
		Path   string `json:"path"`
	}
	_ = json.Unmarshal(args, &a)
	switch tool {
	case "file_copy":
		if a.ToRoot != "" {
			roots = append(roots, a.ToRoot)
		}
	}
	if a.Root != "" {
		roots = append(roots, a.Root)
	}
	return roots, a.Path
}

// personalFileTool says whether a tool works on the files of the account.
func personalFileTool(tool string) bool {
	switch personalToolCaps[tool] {
	case "nas.files.read", "nas.files.change":
		return true
	}
	return tool == "search_all"
}

// personalShareGate applies the levels to one call. free is set when a new
// file may be written without asking (create level or the document folder).
func (s *Server) personalShareGate(u auth.User, v pa.Settings, tool string, args json.RawMessage) (free, card bool, err error) {
	if !personalFileTool(tool) {
		return false, false, nil
	}
	roots, p := fileToolRoots(tool, args)
	change := personalToolCaps[tool] == "nas.files.change"
	blocked := s.personalShareBlocker(u, v)
	for i, root := range roots {
		level := personalShareLevel(v, root)
		if level == shareNone || blocked(root, p) {
			return false, false, errShareDenied{root, shareRead}
		}
		if !change {
			continue
		}
		// file_copy reads from its source root: reading is enough there.
		if tool == "file_copy" && i > 0 {
			continue
		}
		newFile := tool == "file_write" && !s.personalFileExists(u, root, p)
		docRoot, docDir := s.personalDocFolder(u, v)
		inDocs := root == docRoot && (docDir == "" || p == docDir || strings.HasPrefix(strings.Trim(path.Clean("/"+p), "/"), docDir+"/"))
		switch {
		case newFile && (shareLevels[level] >= shareLevels[shareCreate] || inDocs):
			free = true
		case level == shareEdit:
			card = true
		case tool == "folder_create" && (level == shareCreate || inDocs):
			// A new folder adds, it changes nothing.
		default:
			return false, false, errShareDenied{root, shareEdit}
		}
	}
	return free, card, nil
}

// personalFileExists says whether p names something in root now.
func (s *Server) personalFileExists(u auth.User, root, p string) bool {
	for _, r := range s.toolEnv().fileRoots(u) {
		if r.ID == root {
			_, err := os.Lstat(filepath.Join(r.Dir, filepath.FromSlash(path.Clean("/"+p))))
			return !errors.Is(err, os.ErrNotExist)
		}
	}
	return true
}

// personalShareBlocker says whether a path lies in a root at "none", also
// when it is reached through another root (the whole volume of an owner):
// the real directories are compared, links resolved.
func (s *Server) personalShareBlocker(u auth.User, v pa.Settings) func(root, p string) bool {
	dirs := map[string]string{}
	var locked []string
	for _, r := range s.toolEnv().fileRoots(u) {
		dirs[r.ID] = r.Dir
		if personalShareLevel(v, r.ID) == shareNone && r.Dir != "" {
			locked = append(locked, resolveLinks(r.Dir))
		}
	}
	return func(root, p string) bool {
		if personalShareLevel(v, root) == shareNone {
			return true
		}
		dir := dirs[root]
		if dir == "" || len(locked) == 0 {
			return false
		}
		target := resolveLinks(filepath.Join(dir, filepath.FromSlash(path.Clean("/"+p))))
		for _, l := range locked {
			if target == l || strings.HasPrefix(target, l+string(filepath.Separator)) {
				return true
			}
		}
		return false
	}
}

// personalShareLock hides the roots at "none" inside listings and searches.
func (s *Server) personalShareLock(ctx context.Context, u auth.User, v pa.Settings) context.Context {
	if len(v.Shares) == 0 {
		return ctx
	}
	blocked := s.personalShareBlocker(u, v)
	outer, _ := ctx.Value(agentFolderLockKey{}).(agentFolderLock)
	return context.WithValue(ctx, agentFolderLockKey{}, agentFolderLock(func(root, p string) bool {
		return blocked(root, p) || outer != nil && outer(root, p)
	}))
}

// personalSettingsOf reads the Agent settings of the account.
func (s *Server) personalSettingsOf(u auth.User) pa.Settings {
	var v pa.Settings
	_ = s.personalTxn(u, false, func(a *personalAccount) error { v = a.Settings; return nil })
	return v
}

type personalShareRow struct {
	Root     string `json:"root"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Writable bool   `json:"writable"`
	Level    string `json:"level"`
}

type personalSharesView struct {
	Shares    []personalShareRow `json:"shares"`
	DocRoot   string             `json:"docRoot"`
	DocPath   string             `json:"docPath"`
	DocChosen bool               `json:"docChosen"`
}

func (s *Server) personalSharesView(u auth.User) personalSharesView {
	v := s.personalSettingsOf(u)
	out := personalSharesView{Shares: []personalShareRow{}}
	for _, r := range s.toolEnv().fileRoots(u) {
		if r.Kind == "stick" {
			continue
		}
		out.Shares = append(out.Shares, personalShareRow{Root: r.ID, Name: r.Name, Kind: r.Kind, Writable: r.Writable, Level: personalShareLevel(v, r.ID)})
	}
	out.DocRoot, out.DocPath = s.personalDocFolder(u, v)
	out.DocChosen = v.DocFolder != ""
	return out
}

func (s *Server) personalShares(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.personalSharesView(currentUser(r)))
}

func (s *Server) personalSharesSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Shares  map[string]string `json:"shares"`
		DocRoot *string           `json:"docRoot"`
		DocPath string            `json:"docPath"`
	}
	if !readPersonalJSON(w, r, &in) {
		return
	}
	u := currentUser(r)
	known := map[string]files.Root{}
	for _, root := range s.toolEnv().fileRoots(u) {
		if root.Kind != "stick" {
			known[root.ID] = root
		}
	}
	for root, level := range in.Shares {
		if _, ok := known[root]; !ok {
			personalRespond(w, nil, errPersonalInvalid)
			return
		}
		if _, ok := shareLevels[level]; !ok {
			personalRespond(w, nil, errPersonalInvalid)
			return
		}
	}
	doc := ""
	if in.DocRoot != nil && *in.DocRoot != "" {
		root, ok := known[*in.DocRoot]
		clean := strings.Trim(path.Clean("/"+in.DocPath), "/")
		if !ok || !root.Writable || hiddenPath(clean) || len(clean) > 512 {
			personalRespond(w, nil, errPersonalInvalid)
			return
		}
		doc = root.ID + ":" + clean
	}
	err := s.personalTxn(u, true, func(a *personalAccount) error {
		if in.Shares != nil {
			next := map[string]string{}
			for root, level := range in.Shares {
				if level != shareRead { // read is the default; keep the file small
					next[root] = level
				}
			}
			a.Settings.Shares = next
		}
		if in.DocRoot != nil {
			a.Settings.DocFolder = doc
		}
		return nil
	})
	if err != nil {
		personalRespond(w, nil, err)
		return
	}
	writeJSON(w, http.StatusOK, s.personalSharesView(u))
}
