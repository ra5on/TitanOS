package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/activity"
	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// 1.76: the personal Agent of an administrator reads the activity log;
// an ordinary account does not get the tool.
func TestPersonalInsightTools(t *testing.T) {
	ts := personalFixture(t)
	log := activity.New(ts.store)
	ts.server.opts.Activity = log
	log.Record(activity.Entry{At: time.Now().Add(-2 * time.Hour), User: "alex", Via: "web", IP: "192.0.2.7", Action: "files.delete", Target: "share/Docs/alt.txt", OK: true})
	owner, _ := ts.users.Get("alex")
	tool, ok := ts.server.personalModelTool(owner, "activity_log")
	if !ok || tool.Cap != "nas.system.read" || !strings.HasPrefix(tool.Description, "Aktivitätsprotokoll") {
		t.Fatalf("activity_log for the owner: %v %+v", ok, tool)
	}
	text, err := tool.read(t.Context(), owner, json.RawMessage(`{"search":"alt.txt"}`))
	if err != nil || !strings.Contains(text, "files.delete") || strings.Contains(text, "192.0.2.7") {
		t.Fatalf("read: %v %s", err, text)
	}
	if _, ok := ts.server.personalModelTool(owner, "monitoring_history"); ok {
		t.Fatal("monitoring_history without monitoring")
	}
	ts.users.Create("gast", testPassword, auth.RoleUser)
	guest, _ := ts.users.Get("gast")
	if _, ok := ts.server.personalModelTool(guest, "activity_log"); ok {
		t.Fatal("an ordinary account reads the activity log")
	}
}
