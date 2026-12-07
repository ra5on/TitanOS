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
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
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
	if !ok || t.Change != change || !kyceV1Tools[name] {
		return nil, errKyceTool
	}
	if !s.kyceToolAllowed(u, t) {
		return nil, errKyceDenied
	}
	return t, nil
}

// kyceV1Tools is the contract of version 1: only these tools of the layer
// reach an instance. A new tool is decided here or in kyceV1Excluded
// (TestKyceAppToolsDecided), never part of v1 by itself.
var kyceV1Tools = setOf(
	"docs_search", "docs_read",
	// The readers of the NAS's history (owners and administrators only).
	"activity_log", "monitoring_history", "capacity_forecast", "nvr_events",
	"files_list", "file_read", "files_search", "file_jobs", "my_shares", "search_all", "document_read",
	"folder_create", "file_rename", "file_delete", "file_write", "document_edit", "files_move", "files_organize", "file_copy",
	"mail_folders", "mail_list", "mail_search", "mail_read", "mail_digest", "mail_summarize",
	"mail_draft", "mail_send", "mail_move", "mail_delete",
	"calendar_list", "calendar_search", "calendar_free", "calendar_create", "calendar_update", "calendar_delete", "calendar_invite",
	"contacts_search", "contacts_duplicates", "contacts_create", "contacts_update", "contacts_delete",
	"tasks_list", "tasks_create", "tasks_update", "tasks_complete", "tasks_delete",
	"notes_search", "notes_read", "notes_create", "notes_update",
	"web_search", "web_read", "web_research", "weather", "football",
	"system_status", "notifications", "nas_info", "network_status", "hardware_status", "logs_search", "ups_status",
	"update_status", "storage_overview", "disk_tests", "shares_list", "backup_status", "backup_snapshots", "backup_files",
	"network_diagnostics", "firewall_status", "ping", "speedtest", "accounts_list", "plugins_list",
	"metrics_now", "metrics_history", "smart_history", "raid_status", "container_health",
	"docker_list", "container_logs", "docker_auto_updates", "vm_list", "lxc_list",
	"update_action", "power_action", "volume_action", "disk_test", "share_create",
	"container_action", "app_action", "apps_update_all", "docker_check_updates", "docker_auto_update",
	"vm_action", "lxc_action", "backup_action", "backup_check", "backup_restore_files", "backup_schedule", "stick_backup",
	"ha_diagnostics", "ha_capabilities", "ha_entities", "ha_state", "ha_history", "ha_call", "ha_undo",
)

// kyceV1Excluded are tools of the layer an instance never gets, and why.
var kyceV1Excluded = map[string]string{
	// Routines and the monitoring rules of 1.83 belong to the old agent's
	// state; Kyce keeps its own routines.
	"schedule_create": "routines live in Kyce", "schedule_from_template": "routines live in Kyce",
	"schedule_list": "routines live in Kyce", "schedule_update": "routines live in Kyce",
	"schedule_delete": "routines live in Kyce", "schedule_run": "routines live in Kyce",
	"monitor_rule_list": "monitoring rules of the old agent", "monitor_rule_create": "monitoring rules of the old agent",
	"monitor_rule_update": "monitoring rules of the old agent", "monitor_rule_delete": "monitoring rules of the old agent",
}

func setOf(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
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

// kyceSettings carries the share levels the administrator set for the
// account (default: read, as 1.91) into the checks of the tool layer.
func (s *Server) kyceSettings(u auth.User) pa.Settings {
	return pa.Settings{Shares: s.kyceSharesFor(u)}
}

// kyceShareGate applies the level of the share; card: the change always
// needs the person's approval (a share at "edit").
func (s *Server) kyceShareGate(u auth.User, tool string, args json.RawMessage) (card bool, err error) {
	_, card, err = s.personalShareGate(u, s.kyceSettings(u), tool, args)
	return card, err
}

type kyceCallKey struct{}

// kyceCtx marks a call of an instance (search_all applies the ceilings of
// the administrator then) and hides the shares at "none" in listings and
// searches.
func (s *Server) kyceCtx(ctx context.Context, u auth.User) context.Context {
	return s.personalShareLock(context.WithValue(ctx, kyceCallKey{}, true), u, s.kyceSettings(u))
}

func kyceInstanceCall(ctx context.Context) bool { v, _ := ctx.Value(kyceCallKey{}).(bool); return v }

func (s *Server) kyceAccountInfo(w http.ResponseWriter, _ *http.Request, u auth.User) {
	v := s.kyceAccountView(u)
	writeJSON(w, http.StatusOK, map[string]any{
		"version": kyceAppVersion, "account": u.Name, "role": u.Role,
		"areas": v.Areas, "choices": s.kyceChoicesOf(u), "models": v.Models, "shares": s.kyceSharesFor(u),
	})
}

func (s *Server) kyceTools(w http.ResponseWriter, _ *http.Request, u auth.User) {
	out := []kyceToolView{}
	for _, t := range s.personalModelTools(u) {
		area := kyceAreaOfCap(t.Cap)
		if !kyceV1Tools[t.Name] || area == "" || !s.kyceToolAllowed(u, t) {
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
	// Approval is the id the plan returned when the person must approve
	// (do only): titand runs the change only once they did in TitanOS.
	Approval string `json:"approval"`
}

func (s *Server) kyceRead(w http.ResponseWriter, r *http.Request, u auth.User) {
	var c kyceAppCall
	if !readJSONBody(w, r, &c) {
		return
	}
	t, err := s.kyceTool(u, c.Tool, false)
	if err == nil {
		_, err = s.kyceShareGate(u, c.Tool, c.Args)
	}
	if err != nil {
		kyceFail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(s.kyceCtx(r.Context(), u), 2*time.Minute)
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
	planned, _, err := s.kycePlanned(r.Context(), u, c)
	if err != nil {
		kyceFail(w, err)
		return
	}
	// ask: the person chose "ask" for the area; then the change runs only
	// with their approval in TitanOS. Otherwise what is allowed runs.
	ask := s.kyceToolAsks(u, c.Tool, planned)
	out := map[string]any{"summary": planned.Summary, "args": planned.Args, "always": ask}
	if ask {
		a, ok := s.kyceApprovalAsk(u, c.Tool, planned.Summary, planned.Args)
		if !ok {
			writeError(w, http.StatusTooManyRequests, "rate_limited", "too many open approvals")
			return
		}
		out["approval"] = a.ID
		out["expires"] = a.Expires
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) kycePlanned(ctx context.Context, u auth.User, c kyceAppCall) (personalPlanned, bool, error) {
	t, err := s.kyceTool(u, c.Tool, true)
	card := false
	if err == nil {
		card, err = s.kyceShareGate(u, c.Tool, c.Args)
	}
	if err != nil {
		return personalPlanned{}, false, err
	}
	ctx, cancel := context.WithTimeout(s.kyceCtx(ctx, u), time.Minute)
	defer cancel()
	planned, err := t.plan(ctx, u, "", c.Args)
	if err == nil && planned.Destroy {
		// Only into the trash (owner 07.12.2026): out of it never.
		err = toolcatalog.Errorf("this would erase data for good; Kyce only moves into the trash – the person can empty it in TitanOS")
	}
	return planned, card, err
}

// kyceDo plans the change again from the current data and runs it only
// when the plan is still the approved one (as the broker of the personal
// agent did): something that changed meanwhile asks the person again.
func (s *Server) kyceDo(w http.ResponseWriter, r *http.Request, u auth.User) {
	var c kyceAppCall
	if !readJSONBody(w, r, &c) {
		return
	}
	planned, _, err := s.kycePlanned(r.Context(), u, c)
	if err != nil {
		kyceFail(w, err)
		return
	}
	if planned.Summary != c.Summary || !sameJSON(planned.Args, c.Args) {
		writeError(w, http.StatusConflict, "kyce_changed", "the change is no longer the approved one")
		return
	}
	// The limit first: over it, an approval of the person is not used up.
	if kyceSendTools[c.Tool] && !s.kyceDailyAllowed(u, "mail", kyceMailDaily, time.Now()) {
		writeError(w, http.StatusTooManyRequests, "kyce_mail_limit", "Kyce sent as many mails today as it may")
		return
	}
	if s.kyceToolAsks(u, c.Tool, planned) && !s.kyceApprovalUse(u, c.Approval, c.Tool, planned.Summary, planned.Args) {
		writeError(w, http.StatusForbidden, "kyce_unapproved", "the person has not approved this change in TitanOS")
		return
	}
	kept, err := s.kyceTrashKeep(u, c.Tool, planned)
	if err != nil {
		kyceFail(w, err)
		return
	}
	t, _ := s.personalModelTool(u, c.Tool)
	ctx, cancel := context.WithTimeout(s.kyceCtx(r.Context(), u), 2*time.Minute)
	defer cancel()
	result, err := t.do(ctx, u, planned)
	if kept != nil {
		kept(err == nil)
	}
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
	if !s.kyceNotifyAllowed(u, time.Now()) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "daily limit of messages reached")
		return
	}
	s.opts.Notify.NotifyTo(notify.Info, "kyce", "Kyce: "+text, []notify.Target{{User: u.Name, Push: true}}, false, notify.About{Ref: "kyce", Link: "/settings/kyce"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) registerKyceAppInstance(mux *routeMux) {
	g := s.guards()
	k := func(h func(http.ResponseWriter, *http.Request, auth.User)) http.HandlerFunc {
		return g.clusterLocal(s.kyceInstanceRoute(h))
	}
	mux.HandleFunc("GET "+kyceAppPrefix+"account", k(s.kyceAccountInfo))
	mux.HandleFunc("GET "+kyceAppPrefix+"tools", k(s.kyceTools))
	mux.HandleFunc("POST "+kyceAppPrefix+"read", k(s.kyceRead))
	mux.HandleFunc("POST "+kyceAppPrefix+"plan", k(s.kycePlan))
	mux.HandleFunc("POST "+kyceAppPrefix+"do", k(s.kyceDo))
	mux.HandleFunc("GET "+kyceAppPrefix+"approvals/{id}", k(s.kyceApprovalState))
	mux.HandleFunc("GET "+kyceAppPrefix+"events", k(s.kyceEventsRoute))
	mux.HandleFunc("GET "+kyceAppPrefix+"watch", k(s.kyceWatchRoute))
	mux.HandleFunc("PUT "+kyceAppPrefix+"watch", k(s.kyceWatchRoute))
	mux.HandleFunc("POST "+kyceAppPrefix+"model", k(s.kyceModelChat))
	mux.HandleFunc("POST "+kyceAppPrefix+"notify", k(s.kyceNotify))
}

// kyceToolAsks: the change of this tool waits for the person's approval.
func (s *Server) kyceToolAsks(u auth.User, tool string, planned personalPlanned) bool {
	t, ok := s.personalModelTool(u, tool)
	if !ok {
		return false
	}
	// A mail to someone neither the sender of the answered mail nor in the
	// contacts always waits for the person (owner 07.12.2026), as a mail
	// the model was talked into writing would.
	if t.Name == "mail_send" && len(planned.Warn) > 0 {
		return true
	}
	// An invitation is a mail too: "ask" for sending mail asks for it.
	if t.Name == "calendar_invite" && s.kyceChoice(u, "mail", kyceActSend) == "ask" {
		return true
	}
	return s.kyceChoice(u, kyceAreaOfCap(t.Cap), kyceToolAction(t)) == "ask"
}
