package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestKyceReconnect(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	app := newTestApp(t)
	res, body := ts.request("POST", "/api/v1/account/apps/pair", nil)
	var start pairStart
	if res.StatusCode != http.StatusOK || json.Unmarshal(body, &start) != nil {
		t.Fatalf("start: %d %s", res.StatusCode, body)
	}
	phone := ts.newClient()
	if res, body := ts.do(phone, "POST", "/api/v1/app/pair/claim", map[string]string{"code": start.Code, "name": "Pixel · Kyce", "app": "kyce", "publicKey": app.public()}); res.StatusCode != http.StatusOK {
		t.Fatalf("claim: %d %s", res.StatusCode, body)
	}
	if res, body := ts.request("POST", "/api/v1/account/apps/pair/"+start.ID+"/confirm", map[string]string{"password": testPassword}); res.StatusCode != http.StatusOK {
		t.Fatalf("confirm: %d %s", res.StatusCode, body)
	}
	res, body = ts.do(phone, "POST", "/api/v1/app/pair/wait", map[string]string{"code": start.Code, "signature": app.sign("titanos-pair\n" + start.Code)})
	var waited struct{ State, Device, User string }
	if json.Unmarshal(body, &waited) != nil || waited.State != "confirmed" {
		t.Fatalf("wait: %d %s", res.StatusCode, body)
	}
	kyce, res, body := ts.appSession(app, waited.User, waited.Device)
	if kyce == nil {
		t.Fatalf("session: %d %s", res.StatusCode, body)
	}

	grant := strings.Repeat("a", 36)
	post := func(client *http.Client, path string, v any) string {
		t.Helper()
		res, body := ts.do(client, "POST", "/api/v1/kyce/"+path, v)
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, res.StatusCode, body)
		}
		return string(body)
	}
	queue := "queue/" + waited.Device
	sync := map[string]any{"grant": grant}
	post(kyce, "sync", map[string]any{"grant": grant, "chats": true, "state": map[string]any{"prefs": map[string]any{}}})
	post(kyce, "history", map[string]any{"grant": grant, "turns": []kyceTurn{{ID: "one", Thread: "mychat", Question: "Test", Answer: "One", Time: 123}}})
	if !strings.Contains(post(ts.client, "chats", map[string]string{}), "mychat") {
		t.Fatal("no shared chat")
	}
	task := map[string]any{"grant": grant, "method": "submit", "args": map[string]any{"question": "Test"}, "id": "offline"}
	post(ts.client, queue, task)
	post(ts.client, queue, task)
	// Simulate a lost response on both sides.
	first := post(kyce, "sync", sync)
	again := post(kyce, "sync", sync)
	if first != again || !strings.Contains(first, `"id":"offline"`) || !strings.Contains(first, `"expires":0`) {
		t.Fatalf("unstable command %s / %s", first, again)
	}
	ack := map[string]any{"grant": grant, "ack": map[string]any{"id": "offline", "value": "done"}}
	post(kyce, "sync", ack)
	post(kyce, "sync", ack)
	if out := post(ts.client, queue, task); strings.Count(out, `"value":"done"`) != 1 {
		t.Fatal(out)
	}
	if out := post(kyce, "sync", sync); !strings.Contains(out, `"next":null`) {
		t.Fatal(out)
	}
	for _, v := range []struct {
		client *http.Client
		path   string
	}{{ts.client, "sync"}, {kyce, queue}, {ts.client, "queue/another-account"}, {ts.client, "model"}} {
		res, _ := ts.do(v.client, "POST", "/api/v1/kyce/"+v.path, sync)
		if res.StatusCode != 403 {
			t.Fatalf("%s: %d", v.path, res.StatusCode)
		}
	}
	res, _ = ts.request("DELETE", "/api/v1/account/apps/"+waited.Device, nil)
	if res.StatusCode != http.StatusNoContent || strings.Contains(post(ts.client, "chats", map[string]string{}), "mychat") {
		t.Fatal("revoked chat still visible")
	}
}

func TestKyceWithdrawalAndGrant(t *testing.T) {
	now := time.Now()
	m := kyceMirror{Grant: "a"}
	in := kyceChange{Method: "prefs", Grant: "a", Args: json.RawMessage(`{}`), ID: "item"}
	if m.change(in, false, true, now) == nil {
		t.Fatal("paused")
	}
	if err := m.change(in, false, false, now); err != nil {
		t.Fatal(err)
	}
	if err := m.change(kyceChange{Method: "withdraw", ID: "item"}, false, false, now.AddDate(1, 0, 0)); err != nil || len(m.Pending) != 0 {
		t.Fatal(err)
	}
	for _, method := range []string{"approve", "prefs", "submit", "saveLink", "davRestore", "remove", "portal", "grantAll"} {
		if kyceMethod(method) {
			t.Fatal("live bridge allows", method)
		}
	}
}

func TestKyceEntryWithoutGzip(t *testing.T) {
	h := uiHandler(fstest.MapFS{"kyce/index.html": {Data: []byte("Kyce")}})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/kyce/index.html", nil))
	if w.Code != http.StatusOK || w.Body.String() != "Kyce" {
		t.Fatalf("Kyce frame: %d %s", w.Code, w.Body.String())
	}
}
