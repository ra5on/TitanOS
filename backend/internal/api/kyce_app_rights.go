package api

// The rights of Kyce per account (docs/KYCE.md, owner 07.12.2026; built
// into titand again since 1.94): an administrator sets for every account
// and area what its Kyce may at most (never, read, read and write), and
// which models of the NAS it uses. titand applies the ceiling on every
// call of a tool. Below it the
// person chooses per area: auto (default: what is allowed runs at once,
// owner 07.12.2026 "Agent heißt, er macht es, ohne jedes Mal zu fragen"),
// ask (a change runs only after the person approved it in TitanOS) or
// never. The file lives on the stick, is read
// once and kept in RAM, and written only when an administrator saves.

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
)

const kyceAppFile = "system/kyce-app.json"

// kyceLevel is the ceiling of one area.
type kyceLevel string

const (
	kyceNever kyceLevel = "never"
	kyceRead  kyceLevel = "read"
	kyceWrite kyceLevel = "write"
)

func (l kyceLevel) valid() bool { return l == kyceNever || l == kyceRead || l == kyceWrite }

// kyceArea is a group of capabilities with one ceiling.
type kyceArea struct {
	ID string `json:"id"`
	// Admin: only owners and administrators can have the area at all.
	Admin bool `json:"admin"`
	// Default is the ceiling without a saved one.
	Default kyceLevel `json:"default"`
	// Write: the area has changes; without, read is its highest level.
	Write bool `json:"write"`
}

var kyceAreas = []kyceArea{
	{ID: "files", Default: kyceRead, Write: true},
	{ID: "mail", Default: kyceRead, Write: true},
	{ID: "calendar", Default: kyceRead, Write: true},
	{ID: "contacts", Default: kyceRead, Write: true},
	{ID: "reminders", Default: kyceRead, Write: true},
	{ID: "notes", Default: kyceRead, Write: true},
	// Messages to the devices of the account (no data of the account).
	{ID: "notify", Default: kyceRead},
	// Search, pages, weather and football through the NAS (owner
	// 07.12.2026: its search is better); pages only in the public internet.
	{ID: "web", Default: kyceRead},
	// The manual of TitanOS: how something works or is set up.
	{ID: "help", Default: kyceRead},
	{ID: "home", Admin: true, Default: kyceNever, Write: true},
	{ID: "nas.view", Admin: true, Default: kyceNever},
	{ID: "nas.control", Admin: true, Default: kyceNever, Write: true},
	// Kyce's own memory, skills and schedules (docs/KYCE-AGENT-SPEC.md):
	// reading and changing auto, deleting ask (kyceChoice).
	{ID: "agent", Default: kyceWrite, Write: true},
}

func kyceAreaByID(id string) (kyceArea, bool) {
	for _, a := range kyceAreas {
		if a.ID == id {
			return a, true
		}
	}
	return kyceArea{}, false
}

// kyceAreaOfCap is the area of a capability of the tool layer
// (personalAgentCaps); "" means Kyce never gets it (the rules of the old
// agent). Search, pages, weather and
// football go through titand: the container has no internet of its own.
func kyceAreaOfCap(capID string) string {
	switch {
	case strings.HasPrefix(capID, "nas.files."):
		return "files"
	case strings.HasPrefix(capID, "nas.home."):
		return "home"
	case capID == personalNotesRead || capID == personalNotesChange:
		return "notes"
	case strings.HasPrefix(capID, "calendar."):
		return "calendar"
	case strings.HasPrefix(capID, "contacts."):
		return "contacts"
	case strings.HasPrefix(capID, "reminders."):
		return "reminders"
	case strings.HasPrefix(capID, "mail."):
		return "mail"
	case capID == "docs.read":
		return "help"
	case strings.HasPrefix(capID, "web.") && capID != "web.free":
		return "web"
	case strings.HasPrefix(capID, "nas."):
		for _, c := range personalAgentCaps {
			if c.ID == capID && c.Change {
				return "nas.control"
			}
		}
		return "nas.view"
	}
	return ""
}

// kyceModel is one model choice of the administrator.
type kyceModel struct {
	// Name is the model in the Ollama app of the NAS ("" none).
	Name string `json:"name"`
	// Context is num_ctx (0: the model's own).
	Context int `json:"context,omitempty"`
	// Think is the thinking level: "", "off", "low", "medium", "high".
	Think string `json:"think,omitempty"`
}

type kyceModels struct {
	Text  kyceModel `json:"text"`
	Image kyceModel `json:"image"`
	// Video stays empty until Ollama offers such models.
	Video kyceModel `json:"video"`
}

func (m kyceModel) valid() bool {
	return len(m.Name) <= 200 && !strings.ContainsAny(m.Name, " \n\"'") &&
		m.Context >= 0 && m.Context <= 1<<20 &&
		slices.Contains([]string{"", "off", "low", "medium", "high"}, m.Think)
}

func (m kyceModels) valid() bool { return m.Text.valid() && m.Image.valid() && m.Video.valid() }

// kyceAccountRights is what an administrator set for one account. It is
// bound to the creation time: a new account of the same name starts fresh.
type kyceAccountRights struct {
	Created time.Time            `json:"created"`
	Areas   map[string]kyceLevel `json:"areas,omitempty"`
	// Models overrides those of the NAS (nil: the NAS's).
	Models *kyceModels `json:"models,omitempty"`
	// Shares are the levels per share or volume root ("share/<name>"):
	// none, read (default), create, edit (docs/AGENT-PERSOENLICH.md
	// "Speicher je Freigabe", now set by the administrator).
	Shares map[string]string `json:"shares,omitempty"`
	// Person are the choices of the person per area: auto, ask, never
	// (missing: auto). Only the person sets them (kyceMineRoute).
	Person map[string]string `json:"person,omitempty"`
	// Stopped is the person's emergency stop (PUT /api/v1/kyce/stop).
	Stopped bool `json:"stopped,omitempty"`
	// Off: an administrator switched Kyce off for this account (owner
	// 09.12.2026: rights per single person). No runs, no schedules, no Home
	// Assistant, no speech and no PIM tools over MCP; only an administrator
	// switches it on again (kyceAccountRoute), never the person's stop.
	Off bool `json:"off,omitempty"`
}

type kyceAppSettings struct {
	Models kyceModels `json:"models"`
	// Assist is the account whose Kyce answers Home Assistant's
	// questions (owner 07.12.2026: HA Assist goes to Kyce); "" none.
	Assist string `json:"assist,omitempty"`
	// AssistKey is what Home Assistant sends as the API key of its Ollama
	// integration (Authorization: Bearer); made when an account is chosen.
	AssistKey string                       `json:"assistKey,omitempty"`
	Accounts  map[string]kyceAccountRights `json:"accounts,omitempty"`
	// Stopped is the administrator's stop for the whole NAS: no runs, no
	// schedules, no Home Assistant answers until it is off again.
	Stopped bool `json:"stopped,omitempty"`
	// Nod are the rights the Nods of the accounts had (1.98–2.05). Nothing
	// reads them any more; they are only written back as they are, so that
	// a fall-back finds every restriction, until RetireNod drops them.
	Nod json.RawMessage `json:"nod,omitempty"`
}

type kyceAppState struct {
	mu     sync.Mutex
	loaded bool
	v      kyceAppSettings
	// sent counts the messages of an instance per account and day (RAM).
	sent map[string]int
	// approvals waiting for or given by the person (kyce_app_approvals.go).
	approvals map[string]*kyceApproval
}

// kyceNotifyDaily is how many messages an instance sends a day at most: a
// container gone wrong cannot flood the devices.
const kyceNotifyDaily = 30

// kyceMailDaily is how many mails (and invitations) an instance sends a
// day at most, approved or not: a container gone wrong cannot send in bulk.
const kyceMailDaily = 100

func (s *Server) kyceNotifyAllowed(u auth.User, now time.Time) bool {
	return s.kyceDailyAllowed(u, "notify", kyceNotifyDaily, now)
}

// kyceDailyAllowed counts one of what (notify, mail) for the account today
// and says whether it is still within limit.
func (s *Server) kyceDailyAllowed(u auth.User, what string, limit int, now time.Time) bool {
	st := &s.kyceAppSt
	st.mu.Lock()
	defer st.mu.Unlock()
	key := what + "\x00" + u.Name + "\x00" + now.Format("2006-01-02")
	if st.sent == nil || len(st.sent) > 1000 {
		st.sent = map[string]int{}
	}
	if st.sent[key] >= limit {
		return false
	}
	st.sent[key]++
	return true
}

func (s *Server) kyceApp() kyceAppSettings {
	st := &s.kyceAppSt
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.loaded {
		var v kyceAppSettings
		err := s.opts.Store.ReadJSON(kyceAppFile, &v)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			// An unreadable file gives nothing more than the defaults.
			v = kyceAppSettings{}
		}
		if errors.Is(err, fs.ErrNotExist) && s.adoptOldAssist(&v) {
			// Written once, so the choice outlives the old file, which
			// retire removes after the update has settled.
			if werr := s.opts.Store.WriteJSON(kyceAppFile, v); werr != nil {
				slog.Warn("Home Assistant answer account not taken over", "err", werr)
			}
		}
		st.v, st.loaded = v, true
	}
	out := st.v
	out.Accounts = maps.Clone(st.v.Accounts)
	return out
}

func (s *Server) kyceAppSave(change func(*kyceAppSettings)) error {
	cur := s.kyceApp()
	change(&cur)
	if err := s.opts.Store.WriteJSON(kyceAppFile, cur); err != nil {
		return err
	}
	st := &s.kyceAppSt
	st.mu.Lock()
	st.v, st.loaded = cur, true
	st.mu.Unlock()
	return nil
}

// kyceForgetRights drops what the settings of Kyce keep of a removed
// account: its rights, and that Home Assistant asks as it (by name alone).
func (s *Server) kyceForgetRights(name string) {
	v := s.kyceApp()
	if _, ok := v.Accounts[name]; !ok && v.Assist != name {
		return
	}
	if err := s.kyceAppSave(func(v *kyceAppSettings) {
		delete(v.Accounts, name)
		if v.Assist == name {
			v.Assist = ""
		}
	}); err != nil {
		slog.Error("Kyce rights of a removed account not removed", "account", name, "err", err)
	}
}

// kyceCeiling is the ceiling of an area for an account now: the saved one
// or the default, never more than its role or the area allows.
func (s *Server) kyceCeiling(u auth.User, areaID string) kyceLevel {
	a, ok := kyceAreaByID(areaID)
	if !ok || a.Admin && !u.Role.CanAdminister() {
		return kyceNever
	}
	level := a.Default
	if r, ok := s.kyceApp().Accounts[u.Name]; ok && r.Created.Equal(u.Since()) {
		if l, ok := r.Areas[areaID]; ok && l.valid() {
			level = l
		}
	}
	if level == kyceWrite && !a.Write {
		level = kyceRead
	}
	return level
}

// The person chooses per area and per kind of action (owner 07.12.2026:
// "senden will ich einstellen und lesen … bearbeiten … bei Senden mache
// ich nicht den Automodus"): read, write (create, change, move), send
// (mail, invitations) and delete, each auto, ask or never.
const (
	kyceActRead   = "read"
	kyceActWrite  = "write"
	kyceActSend   = "send"
	kyceActDelete = "delete"
)

// kyceAreaActions are the kinds of action an area has.
func kyceAreaActions(a kyceArea) []string {
	out := []string{kyceActRead}
	if !a.Write {
		return out
	}
	out = append(out, kyceActWrite)
	if a.ID == "mail" || a.ID == "calendar" {
		out = append(out, kyceActSend)
	}
	return append(out, kyceActDelete)
}

// kyceSendTools reach other people.
var kyceSendTools = setOf("mail_send", "calendar_invite")

// kyceToolAction is the kind of action a tool does.
func kyceToolAction(t *personalModelTool) string {
	switch {
	case !t.Change:
		return kyceActRead
	case kyceSendTools[t.Name]:
		return kyceActSend
	case strings.HasSuffix(t.Name, "_delete") || strings.HasSuffix(t.Cap, ".delete"):
		return kyceActDelete
	}
	return kyceActWrite
}

// kyceChoice is the person's choice for an action in an area, never above
// the ceiling: a change needs the ceiling write, and never reading means
// nothing else either. Without a choice of its own an action takes the
// area's (older saved form), else auto.
func (s *Server) kyceChoice(u auth.User, areaID, action string) string {
	ceiling := s.kyceCeiling(u, areaID)
	if ceiling == kyceNever || action != kyceActRead && ceiling != kyceWrite {
		return "never"
	}
	var person map[string]string
	if r, ok := s.kyceApp().Accounts[u.Name]; ok && r.Created.Equal(u.Since()) {
		// Kyce off for the account: nothing at all (also MCP's PIM tools).
		// The ceilings stay saved for when it is on again.
		if r.Off {
			return "never"
		}
		person = r.Person
	}
	if s.kyceAdminDenies(u, areaID, action) {
		return "never"
	}
	pick := func(action string) string {
		if c := person[areaID+":"+action]; c == "ask" || c == "never" || c == "auto" {
			return c
		}
		if c := person[areaID]; c == "ask" || c == "never" {
			return c
		}
		// Ab Werk (owner 07.12.2026): reading and changing at once, sending
		// and deleting only after the person approved.
		if action == kyceActSend || action == kyceActDelete {
			return "ask"
		}
		return "auto"
	}
	if action != kyceActRead && pick(kyceActRead) == "never" {
		return "never"
	}
	return pick(action)
}

// kyceAdminDenies: the administrator switched one kind of action of an
// area off for the account (Areas["mail:send"] = "never") while the area
// itself may be changed.
func (s *Server) kyceAdminDenies(u auth.User, areaID, action string) bool {
	if r, ok := s.kyceApp().Accounts[u.Name]; ok && r.Created.Equal(u.Since()) {
		return r.Areas[areaID+":"+action] == kyceNever
	}
	return false
}

// kyceToolAllowed tells whether Kyce may use the tool at all.
func (s *Server) kyceToolAllowed(u auth.User, t *personalModelTool) bool {
	area := kyceAreaOfCap(t.Cap)
	return area != "" && s.kyceChoice(u, area, kyceToolAction(t)) != "never"
}

// kyceAllows tells whether the Kyce of an account may read through a
// capability (change: write in its area).
func (s *Server) kyceAllows(u auth.User, capID string, change bool) bool {
	area := kyceAreaOfCap(capID)
	if area == "" {
		return false
	}
	action := kyceActRead
	if change {
		action = kyceActWrite
	}
	return s.kyceChoice(u, area, action) != "never"
}

// kyceSharesFor are the share levels of an account.
func (s *Server) kyceSharesFor(u auth.User) map[string]string {
	// 1.98: never nil – {"shares": null} made the account page of the web
	// UI fail for an account with rights saved but no shares chosen.
	if r, ok := s.kyceApp().Accounts[u.Name]; ok && r.Created.Equal(u.Since()) && r.Shares != nil {
		return maps.Clone(r.Shares)
	}
	return map[string]string{}
}

// kyceModelsFor are the models of an account: its own, else the NAS's.
func (s *Server) kyceModelsFor(u auth.User) kyceModels {
	v := s.kyceApp()
	if r, ok := v.Accounts[u.Name]; ok && r.Created.Equal(u.Since()) && r.Models != nil {
		return *r.Models
	}
	return v.Models
}

// --- routes for administrators (browser only, see registerKyceApp) ---

func (s *Server) kyceAppSettingsRoute(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		var body struct {
			Models *kyceModels `json:"models"`
			Assist *string     `json:"assist"`
			// NewAssistKey makes a new key; the old one stops working.
			NewAssistKey bool `json:"newAssistKey"`
			// Stopped stops Kyce on the whole NAS (and ends its runs).
			Stopped *bool `json:"stopped"`
		}
		if !readJSON(w, r, &body) {
			return
		}
		if body.Models != nil && !body.Models.valid() {
			writeError(w, http.StatusBadRequest, "invalid_kyce_models", "invalid models")
			return
		}
		if body.Assist != nil && *body.Assist != "" {
			if _, ok := s.opts.Users.Get(*body.Assist); !ok {
				writeError(w, http.StatusBadRequest, "user_not_found", "no such account")
				return
			}
		}
		if err := s.kyceAppSave(func(v *kyceAppSettings) {
			if body.Models != nil {
				v.Models = *body.Models
			}
			if body.Assist != nil {
				v.Assist = *body.Assist
			}
			if v.Assist != "" && (v.AssistKey == "" || body.NewAssistKey) {
				v.AssistKey = newAssistKey()
			}
			if body.Stopped != nil {
				v.Stopped = *body.Stopped
			}
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "config_write_failed", err.Error())
			return
		}
		if body.Stopped != nil && *body.Stopped {
			n := s.kyceStopRuns(func(*kyceRunState) bool { return true })
			slog.Info("Kyce stopped on the whole NAS", "by", currentUser(r).Name, "runs", n, "ip", remoteIP(r))
		}
	}
	v := s.kyceApp()
	writeJSON(w, http.StatusOK, map[string]any{"models": v.Models, "assist": v.Assist, "assistKey": v.AssistKey, "assistPath": assistPrefix, "areas": kyceAreas, "stopped": v.Stopped})
}

type kyceAccountView struct {
	Account string               `json:"account"`
	Areas   map[string]kyceLevel `json:"areas"`
	// Own: the account has models of its own; Models are those in use.
	Own    bool              `json:"own"`
	Models kyceModels        `json:"models"`
	Shares map[string]string `json:"shares"`
	// Admin: the account is an owner or administrator (the areas of the NAS
	// exist only for them).
	Admin bool `json:"admin"`
	// Off: Kyce is switched off for the account (Areas keep the ceilings
	// that apply once it is on again).
	Off bool `json:"off"`
}

func (s *Server) kyceAccountView(u auth.User) kyceAccountView {
	v := kyceAccountView{Account: u.Name, Areas: map[string]kyceLevel{}, Models: s.kyceModelsFor(u), Shares: s.kyceSharesFor(u), Admin: u.Role.CanAdminister()}
	for _, a := range kyceAreas {
		v.Areas[a.ID] = s.kyceCeiling(u, a.ID)
	}
	if r, ok := s.kyceApp().Accounts[u.Name]; ok && r.Created.Equal(u.Since()) {
		v.Own, v.Off = r.Models != nil, r.Off
	}
	return v
}

func (s *Server) kyceAccountRoute(w http.ResponseWriter, r *http.Request) {
	account, ok := s.opts.Users.Get(r.PathValue("account"))
	if !ok {
		writeError(w, http.StatusNotFound, "user_not_found", "no such account")
		return
	}
	// An administrator does not change the owner's account (as the limits
	// of the personal agent before).
	if account.Role == auth.RoleOwner && currentUser(r).Role != auth.RoleOwner {
		writeError(w, http.StatusForbidden, "forbidden", "only an owner changes an owner")
		return
	}
	if r.Method == http.MethodPut {
		// Fields left out stay as they are; {} or null resets one.
		var body struct {
			Areas  *map[string]kyceLevel `json:"areas"`
			Models json.RawMessage       `json:"models"`
			Shares *map[string]string    `json:"shares"`
			// Off switches Kyce off (true) or on (false) for the account.
			Off *bool `json:"off"`
		}
		if !readJSON(w, r, &body) {
			return
		}
		if body.Areas != nil {
			for key, l := range *body.Areas {
				id, action, perAction := strings.Cut(key, ":")
				a, ok := kyceAreaByID(id)
				// "area:action" only switches a kind of action off.
				if perAction && (!ok || action == kyceActRead || !slices.Contains(kyceAreaActions(a), action) || l != kyceNever) {
					writeError(w, http.StatusBadRequest, "invalid_kyce_rights", "invalid level for "+key)
					return
				}
				if !ok || !l.valid() || l == kyceWrite && !a.Write || a.Admin && l != kyceNever && !account.Role.CanAdminister() {
					writeError(w, http.StatusBadRequest, "invalid_kyce_rights", "invalid level for "+key)
					return
				}
			}
		}
		if body.Shares != nil {
			for root, l := range *body.Shares {
				if _, ok := shareLevels[l]; !ok || !strings.HasPrefix(root, "share/") && !strings.HasPrefix(root, "volume/") {
					writeError(w, http.StatusBadRequest, "invalid_kyce_rights", "invalid level for "+root)
					return
				}
			}
		}
		var models *kyceModels
		if len(body.Models) > 0 && string(body.Models) != "null" {
			models = new(kyceModels)
			if json.Unmarshal(body.Models, models) != nil || !models.valid() {
				writeError(w, http.StatusBadRequest, "invalid_kyce_models", "invalid models")
				return
			}
		}
		err := s.kyceAppSave(func(v *kyceAppSettings) {
			if v.Accounts == nil {
				v.Accounts = map[string]kyceAccountRights{}
			}
			cur, ok := v.Accounts[account.Name]
			if !ok || !cur.Created.Equal(account.Since()) {
				cur = kyceAccountRights{Created: account.Since()}
			}
			if body.Areas != nil {
				cur.Areas = *body.Areas
			}
			if body.Shares != nil {
				cur.Shares = *body.Shares
			}
			if len(body.Models) > 0 {
				cur.Models = models
			}
			if body.Off != nil {
				cur.Off = *body.Off
			}
			v.Accounts[account.Name] = cur
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "config_write_failed", err.Error())
			return
		}
		if body.Off != nil && *body.Off {
			n := s.kyceStopRuns(func(x *kyceRunState) bool { return x.account == account.Name })
			slog.Info("Kyce switched off for an account", "account", account.Name, "by", currentUser(r).Name, "runs", n, "ip", remoteIP(r))
		} else if body.Off != nil {
			slog.Info("Kyce switched on for an account", "account", account.Name, "by", currentUser(r).Name, "ip", remoteIP(r))
		}
	}
	writeJSON(w, http.StatusOK, s.kyceAccountView(account))
}

func (s *Server) registerKyceApp(mux *routeMux) {
	// Read at the start, so the old Agent's Home Assistant choice is taken
	// over before retire removes its settings (adoptOldAssist).
	_ = s.kyceApp()
	g := s.guards()
	admin := func(h http.HandlerFunc) http.HandlerFunc { return g.admin(g.clusterLocal(g.browserOnly(h))) }
	mux.HandleFunc("GET /api/v1/kyce-app/settings", admin(s.kyceAppSettingsRoute))
	// Home Assistant's Ollama integration (kyce_app_assist.go): its key
	// is the check, no session.
	mux.HandleFunc(assistPrefix+"/", s.handleKyceOllama)
	mux.HandleFunc("PUT /api/v1/kyce-app/settings", admin(s.kyceAppSettingsRoute))
	mux.HandleFunc("GET /api/v1/kyce-app/models", admin(s.kyceOllamaModels))
	mux.HandleFunc("GET /api/v1/kyce-app/accounts/{account}", admin(s.kyceAccountRoute))
	mux.HandleFunc("PUT /api/v1/kyce-app/accounts/{account}", admin(s.kyceAccountRoute))
	// The person approves in a browser signed in as themselves, never with
	// a token: an instance cannot approve its own change.
	person := func(h http.HandlerFunc) http.HandlerFunc {
		return g.user(g.clusterLocal(g.browserOnly(kyceFromTitanOS(h))))
	}
	mux.HandleFunc("GET /api/v1/kyce-app/mine", person(s.kyceMineRoute))
	mux.HandleFunc("PUT /api/v1/kyce-app/mine", person(s.kyceMineRoute))
	mux.HandleFunc("GET /api/v1/kyce-app/approvals", person(s.kyceApprovalsMine))
	mux.HandleFunc("POST /api/v1/kyce-app/approvals/{id}", person(s.kyceApprovalDecide))
	mux.HandleFunc("GET /api/v1/kyce-app/trash", person(s.kyceTrashList))
	mux.HandleFunc("POST /api/v1/kyce-app/trash/{id}/restore", person(s.kyceTrashRestore))
}

// kyceMineRoute is GET/PUT /api/v1/kyce-app/mine: the person sees what the
// administrator allows and chooses auto, ask or never per area below it.
func (s *Server) kyceMineRoute(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if r.Method == http.MethodPut {
		var in struct {
			Choices map[string]string `json:"choices"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		for key, c := range in.Choices {
			areaID, action, _ := strings.Cut(key, ":")
			a, ok := kyceAreaByID(areaID)
			if !ok || action != "" && !slices.Contains(kyceAreaActions(a), action) || c != "auto" && c != "ask" && c != "never" {
				writeError(w, http.StatusBadRequest, "invalid_kyce_rights", "unknown area, action or choice")
				return
			}
		}
		err := s.kyceAppSave(func(v *kyceAppSettings) {
			if v.Accounts == nil {
				v.Accounts = map[string]kyceAccountRights{}
			}
			a, ok := v.Accounts[u.Name]
			if !ok || !a.Created.Equal(u.Since()) {
				a = kyceAccountRights{Created: u.Since()}
			}
			person := map[string]string{}
			for id, c := range in.Choices {
				if c != "auto" {
					person[id] = c
				}
			}
			a.Person = person
			v.Accounts[u.Name] = a
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "config_write_failed", "could not save")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"areas": s.kyceChoicesOf(u)})
}

type kyceActionChoice struct {
	ID     string `json:"id"`
	Choice string `json:"choice"`
}

type kyceAreaChoices struct {
	ID      string             `json:"id"`
	Ceiling kyceLevel          `json:"ceiling"`
	Actions []kyceActionChoice `json:"actions"`
}

// kyceChoicesOf is what u's Kyce does per area and kind of action, with
// the ceiling above it, for the person's page.
func (s *Server) kyceChoicesOf(u auth.User) []kyceAreaChoices {
	out := []kyceAreaChoices{}
	for _, a := range kyceAreas {
		if a.Admin && !u.Role.CanAdminister() {
			continue
		}
		v := kyceAreaChoices{ID: a.ID, Ceiling: s.kyceCeiling(u, a.ID)}
		for _, act := range kyceAreaActions(a) {
			v.Actions = append(v.Actions, kyceActionChoice{act, s.kyceChoice(u, a.ID, act)})
		}
		out = append(out, v)
	}
	return out
}

// kyceOllamaModels is GET /api/v1/kyce-app/models: the models installed in
// the Ollama app of the NAS with what they can (vision, thinking, tools),
// for the administrator's choice. Empty without the app.
func (s *Server) kyceOllamaModels(w http.ResponseWriter, r *http.Request) {
	out := []agent.Model{}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	reached := false
	if src := s.kyceModels(ctx); src != nil {
		if list, err := src.Models(ctx); err == nil {
			out, reached = list, true
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": out, "ollama": reached})
}

// kyceFromTitanOS lets a change of the person's choices or approvals through
// only from a page of TitanOS itself. Apps of the app proxy run on
// <app>.<nas>: same site as TitanOS, so the session cookie (SameSite)
// would go along with a request their script sends, and a container could
// approve a change of Kyce or turn "ask" back into "auto". Browsers send
// Origin with every POST and PUT; it must name the host the request went
// to, and Sec-Fetch-Site, where sent, must say same-origin.
func kyceFromTitanOS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			site := r.Header.Get("Sec-Fetch-Site")
			if !sameOrigin(r) || site != "" && site != "same-origin" {
				writeError(w, http.StatusForbidden, "origin_refused", "only from a page of TitanOS itself")
				return
			}
		}
		next(w, r)
	}
}

// oldAgentSettings is where the personal Agent kept its settings until
// 1.91; retire removes it once 1.92 has settled.
const oldAgentSettings = "system/agent.json"

// adoptOldAssist takes over the account and key Home Assistant asked the old
// Agent with (1.92), so its Ollama integration keeps answering without a new
// key. Only when Kyce has no settings yet.
func (s *Server) adoptOldAssist(v *kyceAppSettings) bool {
	var old struct {
		HA struct {
			Assist    bool   `json:"assist"`
			AssistAs  string `json:"assistAs"`
			AssistKey string `json:"assistKey"`
		} `json:"homeassistant"`
	}
	if s.opts.Store == nil || s.opts.Store.ReadJSON(oldAgentSettings, &old) != nil {
		return false
	}
	if !old.HA.Assist || old.HA.AssistAs == "" {
		return false
	}
	v.Assist, v.AssistKey = old.HA.AssistAs, old.HA.AssistKey
	if v.AssistKey == "" {
		v.AssistKey = newAssistKey()
	}
	return true
}
