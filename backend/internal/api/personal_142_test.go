package api

import (
	"net/http"
	"testing"
)

// 1.42 (owner 28.11.2026: "Ich hatte die ganze Zeit den Agent offen, aber
// trotzdem legt er mir … Benachrichtigungen an"): while an Agent window is
// in view, a finished job leaves no entry in the bell; without one it does.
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
	s.personalNotice(user, "j1", "done")
	if n := len(s.opts.Notify.MessagesFor(user.Name)); n != before {
		t.Fatalf("bell got %d new entries while the Agent was open", n-before)
	}
	ts.do(ts.client, "POST", personalBase+"/presence", map[string]any{"window": "w1", "visible": false})
	s.personalNotice(user, "j2", "done")
	if n := len(s.opts.Notify.MessagesFor(user.Name)); n != before+1 {
		t.Fatalf("bell after the window closed: %d new, want 1", n-before)
	}
}
