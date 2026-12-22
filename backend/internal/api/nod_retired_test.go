package api

import (
	"strings"
	"testing"
)

// 2.07: Nod is gone. What the administrator had forbidden an account's Nod
// stays in kyce-app.json when Kyce's rights are saved, so that a fall-back
// to the release before gives a Nod no more than it had; RetireNod drops it
// with the week (package retire).
func TestNodRightsStayForAFallBack(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	store := ts.server.opts.Store
	if err := store.Write(kyceAppFile, []byte(`{"models":{},"accounts":{},"nod":{"anna":{"created":"2026-12-10T10:00:00Z","areas":{"mail":"never"},"max":{"files:delete":"never"}}}}`)); err != nil {
		t.Fatal(err)
	}
	// As after a start: read from the stick.
	ts.server.kyceAppSt.mu.Lock()
	ts.server.kyceAppSt.loaded = false
	ts.server.kyceAppSt.mu.Unlock()
	if err := ts.server.kyceAppSave(func(v *kyceAppSettings) { v.Stopped = true }); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		raw, err := store.Read(kyceAppFile)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(string(raw)), "")
	}
	if got := read(); !strings.Contains(got, `"max":{"files:delete":"never"}`) || !strings.Contains(got, `"mail":"never"`) || !strings.Contains(got, `"stopped":true`) {
		t.Fatalf("rights of Nod lost: %s", got)
	}
	if err := ts.server.RetireNod(); err != nil {
		t.Fatal(err)
	}
	if got := read(); strings.Contains(got, `"nod"`) || !strings.Contains(got, `"stopped":true`) {
		t.Fatalf("after RetireNod: %s", got)
	}
}
