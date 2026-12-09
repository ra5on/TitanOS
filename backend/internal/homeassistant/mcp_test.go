package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

// fakeMCP is Home Assistant's MCP server as far as TitanOS uses it:
// initialize, tools/list (one tool marked readOnlyHint, one without
// annotations) and tools/call, answered as JSON or as a stream of events.
type fakeMCP struct {
	mu      sync.Mutex
	stream  bool
	methods []string
	calls   []string
	delay   time.Duration
}

func (f *fakeMCP) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ha-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != MCPPath {
			http.NotFound(w, r)
			return
		}
		if f.delay > 0 {
			time.Sleep(f.delay)
		}
		var msg struct {
			ID     *int            `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&msg)
		f.mu.Lock()
		f.methods = append(f.methods, msg.Method)
		if msg.Method == "tools/call" {
			f.calls = append(f.calls, string(msg.Params))
		}
		stream := f.stream
		f.mu.Unlock()
		if msg.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := `{}`
		switch msg.Method {
		case "initialize":
			result = `{"protocolVersion":"2025-03-26","capabilities":{"tools":{}},"serverInfo":{"name":"home-assistant","version":"2026.12.0"}}`
		case "tools/list":
			result = `{"tools":[` +
				`{"name":"GetLiveContext","description":"Provides real-time information about the CURRENT state of devices.","inputSchema":{"type":"object","properties":{}},"annotations":{"readOnlyHint":true}},` +
				`{"name":"HassTurnOn","description":"Turns on/opens a device or entity","inputSchema":{"type":"object","properties":{"name":{"type":"string"},"area":{"type":"string"}}}}]}`
		case "tools/call":
			if strings.Contains(string(msg.Params), `"HassTurnOn"`) && strings.Contains(string(msg.Params), "Keller") {
				result = `{"content":[{"type":"text","text":"Keller not found"}],"isError":true}`
			} else {
				result = `{"content":[{"type":"text","text":"Küche: Licht aus"}]}`
			}
		}
		answer := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, *msg.ID, result)
		if stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", answer)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(answer))
	})
}

func mcpManager(t *testing.T, url, token, via string) *Manager {
	t.Helper()
	m := NewManager(config.Open(t.TempDir()))
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if err := m.SetSettings(Settings{Enabled: true, URL: url, Token: token, Via: via}); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMCPToolsAndCall(t *testing.T) {
	for _, stream := range []bool{false, true} {
		f := &fakeMCP{stream: stream}
		srv := httptest.NewServer(f.handler(t))
		m := mcpManager(t, srv.URL, "ha-token", ViaMCP)
		if !m.UsesMCP() {
			t.Fatal("not on MCP")
		}
		st, err := m.CheckMCP(context.Background())
		if err != nil || st.Tools != 2 || st.Server != "home-assistant" || st.Version != "2026.12.0" {
			t.Fatalf("stream %v: check %+v %v", stream, st, err)
		}
		tools, err := m.MCPTools(context.Background())
		if err != nil || len(tools) != 2 || !tools[0].ReadOnly() || tools[1].ReadOnly() {
			t.Fatalf("stream %v: tools %+v %v", stream, tools, err)
		}
		// From the cache: no new tools/list.
		f.mu.Lock()
		lists := strings.Count(strings.Join(f.methods, " "), "tools/list")
		f.mu.Unlock()
		m.MCPTools(context.Background())
		f.mu.Lock()
		if again := strings.Count(strings.Join(f.methods, " "), "tools/list"); again != lists {
			t.Fatalf("listed again: %v", f.methods)
		}
		f.mu.Unlock()
		text, failed, err := m.MCPCall(context.Background(), "GetLiveContext", json.RawMessage(`{}`))
		if err != nil || failed || text != "Küche: Licht aus" {
			t.Fatalf("stream %v: call %q %v %v", stream, text, failed, err)
		}
		text, failed, err = m.MCPCall(context.Background(), "HassTurnOn", json.RawMessage(`{"area":"Keller"}`))
		if err != nil || !failed || !strings.Contains(text, "Keller") {
			t.Fatalf("stream %v: tool error %q %v %v", stream, text, failed, err)
		}
		srv.Close()
	}
}

// Each cause is told apart: no integration (404), the token, the
// certificate, a timeout, nothing listening.
func TestMCPProblems(t *testing.T) {
	f := &fakeMCP{}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()

	noMCP := httptest.NewServer(http.NotFoundHandler())
	defer noMCP.Close()
	_, err := mcpManager(t, noMCP.URL, "ha-token", ViaMCP).CheckMCP(context.Background())
	if !errors.Is(err, ErrMCPMissing) || !errors.Is(err, ErrUnreachable) || Classify(err) != ProblemMCPMissing || !strings.Contains(err.Error(), "Model Context Protocol Server") {
		t.Fatalf("404: %v (%s)", err, Classify(err))
	}

	_, err = mcpManager(t, srv.URL, "falsch", ViaMCP).MCPTools(context.Background())
	if !errors.Is(err, ErrToken) || Classify(err) != ProblemToken {
		t.Fatalf("token: %v (%s)", err, Classify(err))
	}

	tlsSrv := httptest.NewTLSServer(f.handler(t))
	defer tlsSrv.Close()
	plain := mcpManager(t, tlsSrv.URL, "ha-token", ViaMCP)
	if _, err := plain.MCPTools(context.Background()); Classify(err) != ProblemCertificate {
		t.Fatalf("untrusted certificate: %v (%s)", err, Classify(err))
	}
	pinned := NewManager(config.Open(t.TempDir()))
	pinned.Load()
	if err := pinned.SetSettings(Settings{Enabled: true, URL: tlsSrv.URL, Token: "ha-token", Via: ViaMCP, Fingerprint: strings.Repeat("ab", 32)}); err != nil {
		t.Fatal(err)
	}
	if _, err := pinned.MCPTools(context.Background()); !errors.Is(err, ErrFingerprint) || Classify(err) != ProblemCertificate {
		t.Fatalf("other fingerprint: %v (%s)", err, Classify(err))
	}

	slow := &fakeMCP{delay: 300 * time.Millisecond}
	slowSrv := httptest.NewServer(slow.handler(t))
	defer slowSrv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := mcpManager(t, slowSrv.URL, "ha-token", ViaMCP).MCPTools(ctx); Classify(err) != ProblemTimeout {
		t.Fatalf("timeout: %v (%s)", err, Classify(err))
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	address := gone.URL
	gone.Close()
	if _, err := mcpManager(t, address, "ha-token", ViaMCP).MCPTools(context.Background()); Classify(err) != ProblemUnreachable {
		t.Fatalf("unreachable: %v (%s)", err, Classify(err))
	}
	// The REST API tells the token apart in the same way.
	if _, err := mcpManager(t, srv.URL, "falsch", "").Check(context.Background()); Classify(err) != ProblemToken {
		t.Fatalf("REST token: %v (%s)", err, Classify(err))
	}
	if Classify(errors.New("decode: bad args")) != ProblemNone {
		t.Fatal("an error of the arguments counts as Home Assistant's")
	}
}

// The way is stored only as "mcp": files of 1.95 and older mean the API,
// "api" is stored as nothing, and 1.95 reading a file of 1.97 ignores it.
func TestViaSetting(t *testing.T) {
	store := config.Open(t.TempDir())
	if err := store.WriteJSON(settingsFile, map[string]any{"enabled": true, "url": "http://ha:8123", "token": "t", "domains": []string{}, "entities": []string{}}); err != nil {
		t.Fatal(err)
	}
	m := NewManager(store)
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if s, _ := m.Settings(); m.UsesMCP() || s.Via != "" {
		t.Fatalf("old file: %+v", s)
	}
	for via, stored := range map[string]bool{ViaAPI: false, "": false, ViaMCP: true} {
		s, _ := m.Settings()
		s.Via = via
		if err := m.SetSettings(s); err != nil {
			t.Fatal(err)
		}
		data, _ := store.Read(settingsFile)
		if strings.Contains(string(data), `"via"`) != stored || m.UsesMCP() != stored {
			t.Fatalf("via %q: %s", via, data)
		}
	}
	s, _ := m.Settings()
	s.Via = "websocket"
	if err := m.SetSettings(s); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown way: %v", err)
	}
	// 1.95's struct (without Via) reads the file of 1.97 as before.
	data, _ := store.Read(settingsFile)
	var old struct {
		Enabled bool   `json:"enabled"`
		URL     string `json:"url"`
		Token   string `json:"token"`
	}
	if err := json.Unmarshal(data, &old); err != nil || !old.Enabled || old.URL != "http://ha:8123" {
		t.Fatalf("1.95: %+v %v", old, err)
	}
}
