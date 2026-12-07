package api

// The interface of a Kyce instance (docs/KYCE-APP.md "Schnittstelle"):
// /api/v1/kyce-app/v1/…, only with the token of the instance, never with a
// browser session or an API token. Every call is checked again here: the
// account exists unchanged and is not locked, the instance is not stopped,
// the administrator's ceiling of the area allows it, and for files the
// level of the share. What the instance itself decides (auto, ask, never,
// approval cards) happens in Kyce; titand never trusts the container.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/activity"
	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

const (
	kyceAppPrefix  = "/api/v1/kyce-app/v1/"
	kyceAppVersion = 1
)

// KyceInstances knows the tokens of the running instances (the manager of
// the Kyce app, cmd/titand). Lookup gives the account of a token; stopped
// says whether the instance is held by its emergency stop.
type KyceInstances interface {
	Lookup(token string) (account string, created time.Time, stopped bool, ok bool)
}

func kyceAppPath(p string) bool { return strings.HasPrefix(p, kyceAppPrefix) }

// kyceInstance checks the Bearer token of an instance.
func (s *Server) kyceInstance(w http.ResponseWriter, r *http.Request) (auth.User, bool) {
	header := r.Header.Get("Authorization")
	plain, found := strings.CutPrefix(header, "Bearer ")
	if !found || s.opts.KyceInstances == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "expected the token of a Kyce instance")
		return auth.User{}, false
	}
	name, created, stopped, ok := s.opts.KyceInstances.Lookup(plain)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "unknown Kyce instance")
		return auth.User{}, false
	}
	u, ok := s.opts.Users.Get(name)
	if !ok || !u.Created.Equal(created) || u.Disabled {
		writeError(w, http.StatusUnauthorized, "unauthorized", "the account of this instance is gone or locked")
		return auth.User{}, false
	}
	if stopped {
		writeError(w, http.StatusForbidden, "kyce_stopped", "the instance is stopped")
		return auth.User{}, false
	}
	return u, true
}

func (s *Server) kyceInstanceRoute(h func(http.ResponseWriter, *http.Request, auth.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.kyceInstance(w, r)
		if !ok {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
		h(w, r, u)
	}
}

type kyceToolView struct {
	Name        string         `json:"name"`
	Area        string         `json:"area"`
	Change      bool           `json:"change"`
	Description string         `json:"description"`
	Params      map[string]any `json:"params,omitempty"`
}

// kyceTool is a tool of the layer the instance may use now, or an error.
func (s *Server) kyceTool(u auth.User, name string, change bool) (*personalModelTool, error) {
	t, ok := s.personalModelTool(u, name)
	if !ok || t.Change != change {
		return nil, errKyceTool
	}
	if !s.kyceAllows(u, t.Cap, t.Change) {
		return nil, errKyceDenied
	}
	return t, nil
}

var (
	errKyceTool   = errors.New("no such tool")
	errKyceDenied = errors.New("not allowed for this account")
)

func kyceFail(w http.ResponseWriter, err error) {
	var share errShareDenied
	switch {
	case errors.Is(err, errKyceTool):
		writeError(w, http.StatusNotFound, "kyce_tool", err.Error())
	case errors.As(err, &share), errors.Is(err, errKyceDenied):
		writeError(w, http.StatusForbidden, "kyce_denied", err.Error())
	default:
		writeError(w, http.StatusBadRequest, "kyce_failed", err.Error())
	}
}

// kyceShareGate applies the level of the share the administrator set for
// the account (default: read, as 1.91).
func (s *Server) kyceShareGate(u auth.User, tool string, args json.RawMessage) error {
	_, _, err := s.personalShareGate(u, pa.Settings{Shares: s.kyceSharesFor(u)}, tool, args)
	return err
}

func (s *Server) kyceAccountInfo(w http.ResponseWriter, _ *http.Request, u auth.User) {
	v := s.kyceAccountView(u)
	writeJSON(w, http.StatusOK, map[string]any{
		"version": kyceAppVersion, "account": u.Name, "role": u.Role,
		"areas": v.Areas, "models": v.Models, "shares": s.kyceSharesFor(u),
	})
}

func (s *Server) kyceTools(w http.ResponseWriter, _ *http.Request, u auth.User) {
	out := []kyceToolView{}
	for _, t := range s.personalModelTools(u) {
		area := kyceAreaOfCap(t.Cap)
		if area == "" || !s.kyceAllows(u, t.Cap, t.Change) {
			continue
		}
		out = append(out, kyceToolView{Name: t.Name, Area: area, Change: t.Change, Description: personalDescription(t.Name, t.Description), Params: t.Params})
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": out})
}

type kyceAppCall struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
	// Summary is the sentence of the plan the person approved (do only).
	Summary string `json:"summary"`
}

func (s *Server) kyceRead(w http.ResponseWriter, r *http.Request, u auth.User) {
	var c kyceAppCall
	if !readJSONBody(w, r, &c) {
		return
	}
	t, err := s.kyceTool(u, c.Tool, false)
	if err == nil {
		err = s.kyceShareGate(u, c.Tool, c.Args)
	}
	if err != nil {
		kyceFail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	result, err := t.read(ctx, u, c.Args)
	if err != nil {
		kyceFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

func (s *Server) kycePlan(w http.ResponseWriter, r *http.Request, u auth.User) {
	var c kyceAppCall
	if !readJSONBody(w, r, &c) {
		return
	}
	planned, err := s.kycePlanned(r.Context(), u, c)
	if err != nil {
		kyceFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"summary": planned.Summary, "args": planned.Args})
}

func (s *Server) kycePlanned(ctx context.Context, u auth.User, c kyceAppCall) (personalPlanned, error) {
	t, err := s.kyceTool(u, c.Tool, true)
	if err == nil {
		err = s.kyceShareGate(u, c.Tool, c.Args)
	}
	if err != nil {
		return personalPlanned{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return t.plan(ctx, u, "", c.Args)
}

// kyceDo plans the change again from the current data and runs it only
// when the plan is still the approved one (as the broker of the personal
// agent did): something that changed meanwhile asks the person again.
func (s *Server) kyceDo(w http.ResponseWriter, r *http.Request, u auth.User) {
	var c kyceAppCall
	if !readJSONBody(w, r, &c) {
		return
	}
	planned, err := s.kycePlanned(r.Context(), u, c)
	if err != nil {
		kyceFail(w, err)
		return
	}
	if planned.Summary != c.Summary || !sameJSON(planned.Args, c.Args) {
		writeError(w, http.StatusConflict, "kyce_changed", "the change is no longer the approved one")
		return
	}
	t, _ := s.personalModelTool(u, c.Tool)
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	result, err := t.do(ctx, u, planned)
	if err != nil {
		kyceFail(w, err)
		return
	}
	if a := s.core().activity; a != nil {
		a.Record(activity.Entry{User: u.Name, Via: activity.ViaKyce, IP: remoteIP(r), Action: "kyce " + c.Tool, Target: personalLimitText(planned.Summary, 200), Status: http.StatusOK, OK: true})
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// kyceModelChat talks to the model the administrator chose: titand sets
// model, context and thinking level, the instance only the messages.
func (s *Server) kyceModelChat(w http.ResponseWriter, r *http.Request, u auth.User) {
	var in struct {
		Kind     string           `json:"kind"` // "text" (default) or "image"
		Messages []agent.Message  `json:"messages"`
		Tools    []agent.ToolSpec `json:"tools"`
		Stream   bool             `json:"stream"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if len(in.Messages) == 0 || len(in.Messages) > 400 {
		writeError(w, http.StatusBadRequest, "kyce_failed", "messages")
		return
	}
	models := s.kyceModelsFor(u)
	m := models.Text
	if in.Kind == "image" {
		m = models.Image
	}
	if m.Name == "" || s.personal.localModel == nil {
		writeError(w, http.StatusServiceUnavailable, "kyce_model_unset", "no model chosen by the administrator")
		return
	}
	req := agent.ChatRequest{Model: m.Name, Messages: in.Messages, Tools: in.Tools, Context: m.Context}
	switch m.Think {
	case "off":
		req.Think = false
	case "low", "medium", "high":
		req.Think = m.Think
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	var onChunk func(agent.Chunk)
	if in.Stream {
		w.Header().Set("Content-Type", "application/x-ndjson")
		enc := json.NewEncoder(w)
		flusher, _ := w.(http.Flusher)
		onChunk = func(c agent.Chunk) {
			_ = enc.Encode(map[string]string{"thinking": c.Thinking, "content": c.Content})
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
	msg, stats, err := s.personal.localModel.Chat(ctx, req, onChunk)
	if err != nil {
		if in.Stream {
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "model unavailable"})
			return
		}
		writeError(w, http.StatusBadGateway, "kyce_model_down", "model unavailable")
		return
	}
	out := map[string]any{"done": true, "message": msg, "stats": stats, "model": m.Name}
	if in.Stream {
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// kyceNotify sends a message to the devices of the account.
func (s *Server) kyceNotify(w http.ResponseWriter, r *http.Request, u auth.User) {
	if s.kyceCeiling(u, "notify") == kyceNever {
		kyceFail(w, errKyceDenied)
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	text := personalLimitText(strings.Join(strings.Fields(in.Text), " "), 300)
	if len(text) < 3 || s.opts.Notify == nil {
		writeError(w, http.StatusBadRequest, "kyce_failed", "text")
		return
	}
	s.opts.Notify.NotifyTo(notify.Info, "kyce", "Kyce: "+text, []notify.Target{{User: u.Name, Push: true}}, false, notify.About{Ref: "kyce", Link: "/kyce"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) registerKyceAppInstance(mux *routeMux) {
	k := s.kyceInstanceRoute
	mux.HandleFunc("GET "+kyceAppPrefix+"account", k(s.kyceAccountInfo))
	mux.HandleFunc("GET "+kyceAppPrefix+"tools", k(s.kyceTools))
	mux.HandleFunc("POST "+kyceAppPrefix+"read", k(s.kyceRead))
	mux.HandleFunc("POST "+kyceAppPrefix+"plan", k(s.kycePlan))
	mux.HandleFunc("POST "+kyceAppPrefix+"do", k(s.kyceDo))
	mux.HandleFunc("POST "+kyceAppPrefix+"model", k(s.kyceModelChat))
	mux.HandleFunc("POST "+kyceAppPrefix+"notify", k(s.kyceNotify))
}
