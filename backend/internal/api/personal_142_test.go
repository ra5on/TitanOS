package api

import (
	"net/http"
	"testing"
)

// 1.42 (owner 28.11.2026: "Ich hatte die ganze Zeit den Agent offen, aber
// trotzdem legt er mir … Benachrichtigungen an"): while an Agent window is
// in view, a finished job leaves no entry in the bell; without one it does.
// 1.83 (AP J): personalNotice is now personalPush; this holds for the
// answer of an interactive chat only (TestPersonalPush183J* for the rest).
func TestPersonalNoticeSkipsTheBellWhileLooking(t *testing.T) {
	ts := personalFixture(t)
	s := ts.server
	if s.opts.Notify == nil {
		t.Skip("fixture without notifications")
	}
	user, _ := ts.users.Get("alex")
	before := len(s.opts.Notify.MessagesFor(user.Name))
	if resp, _ := ts.do(ts.client, "POST", personalBase+"/presence", map[string]any{"window": "w1", "visible": true}); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("presence: %d", resp.StatusCode)
	}
	chat := func(id string) personalPush {
		return personalPush{Kind: personalPushChat, Chat: true, Status: "done", Title: "Agent", Body: "Ein Auftrag hat ein Ergebnis.", Link: "/agent?job=" + id, Tag: "personal-agent-" + id}
	}
	s.personalPush(user, chat("j1"))
	if n := len(s.opts.Notify.MessagesFor(user.Name)); n != before {
		t.Fatalf("bell got %d new entries while the Agent was open", n-before)
	}
	ts.do(ts.client, "POST", personalBase+"/presence", map[string]any{"window": "w1", "visible": false})
	s.personalPush(user, chat("j2"))
	if n := len(s.opts.Notify.MessagesFor(user.Name)); n != before+1 {
		t.Fatalf("bell after the window closed: %d new, want 1", n-before)
	}
}
