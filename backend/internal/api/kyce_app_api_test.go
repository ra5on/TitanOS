package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
)

type fakeKyceInstances struct {
	mu      sync.Mutex
	account string
	created time.Time
	stopped bool
}

func (f *fakeKyceInstances) Lookup(token string) (string, time.Time, bool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if token != "kyce-instance-token" {
		return "", time.Time{}, false, false
	}
	return f.account, f.created, f.stopped, true
}

// The interface of an instance: its own token only, the ceilings of the
// administrator, share levels, plan and do with a fresh plan, the model
// the administrator chose.
func TestKyceAppInstance(t *testing.T) {
	inst := &fakeKyceInstances{}
	ts := newTestServerWith(t, func(o *Options) { o.KyceInstances = inst })
	ts.setup()
	dir := ts.withShare()
	if err := os.WriteFile(filepath.Join(dir, "plan.txt"), []byte("Einkauf"), 0o644); err != nil {
		t.Fatal(err)
	}
	owner, _ := ts.server.opts.Users.Get("alex")
	inst.account, inst.created = owner.Name, owner.Created

	call := func(method, path, token string, body any) (int, []byte) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, ts.url+kyceAppPrefix+path, rd)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, out
	}
	const tok = "kyce-instance-token"

	// No token, a wrong one, a browser session: refused.
	if code, _ := call("GET", "account", "", nil); code != 401 {
		t.Fatalf("no token: %d", code)
	}
	if code, _ := call("GET", "account", "titanos_x_y", nil); code != 401 {
		t.Fatalf("API token: %d", code)
	}
	if res, _ := ts.request("GET", kyceAppPrefix+"account", nil); res.StatusCode != 401 {
		t.Fatalf("browser session: %d", res.StatusCode)
	}
	code, body := call("GET", "account", tok, nil)
	if code != 200 || !strings.Contains(string(body), `"version":1`) {
		t.Fatalf("account: %d %s", code, body)
	}

	// Tools: files read by default, no NAS for an owner either by default.
	code, body = call("GET", "tools", tok, nil)
	if code != 200 || !strings.Contains(string(body), `"files_list"`) || strings.Contains(string(body), `"update_action"`) || strings.Contains(string(body), `"file_delete"`) {
		t.Fatalf("tools: %d %s", code, body)
	}

	// Read a file of the share.
	code, body = call("POST", "read", tok, map[string]any{"tool": "file_read", "args": map[string]string{"root": "share/Docs", "path": "plan.txt"}})
	if code != 200 || !strings.Contains(string(body), "Einkauf") {
		t.Fatalf("read: %d %s", code, body)
	}
	// A change through read is no read.
	if code, _ = call("POST", "read", tok, map[string]any{"tool": "file_write", "args": map[string]string{}}); code != 404 {
		t.Fatalf("change via read: %d", code)
	}
	// The share switched off: nothing there.
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{}, "shares": map[string]string{"share/Docs": "none"}}); res.StatusCode != 200 {
		t.Fatalf("shares: %d %s", res.StatusCode, b)
	}
	if code, body = call("POST", "read", tok, map[string]any{"tool": "file_read", "args": map[string]string{"root": "share/Docs", "path": "plan.txt"}}); code != 403 {
		t.Fatalf("share none: %d %s", code, body)
	}

	// Files writable, share editable: plan, then do; a changed plan is refused.
	ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{"files": "write"}, "shares": map[string]string{"share/Docs": "edit"}})
	args := map[string]string{"root": "share/Docs", "path": "neu.txt", "content": "Hallo"}
	code, body = call("POST", "plan", tok, map[string]any{"tool": "file_write", "args": args})
	if code != 200 {
		t.Fatalf("plan: %d %s", code, body)
	}
	var plan struct {
		Summary string          `json:"summary"`
		Args    json.RawMessage `json:"args"`
	}
	json.Unmarshal(body, &plan)
	if code, body = call("POST", "do", tok, map[string]any{"tool": "file_write", "args": plan.Args, "summary": plan.Summary + " (anders)"}); code != 409 {
		t.Fatalf("changed plan: %d %s", code, body)
	}
	if code, body = call("POST", "do", tok, map[string]any{"tool": "file_write", "args": plan.Args, "summary": plan.Summary}); code != 200 {
		t.Fatalf("do: %d %s", code, body)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "neu.txt")); err != nil || string(b) != "Hallo" {
		t.Fatalf("written: %q %v", b, err)
	}

	// The model: none chosen, then the administrator's with its context.
	if code, _ = call("POST", "model", tok, map[string]any{"messages": []agent.Message{{Role: "user", Content: "Hi"}}}); code != 503 {
		t.Fatalf("no model: %d", code)
	}
	var seen struct {
		Model   string         `json:"model"`
		Options map[string]any `json:"options"`
	}
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/chat" {
			json.NewDecoder(r.Body).Decode(&seen)
			io.WriteString(w, `{"message":{"role":"assistant","content":"Hallo zurück"},"done":true}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer h.Close()
	ts.server.personal.localModel, _ = agent.NewOllama(h.URL)
	ts.request("PUT", "/api/v1/kyce-app/settings", map[string]any{"models": map[string]any{"text": map[string]any{"name": "gemma4:e4b", "context": 16384}}})
	code, body = call("POST", "model", tok, map[string]any{"messages": []agent.Message{{Role: "user", Content: "Hi"}}})
	if code != 200 || !strings.Contains(string(body), "Hallo zurück") || seen.Model != "gemma4:e4b" || seen.Options["num_ctx"] != float64(16384) {
		t.Fatalf("model: %d %s %+v", code, body, seen)
	}

	// Emergency stop and a locked account end everything.
	inst.mu.Lock()
	inst.stopped = true
	inst.mu.Unlock()
	if code, _ = call("GET", "account", tok, nil); code != 403 {
		t.Fatalf("stopped: %d", code)
	}
}
