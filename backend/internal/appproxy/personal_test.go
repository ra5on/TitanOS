package appproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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
	// 1.99: Nod's bridge page for connecting an app (opened in the
	// person's browser, maybe without a pass): GET and POST of exactly
	// that path, without a query, and without any token.
	bridge := "/api/apps/connect/" + strings.Repeat("A", 42) + "_"
	if w := do(bridge, "page", nil); w.Code != http.StatusOK || len(seen) != 1 || seen[0] != "|" {
		t.Fatalf("bridge page: %d %v", w.Code, seen)
	}
	bp := httptest.NewRequest("POST", "https://nod-a1b2.nas.local"+bridge, strings.NewReader("{}"))
	bp.RemoteAddr = "192.168.1.5:40000"
	bp.Header.Set("Authorization", "Bearer guessed")
	bw := httptest.NewRecorder()
	f.h.ServeHTTP(bw, bp)
	if bw.Code != http.StatusOK || len(seen) != 2 || seen[1] != "|" {
		t.Fatalf("bridge POST: %d %v", bw.Code, seen)
	}
	seen = nil
	for _, path := range []string{bridge + "?x=1", bridge + "A", "/api/apps/connect/" + strings.Repeat("A", 42), "/api/apps/connect/" + strings.Repeat("A", 42) + "%2F", bridge + "/x"} {
		if w := do(path, "page", nil); w.Code == http.StatusOK {
			t.Errorf("%s without a pass: %d", path, w.Code)
		}
	}
	del := httptest.NewRequest("DELETE", "https://nod-a1b2.nas.local"+bridge, nil)
	del.RemoteAddr = "192.168.1.5:40000"
	dw := httptest.NewRecorder()
	f.h.ServeHTTP(dw, del)
	if dw.Code == http.StatusOK || len(seen) != 0 {
		t.Fatalf("DELETE of the bridge: %d %v", dw.Code, seen)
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

// TestKycePersonalStrict: the name of a Kyce instance (Strict, with the
// container's address) answers no MCP and lets no sign-in return through
// without the pass; with Anna's pass every request reaches the address
// with the instance's proxy secret. A name or a public address as Host is
// never a route.
func TestKycePersonalStrict(t *testing.T) {
	f := newGateFixture(t)
	f.access.Owner = func(app string) (string, bool) { return "anna", app == "kyce-a1b2" }
	mcp := 0
	f.m.PersonalMCP = func(w http.ResponseWriter, r *http.Request, owner string) { mcp++ }
	var seen []string
	port := upstreamPort(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path+"|"+r.Header.Get("Authorization"))
		io.WriteString(w, "kyce")
	})
	f.m.SetPersonal(map[string]Personal{
		"kyce-a1b2":   {Port: port, Host: "127.0.0.1", Bearer: "ui-secret", Owner: "anna", Strict: true},
		"kyce-byname": {Port: port, Host: "evil.example", Bearer: "x", Owner: "anna", Strict: true},
		"kyce-public": {Port: port, Host: "8.8.8.8", Bearer: "x", Owner: "anna", Strict: true},
	})
	for _, app := range []string{"kyce-byname", "kyce-public"} {
		if _, ok := f.m.personalFor(app); ok {
			t.Errorf("%s became a route", app)
		}
	}
	do := func(method, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://kyce-a1b2.nas.local"+path, nil)
		r.RemoteAddr = "192.168.1.5:40000"
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{PersonalCallbackPath + "?state=s&code=c", PersonalMCPPath, "/"} {
		if w := do("GET", path, nil); w.Code != http.StatusForbidden {
			t.Errorf("%s without a pass: %d", path, w.Code)
		}
	}
	if do("POST", PersonalMCPPath, nil); mcp != 0 || len(seen) != 0 {
		t.Fatalf("reached without a pass: mcp %d, app %v", mcp, seen)
	}
	token, _ := f.access.EnterToken("anna", "kyce-a1b2", auth.SessionID(f.logins["anna"]))
	cookies := do("GET", EnterPath+"?t="+url.QueryEscape(token), nil).Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("anna did not enter: %v", cookies)
	}
	if w := do("GET", PersonalMCPPath, cookies[0]); w.Code != http.StatusOK || mcp != 0 {
		t.Errorf("MCP path with the pass: %d, mcp %d", w.Code, mcp)
	}
	if w := do("GET", "/api/state", cookies[0]); w.Code != http.StatusOK {
		t.Errorf("with anna's pass: %d", w.Code)
	}
	for _, s := range seen {
		if !strings.HasSuffix(s, "|Bearer ui-secret") {
			t.Errorf("the instance saw %q", s)
		}
	}

	// (1) titand's session and device cookies never reach the instance,
	// in either spelling; the instance's own cookies do.
	var cookieSeen []string
	port2 := upstreamPort(t, func(w http.ResponseWriter, r *http.Request) {
		cookieSeen = append(cookieSeen, r.Header.Get("Cookie"))
		io.WriteString(w, "kyce")
	})
	f.m.SetPersonal(map[string]Personal{"kyce-a1b2": {Port: port2, Host: "127.0.0.1", Bearer: "ui-secret", Owner: "anna", Strict: true}})
	r := httptest.NewRequest("GET", "https://kyce-a1b2.nas.local/api/v1/kyce-app/mine", nil)
	r.RemoteAddr = "192.168.1.5:40000"
	r.AddCookie(cookies[0])
	for _, name := range []string{"__Host-titanos_session", "titanos_session", "__Host-titanos_device", "titanos_device"} {
		r.AddCookie(&http.Cookie{Name: name, Value: "stolen-" + name})
	}
	r.AddCookie(&http.Cookie{Name: "kyce_ui", Value: "own"})
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	// (2) /api/v1 on the instance's name goes to the instance, not to titand.
	if w.Code != http.StatusOK || w.Body.String() != "kyce" || len(cookieSeen) != 1 {
		t.Fatalf("/api/v1 on the instance name: %d %q %v", w.Code, w.Body.String(), cookieSeen)
	}
	if got := cookieSeen[0]; strings.Contains(got, "titanos") || strings.Contains(got, "stolen") || !strings.Contains(got, "kyce_ui=own") {
		t.Errorf("the instance saw the cookies %q", got)
	}

	// (2) Unpublished (stopped, removed), the name answers by itself and
	// never as titand's web UI or API, with or without a session.
	f.m.SetPersonal(nil)
	for _, path := range []string{"/", "/api/v1/kyce-app/mine", "/api/v1/auth/me"} {
		r := httptest.NewRequest("GET", "https://kyce-a1b2.nas.local"+path, nil)
		r.RemoteAddr = "192.168.1.5:40000"
		r.AddCookie(&http.Cookie{Name: "__Host-titanos_session", Value: "s"})
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "web ui") {
			t.Errorf("unpublished %s: %d %q", path, w.Code, w.Body.String())
		}
	}
	// Other unknown names still reach the web UI as before.
	r = httptest.NewRequest("GET", "https://other.nas.local/", nil)
	r.RemoteAddr = "192.168.1.5:40000"
	w = httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Body.String() != "web ui" {
		t.Errorf("unknown name: %d %q", w.Code, w.Body.String())
	}
}

// 1.98: the pages of a Nod's name carry the bridge for links (desktop.go),
// its script answers there with the pass, and a model provider's sign-in
// comes back without it; a Kyce name gets none of that.
func TestPersonalDesktopBridge(t *testing.T) {
	f := newGateFixture(t)
	f.access.Owner = func(app string) (string, bool) { return "anna", app == "nod-a1b2" || app == "kyce-x" }
	var seen []string
	port := upstreamPort(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path+"|"+r.Header.Get("Accept-Encoding"))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, "<!doctype html><html><head><title>Nod</title></head><body></body></html>")
	})
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: port, Bearer: "secret-of-anna"}})
	token, _ := f.access.EnterToken("anna", "nod-a1b2", auth.SessionID(f.logins["anna"]))
	enter := httptest.NewRequest("GET", "https://nod-a1b2.nas.local"+EnterPath+"?t="+url.QueryEscape(token), nil)
	enter.RemoteAddr = "192.168.1.5:40000"
	ew := httptest.NewRecorder()
	f.h.ServeHTTP(ew, enter)
	pass := ew.Result().Cookies()
	if len(pass) != 1 {
		t.Fatalf("enter: %d", ew.Code)
	}
	get := func(path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "https://nod-a1b2.nas.local"+path, nil)
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		r.Header.Set("Sec-Fetch-Dest", "iframe")
		r.Header.Set("Accept-Encoding", "gzip, br")
		r.RemoteAddr = "192.168.1.5:40000"
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	w := get("/", pass[0])
	if w.Code != 200 || !strings.Contains(w.Body.String(), `<head><script src="/.titanos/desktop.js"></script><title>`) {
		t.Fatalf("page: %d %s", w.Code, w.Body.String())
	}
	// The browser's encodings are dropped (Go's transport asks for gzip
	// itself and unpacks it).
	if len(seen) != 1 || strings.Contains(seen[0], "br") {
		t.Errorf("the page was asked in the browser's encodings: %v", seen)
	}
	if w := get(PersonalDesktopPath, pass[0]); w.Code != 200 || !strings.Contains(w.Body.String(), "openExternal") || len(seen) != 1 {
		t.Errorf("script: %d %v", w.Code, seen)
	}
	if w := get(PersonalDesktopPath, nil); w.Code == 200 {
		t.Errorf("script without the pass: %d", w.Code)
	}
	if w := get("/api/models/oauth/callback?code=c&state=s", nil); w.Code != 200 || len(seen) != 2 {
		t.Errorf("model sign-in return: %d %v", w.Code, seen)
	}
	// Kyce's strict name: no bridge, no return without the pass.
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: port, Bearer: "secret-of-anna", Strict: true}})
	if w := get("/", pass[0]); strings.Contains(w.Body.String(), "desktop.js") {
		t.Errorf("strict name got the bridge: %s", w.Body.String())
	}
	if w := get("/api/models/oauth/callback?code=c", nil); w.Code == 200 {
		t.Errorf("strict name let the return in: %d", w.Code)
	}
}
