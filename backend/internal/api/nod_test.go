package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/appproxy"
	"github.com/ra5on/TitanOS/backend/internal/nod"
)

type nodTestEngine struct{}

func (nodTestEngine) HasImage(context.Context, string) bool { return true }
func (nodTestEngine) Pull(context.Context, string) error    { return nil }
func (nodTestEngine) Compose(context.Context, string, string, ...string) ([]byte, error) {
	return nil, nil
}
func (nodTestEngine) Exec(context.Context, string, ...string) ([]byte, error) { return nil, nil }
func (nodTestEngine) Ollama(context.Context) (string, string, bool)           { return "", "", false }
func (nodTestEngine) Memory(context.Context, string) int64                    { return 0 }

// PLAN §149: the routes of Nod are for administrators (the account sees
// only its own), a release without pinned images switches nothing on and
// leaves the MCP server as it is, and the MCP answer on a Nod's name takes
// only tokens of its account.
func TestNodRoutes(t *testing.T) {
	var m *nod.Manager
	ts := newTestServerWith(t, func(o *Options) {
		routes := appproxy.NewManager(o.Store)
		routes.Disabled = true
		o.AppProxy = routes
		// A release without pinned images (its own version, not the one of
		// version.json).
		m = &nod.Manager{Store: o.Store, Engine: nodTestEngine{}, DockerRoot: func() string { return t.TempDir() }, Version: nod.Version{Version: "0.0.1", Tag: "nod-v0.0.1"},
			Lookup: func(string) (nod.Account, bool) { return nod.Account{}, false }, URL: func(string) string { return "" }}
		if err := m.Load(); err != nil {
			t.Fatal(err)
		}
		o.Nod = m
	})
	ts.setup()
	if res, body := ts.request("POST", "/api/v1/users", map[string]any{"name": "anna", "password": testPassword, "role": "user"}); res.StatusCode != http.StatusCreated {
		t.Fatalf("user: %d %s", res.StatusCode, body)
	}
	anna := ts.newClient()
	ts.do(anna, "POST", "/api/v1/login", credentials{Name: "anna", Password: testPassword})
	for _, route := range []struct{ method, path string }{{"GET", "/nod"}, {"POST", "/nod/update"}, {"GET", "/users/anna/nod"}, {"PUT", "/users/anna/nod"}} {
		if res, _ := ts.do(anna, route.method, "/api/v1"+route.path, map[string]any{"enabled": true}); res.StatusCode != http.StatusForbidden {
			t.Errorf("anna %s %s: %d", route.method, route.path, res.StatusCode)
		}
	}
	if res, body := ts.do(anna, "GET", "/api/v1/nod/mine", nil); res.StatusCode != 200 || strings.Contains(string(body), `"nod"`) {
		t.Errorf("mine: %d %s", res.StatusCode, body)
	}
	res, body := ts.request("GET", "/api/v1/users/anna/nod", nil)
	if res.StatusCode != 200 || !strings.Contains(string(body), `"ready":false`) || !strings.Contains(string(body), `"mcp":false`) {
		t.Errorf("state: %d %s", res.StatusCode, body)
	}
	res, body = ts.request("PUT", "/api/v1/users/anna/nod", map[string]any{"enabled": true, "model": map[string]string{"kind": "later"}, "enableMCP": true})
	if res.StatusCode != http.StatusConflict || !strings.Contains(string(body), "nod_not_ready") {
		t.Errorf("without pinned images: %d %s", res.StatusCode, body)
	}
	if ts.server.mcpSettings().Enabled {
		t.Error("the MCP server was switched on although nothing could start")
	}
	if res, _ := ts.request("PUT", "/api/v1/users/nobody/nod", map[string]any{"enabled": true}); res.StatusCode != http.StatusNotFound {
		t.Errorf("unknown account: %d", res.StatusCode)
	}
	// MCP on a Nod's name: a token of another account is refused.
	if err := ts.server.setMCPEnabled(true); err != nil {
		t.Fatal(err)
	}
	user, _ := ts.server.opts.Users.Get("anna")
	_, plain, err := ts.server.tokens.Create(user, "test", []string{"mcp", "system:read"})
	if err != nil {
		t.Fatal(err)
	}
	call := func(owner string) int {
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
		r.Header.Set("Authorization", "Bearer "+plain)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		ts.server.nodMCP(w, r, owner)
		return w.Code
	}
	if code := call("bea"); code != http.StatusForbidden {
		t.Errorf("anna's token on bea's Nod: %d", code)
	}
	if code := call("anna"); code != http.StatusOK {
		t.Errorf("anna's token on her Nod: %d", code)
	}
}
