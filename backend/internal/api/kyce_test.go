package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

// 1.88: a paired phone always shares, also one of 0.20 that never opted in,
// and nothing of a conversation is readable on the data volume.
func TestKyceAlwaysSharedAndSealed(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	app := newTestApp(t)
	_, body := ts.request("POST", "/api/v1/account/apps/pair", nil)
	var start pairStart
	if json.Unmarshal(body, &start) != nil {
		t.Fatal(string(body))
	}
	phone := ts.newClient()
	ts.do(phone, "POST", "/api/v1/app/pair/claim", map[string]string{"code": start.Code, "name": "Pixel · Kyce", "app": "kyce", "publicKey": app.public()})
	ts.request("POST", "/api/v1/account/apps/pair/"+start.ID+"/confirm", map[string]string{"password": testPassword})
	_, body = ts.do(phone, "POST", "/api/v1/app/pair/wait", map[string]string{"code": start.Code, "signature": app.sign("titanos-pair\n" + start.Code)})
	var waited struct{ State, Device, User string }
	if json.Unmarshal(body, &waited) != nil || waited.State != "confirmed" {
		t.Fatal(string(body))
	}
	kyce, _, _ := ts.appSession(app, waited.User, waited.Device)
	grant := strings.Repeat("b", 36)
	post := func(client *http.Client, path string, v any) (int, string) {
		res, body := ts.do(client, "POST", "/api/v1/kyce/"+path, v)
		return res.StatusCode, string(body)
	}
	// No "chats" and no "knowledge": the opt-ins of 0.20 are gone.
	if code, out := post(kyce, "sync", map[string]any{"grant": grant, "state": map[string]any{"prefs": map[string]any{}}}); code != 200 {
		t.Fatal(code, out)
	}
	secret := "Hast du morgen um 13 Uhr einen Termin"
	turns := []kyceTurn{
		{ID: "in1", Thread: "incoming-abc", Question: "Neue Nachricht von Schatz", Answer: secret, Time: 5, Title: "Schatz · WhatsApp", Kind: "incoming"},
		{ID: "c1", Thread: "chat1", Question: "Taschenlampe an", Answer: "Ist an.", Time: 6},
	}
	if code, out := post(kyce, "history", map[string]any{"grant": grant, "turns": turns}); code != 200 || !strings.Contains(out, `"sealed":true`) {
		t.Fatal(code, out)
	}
	if _, out := post(ts.client, "chats", map[string]string{}); !strings.Contains(out, "incoming-abc") || !strings.Contains(out, `"kind":"incoming"`) || !strings.Contains(out, "Schatz · WhatsApp") {
		t.Fatal(out)
	}
	if code, _ := post(kyce, "history", map[string]any{"grant": grant, "turns": []kyceTurn{{ID: "x", Thread: "t", Kind: "script"}}}); code == 200 {
		t.Fatal("unknown kind accepted")
	}
	dir := ts.server.opts.PersonalDataDir
	entries, _ := os.ReadDir(dir)
	sealed := 0
	for _, e := range entries {
		data, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		if strings.Contains(string(data), secret) {
			t.Fatalf("%s holds the conversation readable", e.Name())
		}
		if strings.HasSuffix(e.Name(), ".sealed") {
			sealed++
		}
	}
	if sealed != 1 {
		t.Fatalf("%d sealed archives", sealed)
	}
	// What TitanOS knows reaches the phone without the knowledge opt-in.
	alex, _ := ts.users.Get("alex")
	if err := ts.server.personalTxn(alex, true, func(a *personalAccount) error {
		a.Memory = append(a.Memory, "Patrick mag Kaffee")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, out := post(kyce, "sync", map[string]any{"grant": grant}); !strings.Contains(out, "Patrick mag Kaffee") {
		t.Fatal(out)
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
