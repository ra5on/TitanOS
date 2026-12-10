package nod

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

// fakeEngine stands in for Docker: "up" starts a fake Nod on the port of
// the compose file, which answers the calls of titand's setup.
type fakeEngine struct {
	mu      sync.Mutex
	pulled  []string
	compose []string
	calls   []string
	servers map[int]*http.Server
	dump    []byte
}

func (f *fakeEngine) HasImage(context.Context, string) bool { return false }
func (f *fakeEngine) Pull(_ context.Context, ref string) error {
	f.mu.Lock()
	f.pulled = append(f.pulled, ref)
	f.mu.Unlock()
	return nil
}
func (f *fakeEngine) Exec(_ context.Context, container string, cmd ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.compose = append(f.compose, "exec "+container+" "+strings.Join(cmd, " "))
	return f.dump, nil
}
func (f *fakeEngine) Ollama(context.Context) (string, string, bool) {
	return "ollama_default", "ollama-ollama-1", true
}
func (f *fakeEngine) Memory(context.Context, string) int64 { return 500 << 20 }
func (f *fakeEngine) Compose(_ context.Context, project, file string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.compose = append(f.compose, project+" "+args[0])
	f.mu.Unlock()
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var c struct {
		Services map[string]struct {
			Ports []string `json:"ports"`
		} `json:"services"`
	}
	json.Unmarshal(data, &c)
	port, _ := strconv.Atoi(strings.Split(c.Services["server"].Ports[0], ":")[1])
	switch args[0] {
	case "up":
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.servers[port] != nil {
			return nil, nil
		}
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			return nil, err
		}
		srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			f.mu.Lock()
			f.calls = append(f.calls, r.Method+" "+r.URL.Path+" "+r.Host+" "+r.Header.Get("Authorization")+" "+string(body))
			f.mu.Unlock()
			switch r.URL.Path {
			case "/api/models/endpoints":
				io.WriteString(w, `{"connections":[{"id":"c1","models":[{"id":"gpt-oss:20b","efforts":["low","medium","high"]}]}]}`)
			case "/api/apps/mcp":
				io.WriteString(w, `{"id":"p1","name":"TitanOS"}`)
			case "/api/apps":
				io.WriteString(w, `[{"slug":"gmail","status":"disconnected"},{"slug":"mcp-1","connectionId":"old-1","accessPaths":[{"endpoint":"`+"https://nod-"+ID("bea", 1003, time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC))+".titan.local/.titanos/mcp"+`"}]}]`)
			default:
				io.WriteString(w, `{"ok":true}`)
			}
		})}
		f.servers[port] = srv
		go srv.Serve(l)
	case "down":
		f.mu.Lock()
		defer f.mu.Unlock()
		if srv := f.servers[port]; srv != nil {
			srv.Close()
			delete(f.servers, port)
		}
	}
	return nil, nil
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("not reached: %s", what)
}

func TestManagerLifecycle(t *testing.T) {
	root := t.TempDir()
	engine := &fakeEngine{servers: map[int]*http.Server{}, dump: []byte("PGDMP-copy")}
	created := time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)
	accounts := map[string]Account{"bea": {Name: "bea", UID: 1003, Created: created}}
	var published []Published
	var tokens, revoked []string
	var pubMu sync.Mutex
	m := &Manager{
		Store: config.Open(t.TempDir()), Engine: engine,
		DockerRoot: func() string { return filepath.Join(root, "vol", ".titanos", "docker") }, DockerSocket: "/nonexistent.sock",
		RuntimeRoot: filepath.Join(root, "run"),
		Lookup:      func(name string) (Account, bool) { a, ok := accounts[name]; return a, ok },
		// Like the app proxy: an address only for a published name.
		URL: func(app string) string {
			pubMu.Lock()
			defer pubMu.Unlock()
			for _, p := range published {
				if p.App == app {
					return "https://" + app + ".titan.local"
				}
			}
			return ""
		},
		Publish: func(p []Published) { pubMu.Lock(); published = p; pubMu.Unlock() },
		Token: func(user string) (string, string, error) {
			tokens = append(tokens, user)
			return "tok-1", "plain-mcp-token", nil
		},
		Revoke: func(user, id string) { revoked = append(revoked, user+"/"+id) },
		CA:     func() []byte { return []byte("-----BEGIN CERTIFICATE-----\nx\n-----END CERTIFICATE-----\n") },
		Version: Version{Version: "0.10.6", Tag: "nod-v0.10.6", Images: Images{
			Server:    "ghcr.io/ra5on/titanos-nod-server@sha256:" + strings.Repeat("1", 64),
			Browser:   "ghcr.io/ra5on/titanos-nod-browser@sha256:" + strings.Repeat("2", 64),
			Workspace: "ghcr.io/ra5on/titanos-nod-workspace@sha256:" + strings.Repeat("3", 64)}},
	}
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if err := m.Enable("nobody", Model{Kind: "later"}); err != ErrNoAccount {
		t.Errorf("unknown account: %v", err)
	}
	if err := m.Enable("bea", Model{Kind: "cloud"}); err != ErrModel {
		t.Errorf("unknown model kind: %v", err)
	}
	if err := m.Enable("bea", Model{Kind: "ollama", Model: "gpt-oss:20b"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Enable("bea", Model{Kind: "later"}); err != ErrExists {
		t.Errorf("twice: %v", err)
	}
	eventually(t, "running", func() bool { s, _ := m.Status(t.Context(), "bea", false); return s.State == "running" })
	id := ID("bea", 1003, created)
	s, _ := m.Status(t.Context(), "bea", true)
	if s.App != "nod-"+id || s.URL != "https://nod-"+id+".titan.local" || s.Memory == 0 || s.Update || s.Version != "0.10.6" {
		t.Errorf("status %+v", s)
	}
	if len(engine.pulled) != 4 {
		t.Errorf("pulled %v", engine.pulled)
	}
	dir := filepath.Join(root, "vol", ".titanos", "nod", id)
	compose, err := os.ReadFile(filepath.Join(dir, "compose.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"ollama_default"`, `"NODE_EXTRA_CA_CERTS": "/etc/titanos/ca.pem"`, `"nod-` + id + `.titan.local:host-gateway"`, `"DOCKER_HOST": "unix:///run/nod-runtime/docker.sock"`} {
		if !strings.Contains(string(compose), want) {
			t.Errorf("compose lacks %s", want)
		}
	}
	if strings.Contains(string(compose), "docker.sock:/var/run") || strings.Contains(string(compose), "plain-mcp-token") {
		t.Error("compose holds a Docker socket or a token")
	}
	env, _ := os.ReadFile(filepath.Join(dir, "nod.env"))
	if info, _ := os.Stat(filepath.Join(dir, "nod.env")); info.Mode().Perm() != 0o600 || !strings.Contains(string(env), "NOD_AUTH_TOKEN=") {
		t.Errorf("secrets %v %q", info.Mode(), env)
	}
	if _, err := os.Stat(filepath.Join(root, "run", id, "docker.sock")); err != nil {
		t.Errorf("runtime gate: %v", err)
	}
	// Setup: Ollama of the NAS with its model, then TitanOS's MCP with the account's token.
	calls := strings.Join(engine.calls, "\n")
	for _, want := range []string{
		"POST /api/models/endpoints nod-" + id + ".titan.local Bearer ",
		`{"url":"http://ollama-ollama-1:11434/v1"}`,
		`{"connectionId":"c1","effort":"medium","modelId":"gpt-oss:20b"}`,
		`"endpoint":"https://nod-` + id + `.titan.local/.titanos/mcp"`,
		`{"accountName":"bea","token":"plain-mcp-token"}`,
		"POST /api/apps/mcp-1/accounts/old-1/disconnect",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("setup lacks %s in\n%s", want, calls)
		}
	}
	pubMu.Lock()
	if len(published) != 1 || published[0].Owner != "bea" || published[0].App != "nod-"+id || published[0].Bearer == "" {
		t.Errorf("published %+v", published)
	}
	pubMu.Unlock()
	if owner, ok := m.Owner("nod-" + id); !ok || owner != "bea" {
		t.Errorf("owner %q %v", owner, ok)
	}
	if owner, ok := m.Owner("nod-ffffffffff"); !ok || owner != "" {
		t.Errorf("a gone Nod's name belongs to nobody: %q %v", owner, ok)
	}
	if _, ok := m.Owner("immich"); ok {
		t.Error("other apps are no Nods")
	}
	// Stored: a restart knows it, provisioned, with the token's id.
	again := &Manager{Store: m.Store}
	again.Load()
	if e := again.entries["bea"]; !e.Provisioned || e.MCPToken != "tok-1" || e.Version != "0.10.6" {
		t.Errorf("stored %+v", e)
	}
	// A newer Nod in the next release: copy of the database, then up.
	m.Version.Version = "0.10.7"
	if s, _ := m.Status(t.Context(), "bea", false); !s.Update {
		t.Error("no update offered")
	}
	if err := m.Update(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "updated", func() bool {
		s, _ := m.Status(t.Context(), "bea", false)
		return s.State == "running" && s.Version == "0.10.7"
	})
	dumps, _ := filepath.Glob(filepath.Join(dir, "backups", "*-0.10.6.dump"))
	if len(dumps) != 1 {
		t.Errorf("database copy %v", dumps)
	}
	// Off without its data: the same Nod comes back with its secrets, set
	// up as it was; its token was revoked on switching off (1.80) and it
	// gets a new one.
	before, _ := os.ReadFile(filepath.Join(dir, "nod.env"))
	if err := m.Disable("bea", false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "off", func() bool { return !m.Has("bea") })
	pubMu.Lock()
	if len(published) != 0 || len(revoked) != 1 || revoked[0] != "bea/tok-1" {
		t.Errorf("off: published %+v revoked %v", published, revoked)
	}
	pubMu.Unlock()
	if e, _ := m.entry("bea"); e.MCPToken != "" || !e.Off {
		t.Errorf("off keeps a token: %+v", e)
	}
	revoked = nil
	if _, err := os.Stat(filepath.Join(dir, "server")); err != nil {
		t.Errorf("data gone: %v", err)
	}
	if err := m.Enable("bea", Model{Kind: "later"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "on again", func() bool { s, _ := m.Status(t.Context(), "bea", false); return s.State == "running" })
	after, _ := os.ReadFile(filepath.Join(dir, "nod.env"))
	if e, _ := m.entry("bea"); string(before) != string(after) || len(tokens) != 2 || e.MCPToken != "tok-1" {
		t.Errorf("secrets changed or no new token: %d tokens %+v", len(tokens), e)
	}
	// A new password ended the token: a new one, the old connection taken away.
	m.Token = func(user string) (string, string, error) {
		tokens = append(tokens, user)
		return "tok-2", "plain-2", nil
	}
	engine.mu.Lock()
	engine.calls = nil
	engine.mu.Unlock()
	m.renew("bea")
	if e, _ := m.entry("bea"); e.MCPToken != "tok-2" || len(revoked) != 1 || revoked[0] != "bea/tok-1" {
		t.Errorf("renewed %+v revoked %v", e, revoked)
	}
	engine.mu.Lock()
	calls = strings.Join(engine.calls, "\n")
	engine.mu.Unlock()
	if !strings.Contains(calls, "disconnect") || !strings.Contains(calls, `"token":"plain-2"`) || strings.Contains(calls, "models/endpoints") {
		t.Errorf("renew calls:\n%s", calls)
	}
	revoked = nil
	// Gone with its data and token.
	if err := m.Disable("bea", true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "removed", func() bool { return !m.Has("bea") })
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("data kept: %v", err)
	}
	if len(revoked) != 1 || revoked[0] != "bea/tok-2" {
		t.Errorf("revoked %v", revoked)
	}
	pubMu.Lock()
	if len(published) != 0 {
		t.Errorf("still published %+v", published)
	}
	pubMu.Unlock()
}
