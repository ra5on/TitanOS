package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The Kyce app in the mode "Über TitanOS": its commands and events go to
// the account's instance with the proxy secret; nobody else gets through.
func TestKycePhoneRelay(t *testing.T) {
	var gotAuth, gotBody, gotQuery string
	inst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == kycePhoneCall:
			b, _ := io.ReadAll(r.Body)
			gotBody = string(b)
			w.Header().Set("Set-Cookie", "inner=1")
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": "hallo"})
		case r.Method == http.MethodGet && r.URL.Path == kycePhoneEvents:
			gotQuery = r.URL.RawQuery
			writeJSON(w, http.StatusOK, map[string]any{"events": []any{}, "next": 7})
		default:
			http.NotFound(w, r)
		}
	}))
	defer inst.Close()
	fake := &fakeKyce{installed: map[string]string{"alex": ""}, endpoint: inst.URL}
	ts := newTestServerWith(t, func(o *Options) { o.KyceManage = fake })
	ts.setup()

	kyce := newTestApp(t)
	user, device := ts.pairAppKind(kyce, "Pixel", "kyce")
	phone, res, body := ts.appSession(kyce, user, device)
	if phone == nil {
		t.Fatalf("session: %d %s", res.StatusCode, body)
	}
	res, body = ts.do(phone, "POST", kycePhonePrefix+"call", map[string]any{"cmd": "chat.send", "args": map[string]any{"text": "Hi"}})
	if res.StatusCode != http.StatusOK || gotAuth != "Bearer proxy-secret" || res.Header.Get("Set-Cookie") != "" {
		t.Fatalf("call: %d %s auth %q cookie %q", res.StatusCode, body, gotAuth, res.Header.Get("Set-Cookie"))
	}
	var sent map[string]any
	if json.Unmarshal([]byte(gotBody), &sent) != nil || sent["cmd"] != "chat.send" {
		t.Fatalf("sent %s", gotBody)
	}
	if res, body = ts.do(phone, "GET", kycePhonePrefix+"events?after=3&wait=999", nil); res.StatusCode != http.StatusOK || gotQuery != "after=3&wait=50" {
		t.Fatalf("events: %d %s query %q", res.StatusCode, body, gotQuery)
	}

	// The browser, the TitanOS app: no.
	if res, _ := ts.request("POST", kycePhonePrefix+"call", map[string]any{}); res.StatusCode != http.StatusForbidden {
		t.Fatalf("browser: %d", res.StatusCode)
	}
	titanos := newTestApp(t)
	u2, d2 := ts.pairApp(titanos, "Tablet")
	other, _, _ := ts.appSession(titanos, u2, d2)
	if res, _ := ts.do(other, "POST", kycePhonePrefix+"call", map[string]any{}); res.StatusCode != http.StatusForbidden {
		t.Fatalf("TitanOS app: %d", res.StatusCode)
	}
	// A stopped instance says so.
	fake.installed["alex"] = "person"
	if res, body := ts.do(phone, "POST", kycePhonePrefix+"call", map[string]any{}); res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("stopped: %d %s", res.StatusCode, body)
	}
}
