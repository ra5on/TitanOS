package api

// Kyce built into titand (docs/KYCE.md, owner 08.12.2026): one agent per
// account with the rights the administrator and the person set
// (kyce_app_rights.go), its own data on the system data volume (package
// kyce) and the tool layer of TitanOS (kyce_agent_tools.go). This file
// holds the runs: one at a time per chat, a few at once on the NAS, never
// tied to the request that started them, with a stop per chat, per account
// and for the whole NAS.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/kyce"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

const (
	// kyceRunsAtOnce are the runs that talk to the model at the same time
	// on the NAS; more wait their turn.
	kyceRunsAtOnce = 2
	// kyceRunsPerAccount are the runs an account may have going.
	kyceRunsPerAccount = 3
	// kyceRunLimit ends a run that takes longer (approvals included).
	kyceRunLimit = 30 * time.Minute
	// kyceSkillRoom is how much of the system prompt the skill index takes.
	kyceSkillRoom = 3000
	// kyceAllTools: with at most this many tools allowed, all are offered
	// at once; with more, the model loads groups with tools_load.
	kyceAllTools = 24
)

var (
	errKyceStopped  = errors.New("kyce stopped")
	errKyceOff      = errors.New("kyce off for this account")
	errKyceBusy     = errors.New("kyce busy")
	errKyceNoModel  = errors.New("kyce has no model")
	errKyceNoVolume = errors.New("kyce has no volume")
	errKyceTooMany  = errors.New("too many kyce runs")
)

// kyceModelSource is the model server (the Ollama app of the NAS; a fake
// in tests).
type kyceModelSource interface {
	kyce.Model
	Models(ctx context.Context) ([]agent.Model, error)
}

// kyceRunState is a run while it goes on (RAM).
type kyceRunState struct {
	id, chat, account string
	kind              string
	started           time.Time
	cancel            context.CancelFunc
	// stopped: ended by a stop, not by an error.
	stopped bool
	// The live state for a page that opens the chat meanwhile.
	mu                sync.Mutex
	content, thinking string
	steps             []kyce.Step
	tainted           bool
	// links are the web addresses the person or a search gave (kyceLinks).
	links map[string]bool
}

type kyceAgentState struct {
	mu     sync.Mutex
	stores map[string]*kyce.Store
	runs   map[string]*kyceRunState
	// waits are the runs waiting for the person's decision on an approval.
	waits map[string]chan bool
	sem   chan struct{}
	hub   kyceHub
	// model is set by tests; otherwise the Ollama app (kyceModels).
	model kyceModelSource
	// open is set by tests: the folder of an account.
	open func(dir string, create bool) (*os.Root, func(), error)
	// trash is set by tests: the folder of kyceTrashDir.
	trash string
	// ollama is the client of the Ollama app, looked up again after a
	// minute (the app may have moved to another port).
	ollama   *agent.Ollama
	ollamaAt time.Time
	address  string
	// tools: does a model call functions natively (from /api/show).
	tools   map[string]bool
	toolsAt time.Time
}

// kyceAccountDir is the folder of an account below .titanos/kyce-agent:
// bound to the creation time, so a new account of the same name starts
// empty.
func kyceAccountDir(u auth.User) string {
	sum := sha256.Sum256([]byte("kyce/" + u.Name + "/" + strconv.FormatInt(u.Since().UnixNano(), 10)))
	return u.Name + "-" + hex.EncodeToString(sum[:])[:10]
}

// kyceStore is the store of an account (one per account and lifetime).
func (s *Server) kyceStore(u auth.User) *kyce.Store {
	dir := kyceAccountDir(u)
	st := &s.kyce
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.stores == nil {
		st.stores = map[string]*kyce.Store{}
	}
	if store := st.stores[dir]; store != nil {
		return store
	}
	store := kyce.NewStore(func(create bool) (*os.Root, func(), error) { return s.kyceOpen(dir, create) })
	st.stores[dir] = store
	return store
}

// kyceOpen opens the folder of an account on the system data volume.
func (s *Server) kyceOpen(dir string, create bool) (*os.Root, func(), error) {
	if s.kyce.open != nil {
		return s.kyce.open(dir, create)
	}
	if dir == "" || dir != filepath.Base(dir) || strings.HasPrefix(dir, ".") {
		return nil, nil, errKyceNoVolume
	}
	storage := s.core().storage
	if storage == nil {
		return nil, nil, errKyceNoVolume
	}
	var root *os.Root
	release := func() {}
	if home := s.opts.SystemData; home != nil {
		volume, done := home.Use(kyce.Feature)
		release = done
		if volume == "" {
			release()
			return nil, nil, errKyceNoVolume
		}
		open := volumedata.OpenExisting
		if create {
			open = volumedata.Open
		}
		var err error
		if root, err = open("/mnt", volume, kyce.Feature, storage.Mounted()); err != nil {
			release()
			if errors.Is(err, fs.ErrNotExist) {
				return nil, nil, fs.ErrNotExist
			}
			return nil, nil, err
		}
	} else {
		// Without the system data home (tests): the first mounted volume.
		mounted := storage.Mounted()
		if len(mounted) == 0 {
			return nil, nil, errKyceNoVolume
		}
		slices.Sort(mounted)
		base := filepath.Join(storage.MountPoint(mounted[0]), ".titanos", kyce.Feature)
		if create {
			if err := os.MkdirAll(base, 0o700); err != nil {
				return nil, nil, err
			}
		}
		var err error
		if root, err = os.OpenRoot(base); err != nil {
			return nil, nil, err
		}
	}
	defer root.Close()
	if create {
		if err := root.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			release()
			return nil, nil, err
		}
	}
	sub, err := root.OpenRoot(dir)
	if err != nil {
		release()
		return nil, nil, err
	}
	return sub, release, nil
}

// kyceForget removes the data of a deleted account and ends its runs.
func (s *Server) kyceForget(u auth.User) {
	s.kyceStopRuns(func(r *kyceRunState) bool { return r.account == u.Name })
	s.kyceForgetRights(u.Name)
	s.kyceForgetTrash(u.Name)
	dir := kyceAccountDir(u)
	s.kyce.mu.Lock()
	delete(s.kyce.stores, dir)
	s.kyce.mu.Unlock()
	root, release, err := s.kyceOpenFeature()
	if err != nil {
		return
	}
	defer release()
	defer root.Close()
	if err := root.RemoveAll(dir); err != nil {
		slog.Warn("Kyce data of a deleted account not removed", "account", u.Name, "err", err)
	}
}

// kyceOpenFeature opens .titanos/kyce-agent itself (account deletion).
func (s *Server) kyceOpenFeature() (*os.Root, func(), error) {
	if s.kyce.open != nil {
		return nil, nil, errKyceNoVolume
	}
	storage := s.core().storage
	if storage == nil {
		return nil, nil, errKyceNoVolume
	}
	if home := s.opts.SystemData; home != nil {
		volume, release := home.Use(kyce.Feature)
		if volume == "" {
			release()
			return nil, nil, errKyceNoVolume
		}
		root, err := volumedata.OpenExisting("/mnt", volume, kyce.Feature, storage.Mounted())
		if err != nil {
			release()
			return nil, nil, err
		}
		return root, release, nil
	}
	mounted := storage.Mounted()
	if len(mounted) == 0 {
		return nil, nil, errKyceNoVolume
	}
	slices.Sort(mounted)
	root, err := os.OpenRoot(filepath.Join(storage.MountPoint(mounted[0]), ".titanos", kyce.Feature))
	return root, func() {}, err
}

// kyceZone is the time zone of the NAS.
func (s *Server) kyceZone() *time.Location { return s.personalZone() }

// ---------- model ----------

// kyceModels is the model server: the Ollama app of the NAS, found through
// Docker (its published port), else 127.0.0.1:11434.
func (s *Server) kyceModels(ctx context.Context) kyceModelSource {
	st := &s.kyce
	st.mu.Lock()
	if st.model != nil {
		m := st.model
		st.mu.Unlock()
		return m
	}
	if st.ollama != nil && time.Since(st.ollamaAt) < time.Minute {
		o := st.ollama
		st.mu.Unlock()
		return o
	}
	st.mu.Unlock()
	address := "http://127.0.0.1:11434"
	if d := s.opts.Docker; d != nil {
		lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
		if list, err := d.AppEndpoints(lookup, "ollama"); err == nil {
		found:
			for _, e := range list {
				for _, p := range e.Ports {
					if p.Container == 11434 && p.Host != 0 && p.Protocol != "udp" {
						address = "http://127.0.0.1:" + strconv.Itoa(int(p.Host))
						break found
					}
				}
			}
		}
		cancel()
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.ollama == nil || st.address != address {
		o, err := agent.NewOllama(address)
		if err != nil {
			return nil
		}
		st.ollama, st.address = o, address
	}
	st.ollamaAt = time.Now()
	return st.ollama
}

// kyceNative tells whether a model calls functions itself (its
// capabilities name "tools"); otherwise the text protocol is used.
func (s *Server) kyceNative(ctx context.Context, m kyceModelSource, name string) bool {
	st := &s.kyce
	st.mu.Lock()
	if st.tools != nil && time.Since(st.toolsAt) < 10*time.Minute {
		if v, ok := st.tools[name]; ok {
			st.mu.Unlock()
			return v
		}
	}
	st.mu.Unlock()
	lookup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	list, err := m.Models(lookup)
	if err != nil {
		return false
	}
	tools := map[string]bool{}
	for _, x := range list {
		tools[x.Name] = x.Tools()
	}
	st.mu.Lock()
	st.tools, st.toolsAt = tools, time.Now()
	st.mu.Unlock()
	return tools[name]
}

// kyceThink maps the administrator's thinking level onto the request.
func kyceThink(level string) any {
	switch level {
	case "off":
		return false
	case "low", "medium", "high":
		return level
	}
	return nil
}

// ---------- stops ----------

// kyceStopped tells whether Kyce may not run for u now: the administrator
// stopped it for the whole NAS or switched it off for the account, or the
// account's emergency stop is on.
func (s *Server) kyceStopped(u auth.User) bool {
	v := s.kyceApp()
	if v.Stopped {
		return true
	}
	r, ok := v.Accounts[u.Name]
	return ok && r.Created.Equal(u.Since()) && (r.Stopped || r.Off)
}

// kyceOff tells whether an administrator switched Kyce off for u (only an
// administrator switches it on again; the person's stop is another switch).
func (s *Server) kyceOff(u auth.User) bool {
	r, ok := s.kyceApp().Accounts[u.Name]
	return ok && r.Created.Equal(u.Since()) && r.Off
}

// kyceStopRuns ends the runs that match.
func (s *Server) kyceStopRuns(match func(*kyceRunState) bool) int {
	st := &s.kyce
	st.mu.Lock()
	defer st.mu.Unlock()
	n := 0
	for _, r := range st.runs {
		if match(r) {
			r.mu.Lock()
			r.stopped = true
			r.mu.Unlock()
			r.cancel()
			n++
		}
	}
	return n
}

// kyceRunOf is the run of a chat going on now (nil: none).
func (s *Server) kyceRunOf(chat string) *kyceRunState {
	st := &s.kyce
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, r := range st.runs {
		if r.chat == chat {
			return r
		}
	}
	return nil
}

// ---------- runs ----------

// kyceTask is what a run is asked to do.
type kyceTask struct {
	u      auth.User
	chat   string // "" makes a new chat
	kind   string // chat, scheduled, assist
	prompt string
	// title of a new chat ("" from the prompt); schedule of a scheduled one.
	title, schedule string
	// skills are loaded before a scheduled task.
	skills []string
	// project of a new chat ("" none).
	project string
}

// kyceStarted is a run that began.
type kyceStarted struct {
	Chat    string `json:"chat"`
	Run     string `json:"run"`
	Message string `json:"message"`
	done    chan struct{}
}

// kyceStart records the question and starts the run in the background.
func (s *Server) kyceStart(t kyceTask) (kyceStarted, error) {
	if s.kyceOff(t.u) {
		return kyceStarted{}, errKyceOff
	}
	if s.kyceStopped(t.u) {
		return kyceStarted{}, errKyceStopped
	}
	model := s.kyceModelsFor(t.u).Text
	if model.Name == "" {
		return kyceStarted{}, errKyceNoModel
	}
	st := &s.kyce
	st.mu.Lock()
	if st.runs == nil {
		st.runs = map[string]*kyceRunState{}
	}
	mine := 0
	for _, r := range st.runs {
		if r.chat == t.chat && t.chat != "" {
			st.mu.Unlock()
			return kyceStarted{}, errKyceBusy
		}
		if r.account == t.u.Name {
			mine++
		}
	}
	if mine >= kyceRunsPerAccount {
		st.mu.Unlock()
		return kyceStarted{}, errKyceTooMany
	}
	run := kyce.NewID()
	ctx, cancel := context.WithTimeout(s.ctx, kyceRunLimit)
	rs := &kyceRunState{id: run, chat: t.chat, account: t.u.Name, kind: t.kind, started: time.Now(), cancel: cancel}
	// Held under the id while the chat is made, so a second question to
	// the same chat waits for none.
	st.runs[run] = rs
	st.mu.Unlock()
	forget := func() {
		cancel()
		st.mu.Lock()
		delete(st.runs, run)
		st.mu.Unlock()
	}
	now := time.Now()
	answer := kyce.Message{ID: kyce.NewID(), Role: "assistant", Run: run, Time: now, Status: "running"}
	c, err := s.kyceStore(t.u).UpdateChat(t.chat, t.chat == "", func(c *kyce.Chat) error {
		if c.Title == "" {
			c.Title = t.title
			if c.Title == "" {
				c.Title = kyce.TitleOf(t.prompt)
			}
			c.Kind, c.Schedule, c.Project = t.kind, t.schedule, t.project
		}
		s.kyceSettle(c)
		c.Messages = append(c.Messages,
			kyce.Message{ID: kyce.NewID(), Role: "user", Run: run, Time: now, Content: t.prompt},
			answer)
		return nil
	})
	if err != nil {
		forget()
		return kyceStarted{}, err
	}
	st.mu.Lock()
	rs.chat = c.ID
	st.mu.Unlock()
	started := kyceStarted{Chat: c.ID, Run: run, Message: answer.ID, done: make(chan struct{})}
	s.kyce.hub.publish(t.u.Name, "run", map[string]any{"chat": c.ID, "run": run, "message": answer.ID, "kind": t.kind})
	s.goJob(func(context.Context) {
		defer close(started.done)
		defer forget()
		s.kyceExecute(ctx, rs, t, answer.ID, model)
	})
	return started, nil
}

// kyceSettle marks the answers of runs that are no longer going on (titand
// restarted meanwhile) as interrupted.
func (s *Server) kyceSettle(c *kyce.Chat) {
	for i := range c.Messages {
		m := &c.Messages[i]
		if m.Status == "running" && s.kyceRunLive(m.Run) == nil {
			m.Status = "interrupted"
		}
	}
}

func (s *Server) kyceRunLive(run string) *kyceRunState {
	s.kyce.mu.Lock()
	defer s.kyce.mu.Unlock()
	return s.kyce.runs[run]
}

// kyceAcquire waits for a place among the runs at once.
func (s *Server) kyceAcquire(ctx context.Context) (func(), error) {
	st := &s.kyce
	st.mu.Lock()
	if st.sem == nil {
		st.sem = make(chan struct{}, kyceRunsAtOnce)
	}
	sem := st.sem
	st.mu.Unlock()
	select {
	case sem <- struct{}{}:
		return func() { <-sem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// kyceAskingStep puts the step of an approval event in place of the step
// that waits for it: the last running one of the same tool, else the last
// running one, else at the end.
func kyceAskingStep(steps []kyce.Step, asking kyce.Step) []kyce.Step {
	at := -1
	for k := len(steps) - 1; k >= 0 && at < 0; k-- {
		if steps[k].State == "running" && steps[k].Name == asking.Name {
			at = k
		}
	}
	for k := len(steps) - 1; k >= 0 && at < 0; k-- {
		if steps[k].State == "running" {
			at = k
		}
	}
	if at < 0 {
		return append(steps, asking)
	}
	if asking.Args == nil {
		asking.Args = steps[at].Args
	}
	steps[at] = asking
	return steps
}

// kyceExecute works through one run and writes its answer.
func (s *Server) kyceExecute(ctx context.Context, rs *kyceRunState, t kyceTask, answerID string, model kyceModel) {
	u := t.u
	store := s.kyceStore(u)
	zone := s.kyceZone()
	emit := func(e kyce.Event) {
		rs.mu.Lock()
		switch e.Type {
		case "round":
			rs.content, rs.thinking = "", ""
		case "delta":
			rs.content += e.Content
			rs.thinking += e.Thinking
		case "step", "result":
			if e.Step != nil {
				if e.Index < len(rs.steps) {
					rs.steps[e.Index] = *e.Step
				} else {
					rs.steps = append(rs.steps, *e.Step)
				}
			}
		case "approval":
			// No index: the step that waits is the last one running (of
			// this tool). A page that opens the chat meanwhile shows the
			// card from here.
			if e.Step != nil {
				rs.steps = kyceAskingStep(rs.steps, *e.Step)
			}
		}
		rs.mu.Unlock()
		s.kyce.hub.publish(u.Name, e.Type, kyceEventView{Chat: rs.chat, Run: rs.id, Event: e})
	}
	finish := func(out kyce.Outcome, failed string) {
		rs.mu.Lock()
		stopped, tainted := rs.stopped, rs.tainted
		rs.mu.Unlock()
		status := "done"
		switch {
		case stopped || errors.Is(out.Err, context.Canceled):
			status = "stopped"
		case failed != "":
			status = "failed"
		case out.Err != nil:
			status, failed = "failed", kyceRunError(out.Err)
		}
		_, err := store.UpdateChat(rs.chat, false, func(c *kyce.Chat) error {
			i := slices.IndexFunc(c.Messages, func(m kyce.Message) bool { return m.ID == answerID })
			if i < 0 {
				return nil
			}
			var steps []kyce.Message
			for _, step := range out.Steps {
				step := step
				steps = append(steps, kyce.Message{ID: kyce.NewID(), Role: "tool", Run: rs.id, Time: time.Now(), Tool: &step})
			}
			m := c.Messages[i]
			m.Content, m.Thinking, m.Status, m.Error, m.Foreign, m.Time = out.Answer, out.Thinking, status, failed, tainted, time.Now()
			if status == "stopped" && m.Content == "" {
				rs.mu.Lock()
				m.Content = strings.TrimSpace(rs.content)
				rs.mu.Unlock()
			}
			rest := append(steps, m)
			c.Messages = append(c.Messages[:i], append(rest, c.Messages[i+1:]...)...)
			return nil
		})
		if err != nil {
			slog.Warn("Kyce answer not saved", "account", u.Name, "err", err)
		}
		s.kyce.hub.publish(u.Name, "done", map[string]any{"chat": rs.chat, "run": rs.id, "message": answerID, "status": status, "error": failed})
		if t.kind == kyce.KindScheduled {
			s.kyceScheduledResult(u, t, rs.chat, status, out.Answer, failed)
		}
	}
	release, err := s.kyceAcquire(ctx)
	if err != nil {
		finish(kyce.Outcome{Err: err}, "")
		return
	}
	defer release()
	src := s.kyceModels(ctx)
	if src == nil {
		finish(kyce.Outcome{}, "Der Modellserver (Ollama) ist nicht erreichbar: TitanOS findet keine gültige Adresse.")
		return
	}
	c, err := store.Chat(rs.chat)
	if err != nil {
		finish(kyce.Outcome{}, "Der Chat ist nicht lesbar.")
		return
	}
	budget := max(model.Context, 8192) * 2
	var history kyce.History
	if t.kind == kyce.KindChat {
		history = kyce.BuildHistory(c, budget, rs.id)
	}
	mem, _ := store.Memory()
	skills, _ := store.SkillIndex(kyceSkillRoom)
	box := s.kyceToolbox(u, rs, t.kind, store, emit)
	box.project = c.Project
	if history.Foreign {
		box.taint()
	}
	box.knowLinks(t.prompt)
	if t.kind == kyce.KindChat {
		for _, m := range c.Messages {
			switch {
			case m.Role == "user":
				box.knowLinks(m.Content)
			case m.Tool != nil && kyceLinkTools[m.Tool.Name]:
				box.knowLinks(m.Tool.Result)
			}
		}
	}
	in := kyce.PromptInput{Person: u.Name, Now: time.Now(), Zone: zone, Memory: mem, Skills: skills, Groups: box.groupLines(), Kind: t.kind}
	if c.Project != "" && t.kind != kyce.KindAssist {
		// The project's notes and list as they are now (a deleted project:
		// none; the tool then says so).
		if p, err := store.Project(c.Project); err == nil {
			in.Project = kyce.ProjectContext(p, zone)
		}
	}
	if t.kind == kyce.KindScheduled && len(t.skills) > 0 {
		in.SkillText = store.LoadSkills(t.skills)
	}
	out := kyce.Run(ctx, kyce.Config{
		Model: src, ModelName: model.Name, Context: model.Context, Think: kyceThink(model.Think),
		System: kyce.SystemPrompt(in), History: history.Messages, Prompt: t.prompt,
		Tools: box, Native: s.kyceNative(ctx, src, model.Name), Emit: emit,
	})
	if out.Err == nil && out.Answer == "" {
		out.Answer = "Ich habe darauf keine Antwort gefunden."
	}
	finish(out, "")
	if out.Err == nil && t.kind == kyce.KindChat {
		s.kyceCompact(context.WithoutCancel(ctx), u, rs.chat, budget, src, model)
	}
}

// kyceRunError is the German text for an error of a run. Only the model
// server makes a run fail (a failing tool is a result for the model, which
// names the service, see serviceError): it is named with the cause and the
// technical detail (1.97), never a bare "connection interrupted".
func kyceRunError(err error) string {
	switch {
	case errors.Is(err, kyce.ErrLoop):
		return "Kyce hat sich im Kreis gedreht und aufgehört."
	case errors.Is(err, context.DeadlineExceeded):
		return "Der Auftrag hat zu lange gedauert (Zeitlimit des Laufs); der Modellserver (Ollama) hat nicht rechtzeitig fertig geantwortet."
	}
	return "Der Modellserver (Ollama) " + kyceModelCause(err) + ". Technisch: " + personalLimitText(err.Error(), 400)
}

// kyceModelCause is the cause of a failed request to the model server.
func kyceModelCause(err error) string {
	var netErr net.Error
	var opErr *net.OpError
	text := strings.ToLower(err.Error())
	switch {
	case errors.As(err, &netErr) && netErr.Timeout(), strings.Contains(text, "timeout"):
		return "hat nicht rechtzeitig geantwortet (Zeitüberschreitung)"
	case errors.As(err, &opErr), strings.Contains(text, "connection refused"), strings.Contains(text, "no such host"):
		return "ist nicht erreichbar (läuft die App Ollama?)"
	case strings.Contains(text, "not found") && strings.Contains(text, "model"):
		return "kennt das gewählte Sprachmodell nicht (Einstellungen › Kyce › Modelle)"
	case strings.Contains(text, "eof"), strings.Contains(text, "connection reset"):
		return "hat die Verbindung mitten in der Antwort beendet"
	}
	return "hat mit einem Fehler geantwortet"
}

// kyceCompact summarises the older part of a chat when its history no
// longer fits (docs/KYCE-AGENT-SPEC.md "Verdichtung"); after a failure it
// waits 1, 5, 15 minutes before it tries again.
func (s *Server) kyceCompact(ctx context.Context, u auth.User, chat string, budget int, src kyce.Model, model kyceModel) {
	store := s.kyceStore(u)
	c, err := store.Chat(chat)
	if err != nil {
		return
	}
	h := kyce.BuildHistory(c, budget, "")
	todo := kyce.Behind(c, h.Before)
	if len(todo) == 0 || c.Summary != nil && time.Now().Before(c.Summary.Retry) {
		return
	}
	previous := ""
	if c.Summary != nil {
		previous = c.Summary.Text
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	reply, _, err := src.Chat(ctx, agent.ChatRequest{Model: model.Name, Context: model.Context, Think: false, Messages: []agent.Message{
		{Role: "system", Content: kyce.SummarySystem},
		{Role: "user", Content: kyce.SummaryPrompt(previous, todo)},
	}}, nil)
	text := ""
	if err == nil {
		text = kyce.ValidSummary(reply.Content)
	}
	foreign := false
	for _, t := range todo {
		foreign = foreign || t.Foreign
	}
	_, _ = store.UpdateChat(chat, false, func(c *kyce.Chat) error {
		sum := c.Summary
		if sum == nil {
			sum = &kyce.Summary{}
		}
		if text == "" {
			sum.Failed++
			sum.Retry = time.Now().Add(kyce.Backoff(sum.Failed))
			sum.Error = "Zusammenfassung fehlgeschlagen"
		} else {
			sum.Text, sum.Upto, sum.Turns = text, todo[len(todo)-1].Time, sum.Turns+len(todo)
			sum.Foreign = sum.Foreign || foreign
			sum.Failed, sum.Retry, sum.Error = 0, time.Time{}, ""
		}
		c.Summary = sum
		return nil
	})
}

// kyceScheduledResult tells the person what a scheduled run brought.
func (s *Server) kyceScheduledResult(u auth.User, t kyceTask, chat, status, answer, failed string) {
	if s.opts.Notify == nil {
		return
	}
	// A watcher that found nothing says so with kyce.QuietAnswer: no push
	// (docs/KYCE.md "Überwachung"); a failed run always tells.
	if status == "done" && kyce.Quiet(answer) {
		return
	}
	level, text := notify.Info, answer
	if status != "done" {
		level, text = notify.Warning, "Der geplante Auftrag ist nicht fertig geworden."
		if failed != "" {
			text += " " + failed
		}
	}
	title := strings.TrimPrefix(t.title, "Geplant · ")
	s.opts.Notify.NotifyTo(level, "kyce", "Kyce · "+title+": "+personalLimitText(strings.Join(strings.Fields(text), " "), 300),
		[]notify.Target{{User: u.Name, Push: true}}, false, notify.About{Ref: "kyce-chat-" + chat, Link: "/kyce?chat=" + chat})
}

// kyceOnApproval wakes the run that waits for this approval.
func (s *Server) kyceOnApproval(_ string, id string, approved bool) {
	s.kyce.mu.Lock()
	ch := s.kyce.waits[id]
	s.kyce.mu.Unlock()
	if ch != nil {
		select {
		case ch <- approved:
		default:
		}
	}
}

// kyceWait registers a run waiting for an approval.
func (s *Server) kyceWait(id string) (chan bool, func()) {
	ch := make(chan bool, 1)
	s.kyce.mu.Lock()
	if s.kyce.waits == nil {
		s.kyce.waits = map[string]chan bool{}
	}
	s.kyce.waits[id] = ch
	s.kyce.mu.Unlock()
	return ch, func() {
		s.kyce.mu.Lock()
		if s.kyce.waits[id] == ch {
			delete(s.kyce.waits, id)
		}
		s.kyce.mu.Unlock()
	}
}

// kyceApprovalStateOf is the state of an approval of u now ("" gone).
func (s *Server) kyceApprovalStateOf(u auth.User, id string) string {
	st := &s.kyceAppSt
	st.mu.Lock()
	defer st.mu.Unlock()
	if a := st.approvals[id]; a != nil && a.Account == u.Name {
		return a.State
	}
	return ""
}
