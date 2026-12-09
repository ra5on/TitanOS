package api

import (
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// Every tool of the layer is decided for Kyce: offered (with an area of
// rights) or left out with a reason.
func TestKyceLayerToolsDecided(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	owner, _ := ts.server.opts.Users.Get("alex")
	// Every tool name the layer knows, also those this test NAS does not
	// offer (no monitoring, no cameras).
	names := map[string]bool{"activity_log": true, "monitoring_history": true, "capacity_forecast": true, "nvr_events": true}
	for name := range personalToolCaps {
		names[name] = true
	}
	for name := range names {
		if !kyceLayerTools[name] && kyceLayerExcluded[name] == "" {
			t.Errorf("undecided for Kyce: %s", name)
		}
	}
	for _, tool := range ts.server.personalModelTools(owner) {
		if !kyceLayerTools[tool.Name] && kyceLayerExcluded[tool.Name] == "" {
			t.Errorf("undecided for Kyce: %s (%s)", tool.Name, tool.Cap)
		}
		if kyceLayerTools[tool.Name] && kyceAreaOfCap(tool.Cap) == "" {
			t.Errorf("for Kyce without an area: %s (%s)", tool.Name, tool.Cap)
		}
	}
}

func TestKyceNotifyDaily(t *testing.T) {
	s := &Server{}
	u := auth.User{Name: "anna"}
	day := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	for i := 0; i < kyceNotifyDaily; i++ {
		if !s.kyceNotifyAllowed(u, day) {
			t.Fatalf("refused at %d", i)
		}
	}
	if s.kyceNotifyAllowed(u, day) {
		t.Fatal("more than the daily limit")
	}
	if !s.kyceNotifyAllowed(auth.User{Name: "ben"}, day) || !s.kyceNotifyAllowed(u, day.Add(24*time.Hour)) {
		t.Fatal("limit leaks to another account or day")
	}
}
