package api

// The routes of the built-in Kyce for the web UI (docs/KYCE.md "API"):
// /api/v1/kyce/…, only with the browser session of the person
// (user + clusterLocal + browserOnly, changes only from a page of TitanOS
// itself), never with an API token, never as an MCP tool. Each account
// sees only its own chats, memory, skills and schedules.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/kyce"
)

// ---------- the stream ----------

// maxKyceStreams is how many streams an account may have open; a new one
// ends the oldest.
const maxKyceStreams = 6

type kyceStreamEvent struct {
	name string
	data []byte
}

type kyceSub struct {
	ch   chan kyceStreamEvent
	lost atomic.Bool
}

// kyceHub hands the events of the runs of an account to its streams.
type kyceHub struct {
	mu   sync.Mutex
	subs map[string][]*kyceSub
}

func (h *kyceHub) subscribe(user string) (*kyceSub, func()) {
	sub := &kyceSub{ch: make(chan kyceStreamEvent, 256)}
	h.mu.Lock()
	if h.subs == nil {
		h.subs = map[string][]*kyceSub{}
	}
	if list := h.subs[user]; len(list) >= maxKyceStreams {
		close(list[0].ch)
		h.subs[user] = list[1:]
	}
	h.subs[user] = append(h.subs[user], sub)
	h.mu.Unlock()
	var once sync.Once
	return sub, func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			list := h.subs[user]
			if i := slices.Index(list, sub); i >= 0 {
				close(sub.ch)
				h.subs[user] = slices.Delete(slices.Clone(list), i, i+1)
			}
		})
	}
}

// publish never blocks: a stream that falls behind is told to resync.
func (h *kyceHub) publish(user, name string, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, sub := range h.subs[user] {
		select {
		case sub.ch <- kyceStreamEvent{name, data}:
		default:
			sub.lost.Store(true)
		}
	}
}

// kyceEventView is an event of a run in the stream.
type kyceEventView struct {
	Chat string `json:"chat"`
	Run  string `json:"run"`
	kyce.Event
}

func (s *Server) kyceStream(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	sub, cancel := s.kyce.hub.subscribe(user.Name)
	defer cancel()
	holds, stop := s.whileLoginHolds(r, user)
	defer stop()
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "event: ready\ndata: %s\n\n", mustJSON(map[string]any{"running": s.kyceRunning(user)}))
	_ = rc.Flush()
	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()
	for {
		select {
		case <-holds.Done():
			return
		case <-keepAlive.C:
			fmt.Fprint(w, ": keep-alive\n\n")
		case ev, ok := <-sub.ch:
			if !ok {
				return
			}
			if sub.lost.Swap(false) {
				fmt.Fprint(w, "event: resync\ndata: {}\n\n")
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.name, ev.data)
		}
		if rc.Flush() != nil {
			return
		}
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// kyceRunView is a run going on.
type kyceRunView struct {
	Run      string      `json:"run"`
	Chat     string      `json:"chat"`
	Kind     string      `json:"kind"`
	Started  time.Time   `json:"started"`
	Content  string      `json:"content"`
	Thinking string      `json:"thinking,omitempty"`
	Steps    []kyce.Step `json:"steps"`
	Foreign  bool        `json:"foreign,omitempty"`
}

func (r *kyceRunState) view() kyceRunView {
	r.mu.Lock()
	defer r.mu.Unlock()
	return kyceRunView{Run: r.id, Chat: r.chat, Kind: r.kind, Started: r.started, Content: r.content, Thinking: r.thinking, Steps: slices.Clone(r.steps), Foreign: r.tainted}
}

func (s *Server) kyceRunning(u auth.User) []kyceRunView {
	s.kyce.mu.Lock()
	var list []*kyceRunState
	for _, r := range s.kyce.runs {
		if r.account == u.Name && r.chat != "" {
			list = append(list, r)
		}
	}
	s.kyce.mu.Unlock()
	out := []kyceRunView{}
	for _, r := range list {
		out = append(out, r.view())
	}
	slices.SortFunc(out, func(a, b kyceRunView) int { return a.Started.Compare(b.Started) })
	return out
}

// ---------- errors ----------

// kyceError answers an error of the store or a run.
func kyceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, kyce.ErrNotFound):
		writeError(w, http.StatusNotFound, "kyce_not_found", err.Error())
	case errors.Is(err, errKyceOff):
		writeError(w, http.StatusConflict, "kyce_off", "an administrator switched Kyce off for this account")
	case errors.Is(err, errKyceStopped):
		writeError(w, http.StatusConflict, "kyce_stopped", "Kyce is stopped")
	case errors.Is(err, errKyceBusy):
		writeError(w, http.StatusConflict, "kyce_busy", "a run of this chat is going on")
	case errors.Is(err, errKyceTooMany):
		writeError(w, http.StatusTooManyRequests, "kyce_too_many", "too many runs at once")
	case errors.Is(err, errKyceNoModel):
		writeError(w, http.StatusServiceUnavailable, "kyce_model_unset", "no model chosen by the administrator")
	case errors.Is(err, errKyceNoVolume), errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusServiceUnavailable, "kyce_no_volume", "no data volume for Kyce")
	case errors.Is(err, kyce.ErrTooManyChats):
		writeError(w, http.StatusConflict, "kyce_too_many_chats", err.Error())
	case errors.Is(err, kyce.ErrChatFull):
		writeError(w, http.StatusConflict, "kyce_chat_full", err.Error())
	default:
		var bad kyceInvalid
		if errors.As(err, &bad) {
			writeError(w, http.StatusBadRequest, "kyce_invalid", bad.Error())
			return
		}
		slog.Warn("Kyce request failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "kyce_failed", "Kyce data not readable or writable")
	}
}

// kyceInvalid is input the person can fix (the German text says what).
type kyceInvalid struct{ msg string }

func (e kyceInvalid) Error() string { return e.msg }

// ---------- routes ----------

func (s *Server) registerKyce(mux *routeMux) {
	g := s.guards()
	person := func(h http.HandlerFunc) http.HandlerFunc {
		return g.user(g.clusterLocal(g.browserOnly(kyceFromTitanOS(h))))
	}
	mux.HandleFunc("GET /api/v1/kyce/state", person(s.kyceStateRoute))
	mux.HandleFunc("PUT /api/v1/kyce/stop", person(s.kyceStopRoute))
	mux.HandleFunc("GET /api/v1/kyce/events", person(s.kyceStream))
	mux.HandleFunc("GET /api/v1/kyce/chats", person(s.kyceChatsRoute))
	mux.HandleFunc("POST /api/v1/kyce/chats", person(s.kyceChatCreate))
	mux.HandleFunc("GET /api/v1/kyce/chats/{id}", person(s.kyceChatRoute))
	mux.HandleFunc("PATCH /api/v1/kyce/chats/{id}", person(s.kyceChatPatch))
	mux.HandleFunc("DELETE /api/v1/kyce/chats/{id}", person(s.kyceChatDelete))
	mux.HandleFunc("POST /api/v1/kyce/chats/{id}/messages", person(s.kyceChatSend))
	mux.HandleFunc("POST /api/v1/kyce/chats/{id}/stop", person(s.kyceChatStop))
	mux.HandleFunc("GET /api/v1/kyce/memory", person(s.kyceMemoryRoute))
	mux.HandleFunc("PUT /api/v1/kyce/memory", person(s.kyceMemoryRoute))
	mux.HandleFunc("GET /api/v1/kyce/skills", person(s.kyceSkillsRoute))
	mux.HandleFunc("POST /api/v1/kyce/skills", person(s.kyceSkillPut))
	mux.HandleFunc("GET /api/v1/kyce/skills/{name}", person(s.kyceSkillRoute))
	mux.HandleFunc("PUT /api/v1/kyce/skills/{name}", person(s.kyceSkillPut))
	mux.HandleFunc("DELETE /api/v1/kyce/skills/{name}", person(s.kyceSkillDelete))
	mux.HandleFunc("GET /api/v1/kyce/schedules", person(s.kyceSchedulesRoute))
	mux.HandleFunc("POST /api/v1/kyce/schedules", person(s.kyceScheduleCreate))
	mux.HandleFunc("POST /api/v1/kyce/schedules/{id}/{action}", person(s.kyceScheduleAction))
	mux.HandleFunc("PUT /api/v1/kyce/schedules/{id}", person(s.kyceScheduleUpdate))
	mux.HandleFunc("DELETE /api/v1/kyce/schedules/{id}", person(s.kyceScheduleDelete))
	s.registerKyceProjects(mux, person)
	s.registerKycePhones(mux, person)
}

// kyceStateRoute is GET /api/v1/kyce/state: what the page needs first.
func (s *Server) kyceStateRoute(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	v := s.kyceApp()
	own, off := false, false
	if a, ok := v.Accounts[u.Name]; ok && a.Created.Equal(u.Created) {
		own, off = a.Stopped, a.Off
	}
	models := s.kyceModelsFor(u)
	writeJSON(w, http.StatusOK, map[string]any{
		"stopped":      own,
		"adminStopped": v.Stopped,
		// off: an administrator switched Kyce off for this account; the
		// person cannot switch it on (PUT /kyce/stop leaves it).
		"off":     off,
		"models":  models,
		"ready":   models.Text.Name != "" && !own && !off && !v.Stopped,
		"running": s.kyceRunning(u),
		"limits": map[string]any{
			"memory": kyce.MemoryLimits["memory"], "user": kyce.MemoryLimits["user"],
			"skills": kyce.SkillMax, "skillChars": kyce.SkillMaxChars, "schedules": kyce.ScheduleMax,
			"projects": kyce.ProjectMax, "projectItems": kyce.ProjectItems, "projectFiles": kyce.ProjectFiles,
			"question": kyce.MaxQuestion, "title": kyce.MaxTitle,
		},
	})
}

// kyceStopRoute is PUT /api/v1/kyce/stop {"stopped": bool}: the person's
// emergency stop. On, it ends the runs of the account and keeps new ones
// and the schedules from starting until it is off again. It never touches
// the administrator's Off of the account.
func (s *Server) kyceStopRoute(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var in struct {
		Stopped bool `json:"stopped"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if err := s.kyceAppSave(func(v *kyceAppSettings) {
		if v.Accounts == nil {
			v.Accounts = map[string]kyceAccountRights{}
		}
		a, ok := v.Accounts[u.Name]
		if !ok || !a.Created.Equal(u.Created) {
			a = kyceAccountRights{Created: u.Created}
		}
		a.Stopped = in.Stopped
		v.Accounts[u.Name] = a
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "config_write_failed", "could not save")
		return
	}
	n := 0
	if in.Stopped {
		n = s.kyceStopRuns(func(x *kyceRunState) bool { return x.account == u.Name })
		slog.Info("Kyce stopped by its account", "account", u.Name, "runs", n, "ip", remoteIP(r))
	}
	writeJSON(w, http.StatusOK, map[string]any{"stopped": in.Stopped, "ended": n})
}

// ---------- chats ----------

// kyceChatView is a chat with its messages and the run going on.
type kyceChatView struct {
	*kyce.Chat
	Live *kyceRunView `json:"live,omitempty"`
}

func (s *Server) kyceChatsRoute(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	store := s.kyceStore(u)
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 || limit > 50 {
			limit = 20
		}
		chats, err := store.AllChats()
		if err != nil {
			kyceError(w, err)
			return
		}
		hits := kyce.Search(chats, q, limit, "", s.kyceZone())
		if hits == nil {
			hits = []kyce.Hit{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
		return
	}
	list, err := store.Chats()
	if err != nil {
		kyceError(w, err)
		return
	}
	running := map[string]bool{}
	for _, x := range s.kyceRunning(u) {
		running[x.Chat] = true
	}
	for i := range list {
		list[i].Running = running[list[i].ID]
	}
	if list == nil {
		list = []kyce.ChatInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"chats": list})
}

func (s *Server) kyceChatRoute(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	id := r.PathValue("id")
	if !kyce.ValidChatID(id) {
		writeError(w, http.StatusNotFound, "kyce_not_found", "no such chat")
		return
	}
	c, err := s.kyceStore(u).Chat(id)
	if err != nil {
		kyceError(w, err)
		return
	}
	s.kyceSettle(c)
	v := kyceChatView{Chat: c}
	if rs := s.kyceRunOf(id); rs != nil && rs.account == u.Name {
		live := rs.view()
		v.Live = &live
	}
	writeJSON(w, http.StatusOK, v)
}

// kyceQuestion checks the text of a question.
func kyceQuestion(text string) (string, error) {
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return "", kyceInvalid{"Die Frage ist leer."}
	case len(text) > kyce.MaxQuestion || !utf8.ValidString(text):
		return "", kyceInvalid{"Die Frage ist zu lang."}
	}
	return text, nil
}

// kyceChatCreate is POST /api/v1/kyce/chats {"title"?, "text"?}: a new
// chat; with text the first run starts at once (202 with the run).
func (s *Server) kyceChatCreate(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var in struct {
		Title   string `json:"title"`
		Text    string `json:"text"`
		Project string `json:"project"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	title := strings.TrimSpace(strings.Join(strings.Fields(in.Title), " "))
	if utf8.RuneCountInString(title) > kyce.MaxTitle {
		writeError(w, http.StatusBadRequest, "kyce_invalid", "title too long")
		return
	}
	if in.Project != "" {
		// A chat of a project: its notes and list go with every run.
		if _, err := s.kyceStore(u).Project(in.Project); err != nil {
			kyceError(w, err)
			return
		}
	}
	if strings.TrimSpace(in.Text) != "" {
		text, err := kyceQuestion(in.Text)
		if err != nil {
			kyceError(w, err)
			return
		}
		started, err := s.kyceStart(kyceTask{u: u, kind: kyce.KindChat, prompt: text, title: title, project: in.Project})
		if err != nil {
			kyceError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, started)
		return
	}
	if title == "" {
		title = "Neuer Chat"
	}
	c, err := s.kyceStore(u).UpdateChat("", true, func(c *kyce.Chat) error {
		c.Title, c.Kind, c.Project = title, kyce.KindChat, in.Project
		return nil
	})
	if err != nil {
		kyceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c.Info())
}

// kyceChatPatch is PATCH /api/v1/kyce/chats/{id} {"title"?, "pinned"?}.
func (s *Server) kyceChatPatch(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	id := r.PathValue("id")
	var in struct {
		Title  *string `json:"title"`
		Pinned *bool   `json:"pinned"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if !kyce.ValidChatID(id) {
		writeError(w, http.StatusNotFound, "kyce_not_found", "no such chat")
		return
	}
	var title string
	if in.Title != nil {
		title = strings.TrimSpace(strings.Join(strings.Fields(*in.Title), " "))
		if title == "" || utf8.RuneCountInString(title) > kyce.MaxTitle {
			writeError(w, http.StatusBadRequest, "kyce_invalid", "title empty or too long")
			return
		}
	}
	c, err := s.kyceStore(u).UpdateChat(id, false, func(c *kyce.Chat) error {
		if in.Title != nil {
			c.Title = title
		}
		if in.Pinned != nil {
			c.Pinned = *in.Pinned
		}
		return nil
	})
	if err != nil {
		kyceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c.Info())
}

func (s *Server) kyceChatDelete(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	id := r.PathValue("id")
	if !kyce.ValidChatID(id) {
		writeError(w, http.StatusNotFound, "kyce_not_found", "no such chat")
		return
	}
	if rs := s.kyceRunOf(id); rs != nil {
		writeError(w, http.StatusConflict, "kyce_busy", "stop the run first")
		return
	}
	if err := s.kyceStore(u).DeleteChat(id); err != nil {
		kyceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// kyceChatSend is POST /api/v1/kyce/chats/{id}/messages {"text"}: the
// question goes into the chat and a run starts (202 {chat, run, message});
// the answer comes through /api/v1/kyce/events.
func (s *Server) kyceChatSend(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	id := r.PathValue("id")
	var in struct {
		Text string `json:"text"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if !kyce.ValidChatID(id) {
		writeError(w, http.StatusNotFound, "kyce_not_found", "no such chat")
		return
	}
	text, err := kyceQuestion(in.Text)
	if err != nil {
		kyceError(w, err)
		return
	}
	c, err := s.kyceStore(u).Chat(id)
	if err != nil {
		kyceError(w, err)
		return
	}
	if c.Kind != kyce.KindChat && c.Kind != "" {
		writeError(w, http.StatusConflict, "kyce_invalid", "only a chat takes questions")
		return
	}
	started, err := s.kyceStart(kyceTask{u: u, chat: id, kind: kyce.KindChat, prompt: text})
	if err != nil {
		kyceError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, started)
}

func (s *Server) kyceChatStop(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	id := r.PathValue("id")
	n := s.kyceStopRuns(func(x *kyceRunState) bool { return x.account == u.Name && x.chat == id })
	writeJSON(w, http.StatusOK, map[string]any{"ended": n})
}

// ---------- memory ----------

func (s *Server) kyceMemoryRoute(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	store := s.kyceStore(u)
	if r.Method == http.MethodPut {
		var in struct {
			Target string `json:"target"`
			Text   string `json:"text"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if err := store.UpdateMemory(func(m *kyce.Memory) (bool, error) {
			if err := m.SetText(in.Target, in.Text); err != nil {
				return false, kyceInvalid{err.Error()}
			}
			return true, nil
		}); err != nil {
			kyceError(w, err)
			return
		}
	}
	m, err := store.Memory()
	if err != nil {
		kyceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m.View())
}

// ---------- skills ----------

type kyceSkillInfo struct {
	kyce.SkillHead
	Chars   int       `json:"chars"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

func (s *Server) kyceSkillsRoute(w http.ResponseWriter, r *http.Request) {
	list, err := s.kyceStore(currentUser(r)).Skills()
	if err != nil {
		kyceError(w, err)
		return
	}
	out := []kyceSkillInfo{}
	for _, sk := range list {
		out = append(out, kyceSkillInfo{sk.SkillHead, utf8.RuneCountInString(sk.Content), sk.Created, sk.Updated})
	}
	writeJSON(w, http.StatusOK, map[string]any{"skills": out})
}

func (s *Server) kyceSkillRoute(w http.ResponseWriter, r *http.Request) {
	sk, err := s.kyceStore(currentUser(r)).Skill(r.PathValue("name"))
	if err != nil {
		kyceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sk)
}

// kyceSkillPut is POST /api/v1/kyce/skills (new) and PUT
// /api/v1/kyce/skills/{name} (replace; a new name in the head renames)
// with {"content"}: the whole skill with its head.
func (s *Server) kyceSkillPut(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Content string `json:"content"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	store := s.kyceStore(currentUser(r))
	previous := r.PathValue("name")
	if previous != "" {
		if _, err := store.Skill(previous); err != nil {
			kyceError(w, err)
			return
		}
	}
	head, err := store.SaveSkill(in.Content, previous, time.Now())
	if err != nil {
		if !errors.Is(err, kyce.ErrNotFound) {
			err = kyceInvalid{err.Error()}
		}
		kyceError(w, err)
		return
	}
	sk, err := store.Skill(head.Name)
	if err != nil {
		kyceError(w, err)
		return
	}
	status := http.StatusOK
	if previous == "" {
		status = http.StatusCreated
	}
	writeJSON(w, status, sk)
}

func (s *Server) kyceSkillDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.kyceStore(currentUser(r)).DeleteSkill(r.PathValue("name")); err != nil {
		kyceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- schedules ----------

// kyceScheduleView is a schedule with what the page shows: the parts of its
// rhythm (form; the page writes the words), the name of its project and
// the line for the model.
type kyceScheduleView struct {
	kyce.Schedule
	Form        kyce.WhenForm `json:"form"`
	ProjectName string        `json:"projectName,omitempty"`
	Line        string        `json:"line"`
}

func (s *Server) kyceScheduleViewOf(store *kyce.Store, x kyce.Schedule, names map[string]string) kyceScheduleView {
	zone := s.kyceZone()
	v := kyceScheduleView{Schedule: x}
	if w, ok := x.Rhythm(zone); ok {
		v.Form = w.Form(zone)
	} else {
		v.Form = kyce.WhenForm{Repeat: "once"}
	}
	if x.Project != "" {
		if names == nil {
			names = kyceProjectNames(store)
		}
		v.ProjectName = names[x.Project]
	}
	v.Line = x.Line(zone, v.ProjectName)
	return v
}

func kyceProjectNames(store *kyce.Store) map[string]string {
	names := map[string]string{}
	list, _ := store.Projects()
	for _, p := range list {
		names[p.ID] = p.Name
	}
	return names
}

// kyceSchedulesRoute is GET /api/v1/kyce/schedules[?project=<id>].
func (s *Server) kyceSchedulesRoute(w http.ResponseWriter, r *http.Request) {
	store := s.kyceStore(currentUser(r))
	list, err := store.Schedules()
	if err != nil {
		kyceError(w, err)
		return
	}
	only := r.URL.Query().Get("project")
	names := kyceProjectNames(store)
	out := []kyceScheduleView{}
	for _, x := range list {
		if only != "" && x.Project != only {
			continue
		}
		out = append(out, s.kyceScheduleViewOf(store, x, names))
	}
	writeJSON(w, http.StatusOK, map[string]any{"schedules": out, "zone": s.kyceZone().String()})
}

// kyceScheduleArgs reads {when, prompt, title, skills, project}.
func kyceScheduleArgs(w http.ResponseWriter, r *http.Request) (kyce.ScheduleArgs, bool) {
	var in kyce.ScheduleArgs
	if !readJSONBody(w, r, &in) {
		return in, false
	}
	if in.Project == nil {
		none := ""
		in.Project = &none
	}
	in.Action = "create"
	return in, true
}

func (s *Server) kyceScheduleSaved(w http.ResponseWriter, store *kyce.Store, x kyce.Schedule, err error, status int) {
	if err != nil {
		if !errors.Is(err, kyce.ErrNotFound) {
			err = kyceInvalid{err.Error()}
		}
		kyceError(w, err)
		return
	}
	writeJSON(w, status, s.kyceScheduleViewOf(store, x, nil))
}

// kyceScheduleCreate is POST /api/v1/kyce/schedules {when, prompt, title,
// skills, project}.
func (s *Server) kyceScheduleCreate(w http.ResponseWriter, r *http.Request) {
	in, ok := kyceScheduleArgs(w, r)
	if !ok {
		return
	}
	store := s.kyceStore(currentUser(r))
	x, err := store.CreateSchedule(in, "", time.Now(), s.kyceZone())
	s.kyceScheduleSaved(w, store, x, err, http.StatusCreated)
}

// kyceScheduleUpdate is PUT /api/v1/kyce/schedules/{id} with the fields of
// POST: the person's change; runs so far stay.
func (s *Server) kyceScheduleUpdate(w http.ResponseWriter, r *http.Request) {
	in, ok := kyceScheduleArgs(w, r)
	if !ok {
		return
	}
	store := s.kyceStore(currentUser(r))
	x, err := store.UpdateSchedule(r.PathValue("id"), in, time.Now(), s.kyceZone())
	s.kyceScheduleSaved(w, store, x, err, http.StatusOK)
}

// kyceScheduleAction is POST /api/v1/kyce/schedules/{id}/pause|resume|run.
func (s *Server) kyceScheduleAction(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	store := s.kyceStore(u)
	id, zone, now := r.PathValue("id"), s.kyceZone(), time.Now()
	var x kyce.Schedule
	var err error
	switch r.PathValue("action") {
	case "pause", "resume":
		x, err = store.PauseSchedule(id, r.PathValue("action") == "pause", now, zone)
		if err != nil && !errors.Is(err, kyce.ErrNotFound) {
			err = kyceInvalid{err.Error()}
		}
	case "run":
		if x, err = store.ScheduleByID(id); err == nil {
			var started kyceStarted
			if started, err = s.kyceFire(u, x); err == nil {
				err = store.NoteFired(id, started.Chat, "", true, now, zone)
				x, _ = store.ScheduleByID(id)
				if err == nil {
					writeJSON(w, http.StatusAccepted, map[string]any{"schedule": s.kyceScheduleViewOf(store, x, nil), "chat": started.Chat, "run": started.Run})
					return
				}
			}
		}
	default:
		writeError(w, http.StatusNotFound, "not_found", "unknown action")
		return
	}
	if err != nil {
		kyceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.kyceScheduleViewOf(store, x, nil))
}

func (s *Server) kyceScheduleDelete(w http.ResponseWriter, r *http.Request) {
	if _, err := s.kyceStore(currentUser(r)).RemoveSchedule(r.PathValue("id")); err != nil {
		kyceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
