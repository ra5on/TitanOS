package api

// Rights per kind of action, drafts and the activity log of the agent's
// writes to mail, calendar, contacts and reminders (1.13, owner 18 Nov
// 2026, Q27–Q29; agent/actions.go decides). The administrator's values
// stand in agent.json (policy.actionRights, the NAS-wide cap); every
// account may be stricter for itself in its private file actions.json
// (GET/PUT /api/v1/agent/rights/me), never through /agent/prefs, which
// replaces its whole object.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/activity"
	"github.com/ra5on/TitanOS/backend/internal/agent"
)

// actionFor is the kind of action of a call, "" for a tool without one.
func (t *agentTool) actionFor(args json.RawMessage) string {
	if t.actionOf != nil {
		if k := t.actionOf(args); k != "" {
			return k
		}
	}
	return t.action
}

// actionMode is the mode of an action in this chat: the NAS cap, the
// account's own value and the rules of the chat (agent.EffectiveAction).
// Questions from Home Assistant never write mail, events, contacts or
// reminders.
func (b *agentToolbox) actionMode(chat *agent.Chat, name, key string) (string, error) {
	if b.user.Name == agent.AssistProfile {
		return "", fmt.Errorf("%s is not open to questions from Home Assistant", name)
	}
	read := chat != nil && (chat.Tainted || chat.PIMRead || chat.OutsideSkill)
	mode := agent.EffectiveAction(b.settings.Policy, b.own, key, read)
	if mode == agent.ModeDeny {
		return "", fmt.Errorf("the person has not allowed %s for the agent (Einstellungen › KI-Agent › Rechte)", name)
	}
	return mode, nil
}

// mailOpen reports whether mail is open to the agent for this account:
// mail.read on the NAS and for the account.
func (b *agentToolbox) mailOpen() bool {
	return agent.EffectiveAction(b.settings.Policy, b.own, agent.ActMailRead, false) == agent.ModeAllow
}

// logChange writes a change the agent made to mail, the calendar, the
// contacts or the reminders into the activity log ("per KI-Agent"),
// with a short target and never the content (Q27).
func (b *agentToolbox) logChange(t *agentTool, p agent.Prepared, err error) {
	if p.Draft || t.kind == agent.KindRead || t.kind == agent.KindAgent || !agent.ReadsPersonal(t.area) {
		return
	}
	env := b.s.agentEnv()
	if env.activity == nil {
		return
	}
	target := ""
	if t.logged != nil {
		target = t.logged(p.Args)
	}
	status := http.StatusOK
	if err != nil {
		status = http.StatusBadRequest
	}
	env.activity.Record(activity.Entry{At: time.Now().UTC(), User: b.session.user.Name, Via: activity.ViaAgent, Action: t.name, Target: target, Status: status, OK: err == nil})
}

// draftText is what the model reads after a draft: nothing happened yet.
func draftOutcome(d *agent.Draft, what string) (agent.Outcome, error) {
	data, err := json.Marshal(map[string]any{
		"draft": true, "saved": false, "what": what,
		"note": "Nothing was written, saved or sent – it is not in the drafts folder either: the person's right for this is \"Nur Vorschläge\". They see a card under your answer in this chat; with \"Öffnen und bearbeiten\" they finish it in the program. Say exactly that in one sentence; do not call the tool again and do not look for it.",
	})
	return agent.Outcome{Text: string(data), Draft: d}, err
}

// ---------- routes ----------
