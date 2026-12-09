package mcpclient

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
)

// A server that answers once with JSON and once with a stream of events:
// the client starts a session, lists the tools and calls one; the token
// and the session go along, and a refused sign-in is said plainly.
func TestClient(t *testing.T) {
	for _, stream := range []bool{false, true} {
		var methods []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer geheim" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var msg struct {
				ID     *int            `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			json.NewDecoder(r.Body).Decode(&msg)
			methods = append(methods, msg.Method)
			if msg.Method != "initialize" && r.Header.Get("Mcp-Session-Id") != "s1" {
				t.Errorf("%s without the session", msg.Method)
			}
			if msg.ID == nil {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			result := `{}`
			switch msg.Method {
			case "initialize":
				w.Header().Set("Mcp-Session-Id", "s1")
				result = `{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"test","version":"1"}}`
			case "tools/list":
				result = `{"tools":[{"name":"workflow_run","description":"Runs a workflow","inputSchema":{"type":"object","properties":{"name":{"type":"string"}}}}]}`
			case "tools/call":
				if !strings.Contains(string(msg.Params), `"name":"workflow_run"`) || !strings.Contains(string(msg.Params), `"Rechnung"`) {
					t.Errorf("call params %s", msg.Params)
				}
				result = `{"content":[{"type":"text","text":"gestartet"},{"type":"image","data":"x"}]}`
			}
			answer := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, *msg.ID, result)
			if stream {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\nevent: message\ndata: %s\n\n", answer)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(answer))
		}))
		c := &Client{URL: srv.URL, Token: "geheim"}
		tools, err := c.Tools(context.Background())
		if err != nil || len(tools) != 1 || tools[0].Name != "workflow_run" || tools[0].InputSchema["type"] != "object" {
			t.Fatalf("stream %v: tools %+v %v", stream, tools, err)
		}
		text, failed, err := c.Call(context.Background(), "workflow_run", json.RawMessage(`{"name":"Rechnung"}`))
		if err != nil || failed || text != "gestartet\n[image content left out]" {
			t.Fatalf("stream %v: call %q %v %v", stream, text, failed, err)
		}
		if got := strings.Join(methods, " "); got != "initialize notifications/initialized tools/list tools/call" {
			t.Fatalf("stream %v: methods %s", stream, got)
		}
		bad := &Client{URL: srv.URL, Token: "falsch"}
		if _, err := bad.Tools(context.Background()); err == nil || !strings.Contains(err.Error(), "token") {
			t.Fatalf("wrong token: %v", err)
		}
		srv.Close()
	}
}

// A server without MCP (404) and a refused sign-in are a StatusError with
// their code; readOnlyHint is read, a tool without it counts as changing.
func TestStatusAndAnnotations(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	_, err := (&Client{URL: srv.URL}).Tools(context.Background())
	var status *StatusError
	if !errors.As(err, &status) || status.Code != http.StatusNotFound {
		t.Fatalf("404: %v", err)
	}
	var tools []Tool
	if err := json.Unmarshal([]byte(`[{"name":"a","annotations":{"readOnlyHint":true}},{"name":"b","annotations":{"readOnlyHint":false}},{"name":"c"}]`), &tools); err != nil {
		t.Fatal(err)
	}
	if !tools[0].ReadOnly() || tools[1].ReadOnly() || tools[2].ReadOnly() {
		t.Fatalf("hints: %+v", tools)
	}
}

// A server that restarted forgets the session (404 for it): the client
// starts a new one and sends the request once more.
func TestSessionEndedIsSentAgain(t *testing.T) {
	var mu sync.Mutex
	session, inits := "s1", 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
		}
		json.NewDecoder(r.Body).Decode(&msg)
		mu.Lock()
		defer mu.Unlock()
		if msg.Method == "initialize" {
			inits++
			w.Header().Set("Mcp-Session-Id", session)
		} else if r.Header.Get("Mcp-Session-Id") != session {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if msg.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := `{"protocolVersion":"2025-06-18","serverInfo":{"name":"t","version":"1"}}`
		if msg.Method == "tools/call" {
			result = `{"content":[{"type":"text","text":"ok"}]}`
		}
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, *msg.ID, result)
	}))
	defer srv.Close()
	c := &Client{URL: srv.URL}
	if _, err := c.Info(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	session = "s2" // the server restarted
	mu.Unlock()
	text, _, err := c.Call(context.Background(), "x", nil)
	if err != nil || text != "ok" || inits != 2 {
		t.Fatalf("call after restart: %q %v (initialize %d times)", text, err, inits)
	}
}
