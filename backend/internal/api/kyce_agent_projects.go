package api

// The projects of Kyce (docs/KYCE.md "Projekte", owner 09.12.2026): a
// name, a color, notes, a checklist, references to files of the NAS the
// account may read and the chats of the project. Only with the browser
// session of the person, like every route of /api/v1/kyce.

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/files"
	"github.com/ra5on/TitanOS/backend/internal/kyce"
)

func (s *Server) registerKyceProjects(mux *routeMux, person func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/kyce/projects", person(s.kyceProjectsRoute))
	mux.HandleFunc("POST /api/v1/kyce/projects", person(s.kyceProjectSave))
	mux.HandleFunc("GET /api/v1/kyce/projects/{id}", person(s.kyceProjectRoute))
	mux.HandleFunc("PUT /api/v1/kyce/projects/{id}", person(s.kyceProjectSave))
	mux.HandleFunc("DELETE /api/v1/kyce/projects/{id}", person(s.kyceProjectDelete))
	mux.HandleFunc("POST /api/v1/kyce/projects/{id}/items", person(s.kyceProjectItemAdd))
	mux.HandleFunc("PATCH /api/v1/kyce/projects/{id}/items/{item}", person(s.kyceProjectItemPatch))
	mux.HandleFunc("DELETE /api/v1/kyce/projects/{id}/items/{item}", person(s.kyceProjectItemDelete))
	mux.HandleFunc("POST /api/v1/kyce/projects/{id}/files", person(s.kyceProjectFilesAdd))
	mux.HandleFunc("DELETE /api/v1/kyce/projects/{id}/files/{file}", person(s.kyceProjectFileDelete))
}

// kyceProjectView is a project with how many of its points are open and
// how many schedules it has.
type kyceProjectView struct {
	kyce.Project
	Open      int `json:"open"`
	Schedules int `json:"schedules"`
}

func kyceProjectViewOf(store *kyce.Store, p kyce.Project) kyceProjectView {
	v := kyceProjectView{Project: p, Open: p.Open()}
	list, _ := store.Schedules()
	for _, x := range list {
		if x.Project == p.ID {
			v.Schedules++
		}
	}
	return v
}

// kyceProjectError: what the person can fix is kyce_invalid with the
// German reason.
func kyceProjectError(w http.ResponseWriter, err error) {
	if !errors.Is(err, kyce.ErrNotFound) && !errors.Is(err, errKyceNoVolume) && !errors.Is(err, fs.ErrNotExist) {
		err = kyceInvalid{err.Error()}
	}
	kyceError(w, err)
}

func (s *Server) kyceProjectsRoute(w http.ResponseWriter, r *http.Request) {
	store := s.kyceStore(currentUser(r))
	list, err := store.Projects()
	if err != nil {
		kyceError(w, err)
		return
	}
	out := []kyceProjectView{}
	for _, p := range list {
		out = append(out, kyceProjectViewOf(store, p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": out, "colors": kyce.ProjectColors})
}

func (s *Server) kyceProjectRoute(w http.ResponseWriter, r *http.Request) {
	store := s.kyceStore(currentUser(r))
	p, err := store.Project(r.PathValue("id"))
	if err != nil {
		kyceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, kyceProjectViewOf(store, p))
}

// kyceProjectSave is POST /api/v1/kyce/projects (new) and PUT
// /api/v1/kyce/projects/{id} with {name?, color?, notes?, items?}; a field
// left out stays.
func (s *Server) kyceProjectSave(w http.ResponseWriter, r *http.Request) {
	var in kyce.ProjectInput
	if !readJSONBody(w, r, &in) {
		return
	}
	store := s.kyceStore(currentUser(r))
	id := r.PathValue("id")
	if r.Method == http.MethodPut && id == "" {
		writeError(w, http.StatusNotFound, "kyce_not_found", "no such project")
		return
	}
	p, err := store.SaveProject(id, in, time.Now())
	if err != nil {
		kyceProjectError(w, err)
		return
	}
	status := http.StatusOK
	if id == "" {
		status = http.StatusCreated
	}
	writeJSON(w, status, kyceProjectViewOf(store, p))
}

// kyceProjectDelete removes a project with its schedules; its chats stay.
// Answers {schedules: n}.
func (s *Server) kyceProjectDelete(w http.ResponseWriter, r *http.Request) {
	n, err := s.kyceStore(currentUser(r)).DeleteProject(r.PathValue("id"))
	if err != nil {
		kyceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schedules": n})
}

// kyceProjectItems changes the checklist of a project under the store's
// lock: only the point named, so that a tick made meanwhile (a chat, an
// other window) stays.
func (s *Server) kyceProjectItems(w http.ResponseWriter, r *http.Request, fn func(items []kyce.ProjectItem) ([]kyce.ProjectItem, error)) {
	store := s.kyceStore(currentUser(r))
	now := time.Now()
	p, err := store.UpdateProject(r.PathValue("id"), func(p *kyce.Project) error {
		items, err := fn(slices.Clone(p.Items))
		if err != nil {
			return err
		}
		return kyce.ApplyItems(p, items, now)
	})
	if err != nil {
		kyceProjectError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, kyceProjectViewOf(store, p))
}

// kyceProjectItemAdd is POST …/items {text}: a new point at the end.
func (s *Server) kyceProjectItemAdd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	s.kyceProjectItems(w, r, func(items []kyce.ProjectItem) ([]kyce.ProjectItem, error) {
		if strings.TrimSpace(in.Text) == "" {
			return nil, kyceInvalid{"Der Punkt ist leer"}
		}
		return append(items, kyce.ProjectItem{Text: in.Text}), nil
	})
}

// kyceProjectItemPatch is PATCH …/items/{item} {done?, text?}.
func (s *Server) kyceProjectItemPatch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Done *bool   `json:"done"`
		Text *string `json:"text"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	id := r.PathValue("item")
	s.kyceProjectItems(w, r, func(items []kyce.ProjectItem) ([]kyce.ProjectItem, error) {
		i := slices.IndexFunc(items, func(it kyce.ProjectItem) bool { return it.ID == id })
		if i < 0 {
			return nil, kyceItemGone
		}
		if in.Done != nil {
			items[i].Done = *in.Done
		}
		if in.Text != nil {
			items[i].Text = *in.Text
		}
		return items, nil
	})
}

func (s *Server) kyceProjectItemDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("item")
	s.kyceProjectItems(w, r, func(items []kyce.ProjectItem) ([]kyce.ProjectItem, error) {
		i := slices.IndexFunc(items, func(it kyce.ProjectItem) bool { return it.ID == id })
		if i < 0 {
			return nil, kyceItemGone
		}
		return slices.Delete(items, i, i+1), nil
	})
}

var kyceItemGone = kyceNotFound("Diesen Punkt gibt es nicht mehr.")

// kyceNotFound is kyce.ErrNotFound with a German text.
type kyceNotFound string

func (e kyceNotFound) Error() string        { return string(e) }
func (e kyceNotFound) Is(target error) bool { return target == kyce.ErrNotFound }

// kyceProjectFilesAdd is POST …/files {refs:["root:path", …]}: files of
// the NAS join the project as references. Each must be a regular file the
// account may read now (its roots as in the file manager); nothing is
// copied.
func (s *Server) kyceProjectFilesAdd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Refs []string `json:"refs"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if len(in.Refs) == 0 || len(in.Refs) > kyce.ProjectFiles {
		writeError(w, http.StatusBadRequest, "kyce_invalid", "Keine Datei gewählt.")
		return
	}
	if s.opts.Files == nil {
		writeError(w, http.StatusServiceUnavailable, "kyce_failed", "files not available")
		return
	}
	roots := s.filesArea().requestRoots(r)
	now := time.Now()
	var add []kyce.ProjectFile
	for _, ref := range in.Refs {
		rootID, rel, ok := strings.Cut(ref, ":")
		i := slices.IndexFunc(roots, func(x files.Root) bool { return x.ID == rootID })
		if !ok || i < 0 || rel == "" {
			writeError(w, http.StatusNotFound, "kyce_not_found", "Diese Datei gibt es nicht oder du darfst sie nicht lesen.")
			return
		}
		f, info, err := s.opts.Files.Open(roots[i], rel)
		if err != nil {
			writeError(w, http.StatusNotFound, "kyce_not_found", "Diese Datei gibt es nicht oder du darfst sie nicht lesen.")
			return
		}
		f.Close()
		if !info.Mode().IsRegular() {
			writeError(w, http.StatusBadRequest, "kyce_invalid", "Nur Dateien, keine Ordner.")
			return
		}
		add = append(add, kyce.ProjectFile{ID: kyce.NewID(), Root: rootID, Path: strings.Trim(path.Clean("/"+rel), "/"), Name: info.Name(), Size: info.Size(), Added: now})
	}
	store := s.kyceStore(currentUser(r))
	p, err := store.UpdateProject(r.PathValue("id"), func(p *kyce.Project) error {
		for _, f := range add {
			if slices.ContainsFunc(p.Files, func(g kyce.ProjectFile) bool { return g.Root == f.Root && g.Path == f.Path }) {
				continue
			}
			p.Files = append(p.Files, f)
		}
		if len(p.Files) > kyce.ProjectFiles {
			return kyceInvalid{"Höchstens 50 Dateien je Projekt"}
		}
		p.Updated = now
		return nil
	})
	if err != nil {
		kyceProjectError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, kyceProjectViewOf(store, p))
}

// kyceProjectFileDelete takes a file out of the project (the file itself
// stays where it is).
func (s *Server) kyceProjectFileDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("file")
	store := s.kyceStore(currentUser(r))
	p, err := store.UpdateProject(r.PathValue("id"), func(p *kyce.Project) error {
		i := slices.IndexFunc(p.Files, func(f kyce.ProjectFile) bool { return f.ID == id })
		if i < 0 {
			return kyceNotFound("Diese Datei gehört nicht mehr zum Projekt.")
		}
		p.Files = slices.Delete(slices.Clone(p.Files), i, i+1)
		p.Updated = time.Now()
		return nil
	})
	if err != nil {
		kyceProjectError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, kyceProjectViewOf(store, p))
}
