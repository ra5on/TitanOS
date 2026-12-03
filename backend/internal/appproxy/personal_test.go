package appproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/appaccess"
	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// PLAN §149 (Nod): a personal name passes every request – a page, fetch,
// WebSocket – only with the pass of its account, and only then with the
// account's token. No administrator gets in, nobody without a pass sees
// the token or the app.
func TestPersonalName(t *testing.T) {
	f := newGateFixture(t)
	f.access.Owner = func(app string) (string, bool) { return "anna", app == "nod-a1b2" }
	var seen []string
	port := upstreamPort(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization")+"|"+r.Header.Get("Cookie"))
		io.WriteString(w, "nod")
	})
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: port, Bearer: "secret-of-anna"}})
	do := func(path string, kind string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "https://nod-a1b2.nas.local"+path, nil)
		switch kind {
		case "page":
			r.Header.Set("Sec-Fetch-Mode", "navigate")
			r.Header.Set("Sec-Fetch-Dest", "document")
		case "fetch":
			r.Header.Set("Sec-Fetch-Mode", "cors")
			r.Header.Set("Sec-Fetch-Dest", "empty")
		case "websocket":
			r.Header.Set("Sec-Fetch-Mode", "websocket")
		}
		r.RemoteAddr = "192.168.1.5:40000"
		r.Header.Set("Authorization", "Bearer guessed")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	for _, kind := range []string{"page", "fetch", "websocket", "plain"} {
		if w := do("/api/state", kind, nil); w.Code != http.StatusForbidden {
			t.Errorf("%s without a pass: %d", kind, w.Code)
		}
	}
	if len(seen) != 0 {
		t.Fatalf("the app was reached without a pass: %v", seen)
	}
	// 1.80: only the return of an app's sign-in comes through without a
	// pass, GET only, exactly this path; with Nod's token, never the guess.
	if w := do(PersonalCallbackPath+"?state=s1&code=c", "page", nil); w.Code != http.StatusOK || len(seen) != 1 || seen[0] != "Bearer secret-of-anna|" {
		t.Fatalf("sign-in return: %d %v", w.Code, seen)
	}
	seen = nil
	for _, path := range []string{PersonalCallbackPath + "/x", "/api/apps/callback2", "/api/apps/%63allback", "/api/apps"} {
		if w := do(path, "page", nil); w.Code == http.StatusOK {
			t.Errorf("%s without a pass: %d", path, w.Code)
		}
	}
	post := httptest.NewRequest("POST", "https://nod-a1b2.nas.local"+PersonalCallbackPath, nil)
	post.RemoteAddr = "192.168.1.5:40000"
	pw := httptest.NewRecorder()
	f.h.ServeHTTP(pw, post)
	if pw.Code == http.StatusOK || len(seen) != 0 {
		t.Fatalf("POST to the sign-in return: %d %v", pw.Code, seen)
	}
	// An administrator's window token does not enter.
	token, _ := f.access.EnterToken("alex", "nod-a1b2", auth.SessionID(f.logins["alex"]))
	if w := do(EnterPath+"?t="+url.QueryEscape(token), "page", nil); w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
		t.Fatalf("administrator entered: %d", w.Code)
	}
	// Anna enters and every kind of request carries her token, never her pass.
	token, _ = f.access.EnterToken("anna", "nod-a1b2", auth.SessionID(f.logins["anna"]))
	w := do(EnterPath+"?t="+url.QueryEscape(token), "page", nil)
	cookies := w.Result().Cookies()
	if w.Code != http.StatusSeeOther || len(cookies) != 1 {
		t.Fatalf("anna: %d %v", w.Code, cookies)
	}
	for _, kind := range []string{"page", "fetch", "websocket", "plain"} {
		if w := do("/api/state", kind, cookies[0]); w.Code != http.StatusOK {
			t.Errorf("%s with anna's pass: %d %s", kind, w.Code, w.Body.String())
		}
	}
	for _, s := range seen {
		if s != "Bearer secret-of-anna|" {
			t.Errorf("the app saw %q", s)
		}
	}
	// A pass for another app's name does not open the Nod.
	if err := f.access.Set(appaccess.Settings{Apps: map[string]appaccess.App{"immich": {Users: []string{"anna"}}}}); err != nil {
		t.Fatal(err)
	}
	other := f.enter(t, "anna")
	if w := do("/", "fetch", other); w.Code != http.StatusForbidden {
		t.Errorf("immich's pass opened the Nod: %d", w.Code)
	}
	// Gone: the name answers as the web UI again.
	f.m.SetPersonal(nil)
	if w := do("/", "fetch", cookies[0]); w.Body.String() != "web ui" {
		t.Errorf("after removal: %d %s", w.Code, w.Body.String())
	}
}
