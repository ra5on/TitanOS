package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/appproxy"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/nod"
)

// 1.80: a Nod's token works only at the MCP server, never on the REST API;
// a Nod's token from before (it opened the REST API too) counts as invalid,
// so the Nod gets a new one; a failed Nod can be started again by an
// administrator only.
func TestNodTokenOnlyForMCPAndRetry(t *testing.T) {
	var m *nod.Manager
	ts := newTestServerWith(t, func(o *Options) {
		routes := appproxy.NewManager(o.Store)
		routes.Disabled = true
		o.AppProxy = routes
		m = &nod.Manager{Store: o.Store, Engine: nodTestEngine{}, DockerRoot: func() string { return t.TempDir() }, Version: nod.Version{Version: "0.0.1", Tag: "nod-v0.0.1"},
			Lookup: func(string) (nod.Account, bool) { return nod.Account{}, false }, URL: func(string) string { return "" }}
		if err := m.Load(); err != nil {
			t.Fatal(err)
		}
		o.Nod = m
	})
	ts.setup()
	if err := ts.server.setMCPEnabled(true); err != nil {
		t.Fatal(err)
	}
	// An administrator's Nod: its token works only at MCP.
	id, plain, err := m.Token("alex")
	if err != nil {
		t.Fatal(err)
	}
	if !m.TokenValid("alex", id) {
		t.Error("a new Nod token is not valid")
	}
	// No scope of administrators, also for an administrator's Nod.
	alex, _ := ts.server.opts.Users.Get("alex")
	for _, token := range ts.server.tokens.List(alex) {
		if token.ID == id && (!token.MCPOnly || slices.ContainsFunc(token.Scopes, auth.AdminScope) || !slices.Contains(token.Scopes, "mcp")) {
			t.Errorf("Nod token %+v", token)
		}
	}
	var scopes []string
	for _, token := range ts.server.tokens.List(alex) {
		if token.ID == id {
			scopes = token.Scopes
		}
	}
	if nodTools, all := ts.server.mcpAvailable(alex, scopes), ts.server.mcpAvailable(alex, auth.TokenScopes); len(nodTools) >= len(all) {
		t.Errorf("an administrator's Nod has the administrator's tools: %d of %d", len(nodTools), len(all))
	}
	rest := func(path string) (int, string) {
		req, _ := http.NewRequest("GET", ts.url+path, nil)
		req.Header.Set("Authorization", "Bearer "+plain)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	for _, path := range []string{"/api/v1/system", "/api/v1/docker", "/api/v1/storage"} {
		if code, body := rest(path); code != http.StatusForbidden || !strings.Contains(body, "token_mcp_only") {
			t.Errorf("REST %s with a Nod token: %d %s", path, code, body)
		}
	}
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	r.Header.Set("Authorization", "Bearer "+plain)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	ts.server.nodMCP(w, r, "alex")
	if w.Code != http.StatusOK {
		t.Errorf("MCP with the Nod token: %d %s", w.Code, w.Body)
	}
	// A token of a Nod before 1.80 is replaced.
	user, _ := ts.server.opts.Users.Get("alex")
	old, _, err := ts.server.tokens.Create(user, "Nod", []string{"mcp", "system:read"})
	if err != nil {
		t.Fatal(err)
	}
	if m.TokenValid("alex", old.ID) {
		t.Error("an old Nod token that opens the REST API stays")
	}
	admin, _, err := ts.server.tokens.CreateMCPOnly(user, "Nod", []string{"mcp", "system:write"})
	if err != nil {
		t.Fatal(err)
	}
	if m.TokenValid("alex", admin.ID) {
		t.Error("a Nod token with a scope of administrators stays")
	}

	// Retry: administrators only; an account without a Nod has nothing to retry.
	if res, _ := ts.request("POST", "/api/v1/users", map[string]any{"name": "anna", "password": testPassword, "role": "user"}); res.StatusCode != http.StatusCreated {
		t.Fatal(res.StatusCode)
	}
	anna := ts.newClient()
	ts.do(anna, "POST", "/api/v1/login", credentials{Name: "anna", Password: testPassword})
	if res, _ := ts.do(anna, "POST", "/api/v1/users/anna/nod/retry", map[string]any{}); res.StatusCode != http.StatusForbidden {
		t.Errorf("anna retries: %d", res.StatusCode)
	}
	if res, body := ts.request("POST", "/api/v1/users/anna/nod/retry", map[string]any{}); res.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "nod_unknown") {
		t.Errorf("retry without a Nod: %d %s", res.StatusCode, body)
	}
}

func TestNodErrorsForRoom(t *testing.T) {
	for err, code := range map[error]string{nod.ErrMemory: "nod_memory", nod.ErrDisk: "nod_disk"} {
		w := httptest.NewRecorder()
		nodError(w, err)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), code) {
			t.Errorf("%v: %d %s", err, w.Code, w.Body)
		}
	}
}
