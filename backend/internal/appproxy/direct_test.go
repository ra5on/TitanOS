package appproxy

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// PLAN 75-14: a direct window takes the app's name under the suffix the
// web UI is reached by; reached by an IP or a tunnel's own name: none.
func TestDirectHost(t *testing.T) {
	m, _ := newTestManager(t)
	if err := m.SetRoute("thunderbird", Route{Enabled: true, Name: "mail", Port: 5800, Scheme: "https"}); err != nil {
		t.Fatal(err)
	}
	for ui, want := range map[string]string{
		"nas.local":         "mail.nas.local",
		"nas.local:443":     "mail.nas.local",
		"immich.nas.local":  "mail.nas.local",
		"192.168.1.20":      "",
		"titan.example.org": "",
		"evilnas.local":     "",
	} {
		got, ok := m.DirectHost("thunderbird", ui)
		if got != want || ok != (want != "") {
			t.Errorf("ui %q: %q %v, want %q", ui, got, ok, want)
		}
	}
	if _, ok := m.DirectHost("none", "nas.local"); ok {
		t.Error("direct host for an app without a name")
	}
	if got := m.FrameSources(); len(got) != 1 || got[0] != "https://*.nas.local" {
		t.Errorf("frame sources %v", got)
	}
}

// 2.00: an account's name (Nod) only under the address it was started
// with: with a domain of one's own that is the domain, and a web UI reached
// by the .local name takes the remote view instead of a page Nod refuses.
func TestDirectHostPersonal(t *testing.T) {
	m, _ := newTestManager(t)
	m.SetPersonal(map[string]Personal{"nod-ab12cd34ef": {Port: 43117, Bearer: "tok", Owner: "anna"}})
	if got, ok := m.DirectHost("nod-ab12cd34ef", "nas.local"); !ok || got != "nod-ab12cd34ef.nas.local" {
		t.Errorf("without a domain: %q %v", got, ok)
	}
	if err := m.SetDomain("home.example.org"); err != nil {
		t.Fatal(err)
	}
	if got, ok := m.DirectHost("nod-ab12cd34ef", "nas.local"); ok {
		t.Errorf("by .local with a domain: %q", got)
	}
	if got, ok := m.DirectHost("nod-ab12cd34ef", "home.example.org"); !ok || got != "nod-ab12cd34ef.home.example.org" {
		t.Errorf("by the domain: %q %v", got, ok)
	}
}

// The enter page of a direct window tells only the web UI's origins that
// the app was reached, by a script with a nonce, then goes on.
func TestDirectEnterPage(t *testing.T) {
	f := newGateFixture(t)
	w := f.do(EnterPath+"?t="+url.QueryEscape(directToken(f, "alex"))+"&frame=1", true, nil)
	body := w.Body.String()
	csp := w.Header().Get("Content-Security-Policy")
	if w.Code != http.StatusOK || len(w.Result().Cookies()) != 1 {
		t.Fatalf("enter: %d %v", w.Code, w.Result().Cookies())
	}
	if !strings.Contains(body, "titanos-direct") || !strings.Contains(body, `location.replace("/")`) || strings.Contains(body, `"*"`) {
		t.Fatalf("page %s", body)
	}
	if !strings.Contains(csp, "script-src 'nonce-") || !strings.Contains(csp, "frame-ancestors 'self'") || strings.Contains(csp, "unsafe-inline") {
		t.Fatalf("csp %q", csp)
	}
	// Without frame=1 the enter address stays a redirect.
	w = f.do(EnterPath+"?t="+url.QueryEscape(directToken(f, "alex")), true, nil)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("plain enter: %d", w.Code)
	}
}

func directToken(f *gateFixture, user string) string {
	token, _ := f.access.EnterToken(user, "immich", auth.SessionID(f.logins[user]))
	return token
}

// 1.80: the enter page says "reached" only when the app answers HTTP. A
// port that takes the connection and drops it (Docker's forwarding while
// the app inside starts), a gateway error and a closed port are "not yet":
// the page tells the window so and stays, so the window shows its hint
// instead of the proxy's error. Any other answer counts (401 too).
func TestDirectEnterPageAsksTheApp(t *testing.T) {
	f := newGateFixture(t)
	dropping, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dropping.Close() })
	go func() {
		for {
			c, err := dropping.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	closedPort := closed.Addr().(*net.TCPAddr).Port
	closed.Close()
	status := func(code int) int {
		return upstreamPort(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) })
	}
	var probedHost string
	hostSeen := upstreamPort(t, func(w http.ResponseWriter, r *http.Request) {
		probedHost = r.Host + "|" + r.Header.Get("Authorization")
		w.WriteHeader(http.StatusUnauthorized)
	})
	for _, c := range []struct {
		name string
		port int
		ok   bool
	}{
		{"drops the connection", dropping.Addr().(*net.TCPAddr).Port, false},
		{"nothing listens", closedPort, false},
		{"503", status(http.StatusServiceUnavailable), false},
		{"502", status(http.StatusBadGateway), false},
		{"200", status(http.StatusOK), true},
		{"401 without a token", hostSeen, true},
	} {
		if err := f.m.SetRoute("immich", Route{Enabled: true, Name: "immich", Port: c.port}); err != nil {
			t.Fatal(err)
		}
		w := f.do(EnterPath+"?t="+url.QueryEscape(directToken(f, "alex"))+"&frame=1", true, nil)
		body := w.Body.String()
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d", c.name, w.Code)
		}
		if c.ok != strings.Contains(body, "ok: true") || c.ok == strings.Contains(body, "ok: false") || c.ok != strings.Contains(body, `location.replace("/")`) {
			t.Errorf("%s: ok %v, page %s", c.name, c.ok, body)
		}
		if !c.ok && !strings.Contains(body, "reason: 'no_answer'") {
			t.Errorf("%s: no reason: %s", c.name, body)
		}
	}
	if probedHost != "immich.nas.local|" {
		t.Errorf("probe asked as %q (the app's name, never a token)", probedHost)
	}
	// A personal name (Nod) is asked without its token too.
	var nodSeen string
	nodPort := upstreamPort(t, func(w http.ResponseWriter, r *http.Request) {
		nodSeen = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusUnauthorized)
	})
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: nodPort, Bearer: "secret", Owner: "anna"}})
	if !f.m.answers(t.Context(), "nod-a1b2", "nod-a1b2.nas.local") || nodSeen != "" {
		t.Errorf("Nod's probe: token %q", nodSeen)
	}
	if f.m.answers(t.Context(), "gone", "gone.nas.local") {
		t.Error("an app without a route answers")
	}
}

// 1.80: a page load while the app does not answer gets a short page in
// German and English (framed by the web UI only); fetch, WebSocket and
// HEAD keep their plain answers.
func TestUnansweredPage(t *testing.T) {
	f := newGateFixture(t)
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	port := closed.Addr().(*net.TCPAddr).Port
	closed.Close()
	if err := f.m.SetRoute("immich", Route{Enabled: true, Name: "immich", Port: port}); err != nil {
		t.Fatal(err)
	}
	cookie := f.enter(t, "alex")
	w := f.do("/photos?x=<b>", true, cookie)
	body := w.Body.String()
	if w.Code != http.StatusBadGateway || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("page: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	for _, want := range []string{"Die App antwortet nicht", "The app does not answer", `lang="en"`, `href="/photos?x=&lt;b&gt;"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q: %s", want, body)
		}
	}
	if strings.Contains(body, "<b>") || strings.Contains(body, "<script") {
		t.Errorf("page not escaped or with a script: %s", body)
	}
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'self' https://nas") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers: %v", w.Header())
	}
	// fetch and WebSocket: the text as before.
	for _, mode := range []string{"cors", "websocket"} {
		r := httptest.NewRequest("GET", "https://immich.nas.local/api", nil)
		r.Header.Set("Sec-Fetch-Mode", mode)
		r.AddCookie(cookie)
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, r)
		if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "The app does not answer. Is it running?") {
			t.Errorf("%s: %d %s", mode, rec.Code, rec.Body.String())
		}
	}
	r := httptest.NewRequest("HEAD", "https://immich.nas.local/", nil)
	r.Header.Set("Sec-Fetch-Mode", "navigate")
	r.AddCookie(cookie)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, r)
	if rec.Code != http.StatusBadGateway || rec.Body.Len() != 0 {
		t.Errorf("HEAD: %d %q", rec.Code, rec.Body.String())
	}
}
