package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/homeassistant"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	"github.com/ra5on/TitanOS/backend/internal/tmail"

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
	// person sends what a page of TitanOS sends (its own Origin), or one of
	// another origin when origin is given.
	person := func(method, path string, body any, headers ...string) (int, []byte) {
		data, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, ts.url+path, bytes.NewReader(data))
		req.Header.Set("Origin", ts.url)
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res, err := ts.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, out
	}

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
	// search_all finds it at read …
	if code, body = call("POST", "read", tok, map[string]any{"tool": "search_all", "args": map[string]string{"query": "plan"}}); code != 200 || !strings.Contains(string(body), "plan.txt") {
		t.Fatalf("search_all: %d %s", code, body)
	}
	// The share switched off: nothing there.
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{}, "shares": map[string]string{"share/Docs": "none"}}); res.StatusCode != 200 {
		t.Fatalf("shares: %d %s", res.StatusCode, b)
	}
	if code, body = call("POST", "read", tok, map[string]any{"tool": "file_read", "args": map[string]string{"root": "share/Docs", "path": "plan.txt"}}); code != 403 {
		t.Fatalf("share none: %d %s", code, body)
	}
	// … and nothing of it at none, also not through a search without a root.
	if code, body = call("POST", "read", tok, map[string]any{"tool": "search_all", "args": map[string]string{"query": "plan"}}); code != 200 || strings.Contains(string(body), "plan.txt") {
		t.Fatalf("search_all at none: %d %s", code, body)
	}
	if code, body = call("POST", "read", tok, map[string]any{"tool": "files_search", "args": map[string]string{"query": "plan"}}); strings.Contains(string(body), "plan.txt") {
		t.Fatalf("files_search at none: %d %s", code, body)
	}
	// Saving only the shares keeps the areas (fields left out stay).
	ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{"mail": "never"}})
	ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"shares": map[string]string{"share/Docs": "none"}})
	if v := ts.server.kyceAccountView(owner); v.Areas["mail"] != kyceNever || v.Shares["share/Docs"] != "none" {
		t.Fatalf("partial save: %+v", v)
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
		Always  bool            `json:"always"`
	}
	json.Unmarshal(body, &plan)
	if plan.Always {
		t.Fatalf("a new file asks for approval: %s", body)
	}
	// Allowed and the person left it at auto: an overwrite runs at once.
	code, body = call("POST", "plan", tok, map[string]any{"tool": "file_write", "args": map[string]any{"root": "share/Docs", "path": "plan.txt", "content": "auto", "reason": "Agent", "replace": true}})
	if code != 200 || strings.Contains(string(body), `"approval"`) || !strings.Contains(string(body), `"always":false`) {
		t.Fatalf("auto asks: %d %s", code, body)
	}
	// Per kind of action: deleting asks, writing still runs at once.
	if c, b := person("PUT", "/api/v1/kyce-app/mine", map[string]any{"choices": map[string]string{"files:delete": "ask"}}); c != 200 || !strings.Contains(string(b), `{"id":"delete","choice":"ask"}`) || !strings.Contains(string(b), `{"id":"write","choice":"auto"}`) {
		t.Fatalf("choose per action: %d %s", c, b)
	}
	// The instance sees the same choices (the phone shows them).
	if c, b := call("GET", "account", tok, nil); c != 200 || !strings.Contains(string(b), `"choices":[`) || !strings.Contains(string(b), `{"id":"delete","choice":"ask"}`) {
		t.Fatalf("choices in account: %d %s", c, b)
	}
	// A share without a recycle bin: deleting would erase for good, so
	// Kyce may not (only into the trash).
	if c, b := call("POST", "plan", tok, map[string]any{"tool": "file_delete", "args": map[string]string{"root": "share/Docs", "path": "neu.txt", "reason": "Agent"}}); c != 400 || !strings.Contains(string(b), "for good") {
		t.Fatalf("delete for good: %d %s", c, b)
	}
	if c, b := call("POST", "plan", tok, map[string]any{"tool": "file_write", "args": map[string]any{"root": "share/Docs", "path": "plan.txt", "content": "x", "reason": "Agent", "replace": true}}); c != 200 || strings.Contains(string(b), `"approval"`) {
		t.Fatalf("write asks: %d %s", c, b)
	}
	if c, _ := person("PUT", "/api/v1/kyce-app/mine", map[string]any{"choices": map[string]string{"files:send": "ask"}}); c != 400 {
		t.Fatalf("files have no sending: %d", c)
	}
	// The person chose "ask" for files: the change waits for them.
	// Not from the instance's own pages (same site, other origin).
	if c, _ := ts.do(ts.client, "PUT", "/api/v1/kyce-app/mine", nil); c.StatusCode != 403 {
		t.Fatalf("choice without Origin: %d", c.StatusCode)
	}
	if c, _ := person("PUT", "/api/v1/kyce-app/mine", map[string]any{"choices": map[string]string{"files": "auto"}}, "Origin", "http://kyce-alex.titanos.local"); c != 403 {
		t.Fatalf("choice from the instance's origin: %d", c)
	}
	if c, b := person("PUT", "/api/v1/kyce-app/mine", map[string]any{"choices": map[string]string{"files": "ask"}}); c != 200 || !strings.Contains(string(b), `"choice":"ask"`) {
		t.Fatalf("choose ask: %d %s", c, b)
	}
	over := map[string]any{"root": "share/Docs", "path": "plan.txt", "content": "neu", "reason": "Agent", "replace": true}
	code, body = call("POST", "plan", tok, map[string]any{"tool": "file_write", "args": over})
	var ask struct {
		Summary  string          `json:"summary"`
		Args     json.RawMessage `json:"args"`
		Always   bool            `json:"always"`
		Approval string          `json:"approval"`
	}
	json.Unmarshal(body, &ask)
	if code != 200 || !ask.Always || ask.Approval == "" {
		t.Fatalf("overwrite without approval: %d %s", code, body)
	}
	doOver := func(id string) int {
		c, _ := call("POST", "do", tok, map[string]any{"tool": "file_write", "args": ask.Args, "summary": ask.Summary, "approval": id})
		return c
	}
	// The instance cannot run it, nor approve it (no browser session).
	if c := doOver(ask.Approval); c != 403 {
		t.Fatalf("unapproved do: %d", c)
	}
	{
		req, _ := http.NewRequest("POST", ts.url+"/api/v1/kyce-app/approvals/"+ask.Approval, strings.NewReader(`{"approve":true}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 && res.StatusCode != 403 {
			t.Fatalf("the instance approved itself: %d", res.StatusCode)
		}
	}
	// Nor through a script on its own pages with the person's cookie.
	if c, _ := person("POST", "/api/v1/kyce-app/approvals/"+ask.Approval, map[string]bool{"approve": true}, "Sec-Fetch-Site", "same-site"); c != 403 {
		t.Fatalf("approved from a same-site page: %d", c)
	}
	if c, _ := person("POST", "/api/v1/kyce-app/approvals/"+ask.Approval, map[string]bool{"approve": true}, "Origin", "http://kyce-alex.titanos.local"); c != 403 {
		t.Fatalf("approved from the instance's origin: %d", c)
	}
	if c, b := call("GET", "approvals/"+ask.Approval, tok, nil); c != 200 || !strings.Contains(string(b), `"pending"`) {
		t.Fatalf("approval state: %d %s", c, b)
	}
	// The person sees and approves it in TitanOS: it runs once.
	if res, b := ts.request("GET", "/api/v1/kyce-app/approvals", nil); res.StatusCode != 200 || !strings.Contains(string(b), ask.Approval) {
		t.Fatalf("approvals: %d %s", res.StatusCode, b)
	}
	if c, b := person("POST", "/api/v1/kyce-app/approvals/"+ask.Approval, map[string]bool{"approve": true}); c != 200 {
		t.Fatalf("approve: %d %s", c, b)
	}
	if c := doOver("falsch"); c != 403 {
		t.Fatalf("other id: %d", c)
	}
	if c := doOver(ask.Approval); c != 200 {
		t.Fatalf("approved do: %d", c)
	}
	if c := doOver(ask.Approval); c != 403 {
		t.Fatalf("approval used twice: %d", c)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "plan.txt")); string(b) != "neu" {
		t.Fatalf("overwritten: %q", b)
	}
	// never: not even reading.
	person("PUT", "/api/v1/kyce-app/mine", map[string]any{"choices": map[string]string{"files": "never"}})
	if c, _ := call("POST", "read", tok, map[string]any{"tool": "file_read", "args": map[string]string{"root": "share/Docs", "path": "plan.txt"}}); c != 403 {
		t.Fatalf("never reads: %d", c)
	}
	person("PUT", "/api/v1/kyce-app/mine", map[string]any{"choices": map[string]string{}})

	// The event feed: a message of the NAS reaches the instance of an
	// account that may see the NAS, and the wait ends with it.
	ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{"files": "write", "nas.view": "read"}})
	// From the newest number on: the approvals above are events too.
	var feed struct {
		Next int64 `json:"next"`
	}
	_, b0 := call("GET", "events?after=0&wait=0", tok, nil)
	json.Unmarshal(b0, &feed)
	at := strconv.FormatInt(feed.Next, 10)
	go func() {
		time.Sleep(200 * time.Millisecond)
		ts.server.kyceOnMessage(notify.Message{Kind: "disk_hot", Severity: "warning", Title: "Platte heiß"})
	}()
	if c, b := call("GET", "events?after="+at+"&wait=5", tok, nil); c != 200 || !strings.Contains(string(b), "disk_hot") {
		t.Fatalf("events: %d %s", c, b)
	}
	// A new mail of the account (mail at read), not one of someone else.
	ts.server.kyceOnMail(owner.Name, "box1", tmail.Summary{UID: 7, Subject: "Rechnung", From: tmail.Address{Name: "Stadtwerke", Addr: "info@stadtwerke.test"}})
	ts.server.kyceOnMail("jemand", "box9", tmail.Summary{UID: 8, Subject: "Geheim"})
	if c, b := call("GET", "events?after="+strconv.FormatInt(feed.Next+1, 10)+"&wait=0", tok, nil); c != 200 || !strings.Contains(string(b), "Rechnung") || !strings.Contains(string(b), `"uid":7`) || strings.Contains(string(b), "Geheim") {
		t.Fatalf("mail events: %d %s", c, b)
	}
	ts.server.kyceOnMessage(notify.Message{Kind: "camera", To: []string{"jemand"}})
	if c, b := call("GET", "events?after="+at+"&wait=0", tok, nil); c != 200 || strings.Contains(string(b), "camera") {
		t.Fatalf("someone else's event: %d %s", c, b)
	}

	// Home Assistant: without the area at read the instance watches
	// nothing; with it the change of a watched entity is an event of the
	// account, one nobody watches is none.
	if c, b := call("PUT", "watch", tok, map[string]any{"entities": []string{"light.flur"}}); c != 403 {
		t.Fatalf("watch without the area: %d %s", c, b)
	}
	ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{"files": "write", "nas.view": "read", "home": "read"}})
	if c, b := call("PUT", "watch", tok, map[string]any{"entities": []string{"bad entity"}}); c != 400 {
		t.Fatalf("bad entity: %d %s", c, b)
	}
	many := make([]string, kyceWatchMax+1)
	for i := range many {
		many[i] = "sensor.s" + strconv.Itoa(i)
	}
	if c, b := call("PUT", "watch", tok, map[string]any{"entities": many}); c != 400 {
		t.Fatalf("too many: %d %s", c, b)
	}
	if c, b := call("PUT", "watch", tok, map[string]any{"entities": []string{"light.flur", "light.flur", "binary_sensor.tuer"}}); c != 200 || !strings.Contains(string(b), `"entities":["binary_sensor.tuer","light.flur"]`) {
		t.Fatalf("watch: %d %s", c, b)
	}
	if c, b := call("GET", "watch", tok, nil); c != 200 || !strings.Contains(string(b), "light.flur") {
		t.Fatalf("watch list: %d %s", c, b)
	}
	_, b1 := call("GET", "events?after=0&wait=0", tok, nil)
	json.Unmarshal(b1, &feed)
	ts.server.kyceOnHA(homeassistant.Transition{Entity: "light.kueche", From: "off", To: "on", Time: time.Now()})
	ts.server.kyceOnHA(homeassistant.Transition{Entity: "light.flur", From: "off", To: "on", Time: time.Now()})
	if c, b := call("GET", "events?after="+strconv.FormatInt(feed.Next, 10)+"&wait=0", tok, nil); c != 200 || !strings.Contains(string(b), `"kind":"ha_state"`) || !strings.Contains(string(b), `"entity":"light.flur","previous":"off","state":"on"`) || strings.Contains(string(b), "kueche") {
		t.Fatalf("home events: %d %s", c, b)
	}
	// Taking the area back hides the changes again.
	ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{"files": "write", "nas.view": "read"}})
	if c, b := call("GET", "events?after="+strconv.FormatInt(feed.Next, 10)+"&wait=0", tok, nil); c != 200 || strings.Contains(string(b), "ha_state") {
		t.Fatalf("home events without the area: %d %s", c, b)
	}
	if c, _ := call("PUT", "watch", tok, map[string]any{"entities": []string{}}); c != 403 {
		t.Fatalf("watch after the area was taken: %d", c)
	}
	ts.server.kyceWatch.mu.Lock()
	ts.server.kyceWatch.by = nil
	ts.server.kyceWatch.mu.Unlock()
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

// Every tool of the layer is decided for v1: in the contract or excluded
// with a reason. A new tool fails here until someone decides.
func TestKyceAppToolsDecided(t *testing.T) {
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
		if !kyceV1Tools[name] && kyceV1Excluded[name] == "" {
			t.Errorf("undecided for the Kyce app: %s", name)
		}
	}
	for _, tool := range ts.server.personalModelTools(owner) {
		if !kyceV1Tools[tool.Name] && kyceV1Excluded[tool.Name] == "" {
			t.Errorf("undecided for the Kyce app: %s (%s)", tool.Name, tool.Cap)
		}
		if kyceV1Tools[tool.Name] && kyceAreaOfCap(tool.Cap) == "" {
			t.Errorf("in v1 without an area: %s (%s)", tool.Name, tool.Cap)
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
