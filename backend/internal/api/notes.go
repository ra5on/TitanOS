package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/notes"
)

// Notizen (1.56, PLAN §140, docs/NOTIZEN.md): the routes of the program.
// Every route is user + clusterLocal + browserOnly like the personal
// routes of T-Kalender (a web session of this node: no token, no MCP, no
// agent, not through the cluster) and none is in publicRoutes. The
// personal Agent reaches the notes only through its own tools
// (personal_notes_tools.go) with the rights of the person.
//
//	GET    /notes/app                       the switch (everyone; the App-Center shows it)
//	POST   /notes/app                       install = switch on (owner/admin)
//	DELETE /notes/app                       remove = switch off, nothing is deleted (owner/admin)
//	GET    /notes                           own and shared folders and notes
//	GET    /notes/search?q=                 search
//	GET    /notes/share-accounts            the other accounts (names only)
//	POST   /notes/notes                     {folder, text}
//	GET    /notes/notes/{id}                with its text
//	PUT    /notes/notes/{id}                {text, rev} | {folder} | {pinned}
//	DELETE /notes/notes/{id}             into the Papierkorb; from there for good (1.60)
//	GET    /notes/trash, DELETE /notes/trash   the Papierkorb, empty it (1.60)
//	GET|PUT /notes/lock                     the wrapped note key and the pepper (1.62)
//	GET    /notes/preview?url=              the card of a link, read by the NAS (1.61)
//	GET    /notes/export                    all own notes as a ZIP of Markdown (1.61)
//	POST   /notes/import?kind=zip|jex|md    the file as the body, into a new folder (1.61)
//	GET    /notes/notes/{id}/backlinks      notes linking here with [[Titel]] (1.60)
//	POST   /notes/notes/{id}/attachments?name=   the file as the body
//	GET    /notes/notes/{id}/attachments/{att}
//	DELETE /notes/notes/{id}/attachments/{att}
//	POST   /notes/folders                   {name, parent}
//	PUT    /notes/folders/{id}              {name} | {parent}
//	GET    /notes/folders/{id}/content      what deleting takes along
//	DELETE /notes/folders/{id}
//	GET|PUT|DELETE /notes/notes/{id}/shares, /notes/folders/{id}/shares
//	DELETE /notes/shared/{id}               a recipient takes a share out of its view

var notesMessages = map[string]string{
	"notes_off":            "Notizen is not installed",
	"notes_unavailable":    "the volume of the notes is not available",
	"notes_not_found":      "no such note or folder",
	"notes_read_only":      "this note is shared with you to read only",
	"notes_owner_only":     "only the owner of this note or folder may do this",
	"notes_conflict":       "the note was changed meanwhile",
	"notes_locked":         "the note is locked",
	"notes_invalid":        "the name or the text is not valid",
	"notes_too_big":        "the note or the file is too big",
	"notes_full":           "the limit of notes, folders or files is reached",
	"notes_share_invalid":  "the accounts to share with are not valid",
	"notes_no_volume":      "there is no mounted volume for the notes",
	"notes_volume_missing": "the volume of the notes is not mounted",
}

type notesArea struct {
	store *notes.Store
	app   *notes.App
	users *auth.Users
	// preview reads the card of a link (1.61): the guarded web client of
	// the agent, public internet only.
	preview func(ctx context.Context, address string) (agent.Preview, error)
}

func (s *Server) notesArea() notesArea {
	return notesArea{store: s.opts.Notes, app: s.opts.NotesApp, users: s.opts.Users,
		preview: func(ctx context.Context, address string) (agent.Preview, error) {
			return s.agentWeb().Preview(ctx, s.opts.Version, address)
		}}
}

func (a notesArea) register(mux *routeMux, g guards) {
	web := func(h http.HandlerFunc) http.HandlerFunc { return g.user(g.clusterLocal(g.browserOnly(h))) }
	admin := func(h http.HandlerFunc) http.HandlerFunc { return g.admin(g.clusterLocal(g.browserOnly(h))) }
	on := func(h http.HandlerFunc) http.HandlerFunc { return web(a.on(h)) }
	mux.HandleFunc("GET /api/v1/notes/app", web(a.handleApp))
	mux.HandleFunc("POST /api/v1/notes/app", admin(a.handleInstall))
	mux.HandleFunc("DELETE /api/v1/notes/app", admin(a.handleRemove))
	mux.HandleFunc("GET /api/v1/notes", on(a.handleList))
	mux.HandleFunc("GET /api/v1/notes/search", on(a.handleSearch))
	mux.HandleFunc("GET /api/v1/notes/share-accounts", on(a.handleShareAccounts))
	mux.HandleFunc("POST /api/v1/notes/notes", on(a.handleCreate))
	mux.HandleFunc("GET /api/v1/notes/notes/{id}", on(a.handleGet))
	mux.HandleFunc("PUT /api/v1/notes/notes/{id}", on(a.handleUpdate))
	mux.HandleFunc("DELETE /api/v1/notes/notes/{id}", on(a.handleDelete))
	mux.HandleFunc("GET /api/v1/notes/trash", on(a.handleTrash))
	mux.HandleFunc("GET /api/v1/notes/lock", on(a.handleKeyring))
	mux.HandleFunc("PUT /api/v1/notes/lock", on(a.handleKeyring))
	mux.HandleFunc("POST /api/v1/notes/lock/pepper", on(a.handlePepper))
	mux.HandleFunc("GET /api/v1/notes/preview", on(a.handlePreview))
	mux.HandleFunc("GET /api/v1/notes/export", on(a.handleExport))
	mux.HandleFunc("POST /api/v1/notes/import", on(a.handleImport))
	mux.HandleFunc("DELETE /api/v1/notes/trash", on(a.handleEmptyTrash))
	mux.HandleFunc("GET /api/v1/notes/notes/{id}/backlinks", on(a.handleBacklinks))
	mux.HandleFunc("GET /api/v1/notes/notes/{id}/versions", on(a.handleVersions))
	mux.HandleFunc("GET /api/v1/notes/notes/{id}/versions/{rev}", on(a.handleVersion))
	mux.HandleFunc("POST /api/v1/notes/notes/{id}/attachments", on(a.handleAttach))
	mux.HandleFunc("GET /api/v1/notes/notes/{id}/attachments/{att}", on(a.handleAttachment))
	mux.HandleFunc("DELETE /api/v1/notes/notes/{id}/attachments/{att}", on(a.handleDetach))
	mux.HandleFunc("POST /api/v1/notes/folders", on(a.handleCreateFolder))
	mux.HandleFunc("PUT /api/v1/notes/folders/{id}", on(a.handleUpdateFolder))
	mux.HandleFunc("GET /api/v1/notes/folders/{id}/content", on(a.handleFolderContent))
	mux.HandleFunc("DELETE /api/v1/notes/folders/{id}", on(a.handleDeleteFolder))
	for _, kind := range []string{"note", "folder"} {
		prefix := "/api/v1/notes/" + kind + "s/{id}/shares"
		mux.HandleFunc("GET "+prefix, on(func(w http.ResponseWriter, r *http.Request) { a.handleShares(w, r, kind) }))
		mux.HandleFunc("PUT "+prefix, on(func(w http.ResponseWriter, r *http.Request) { a.handleSetShares(w, r, kind) }))
		mux.HandleFunc("DELETE "+prefix, on(func(w http.ResponseWriter, r *http.Request) { a.handleEndShares(w, r, kind) }))
	}
	mux.HandleFunc("DELETE /api/v1/notes/shared/{id}", on(a.handleLeave))
}

// notesOn reports whether Notizen is installed and the account may use it
// (every account that is not locked, as T-Kalender).
func (a notesArea) notesOn(u auth.User) bool {
	return a.app != nil && a.store != nil && a.app.Enabled() && pimOn(u)
}

func (a notesArea) on(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.notesOn(currentUser(r)) {
			writeError(w, http.StatusNotFound, "notes_off", notesMessages["notes_off"])
			return
		}
		next(w, r)
	}
}

// notesFail answers an error of the store.
func notesFail(w http.ResponseWriter, r *http.Request, err error) {
	code, status := "", 0
	switch {
	case errors.Is(err, notes.ErrNotFound), errors.Is(err, notes.ErrNoAccount):
		code, status = "notes_not_found", http.StatusNotFound
	case errors.Is(err, notes.ErrReadOnly):
		code, status = "notes_read_only", http.StatusForbidden
	case errors.Is(err, notes.ErrOwnerOnly):
		code, status = "notes_owner_only", http.StatusForbidden
	case errors.Is(err, notes.ErrConflict):
		code, status = "notes_conflict", http.StatusConflict
	case errors.Is(err, notes.ErrLocked):
		code, status = "notes_locked", http.StatusConflict
	case errors.Is(err, notes.ErrInvalid):
		code, status = "notes_invalid", http.StatusBadRequest
	case errors.Is(err, notes.ErrTooBig):
		code, status = "notes_too_big", http.StatusRequestEntityTooLarge
	case errors.Is(err, notes.ErrFull):
		code, status = "notes_full", http.StatusInsufficientStorage
	case errors.Is(err, notes.ErrShareInvalid):
		code, status = "notes_share_invalid", http.StatusBadRequest
	case errors.Is(err, notes.ErrNoVolume):
		code, status = "notes_no_volume", http.StatusConflict
	case errors.Is(err, notes.ErrVolumeMissing):
		code, status = "notes_volume_missing", http.StatusServiceUnavailable
	case errors.Is(err, notes.ErrUnavailable):
		if err != notes.ErrUnavailable {
			slog.Warn("Notizen: volume not usable", "account", currentUser(r).Name, "err", err)
		}
		code, status = "notes_unavailable", http.StatusServiceUnavailable
	default:
		slog.Error("Notizen: request failed", "account", currentUser(r).Name, "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "the notes could not be read or written")
		return
	}
	writeError(w, status, code, notesMessages[code])
}

func (a notesArea) handleApp(w http.ResponseWriter, r *http.Request) {
	if a.app == nil {
		writeJSON(w, http.StatusOK, notes.AppState{})
		return
	}
	st := a.app.State()
	if !currentUser(r).Role.CanAdminister() {
		st.Volume, st.Target = "", "" // the volumes are the administrators'
	}
	writeJSON(w, http.StatusOK, st)
}

func (a notesArea) handleInstall(w http.ResponseWriter, r *http.Request) {
	if a.app == nil {
		writeError(w, http.StatusServiceUnavailable, "notes_unavailable", notesMessages["notes_unavailable"])
		return
	}
	st, err := a.app.Install()
	if err != nil {
		var known bool
		for _, e := range []error{notes.ErrNoVolume, notes.ErrVolumeMissing} {
			known = known || errors.Is(err, e)
		}
		if !known {
			writeError(w, http.StatusServiceUnavailable, "config_unavailable", err.Error())
			return
		}
		notesFail(w, r, err)
		return
	}
	noteTarget(r, "notes")
	writeJSON(w, http.StatusOK, st)
}

func (a notesArea) handleRemove(w http.ResponseWriter, r *http.Request) {
	if a.app == nil {
		writeError(w, http.StatusServiceUnavailable, "notes_unavailable", notesMessages["notes_unavailable"])
		return
	}
	st, err := a.app.Remove()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "config_unavailable", err.Error())
		return
	}
	noteTarget(r, "notes")
	writeJSON(w, http.StatusOK, st)
}

func (a notesArea) handleList(w http.ResponseWriter, r *http.Request) {
	v, err := a.store.List(currentUser(r).Name)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a notesArea) handleSearch(w http.ResponseWriter, r *http.Request) {
	hits, err := a.store.Search(currentUser(r).Name, r.URL.Query().Get("q"))
	if err != nil {
		notesFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, hits)
}

// handleShareAccounts lists the other accounts by name only (as §133).
func (a notesArea) handleShareAccounts(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r).Name
	out := []shareAccount{}
	if a.users != nil {
		for _, u := range a.users.List() {
			if u.Name != me && notes.ValidAccount(u.Name) {
				out = append(out, shareAccount{Name: u.Name})
			}
		}
	}
	slices.SortFunc(out, func(x, y shareAccount) int { return strings.Compare(x.Name, y.Name) })
	writeJSON(w, http.StatusOK, out)
}

// maxNoteRequest bounds a request with the text of a note.
const maxNoteRequest = notes.MaxNoteBytes*2 + 4096

func readNoteJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxNoteRequest)
	return readJSONBody(w, r, v)
}

func (a notesArea) handleCreate(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Folder string `json:"folder"`
		Text   string `json:"text"`
	}
	if !readNoteJSON(w, r, &q) {
		return
	}
	n, err := a.store.Create(currentUser(r).Name, q.Folder, q.Text)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	noteTarget(r, "note/"+n.ID)
	writeJSON(w, http.StatusCreated, n)
}

func (a notesArea) handleGet(w http.ResponseWriter, r *http.Request) {
	n, err := a.store.Get(currentUser(r).Name, r.PathValue("id"))
	if err != nil {
		notesFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

// notesPreviews keeps the cards of links for a day (RAM, at most 500).
var notesPreviews = struct {
	sync.Mutex
	m map[string]notesPreviewEntry
}{m: map[string]notesPreviewEntry{}}

type notesPreviewEntry struct {
	at time.Time
	p  agent.Preview
	ok bool
}

// handlePreview answers the card of a link (1.61). A page that cannot be
// read answers 404 notes_preview; the note shows the plain link then.
func (a notesArea) handlePreview(w http.ResponseWriter, r *http.Request) {
	address := strings.TrimSpace(r.URL.Query().Get("url"))
	if len(address) > 2048 || !(strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://")) {
		notesFail(w, r, notes.ErrInvalid)
		return
	}
	notesPreviews.Lock()
	e, hit := notesPreviews.m[address]
	notesPreviews.Unlock()
	if !hit || time.Since(e.at) > 24*time.Hour {
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		p, err := a.preview(ctx, address)
		cancel()
		e = notesPreviewEntry{at: time.Now(), p: p, ok: err == nil}
		notesPreviews.Lock()
		if len(notesPreviews.m) >= 500 {
			for k, old := range notesPreviews.m {
				if time.Since(old.at) > time.Hour || len(notesPreviews.m) >= 500 {
					delete(notesPreviews.m, k)
				}
			}
		}
		notesPreviews.m[address] = e
		notesPreviews.Unlock()
	}
	if !e.ok {
		writeError(w, http.StatusNotFound, "notes_preview", "the page could not be read")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	writeJSON(w, http.StatusOK, e.p)
}

// handleExport sends all own notes as a ZIP of Markdown files (1.61).
func (a notesArea) handleExport(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	if err := a.store.Export(currentUser(r).Name, &buf); err != nil {
		notesFail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="notizen-`+time.Now().Format("2006-01-02")+`.zip"`)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

// handleImport reads a ZIP of Markdown files, a Joplin export (.jex) or
// one Markdown file into a new folder (1.61).
func (a notesArea) handleImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, notes.MaxImportBytes+1)
	res, err := a.store.Import(currentUser(r).Name, r.URL.Query().Get("kind"), r.Body)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			err = notes.ErrTooBig
		}
		notesFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleKeyring reads or writes the account's lock.json (1.62) and gives
// the pepper of this NAS for the PIN and the password. Neither the PIN nor
// the password nor the note key ever reach the NAS.
func (a notesArea) handleKeyring(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r).Name
	if r.Method == http.MethodPut {
		var q struct {
			Keyring json.RawMessage `json:"keyring"`
		}
		if !readNoteJSON(w, r, &q) {
			return
		}
		if err := a.store.SetKeyring(u, string(q.Keyring)); err != nil {
			notesFail(w, r, err)
			return
		}
	}
	ring, err := a.store.Keyring(u)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	pepper, err := a.app.Pepper(u, false)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	out := map[string]any{"pepper": pepper, "keyring": nil}
	if ring != "" {
		out["keyring"] = json.RawMessage(ring)
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePepper makes the secret of this NAS for locked notes on the first
// setup (written once into /config) and gives the account's pepper.
func (a notesArea) handlePepper(w http.ResponseWriter, r *http.Request) {
	pepper, err := a.app.Pepper(currentUser(r).Name, true)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"pepper": pepper})
}

// handleTrash lists the Papierkorb (1.60), handleEmptyTrash empties it.
func (a notesArea) handleTrash(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.Trash(currentUser(r).Name)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"notes": list, "days": notes.TrashDays})
}

func (a notesArea) handleEmptyTrash(w http.ResponseWriter, r *http.Request) {
	n, err := a.store.EmptyTrash(currentUser(r).Name)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}

// handleBacklinks lists the notes that link here with [[Titel]] (1.60).
func (a notesArea) handleBacklinks(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.Backlinks(currentUser(r).Name, r.PathValue("id"))
	if err != nil {
		notesFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"notes": list})
}

// handleVersions lists the earlier versions of a note (1.58), newest first.
func (a notesArea) handleVersions(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.Versions(currentUser(r).Name, r.PathValue("id"))
	if err != nil {
		notesFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": list})
}

// handleVersion returns one earlier version with its text; restoring it is
// an ordinary PUT of the text.
func (a notesArea) handleVersion(w http.ResponseWriter, r *http.Request) {
	rev, err := strconv.ParseInt(r.PathValue("rev"), 10, 64)
	if err != nil || rev < 1 {
		notesFail(w, r, notes.ErrNotFound)
		return
	}
	v, err := a.store.VersionText(currentUser(r).Name, r.PathValue("id"), rev)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a notesArea) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Text     *string `json:"text"`
		Rev      int64   `json:"rev"`
		Folder   *string `json:"folder"`
		Pinned   *bool   `json:"pinned"`
		Template *bool   `json:"template"`
		Restore  bool    `json:"restore"`
		Lock     bool    `json:"lock"`
		Unlock   bool    `json:"unlock"`
		Title    string  `json:"title"`
	}
	if !readNoteJSON(w, r, &q) {
		return
	}
	id := r.PathValue("id")
	n, err := a.store.Update(currentUser(r).Name, id, notes.Change{Text: q.Text, Rev: q.Rev, Folder: q.Folder, Pinned: q.Pinned, Template: q.Template, Restore: q.Restore, Lock: q.Lock, Unlock: q.Unlock, Title: q.Title})
	if err != nil {
		notesFail(w, r, err)
		return
	}
	noteTarget(r, "note/"+id)
	writeJSON(w, http.StatusOK, n)
}

func (a notesArea) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := a.store.Delete(currentUser(r).Name, id); err != nil {
		notesFail(w, r, err)
		return
	}
	noteTarget(r, "note/"+id)
	w.WriteHeader(http.StatusNoContent)
}

func (a notesArea) handleAttach(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	r.Body = http.MaxBytesReader(w, r.Body, notes.MaxAttachmentBytes+1)
	mode := notes.AttachPlain
	switch {
	case r.URL.Query().Get("encrypted") == "1":
		mode = notes.AttachEncrypted
	case r.URL.Query().Get("unlocking") == "1":
		mode = notes.AttachUnlocking
	}
	att, err := a.store.AddAttachmentAs(currentUser(r).Name, id, r.URL.Query().Get("name"), r.Body, mode)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	noteTarget(r, "note/"+id)
	writeJSON(w, http.StatusCreated, att)
}

// handleAttachment sends an attachment. Only a sniffed raster picture is
// shown inline; everything else is a download that never runs in the page
// (another account's file on the origin of TitanOS).
func (a notesArea) handleAttachment(w http.ResponseWriter, r *http.Request) {
	att, f, err := a.store.OpenAttachment(currentUser(r).Name, r.PathValue("id"), r.PathValue("att"))
	if err != nil {
		notesFail(w, r, err)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-cache")
	disposition := "attachment"
	typ := "application/octet-stream"
	if notes.Inline(att.Type) && r.URL.Query().Get("download") == "" {
		disposition, typ = "inline", att.Type
	}
	h.Set("Content-Type", typ)
	if d := mime.FormatMediaType(disposition, map[string]string{"filename": att.Name}); d != "" {
		h.Set("Content-Disposition", d)
	} else {
		h.Set("Content-Disposition", disposition)
	}
	http.ServeContent(w, r, "", att.Created, f)
}

func (a notesArea) handleDetach(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := a.store.DeleteAttachment(currentUser(r).Name, id, r.PathValue("att")); err != nil {
		notesFail(w, r, err)
		return
	}
	noteTarget(r, "note/"+id)
	w.WriteHeader(http.StatusNoContent)
}

func (a notesArea) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Name   string `json:"name"`
		Parent string `json:"parent"`
	}
	if !readJSON(w, r, &q) {
		return
	}
	f, err := a.store.CreateFolder(currentUser(r).Name, q.Parent, q.Name)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	noteTarget(r, "folder/"+f.ID)
	writeJSON(w, http.StatusCreated, f)
}

func (a notesArea) handleUpdateFolder(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Name   *string `json:"name"`
		Parent *string `json:"parent"`
	}
	if !readJSON(w, r, &q) {
		return
	}
	id := r.PathValue("id")
	f, err := a.store.UpdateFolder(currentUser(r).Name, id, q.Name, q.Parent)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	noteTarget(r, "folder/"+id)
	writeJSON(w, http.StatusOK, f)
}

func (a notesArea) handleFolderContent(w http.ResponseWriter, r *http.Request) {
	folders, count, err := a.store.FolderContent(currentUser(r).Name, r.PathValue("id"))
	if err != nil {
		notesFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"folders": folders, "notes": count})
}

func (a notesArea) handleDeleteFolder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := a.store.DeleteFolder(currentUser(r).Name, id); err != nil {
		notesFail(w, r, err)
		return
	}
	noteTarget(r, "folder/"+id)
	w.WriteHeader(http.StatusNoContent)
}

// notesGrantView is a grant as the owner sees it.
type notesGrantView struct {
	Account string    `json:"account"`
	Write   bool      `json:"write"`
	Since   time.Time `json:"since,omitzero"`
}

func notesGrants(id, kind string, grants []notes.Grant) map[string]any {
	out := []notesGrantView{}
	for _, g := range grants {
		out = append(out, notesGrantView{Account: g.Account, Write: g.Write, Since: g.Since})
	}
	return map[string]any{"id": id, "kind": kind, "shares": out}
}

func (a notesArea) handleShares(w http.ResponseWriter, r *http.Request, kind string) {
	id := r.PathValue("id")
	grants, err := a.store.Shares(currentUser(r).Name, kind, id)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, notesGrants(id, kind, grants))
}

func (a notesArea) handleSetShares(w http.ResponseWriter, r *http.Request, kind string) {
	var q setSharesRequest
	if !readJSON(w, r, &q) {
		return
	}
	if q.Shares == nil {
		writeError(w, http.StatusBadRequest, "notes_share_invalid", "shares is required (an empty list ends sharing)")
		return
	}
	want := make([]notes.GrantSpec, 0, len(q.Shares))
	for _, s := range q.Shares {
		want = append(want, notes.GrantSpec{Account: s.Account, Write: s.Write})
	}
	id := r.PathValue("id")
	grants, err := a.store.SetShares(currentUser(r).Name, kind, id, want)
	if err != nil {
		notesFail(w, r, err)
		return
	}
	noteTarget(r, kind+"/"+id)
	writeJSON(w, http.StatusOK, notesGrants(id, kind, grants))
}

// handleEndShares: the owner ends sharing with everyone.
func (a notesArea) handleEndShares(w http.ResponseWriter, r *http.Request, kind string) {
	id := r.PathValue("id")
	if _, err := a.store.SetShares(currentUser(r).Name, kind, id, nil); err != nil {
		notesFail(w, r, err)
		return
	}
	noteTarget(r, kind+"/"+id)
	w.WriteHeader(http.StatusNoContent)
}

// handleLeave: a recipient takes a shared note or folder out of its view.
func (a notesArea) handleLeave(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := a.store.Leave(currentUser(r).Name, id); err != nil {
		notesFail(w, r, err)
		return
	}
	noteTarget(r, "shared/"+id)
	w.WriteHeader(http.StatusNoContent)
}

// notesForget drops the notes of an account that was deleted or made anew
// (pimForgetUser).
func (s *Server) notesForget(name string) {
	if s.opts.Notes == nil {
		return
	}
	if err := s.opts.Notes.ForgetUser(name); err != nil && !errors.Is(err, notes.ErrUnavailable) {
		slog.Warn("Notizen: notes of a deleted account not removed", "account", name, "err", err)
	}
}
