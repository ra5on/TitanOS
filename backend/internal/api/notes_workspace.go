package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/ra5on/TitanOS/backend/internal/notes"
)

// Personal shortcuts reference the viewer's existing note and folder handles.
// Access to their contents always goes through the normal notes routes.
type noteShortcut struct {
	Kind   string `json:"kind"`
	Note   string `json:"note,omitempty"`
	Target string `json:"target,omitempty"`
	Folder string `json:"folder,omitempty"`
	Query  string `json:"query,omitempty"`
}
type noteWorkspace struct {
	Entries []noteShortcut `json:"entries"`
}

func (s noteShortcut) valid() bool {
	switch s.Kind {
	case "filter":
		return s.Note == "" && s.Target == "" && s.Folder == "" && strings.TrimSpace(s.Query) != "" && len(s.Query) <= 200 && strings.IndexFunc(s.Query, unicode.IsControl) < 0
	case "location":
		return notes.ValidHandle(s.Note) && notes.ValidHandle(s.Folder) && s.Target == "" && s.Query == ""
	case "bookmark":
		return notes.ValidHandle(s.Note) && len(s.Target) <= 80 && strings.IndexFunc(s.Target, unicode.IsControl) < 0 && s.Folder == "" && s.Query == ""
	default:
		return false
	}
}

func (a prefsArea) changeNoteWorkspace(w http.ResponseWriter, r *http.Request, value json.RawMessage) {
	var change struct {
		Entry  noteShortcut `json:"entry"`
		Remove bool         `json:"remove"`
	}
	if json.Unmarshal(value, &change) != nil || !change.Entry.valid() {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid note shortcut")
		return
	}
	result := noteWorkspace{Entries: []noteShortcut{}}
	limit := errors.New("too many note shortcuts")
	err := a.prefs.update(currentUser(r).Name, "notesworkspace", func(stored json.RawMessage) (json.RawMessage, error) {
		if len(stored) > 0 {
			if err := json.Unmarshal(stored, &result); err != nil {
				return nil, err
			}
		}
		i := slices.Index(result.Entries, change.Entry)
		switch {
		case change.Remove && i >= 0:
			result.Entries = slices.Delete(result.Entries, i, i+1)
		case !change.Remove && i < 0:
			if len(result.Entries) >= 300 {
				return nil, limit
			}
			result.Entries = append(result.Entries, change.Entry)
		}
		return json.Marshal(result)
	})
	if errors.Is(err, limit) {
		writeError(w, http.StatusConflict, "bad_request", "shortcut limit reached")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "config_write_failed", "could not save note shortcut")
		return
	}
	writeJSON(w, http.StatusOK, result)
}
