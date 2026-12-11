package api

import (
	"context"
	"encoding/json"
	"io"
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

// 2.01: the desktop access of Nod's desktop app: only the account itself
// switches it and sees its key, only from a browser session; no
// administrator sees the key in any view of Nod.
func TestNodDesktopRoutes(t *testing.T) {
	var m *nod.Manager
	ts := newTestServerWith(t, func(o *Options) {
		routes := appproxy.NewManager(o.Store)
		routes.Disabled = true
		o.AppProxy = routes
		if err := o.Store.WriteJSON("nod/settings.json", map[string]any{"accounts": map[string]nod.Entry{
			"anna": {User: "anna", ID: "a1b2c3d4e5", Port: 47310, Token: "nod-token-of-anna"},
		}}); err != nil {
			t.Fatal(err)
		}
		m = &nod.Manager{Store: o.Store, Engine: nodTestEngine{}, DockerRoot: func() string { return "" }, Version: nod.Version{Version: "0.0.1", Tag: "nod-v0.0.1"},
			Lookup: func(name string) (nod.Account, bool) {
				u, ok := o.Users.Get(name)
				return nod.Account{Name: u.Name, UID: u.UID, Created: u.Created, Disabled: u.Disabled}, ok
			},
			URL: func(app string) string { return "https://" + app + ".thor.local" }}
		if err := m.Load(); err != nil {
			t.Fatal(err)
		}
		o.Nod = m
		o.NodDesktopPort = func() (int, bool, string) { return 8753, false, "" }
	})
	ts.setup()
	if res, body := ts.request("POST", "/api/v1/users", map[string]any{"name": "anna", "password": testPassword, "role": "user"}); res.StatusCode != http.StatusCreated {
		t.Fatalf("user: %d %s", res.StatusCode, body)
	}
	anna := ts.newClient()
	ts.do(anna, "POST", "/api/v1/login", credentials{Name: "anna", Password: testPassword})
	// Changes come only from a page of TitanOS itself (kyceFromTitanOS).
	same := func(c *http.Client, method, path string, in any) (*http.Response, []byte) {
		data, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, ts.url+path, strings.NewReader(string(data)))
		req.Header.Set("Origin", ts.url)
		req.Header.Set("Content-Type", "application/json")
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res, out
	}
	res, body := ts.do(anna, "GET", "/api/v1/nod/desktop", nil)
	if res.StatusCode != 200 || !strings.Contains(string(body), `"enabled":false`) || !strings.Contains(string(body), `"address":"https://nod-a1b2c3d4e5.thor.local"`) || strings.Contains(string(body), `"key"`) {
		t.Fatalf("off by default: %d %s", res.StatusCode, body)
	}
	// 2.02: the desktop app's own port and its addresses (never the
	// loopback address the test reaches TitanOS by).
	if !strings.Contains(string(body), `"port":8753`) || !strings.Contains(string(body), `"addresses":[`) || strings.Contains(string(body), "127.0.0.1:8753") {
		t.Errorf("port and addresses: %s", body)
	}
	if res, body := same(anna, "POST", "/api/v1/nod/desktop/renew", nil); res.StatusCode != http.StatusConflict {
		t.Errorf("renew while off: %d %s", res.StatusCode, body)
	}
	res, body = same(anna, "PUT", "/api/v1/nod/desktop", map[string]any{"enabled": true})
	var on struct {
		Enabled bool   `json:"enabled"`
		Key     string `json:"key"`
		Host    string `json:"host"`
		Local   bool   `json:"local"`
	}
	json.Unmarshal(body, &on)
	if res.StatusCode != 200 || !on.Enabled || len(on.Key) < 43 || on.Host != "nod-a1b2c3d4e5.thor.local" || !on.Local {
		t.Fatalf("on: %d %s", res.StatusCode, body)
	}
	// The owner of the NAS sees no key: not in the account's Nod, not in
	// the list, not under its own desktop access (it has no Nod).
	for _, path := range []string{"/api/v1/users/anna/nod", "/api/v1/nod", "/api/v1/nod/desktop"} {
		res, body := ts.request("GET", path, nil)
		if strings.Contains(string(body), on.Key) {
			t.Errorf("%s shows anna's key to the owner: %d", path, res.StatusCode)
		}
	}
	if res, body := same(ts.client, "PUT", "/api/v1/nod/desktop", map[string]any{"enabled": true}); res.StatusCode == 200 {
		t.Errorf("the owner switched a desktop access without a Nod: %s", body)
	}
	// Renew gives a new key; off takes it away.
	res, body = same(anna, "POST", "/api/v1/nod/desktop/renew", nil)
	if res.StatusCode != 200 || strings.Contains(string(body), on.Key) || !strings.Contains(string(body), `"key"`) {
		t.Errorf("renew: %d %s", res.StatusCode, body)
	}
	res, body = same(anna, "PUT", "/api/v1/nod/desktop", map[string]any{"enabled": false})
	if res.StatusCode != 200 || strings.Contains(string(body), `"key"`) || m.Desktop("anna").Enabled {
		t.Errorf("off: %d %s", res.StatusCode, body)
	}
	// An API token of anna does not reach the routes.
	user, _ := ts.server.opts.Users.Get("anna")
	_, plain, err := ts.server.tokens.Create(user, "test", []string{"system:read"})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := http.NewRequest("GET", ts.url+"/api/v1/nod/desktop", nil)
	r.Header.Set("Authorization", "Bearer "+plain)
	if res, err := http.DefaultClient.Do(r); err != nil || res.StatusCode == 200 {
		t.Errorf("API token: %v %v", err, res.StatusCode)
	}
}
