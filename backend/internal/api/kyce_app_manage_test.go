package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/activity"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/kyceapp"
)

// fakeKyce stands in for the manager of the instances.
type fakeKyce struct {
	mu        sync.Mutex
	calls     []string
	installed map[string]string // account → who stopped ("" none)
	ready     error
	endpoint  string
}

func (f *fakeKyce) log(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }
func (f *fakeKyce) Ready() error { return f.ready }
func (f *fakeKyce) List() []kyceapp.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []kyceapp.Status{}
	for a := range f.installed {
		out = append(out, kyceapp.Status{Account: a, State: "running"})
	}
	return out
}
func (f *fakeKyce) Status(a string) (kyceapp.Status, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	by, ok := f.installed[a]
	state := "running"
	if by != "" {
		state = "stopped"
	}
	return kyceapp.Status{Account: a, State: state, Stopped: by}, ok
}
func (f *fakeKyce) Install(a string) error {
	f.log("install " + a)
	f.mu.Lock()
	f.installed[a] = ""
	f.mu.Unlock()
	return nil
}
func (f *fakeKyce) Start(a, by string) error {
	f.log("start " + a + " " + by)
	f.mu.Lock()
	defer f.mu.Unlock()
	cur, ok := f.installed[a]
	if !ok {
		return kyceapp.ErrUnknown
	}
	if cur == kyceapp.ByAdmin && by != kyceapp.ByAdmin {
		return kyceapp.ErrAdminStop
	}
	f.installed[a] = ""
	return nil
}
func (f *fakeKyce) Stop(a, by string) error {
	f.log("stop " + a + " " + by)
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.installed[a]; !ok {
		return kyceapp.ErrUnknown
	}
	if f.installed[a] != kyceapp.ByAdmin {
		f.installed[a] = by
	}
	return nil
}
func (f *fakeKyce) Remove(a string) error {
	f.log("remove " + a)
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.installed[a]; !ok {
		return kyceapp.ErrUnknown
	}
	delete(f.installed, a)
	return nil
}
func (f *fakeKyce) Forget(a string) { f.log("forget " + a) }
func (f *fakeKyce) Endpoint(a string) (string, string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if by, ok := f.installed[a]; !ok || by != "" || f.endpoint == "" {
		return "", "", false
	}
	return f.endpoint, "proxy-secret", true
}

func (f *fakeKyce) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// TestKyceAppManage: administrators install, start, stop and remove the
// instance of an account; the owner's only an owner; a person stops and
// starts only their own and cannot lift an administrator's stop; nothing
// from another origin (an instance's kyce-<id> name) or with a token.
func TestKyceAppManage(t *testing.T) {
	fake := &fakeKyce{installed: map[string]string{}}
	var log *activity.Manager
	ts := newTestServerWith(t, func(o *Options) {
		o.KyceManage = fake
		log = activity.New(o.Store)
		o.Activity = log
	})
	ts.setup()
	admin := ts.signIn("admina", auth.RoleAdmin)
	gast := ts.signIn("gast", auth.RoleUser)

	call := func(client *http.Client, method, path string, body any, origin string) (int, []byte) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			data, _ := json.Marshal(body)
			rd = bytes.NewReader(data)
		}
		req, _ := http.NewRequest(method, ts.url+path, rd)
		if origin != "-" {
			if origin == "" {
				origin = ts.url
			}
			req.Header.Set("Origin", origin)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, out
	}
	act := func(client *http.Client, account, action string, extra ...string) (int, []byte) {
		body := map[string]string{"action": action}
		if len(extra) > 0 {
			body["confirm"] = extra[0]
		}
		return call(client, "POST", "/api/v1/kyce-app/instances/"+account, body, "")
	}

	if c, b := act(admin, "gast", "install"); c != 200 || !strings.Contains(string(b), `"account":"gast"`) {
		t.Fatalf("install: %d %s", c, b)
	}
	if c, b := call(admin, "GET", "/api/v1/kyce-app/instances", nil, "-"); c != 200 || !strings.Contains(string(b), `"gast"`) || !strings.Contains(string(b), `"ready":true`) {
		t.Fatalf("list: %d %s", c, b)
	}
	// The activity log names the account and what was done to its instance.
	if e, ok := findActivity(activityEntries(t, log), "POST /api/v1/kyce-app/instances/{account}"); !ok || e.Target != "gast, kyce install" || e.User != "admina" || !e.OK {
		t.Errorf("activity: %+v %v", e, ok)
	}
	// Users do not manage instances, not even their own this way.
	if c, _ := act(gast, "gast", "install"); c != 403 {
		t.Errorf("user installs: %d", c)
	}
	if c, _ := call(gast, "GET", "/api/v1/kyce-app/instances", nil, "-"); c != 403 {
		t.Errorf("user lists: %d", c)
	}
	// The owner's instance only an owner changes.
	if c, _ := act(admin, "alex", "install"); c != 403 {
		t.Errorf("admin changes the owner's instance: %d", c)
	}
	if c, _ := act(ts.client, "alex", "install"); c != 200 {
		t.Errorf("owner installs own: %d", c)
	}
	if c, _ := act(admin, "nobody", "install"); c != 404 {
		t.Errorf("unknown account: %d", c)
	}
	if c, b := act(admin, "gast", "explode"); c != 400 || errorCode(t, b) != "kyce_action" {
		t.Errorf("unknown action: %d %s", c, b)
	}
	// Not from an instance's own origin, and not without Origin.
	if c, _ := call(admin, "POST", "/api/v1/kyce-app/instances/gast", map[string]string{"action": "stop"}, "https://kyce-0123456789.titanos.local"); c != 403 {
		t.Errorf("from the instance's origin: %d", c)
	}
	if c, _ := call(admin, "POST", "/api/v1/kyce-app/instances/gast", map[string]string{"action": "stop"}, "-"); c != 403 {
		t.Errorf("without Origin: %d", c)
	}
	if fake.count("stop") != 0 {
		t.Fatalf("calls %v", fake.calls)
	}

	// The person's emergency stop.
	if c, b := call(gast, "POST", "/api/v1/kyce-app/mine/stop", nil, ""); c != 200 || !strings.Contains(string(b), `"stopped":"person"`) {
		t.Fatalf("own stop: %d %s", c, b)
	}
	if c, b := call(gast, "GET", "/api/v1/kyce-app/mine/instance", nil, "-"); c != 200 || !strings.Contains(string(b), `"state":"stopped"`) {
		t.Fatalf("own view: %d %s", c, b)
	}
	if c, _ := call(gast, "POST", "/api/v1/kyce-app/mine/start", nil, "https://kyce-0123456789.titanos.local"); c != 403 {
		t.Errorf("own start from the instance's origin: %d", c)
	}
	if c, _ := call(gast, "POST", "/api/v1/kyce-app/mine/start", nil, ""); c != 200 {
		t.Errorf("own start: %d", c)
	}
	if c, _ := act(admin, "gast", "stop"); c != 200 {
		t.Fatalf("admin stop: %d", c)
	}
	if c, b := call(gast, "POST", "/api/v1/kyce-app/mine/start", nil, ""); c != 403 || errorCode(t, b) != "kyce_admin_stop" {
		t.Errorf("person lifts the admin's stop: %d %s", c, b)
	}
	if c, _ := act(admin, "gast", "start"); c != 200 {
		t.Errorf("admin start: %d", c)
	}
	// Without an instance the person's stop says so.
	if c, b := call(admin, "POST", "/api/v1/kyce-app/mine/stop", nil, ""); c != 404 || errorCode(t, b) != "kyce_no_instance" {
		t.Errorf("stop without instance: %d %s", c, b)
	}

	// Remove: the page sends the account's name itself; without it nothing.
	if c, b := act(admin, "gast", "remove"); c != 400 || errorCode(t, b) != "kyce_confirm" {
		t.Errorf("remove without confirm: %d %s", c, b)
	}
	if c, _ := act(admin, "gast", "remove", "other"); c != 400 {
		t.Errorf("remove with a wrong confirm: %d", c)
	}
	if fake.count("remove") != 0 {
		t.Fatal("removed without confirm")
	}
	if c, _ := act(admin, "gast", "remove", "gast"); c != 200 || fake.count("remove gast") != 1 {
		t.Errorf("remove: %d %v", c, fake.calls)
	}

	// Deleting an account takes its instance.
	ts.request("DELETE", "/api/v1/users/admina", nil)
	if fake.count("forget admina") != 1 {
		t.Errorf("not forgotten: %v", fake.calls)
	}
}

// TestKyceAppManageNoToken: an API token never reaches the management
// routes, and they are no public route.
func TestKyceAppManageNoToken(t *testing.T) {
	fake := &fakeKyce{installed: map[string]string{"alex": ""}}
	ts := newTestServerWith(t, func(o *Options) { o.KyceManage = fake })
	ts.setup()
	token := ts.mcpToken("alex", auth.TokenScopes...)
	for _, path := range []string{"/api/v1/kyce-app/instances", "/api/v1/kyce-app/instances/alex", "/api/v1/kyce-app/mine/stop", "/api/v1/kyce-app/mine/start"} {
		method := "POST"
		if path == "/api/v1/kyce-app/instances" {
			method = "GET"
		}
		req, _ := http.NewRequest(method, ts.url+path, strings.NewReader(`{"action":"stop"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", ts.url)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode < 400 {
			t.Errorf("%s %s with a token: %d", method, path, res.StatusCode)
		}
		for _, r := range publicRoutes {
			if strings.Contains(r.Path, "kyce-app") {
				t.Errorf("public route %s", r.Path)
			}
		}
	}
	if fake.count("stop") != 0 {
		t.Errorf("calls %v", fake.calls)
	}
}
