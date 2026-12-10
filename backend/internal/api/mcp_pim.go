package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// The calendar, contact, reminder, mail and note tools of an account over
// MCP (1.93, owner 09.12.2026: Kyce for Android reaches TitanOS only
// through the MCP server). They are no list of their own either: they are
// the tools of the per-account tool layer (personalModelTools) that the
// Kyce interface v1 offers, run as the account of the token on its own
// data. The token needs pim:read for reading and pim:write for changes.
//
// The rights are those of Kyce (kyce_app_rights.go), keyed on the account:
// the ceiling of the administrator and the person's choice per area and
// kind of action. "never" refuses, "ask" needs confirm=true (the client
// asked the person, as for dangerous calls), "auto" runs. Deletes of
// events, contacts and reminders keep a copy in the Kyce trash first, a
// delete for good (out of a trash) is refused, mails count against the
// daily limit, and a mail to a stranger always asks.

// mcpPIM are the tools the adapter offers, with their area (titanos/area)
// and kind of action (titanos/act). A tool of the layer not listed here is
// not offered (TestMCPPIMToolsDecided); the settings page lists these even
// when the administrator's own account lacks a mailbox.
var mcpPIM = map[string][2]string{
	"mail_folders": {"mail", kyceActRead}, "mail_list": {"mail", kyceActRead}, "mail_search": {"mail", kyceActRead},
	"mail_read": {"mail", kyceActRead}, "mail_digest": {"mail", kyceActRead}, "mail_summarize": {"mail", kyceActRead},
	"mail_draft": {"mail", kyceActWrite}, "mail_move": {"mail", kyceActWrite}, "mail_send": {"mail", kyceActSend}, "mail_delete": {"mail", kyceActDelete},
	"calendar_list": {"calendar", kyceActRead}, "calendar_search": {"calendar", kyceActRead}, "calendar_free": {"calendar", kyceActRead},
	"calendar_create": {"calendar", kyceActWrite}, "calendar_update": {"calendar", kyceActWrite},
	"calendar_delete": {"calendar", kyceActDelete}, "calendar_invite": {"calendar", kyceActSend},
	"contacts_search": {"contacts", kyceActRead}, "contacts_duplicates": {"contacts", kyceActRead},
	"contacts_create": {"contacts", kyceActWrite}, "contacts_update": {"contacts", kyceActWrite}, "contacts_delete": {"contacts", kyceActDelete},
	"tasks_list": {"reminders", kyceActRead}, "tasks_create": {"reminders", kyceActWrite}, "tasks_update": {"reminders", kyceActWrite},
	"tasks_complete": {"reminders", kyceActWrite}, "tasks_delete": {"reminders", kyceActDelete},
	"notes_search": {"notes", kyceActRead}, "notes_read": {"notes", kyceActRead}, "notes_create": {"notes", kyceActWrite}, "notes_update": {"notes", kyceActWrite},
}

// mcpPIMScope is the scope a PIM tool needs besides mcp.
func mcpPIMScope(act string) string {
	if act == kyceActRead {
		return "pim:read"
	}
	return "pim:write"
}

// mcpPIMLayer are the PIM tools of the layer for the account now (its
// mounted data, Mail released for it, Notes installed). The three create
// tools of the layer map onto capabilities of the old personal agent
// (into); here they take the tool of the toolbox with its full schema
// (repeat, alarms, several numbers) and its own plan.
func (s *Server) mcpPIMLayer(u auth.User) []*personalModelTool {
	var all []*personalModelTool
	all = append(all, s.personalPIMModelTools(u)...)
	all = append(all, s.personalNotesModelTools(u)...)
	all = append(all, s.personalMailModelTools(u)...)
	if t := s.kyceInviteModelTool(u); t != nil {
		all = append(all, t)
	}
	var box *agentToolbox
	out := []*personalModelTool{}
	for _, t := range all {
		if _, ok := mcpPIM[t.Name]; !ok || !kyceLayerTools[t.Name] {
			continue
		}
		if t.into != nil {
			if box == nil {
				box = s.personalPIMBox(u)
			}
			own := box.tools[t.Name]
			if own == nil {
				continue
			}
			c := *t
			c.into, c.Params = nil, own.params
			c.plan, c.do = s.personalPIMPlan(t.Name), s.personalPIMDo(t.Name)
			t = &c
		}
		out = append(out, t)
	}
	return out
}

// mcpPIMTools are the PIM tools of an account as MCP tools, before scopes
// and the switches of the MCP page.
func (s *Server) mcpPIMTools(u auth.User) []mcpTool {
	var out []mcpTool
	for _, t := range s.mcpPIMLayer(u) {
		out = append(out, s.mcpPIMTool(t))
	}
	return out
}

const mcpPIMRules = "Runs with the Kyce rights of the account (Settings › Kyce): refused when the person or the administrator chose never; when the person chose ask, call again with confirm=true after the person agreed to exactly this call. / Es gelten die Kyce-Rechte des Kontos (Einstellungen › Kyce): bei „Nie“ abgelehnt, bei „Nachfragen“ erst die Person fragen und dann mit confirm=true erneut aufrufen."

func (s *Server) mcpPIMTool(t *personalModelTool) mcpTool {
	meta := mcpPIM[t.Name]
	area, act := meta[0], meta[1]
	props := map[string]any{}
	required := []string{}
	params := t.Params
	if params == nil {
		params = schema(nil)
	}
	if p, ok := params["properties"].(map[string]any); ok {
		for k, v := range p {
			props[k] = v
		}
	}
	if r, ok := params["required"].([]string); ok {
		required = slices.Clone(r)
	}
	props["confirm"] = map[string]any{"type": "boolean", "enum": []any{true},
		"description": "Only when the person chose ask for this kind of action: true after the person explicitly agreed to exactly this call. Never set it on your own. / Nur bei „Nachfragen“: true erst nach ausdrücklicher Zustimmung der Person zu genau diesem Aufruf."}
	parameters := schema(props, required...)
	description := withExample(t.Name, t.Description) + "\n" + mcpPIMRules + "\n" + mcpDataNote
	name := t.Name
	tool := t
	return mcpTool{
		Name: name, Title: strings.ReplaceAll(name, "_", " "), Description: description, Schema: parameters,
		ReadOnly: act == kyceActRead, Destructive: act == kyceActDelete, OpenWorld: act == kyceActSend,
		Area: area, Scope: mcpPIMScope(act), MetaArea: area, Act: act,
		run: func(ctx context.Context, session *mcpSession, args json.RawMessage) (string, int, error) {
			if err := toolcatalog.ValidateArguments(parameters, args); err != nil {
				return "", http.StatusBadRequest, err
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(args, &fields); err != nil {
				return "", http.StatusBadRequest, toolcatalog.Errorf("invalid arguments: %v", err)
			}
			confirmed := string(fields["confirm"]) == "true"
			delete(fields, "confirm")
			args, _ = json.Marshal(fields)
			return s.mcpPIMRun(ctx, session.user, tool, area, act, args, confirmed)
		},
	}
}

// mcpPIMRun applies the Kyce rights of the account to one call and runs it.
func (s *Server) mcpPIMRun(ctx context.Context, u auth.User, t *personalModelTool, area, act string, args json.RawMessage, confirmed bool) (string, int, error) {
	if s.kyceOff(u) {
		return "", http.StatusForbidden, toolcatalog.Errorf("%s is not allowed for this account: an administrator switched Kyce off for it (Users › account › Kyce). / Für dieses Konto nicht erlaubt: Ein Administrator hat Kyce für das Konto ausgeschaltet (Benutzer › Konto › Kyce).", t.Name)
	}
	if s.mcpPIMDenied(u, t, area, act) {
		return "", http.StatusForbidden, toolcatalog.Errorf("%s is not allowed for this account: the administrator or the person set %s to never (Settings › Kyce). / Für dieses Konto nicht erlaubt: Administrator oder Person haben „Nie“ gewählt (Einstellungen › Kyce).", t.Name, area+":"+act)
	}
	ctx = s.kyceCtx(ctx, u)
	if !t.Change {
		if s.kyceToolAsks(u, t.Name, personalPlanned{}) && !confirmed {
			return "", http.StatusConflict, toolcatalog.Errorf("the person chose ask for reading %s: ask them, then call again with confirm=true. / Die Person hat für Lesen „Nachfragen“ gewählt: erst fragen, dann mit confirm=true erneut aufrufen.", area)
		}
		text, err := t.read(ctx, u, args)
		return text, 0, err
	}
	planned, err := t.plan(ctx, u, "", args)
	if err != nil {
		return "", http.StatusBadRequest, err
	}
	if planned.Destroy {
		return "", http.StatusForbidden, toolcatalog.Errorf("this would erase data for good; over MCP only into the trash – the person can empty it in TitanOS. / Das würde endgültig löschen; über MCP nur in den Papierkorb.")
	}
	if s.kyceToolAsks(u, t.Name, planned) && !confirmed {
		why := "the person chose ask for this. / Die Person hat dafür „Nachfragen“ gewählt."
		if t.Name == "mail_send" && len(planned.Warn) > 0 {
			why = "a recipient is neither in the contacts nor the sender of the answered mail: " + strings.Join(planned.Warn, ", ") + ". / Ein Empfänger ist weder in den Kontakten noch Absender der beantworteten Mail."
		}
		return "", http.StatusConflict, toolcatalog.Errorf("needs confirm=true: %s Ask the person about exactly this, then call again with the same arguments and confirm=true. / Braucht confirm=true: erst die Person fragen.\n%s", why, planned.Summary)
	}
	// The limit after the confirmation: a call that still waits for the
	// person uses none of it.
	if kyceSendTools[t.Name] && !s.kyceDailyAllowed(u, "mail", kyceMailDaily, time.Now()) {
		return "", http.StatusTooManyRequests, toolcatalog.Errorf("as many mails sent today over MCP and Kyce as allowed (%d). / Tageslimit für Mails erreicht.", kyceMailDaily)
	}
	kept, err := s.kyceTrashKeep(u, t.Name, planned)
	if err != nil {
		return "", http.StatusServiceUnavailable, err
	}
	text, err := t.do(ctx, u, planned)
	if kept != nil {
		kept(err == nil)
	}
	return text, 0, err
}

// mcpPIMDenied: the ceiling of the administrator or the choice of the
// person is never for this call. An invitation is a mail too.
func (s *Server) mcpPIMDenied(u auth.User, t *personalModelTool, area, act string) bool {
	if s.kyceChoice(u, area, act) == "never" {
		return true
	}
	return t.Name == "calendar_invite" && s.kyceChoice(u, "mail", kyceActSend) == "never"
}

// mcpPIMViews are the PIM tools for the MCP page that the list of the
// viewing account lacks (no mailbox, Notes not installed).
func mcpPIMViews(have map[string]bool, mode func(string) string) []mcpToolView {
	var out []mcpToolView
	for name, meta := range mcpPIM {
		if have[name] {
			continue
		}
		kind := "change"
		if meta[1] == kyceActRead {
			kind = "read"
		}
		out = append(out, mcpToolView{name, meta[0], mcpPIMScope(meta[1]), kind, false, mode(name)})
	}
	slices.SortFunc(out, func(a, b mcpToolView) int { return strings.Compare(a.Name, b.Name) })
	return out
}
