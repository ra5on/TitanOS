package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ra5on/TitanOS/backend/internal/docker"

	"github.com/ra5on/TitanOS/backend/internal/config"
	"github.com/ra5on/TitanOS/backend/internal/webapps"
)

// preferenceKinds are the per-account settings the web UI stores. The
// backend keeps them as opaque JSON objects; their shape belongs to the UI.
// "androiddesktop" (1.19) is the Android app's own desktop when the account
// switches on "eigene Einrichtung für Android"; same shape as "desktop", the
// web never writes it (docs/ANDROID-APP.md, Arbeitsplatz).
var preferenceKinds = []string{"appearance", "dashboard", "sound", "docker", "vnc", "files", "fileviews", "bell", "shares", "hints", "desktop", "fileapps", "fileappsdocker", "calendar", "order", "contacts", "androiddesktop", "notesworkspace"}

// maxBackgroundBytes limits an uploaded background image. It is stored on the stick.
const maxBackgroundBytes = 10 << 20

// Up to 100 individually configured dashboard tiles no longer fit 64 KiB.
// Keep this exception per preference kind; other JSON endpoints stay bounded.
const maxDashboardPreferences = 512 << 10

var backgroundTypes = []string{"image/jpeg", "image/png", "image/webp"}

// preferences reads and writes /config/users/<name>/<kind>.json and keeps
// what it has read in memory, so that loading a page does not wake the stick.
type preferences struct {
	store *config.Store

	mu    sync.Mutex
	cache map[string]json.RawMessage // key: user + "/" + kind
	// updateMu runs one read-change-write (update) at a time.
	updateMu sync.Mutex
	// locks caches the field lockMinutes of the desktop preferences per
	// account, read on every request of a session (session_lock.go).
	locks map[string]lockTimes
	// lockFailed is when reading them last failed, per account.
	lockFailed map[string]time.Time
}

func newPreferences(store *config.Store) *preferences {
	return &preferences{store: store, cache: map[string]json.RawMessage{}}
}

func preferenceFile(user, kind string) string {
	return "users/" + user + "/" + kind + ".json"
}

// get returns the stored JSON object, or nil if nothing was stored yet.
func (p *preferences) get(user, kind string) (json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := user + "/" + kind
	if value, ok := p.cache[key]; ok {
		return value, nil
	}
	data, err := p.store.Read(preferenceFile(user, kind))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		data = nil
	case err != nil:
		return nil, err
	case !isJSONObject(data):
		slog.Warn("ignoring damaged preferences", "user", user, "kind", kind)
		data = nil
	}
	p.cache[key] = data
	return data, nil
}

func (p *preferences) set(user, kind string, value json.RawMessage) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	// The web UI saves on many occasions; what is stored already is not
	// written to the stick again, and the stick is not even asked.
	if old, ok := p.cache[user+"/"+kind]; ok && old != nil && bytes.Equal(bytes.TrimSpace(old), bytes.TrimSpace(value)) {
		return nil
	}
	if err := p.store.Write(preferenceFile(user, kind), append(bytes.TrimSpace(value), '\n')); err != nil {
		return err
	}
	p.cache[user+"/"+kind] = value
	if kind == "desktop" {
		delete(p.locks, user)
		delete(p.lockFailed, user)
	}
	return nil
}

// forget drops what is cached for a deleted account.
func (p *preferences) forget(user string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, kind := range preferenceKinds {
		delete(p.cache, user+"/"+kind)
	}
	delete(p.locks, user)
}

func isJSONObject(data []byte) bool {
	var object map[string]json.RawMessage
	return json.Unmarshal(data, &object) == nil && object != nil
}

// prefsArea is the preferences and backgrounds of each account; an area
// with narrow dependencies (PLAN 8a, see fansArea). store holds the
// backgrounds, prefs the preferences.
type prefsArea struct {
	store *config.Store
	prefs *preferences
	// calendarChanged is told when an account's preference "calendar"
	// changed (1.13: the reminders are planned again).
	calendarChanged func(user string)
}

func (a prefsArea) register(mux *routeMux, user func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/preferences", user(a.handleGetPreferences))
	mux.HandleFunc("PUT /api/v1/preferences/{kind}", user(a.handlePutPreferences))
	mux.HandleFunc("GET /api/v1/background/{id}", user(a.handleGetDashboardImage))
	mux.HandleFunc("GET /api/v1/background", user(a.handleGetBackground))
	mux.HandleFunc("PUT /api/v1/background", user(a.handlePutBackground))
	mux.HandleFunc("DELETE /api/v1/background", user(a.handleDeleteBackground))
}

func (a prefsArea) handleGetPreferences(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r).Name
	res := map[string]json.RawMessage{}
	for _, kind := range preferenceKinds {
		value, err := a.prefs.get(user, kind)
		if err == nil && kind == "fileviews" && value == nil {
			value, err = a.prefs.initialFileViews(user)
		}
		if err != nil {
			slog.Error("read preferences", "user", user, "kind", kind, "err", err)
			writeError(w, http.StatusServiceUnavailable, "config_unavailable", "/config could not be read")
			return
		}
		if value == nil {
			value = json.RawMessage("null")
		}
		res[kind] = value
	}
	writeJSON(w, http.StatusOK, res)
}

func (a prefsArea) handlePutPreferences(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !slices.Contains(preferenceKinds, kind) {
		writeError(w, http.StatusNotFound, "not_found", "no such preference")
		return
	}
	var value json.RawMessage
	if kind == "dashboard" && isMultipartImageUpload(r) {
		a.handlePutDashboardImages(w, r)
		return
	}
	if kind == "dashboard" {
		r.Body = http.MaxBytesReader(w, r.Body, maxDashboardPreferences)
		if !readJSONBody(w, r, &value) {
			return
		}
	} else if !readJSON(w, r, &value) {
		return
	}
	if !isJSONObject(value) {
		writeError(w, http.StatusBadRequest, "bad_request", "preferences must be a JSON object")
		return
	}
	if kind == "dashboard" {
		a.saveDashboard(w, r, value, nil)
		return
	}
	if kind == "notesworkspace" {
		a.changeNoteWorkspace(w, r, value)
		return
	}
	if kind == "fileviews" {
		a.changeFileView(w, r, value)
		return
	}
	if kind == "fileappsdocker" && !validDockerFileApps(value) {
		writeError(w, http.StatusBadRequest, "bad_request", `fileappsdocker maps file endings (lower case, without dot) to "docker:<app>"`)
		return
	}
	if kind == "contacts" && !validContactsPrefs(value) {
		writeError(w, http.StatusBadRequest, "bad_request", `contacts holds me: the id of the own card (at most 256 bytes)`)
		return
	}
	if kind == "calendar" {
		if !validCalendarPrefs(value) {
			writeError(w, http.StatusBadRequest, "bad_request", `calendar holds hidden: a list of calendar ids, reminderHints and reminderPush: true or false`)
			return
		}
		// 1.13: the keys sent replace theirs, the others stay (hidden and
		// the reminders' choice are saved apart).
		user := currentUser(r).Name
		if err := a.prefs.update(user, kind, func(stored json.RawMessage) (json.RawMessage, error) {
			return mergeCalendarPrefs(stored, value)
		}); err != nil {
			slog.Error("write preferences", "user", user, "kind", kind, "err", err)
			writeError(w, http.StatusInternalServerError, "config_write_failed", "the settings could not be saved to /config")
			return
		}
		if a.calendarChanged != nil {
			a.calendarChanged(user)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if kind == "order" {
		if !validOrderPrefs(value) {
			writeError(w, http.StatusBadRequest, "bad_request", `order holds mail (mailbox id to folder paths), contacts and calendar (lists of ids), files and filesHidden (side bar entries of Dateien)`)
			return
		}
		user := currentUser(r).Name
		if err := a.prefs.update(user, kind, func(stored json.RawMessage) (json.RawMessage, error) {
			return mergeOrderPrefs(stored, value)
		}); err != nil {
			slog.Error("write preferences", "user", user, "kind", kind, "err", err)
			writeError(w, http.StatusInternalServerError, "config_write_failed", "the settings could not be saved to /config")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if kind == "fileapps" && !validFileApps(value) {
		writeError(w, http.StatusBadRequest, "bad_request", `fileapps maps file endings (lower case, without dot) to "webapp:<id>" or "editor"`)
		return
	}
	user := currentUser(r).Name
	if err := a.prefs.set(user, kind, value); err != nil {
		slog.Error("write preferences", "user", user, "kind", kind, "err", err)
		writeError(w, http.StatusInternalServerError, "config_write_failed", "the settings could not be saved to /config")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func backgroundFile(user string) string {
	return "users/" + user + "/background"
}

func (a prefsArea) handleGetBackground(w http.ResponseWriter, r *http.Request) {
	data, err := a.store.Read(backgroundFile(currentUser(r).Name))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "no background image")
		return
	}
	contentType := http.DetectContentType(data)
	if !slices.Contains(backgroundTypes, contentType) {
		writeError(w, http.StatusNotFound, "not_found", "no background image")
		return
	}
	// The web UI adds a version to the URL whenever the image changes, so the
	// browser may keep it and the stick is read once per image.
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Write(data)
}

func (a prefsArea) handlePutBackground(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBackgroundBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the image is larger than 10 MB")
		} else {
			writeError(w, http.StatusBadRequest, "bad_request", "could not read the image")
		}
		return
	}
	if !slices.Contains(backgroundTypes, http.DetectContentType(data)) {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_type", "the image must be JPEG, PNG or WebP")
		return
	}
	user := currentUser(r).Name
	if err := a.store.Write(backgroundFile(user), data); err != nil {
		slog.Error("write background", "user", user, "err", err)
		writeError(w, http.StatusInternalServerError, "config_write_failed", "the image could not be saved to /config")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a prefsArea) handleDeleteBackground(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r).Name
	if err := a.store.Remove(backgroundFile(user)); err != nil {
		slog.Error("remove background", "user", user, "err", err)
		writeError(w, http.StatusInternalServerError, "config_write_failed", "the image could not be removed from /config")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fileAppsExt is a file ending as the default apps store it (PLAN 66).
var fileAppsExt = regexp.MustCompile(`^[a-z0-9]{1,10}$`)

// validDockerFileApps checks the preference kind fileappsdocker (PLAN 72):
// the default Docker app per file ending, {"3mf":"docker:bambu-lab"}. It is
// a kind of its own, so that titand 0.66 keeps reading and writing
// fileapps unchanged after going back.
func validDockerFileApps(value json.RawMessage) bool {
	var m map[string]string
	if json.Unmarshal(value, &m) != nil || len(m) > 200 {
		return false
	}
	for ext, app := range m {
		name, ok := strings.CutPrefix(app, "docker:")
		if !fileAppsExt.MatchString(ext) || !ok || !docker.ValidAppName(name) {
			return false
		}
	}
	return true
}

// validFileApps checks the preference kind fileapps: the default app per
// file ending, {"docx":"webapp:wordcraft","txt":"editor"}.
func validFileApps(value json.RawMessage) bool {
	var m map[string]string
	if json.Unmarshal(value, &m) != nil || len(m) > 200 {
		return false
	}
	for ext, app := range m {
		if !fileAppsExt.MatchString(ext) {
			return false
		}
		if app == "editor" {
			continue
		}
		id, ok := strings.CutPrefix(app, "webapp:")
		if _, known := webapps.Lookup(id); !ok || !known {
			return false
		}
	}
	return true
}

// replaceOpenWith points every account's "open with" choice from one app
// to another ("webapp:wordcraft" → "webapp:t-word"). Files of accounts
// without such a choice are not written (the stick is written rarely).
func (p *preferences) replaceOpenWith(from, to string) error {
	users, err := p.store.List("users")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	var errs []error
	for _, user := range users {
		data, err := p.get(user, "fileapps")
		if err != nil || data == nil {
			continue
		}
		var m map[string]string
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		changed := false
		for ext, app := range m {
			if app == from {
				m[ext], changed = to, true
			}
		}
		if !changed {
			continue
		}
		out, err := json.Marshal(m)
		if err == nil {
			err = p.set(user, "fileapps", out)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// validContactsPrefs checks the kind "contacts" (1.15, Kontakte "Meine
// Karte"): {} or {"me": "<id of the card>"}, the id at most 256 bytes of
// UTF-8 without control characters; since 1.48 (§129) also "sort":
// "first" or "last" (the order of the list); nothing else.
func validContactsPrefs(value json.RawMessage) bool {
	var top map[string]json.RawMessage
	if json.Unmarshal(value, &top) != nil {
		return false
	}
	for key, raw := range top {
		if key == "sort" {
			var sort string
			if json.Unmarshal(raw, &sort) != nil || (sort != "first" && sort != "last") {
				return false
			}
			continue
		}
		if key != "me" {
			return false
		}
		var me string
		if json.Unmarshal(raw, &me) != nil || len(me) > 256 || !utf8.ValidString(me) {
			return false
		}
		for _, r := range me {
			if unicode.IsControl(r) {
				return false
			}
		}
	}
	return true
}
