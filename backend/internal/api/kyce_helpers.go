package api

// The Kyce fields of Mail, Calendar, Contacts and Notizen and the preset
// schedules (docs/KYCE.md "Kyce in den Programmen", "Überwachung,
// Vorausschau und Rückblick"). Routes of the person's browser session like
// all of /api/v1/kyce (registerKyce's guards): a task of a field is an
// ordinary run of the account's Kyce, so its tools follow the rights, and a
// change waits for the approval card where the person chose "Nachfragen".
//
//   GET  /api/v1/kyce/helpers?from=mail  the tasks of a program and whether they may run
//   POST /api/v1/kyce/helpers/{id}       {items, text?, quote?, lang?, chat?} → 202 {chat, run, message}
//   GET  /api/v1/kyce/presets            the preset schedules
//   POST /api/v1/kyce/presets/{id}       {when?, params?} → 201 Schedule

import (
	"errors"
	"net/http"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/kyce"
)

func (s *Server) registerKyceHelpers(mux *routeMux) {
	g := s.guards()
	person := func(h http.HandlerFunc) http.HandlerFunc {
		return g.user(g.clusterLocal(g.browserOnly(kyceFromTitanOS(h))))
	}
	mux.HandleFunc("GET /api/v1/kyce/helpers", person(s.kyceHelpersRoute))
	mux.HandleFunc("POST /api/v1/kyce/helpers/{id}", person(s.kyceHelperRun))
	mux.HandleFunc("GET /api/v1/kyce/presets", person(s.kycePresetsRoute))
	mux.HandleFunc("POST /api/v1/kyce/presets/{id}", person(s.kycePresetCreate))
}

// kyceBlocked is why no run of the account can start now ("" none): off
// by an administrator, stopped for the NAS, stopped by the person, no
// model – the first that applies (as blockedReason of the page).
func (s *Server) kyceBlocked(u auth.User) string {
	switch {
	case s.kyceOff(u):
		return "off"
	case s.kyceApp().Stopped:
		return "admin"
	case s.kyceStopped(u):
		return "stopped"
	case s.kyceModelsFor(u).Text.Name == "":
		return "model"
	}
	return ""
}

// kyceHelperView is a task of a field as the program shows it.
type kyceHelperView struct {
	ID    string   `json:"id"`
	Kinds []string `json:"kinds"`
	Needs string   `json:"needs,omitempty"`
	Text  string   `json:"text,omitempty"`
	Block string   `json:"block,omitempty"`
	// Write is the area the task changes; Mode says how it runs: "do"
	// (changes, Asks: after the person's approval), "answer" (the area may
	// not be changed: the result only in the answer) or "read".
	Write string `json:"write,omitempty"`
	Mode  string `json:"mode"`
	Asks  bool   `json:"asks,omitempty"`
}

// kyceHelperMode is how a task runs for an account: "" not at all (its
// program's area may not be read), "read", "do" or "answer".
func (s *Server) kyceHelperMode(u auth.User, h kyce.Helper) (mode string, asks bool) {
	if s.kyceChoice(u, kyce.HelperApps[h.From].Area, kyceActRead) == "never" {
		return "", false
	}
	if h.Write == "" {
		return "read", false
	}
	switch s.kyceChoice(u, h.Write, kyceActWrite) {
	case "never":
		if h.Answer == "" {
			return "", false
		}
		return "answer", false
	case "ask":
		return "do", true
	}
	return "do", false
}

// kyceHelpersFor are the tasks of a program for an account.
func (s *Server) kyceHelpersFor(u auth.User, from string) []kyceHelperView {
	out := []kyceHelperView{}
	for _, h := range kyce.Helpers {
		if h.From != from {
			continue
		}
		mode, asks := s.kyceHelperMode(u, h)
		if mode == "" {
			continue
		}
		out = append(out, kyceHelperView{ID: h.ID, Kinds: h.Kinds, Needs: h.Needs, Text: h.TextIs, Block: h.Block, Write: h.Write, Mode: mode, Asks: asks})
	}
	return out
}

func (s *Server) kyceHelpersRoute(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	from := r.URL.Query().Get("from")
	app, ok := kyce.HelperApps[from]
	if !ok {
		writeError(w, http.StatusBadRequest, "kyce_invalid", "unknown program")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from":    from,
		"blocked": s.kyceBlocked(u),
		// read: Kyce may read the program's data at all (else the field
		// says so instead of offering tasks).
		"read":    s.kyceChoice(u, app.Area, kyceActRead) != "never",
		"helpers": s.kyceHelpersFor(u, from),
	})
}

// kyceHelperRun is POST /api/v1/kyce/helpers/{id}: starts the task as a
// run in a new chat ("Mail · Zusammenfassen: …") or, with chat, in the
// chat the field already has for the same thing.
func (s *Server) kyceHelperRun(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	h, ok := kyce.HelperByID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "kyce_not_found", "no such task")
		return
	}
	var in struct {
		kyce.HelperInput
		Chat string `json:"chat"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	mode, _ := s.kyceHelperMode(u, h)
	if mode == "" {
		writeError(w, http.StatusForbidden, "kyce_denied", "Kyce may not read this program's data for this account")
		return
	}
	if err := kyce.CheckHelper(h, &in.HelperInput); err != nil {
		kyceError(w, kyceInvalid{err.Error()})
		return
	}
	prompt := kyce.HelperPrompt(h, mode == "answer", in.HelperInput)
	if _, err := kyceQuestion(prompt); err != nil {
		kyceError(w, err)
		return
	}
	task := kyceTask{u: u, kind: kyce.KindChat, prompt: prompt, title: kyce.HelperTitle(h, in.HelperInput)}
	if in.Chat != "" {
		if !kyce.ValidChatID(in.Chat) {
			writeError(w, http.StatusNotFound, "kyce_not_found", "no such chat")
			return
		}
		c, err := s.kyceStore(u).Chat(in.Chat)
		if err != nil {
			kyceError(w, err)
			return
		}
		if c.Kind != kyce.KindChat && c.Kind != "" {
			writeError(w, http.StatusConflict, "kyce_invalid", "only a chat takes questions")
			return
		}
		task.chat, task.title = in.Chat, ""
	}
	started, err := s.kyceStart(task)
	if err != nil {
		kyceError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, started)
}

// kycePresetView is a preset with whether Kyce may do it for the account.
type kycePresetView struct {
	kyce.Preset
	Available bool `json:"available"`
	// Missing is the first area Kyce may not read for it.
	Missing string `json:"missing,omitempty"`
}

func (s *Server) kycePresetsFor(u auth.User) []kycePresetView {
	out := []kycePresetView{}
	for _, p := range kyce.Presets {
		v := kycePresetView{Preset: p, Available: true}
		for _, a := range p.Areas {
			if s.kyceChoice(u, a, kyceActRead) == "never" {
				v.Available, v.Missing = false, a
				break
			}
		}
		// The NAS's state is for owners and administrators only; a person
		// without it does not see the preset at all.
		if v.Missing == "nas.view" && !u.Role.CanAdminister() {
			continue
		}
		out = append(out, v)
	}
	return out
}

func (s *Server) kycePresetsRoute(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	writeJSON(w, http.StatusOK, map[string]any{"presets": s.kycePresetsFor(u), "zone": s.kyceZone().String(), "quiet": kyce.QuietAnswer})
}

// kycePresetCreate is POST /api/v1/kyce/presets/{id}: the schedule of the
// preset, counted like every schedule (at most kyce.ScheduleMax).
func (s *Server) kycePresetCreate(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	p, ok := kyce.PresetByID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "kyce_not_found", "no such preset")
		return
	}
	var in kyce.PresetArgs
	if !readJSONBody(w, r, &in) {
		return
	}
	for _, a := range p.Areas {
		if s.kyceChoice(u, a, kyceActRead) == "never" {
			writeError(w, http.StatusForbidden, "kyce_denied", "Kyce may not read "+a+" for this account")
			return
		}
	}
	args, err := kyce.PresetSchedule(p, in)
	if err != nil {
		kyceError(w, kyceInvalid{err.Error()})
		return
	}
	store := s.kyceStore(u)
	x, err := store.CreateSchedule(args, "", time.Now(), s.kyceZone())
	if err != nil {
		if !errors.Is(err, kyce.ErrNotFound) {
			err = kyceInvalid{err.Error()}
		}
		kyceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.kyceScheduleViewOf(store, x, nil))
}
