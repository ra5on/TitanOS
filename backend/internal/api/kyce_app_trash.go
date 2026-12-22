package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// The trash of Kyce (owner 07.12.2026: Kyce deletes only into the trash).
// Files and mails have one of their own; calendars, address books and
// reminder lists do not: a delete there is for good. So before Kyce deletes
// an event, a contact or a reminder, titand keeps a copy of the object for
// kyceTrashKeepFor, and the person can put it back in Settings › Kyce. No
// copy, no delete. The copies lie with the private data of TitanOS
// (.titanos/kyce-trash/<account>/), next to Kyce's own data.

const (
	kyceTrashKeepFor = 30 * 24 * time.Hour
	kyceTrashMax     = 500 // per account; the oldest go first
)

var kyceTrashMu sync.Mutex

// kyceTrashTools are the deletes without a trash of their own, and what
// their id names.
var kyceTrashTools = map[string]pimstore.Kind{
	"calendar_delete": pimstore.Calendar,
	"contacts_delete": pimstore.Contacts,
	"tasks_delete":    pimstore.Tasks,
}

type kyceTrashEntry struct {
	ID      string        `json:"id"`
	Tool    string        `json:"tool"`
	Kind    pimstore.Kind `json:"kind"`
	Owner   string        `json:"owner"`
	Col     string        `json:"col"`
	View    string        `json:"view"` // the id of the collection as the person sees it
	Name    string        `json:"name"`
	Summary string        `json:"summary"`
	Deleted time.Time     `json:"deleted"`
	// After is the ETag the object had after the delete when it is still
	// there (one occurrence of a series): it is put back only over that.
	After string `json:"after,omitempty"`
	Data  []byte `json:"data,omitempty"`
}

// kyceTrashDir is where the copies of an account lie: on the system data
// volume, like the notifications, never on the stick.
func (s *Server) kyceTrashDir(account string) (string, bool) {
	if account == "" || account != filepath.Base(account) || strings.HasPrefix(account, ".") {
		return "", false
	}
	if s.kyce.trash != "" {
		return filepath.Join(s.kyce.trash, account), true
	}
	if s.core().storage == nil {
		return "", false
	}
	var volume string
	if home := s.opts.SystemData; home != nil {
		volume = home.Volume("kyce-trash")
	} else if mounted := s.core().storage.Mounted(); len(mounted) > 0 {
		slices.Sort(mounted)
		volume = mounted[0]
	}
	if volume == "" {
		return "", false
	}
	return filepath.Join(s.core().storage.MountPoint(volume), ".titanos", "kyce-trash", account), true
}

// kyceForgetTrash removes the copies of a removed account. The folder goes
// by the name alone, so a new account must not find it.
func (s *Server) kyceForgetTrash(account string) {
	dir, ok := s.kyceTrashDir(account)
	if !ok {
		return
	}
	kyceTrashMu.Lock()
	defer kyceTrashMu.Unlock()
	if err := os.RemoveAll(dir); err != nil {
		slog.Warn("Kyce trash of a removed account not removed", "account", account, "err", err)
	}
}

// kyceTrashObject finds the object a delete names.
func kyceTrashObject(tool, id string) (col, name string, err error) {
	switch tool {
	case "calendar_delete":
		col, name, _, err = parseCalID(id)
	case "contacts_delete":
		col, name, err = parseCardRef(id)
	case "tasks_delete":
		col, name, err = parseTaskID(id)
	}
	return col, name, err
}

// kyceTrashKeep keeps the copy before a delete. It returns a function to
// call after the delete: with true it notes the state after it, with false
// (the delete failed) the copy goes again. Nil for a tool that needs none.
func (s *Server) kyceTrashKeep(u auth.User, tool string, planned personalPlanned) (func(deleted bool), error) {
	kind, ok := kyceTrashTools[tool]
	if !ok {
		return nil, nil
	}
	refuse := toolcatalog.Errorf("TitanOS could not keep a copy for the Kyce trash, so nothing was deleted")
	store := s.opts.PIM
	dir, ok := s.kyceTrashDir(u.Name)
	if store == nil || !ok {
		return nil, refuse
	}
	var args struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(planned.Args, &args) != nil {
		return nil, refuse
	}
	col, name, err := kyceTrashObject(tool, args.ID)
	if err != nil {
		return nil, err
	}
	ref, err := s.personalPIMBox(u).pimResolve(kind, col, true)
	if err != nil {
		return nil, err
	}
	obj, err := store.Get(kind, ref.Owner, ref.Col, name)
	if err != nil {
		return nil, err
	}
	var idb [12]byte
	if _, err := rand.Read(idb[:]); err != nil {
		return nil, refuse
	}
	e := kyceTrashEntry{ID: hex.EncodeToString(idb[:]), Tool: tool, Kind: kind, Owner: ref.Owner, Col: ref.Col, View: col, Name: name,
		Summary: personalLimitText(planned.Summary, 300), Deleted: time.Now().UTC(), Data: obj.Data}
	// Saved first, so that a delete never runs without its copy.
	if err := kyceTrashSave(dir, e); err != nil {
		return nil, refuse
	}
	return func(deleted bool) {
		if !deleted {
			kyceTrashMu.Lock()
			_ = os.Remove(filepath.Join(dir, e.ID+".json"))
			kyceTrashMu.Unlock()
			return
		}
		if after, err := store.Get(kind, ref.Owner, ref.Col, name); err == nil {
			e.After = after.ETag
			_ = kyceTrashSave(dir, e)
		}
	}, nil
}

func kyceTrashSave(dir string, e kyceTrashEntry) error {
	kyceTrashMu.Lock()
	defer kyceTrashMu.Unlock()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if err := kyceWritePrivate(filepath.Join(dir, e.ID+".json"), data); err != nil {
		return err
	}
	kyceTrashPruneLocked(dir, time.Now())
	return nil
}

// kyceTrashLoadLocked reads the entries of an account, newest first, and
// forgets those past their time.
func kyceTrashLoadLocked(dir string, now time.Time) []kyceTrashEntry {
	names, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	out := []kyceTrashEntry{}
	for _, p := range names {
		data, err := os.ReadFile(p)
		var e kyceTrashEntry
		if err != nil || json.Unmarshal(data, &e) != nil || e.ID+".json" != filepath.Base(p) {
			continue
		}
		if now.Sub(e.Deleted) > kyceTrashKeepFor {
			_ = os.Remove(p)
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Deleted.After(out[j].Deleted) })
	return out
}

func kyceTrashPruneLocked(dir string, now time.Time) {
	entries := kyceTrashLoadLocked(dir, now)
	for _, e := range entries[min(len(entries), kyceTrashMax):] {
		_ = os.Remove(filepath.Join(dir, e.ID+".json"))
	}
}

func kyceValidTrashID(id string) bool {
	if len(id) != 24 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

// kyceTrashList is GET /api/v1/kyce-app/trash: what Kyce deleted, without
// the data.
func (s *Server) kyceTrashList(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	out := []kyceTrashEntry{}
	if dir, ok := s.kyceTrashDir(u.Name); ok {
		kyceTrashMu.Lock()
		out = kyceTrashLoadLocked(dir, time.Now())
		kyceTrashMu.Unlock()
		for i := range out {
			out[i].Data = nil
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"trash": out, "keepDays": int(kyceTrashKeepFor / (24 * time.Hour))})
}

// kyceTrashRestore is POST /api/v1/kyce-app/trash/{id}/restore: the copy
// goes back where it was, with the rights the person has there now.
func (s *Server) kyceTrashRestore(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	id := r.PathValue("id")
	dir, ok := s.kyceTrashDir(u.Name)
	if !ok || !kyceValidTrashID(id) || s.opts.PIM == nil {
		writeError(w, http.StatusNotFound, "not_found", "not in the trash")
		return
	}
	kyceTrashMu.Lock()
	defer kyceTrashMu.Unlock()
	path := filepath.Join(dir, id+".json")
	data, err := os.ReadFile(path)
	var e kyceTrashEntry
	if err != nil || json.Unmarshal(data, &e) != nil || e.ID != id {
		writeError(w, http.StatusNotFound, "not_found", "not in the trash")
		return
	}
	// The collection is resolved again: a share taken back since then
	// takes the way back too.
	ref, err := s.personalPIMBox(u).pimResolve(e.Kind, e.View, true)
	if err != nil || ref.Owner != e.Owner || ref.Col != e.Col {
		writeError(w, http.StatusForbidden, "kyce_trash_gone", "the calendar, list or address book is no longer there or not writable")
		return
	}
	opt := pimstore.PutOptions{IfNoneMatch: e.After == "", IfMatch: e.After}
	if _, err := s.opts.PIM.Put(e.Kind, e.Owner, e.Col, e.Name, e.Data, opt); err != nil {
		if errors.Is(err, pimstore.ErrPrecondition) {
			writeError(w, http.StatusConflict, "kyce_trash_changed", "it was changed or made again since then")
			return
		}
		writeError(w, http.StatusInternalServerError, "kyce_failed", "could not put it back")
		return
	}
	_ = os.Remove(path)
	writeJSON(w, http.StatusOK, map[string]any{"restored": true})
}

// kyceWritePrivate writes a file of the trash whole or not at all.
func kyceWritePrivate(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
