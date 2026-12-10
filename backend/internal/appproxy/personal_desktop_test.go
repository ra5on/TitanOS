package appproxy

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/appaccess"
	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// 2.01: Nod's desktop app brings the account's desktop key as Bearer with
// every request (Nod desktop/main/main.mjs); the proxy lets it in only
// while the access is on, the key matches and the account is not locked,
// and hands Nod its own token instead of the key.
func TestPersonalDesktopKey(t *testing.T) {
	f := newGateFixture(t)
	f.access.Owner = func(app string) (string, bool) {
		switch app {
		case "nod-a1b2":
			return "anna", true
		case "nod-c3d4":
			return "alex", true
		}
		return "", false
	}
	var seen []string
	port := upstreamPort(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, "<!doctype html><html><head><title>Nod</title></head><body></body></html>")
	})
	const key = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	const other = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
	f.m.SetPersonal(map[string]Personal{
		"nod-a1b2": {Port: port, Bearer: "secret-of-anna", Owner: "anna", DesktopKey: key},
		"nod-c3d4": {Port: port, Bearer: "secret-of-alex", Owner: "alex", DesktopKey: other},
	})
	addr := 1
	do := func(host, kind, bearer string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "https://"+host+"/api/session", nil)
		switch kind {
		case "page":
			r.Header.Set("Sec-Fetch-Mode", "navigate")
			r.Header.Set("Sec-Fetch-Dest", "document")
			r.Header.Set("Accept", "text/html")
		case "fetch":
			r.Header.Set("Sec-Fetch-Mode", "cors")
			r.Header.Set("Sec-Fetch-Dest", "empty")
		}
		r.RemoteAddr = fmt.Sprintf("192.168.1.%d:40000", addr)
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	// The right key: every kind of request, with Nod's token, never the key.
	for _, kind := range []string{"page", "fetch", "plain"} {
		w := do("nod-a1b2.nas.local", kind, key, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s with the key: %d %s", kind, w.Code, w.Body.String())
		}
		// Nod's desktop app has its own bridge: no script of TitanOS.
		if strings.Contains(w.Body.String(), PersonalDesktopPath) {
			t.Errorf("%s: the bridge went into a page of the desktop app", kind)
		}
	}
	for _, s := range seen {
		if s != "Bearer secret-of-anna" {
			t.Fatalf("Nod got %q", s)
		}
	}
	seen = nil
	// Wrong key, the key of another Nod, no key: refused, Nod not reached.
	// 401 (plain) for a wrong key, which the desktop app takes as "token
	// rejected"; 403 without any key, as before.
	if w := do("nod-a1b2.nas.local", "fetch", "wrong", nil); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "<html") {
		t.Errorf("wrong key: %d %s", w.Code, w.Body.String())
	}
	if w := do("nod-a1b2.nas.local", "fetch", other, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("the key of another Nod: %d", w.Code)
	}
	if w := do("nod-a1b2.nas.local", "fetch", "", nil); w.Code != http.StatusForbidden {
		t.Errorf("no key: %d", w.Code)
	}
	if w := do("nod-a1b2.nas.local", "fetch", "secret-of-anna", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("Nod's own token from outside: %d", w.Code)
	}
	if len(seen) != 0 {
		t.Fatalf("Nod was reached: %v", seen)
	}
	// A locked account: refused even with the right key.
	addr++
	f.accounts["anna"] = appaccess.Account{Name: "anna", Disabled: true}
	if w := do("nod-a1b2.nas.local", "fetch", key, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("locked account: %d", w.Code)
	}
	f.accounts["anna"] = appaccess.Account{Name: "anna"}
	// Desktop access off: the key is just a guess, as before 2.01.
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: port, Bearer: "secret-of-anna", Owner: "anna"}})
	if w := do("nod-a1b2.nas.local", "fetch", key, nil); w.Code != http.StatusForbidden {
		t.Errorf("desktop access off: %d", w.Code)
	}
	// A new key: the old one stops at once.
	const renewed = "CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC"
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: port, Bearer: "secret-of-anna", Owner: "anna", DesktopKey: renewed}})
	if w := do("nod-a1b2.nas.local", "fetch", key, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("old key after renewing: %d", w.Code)
	}
	if w := do("nod-a1b2.nas.local", "fetch", renewed, nil); w.Code != http.StatusOK {
		t.Errorf("new key: %d", w.Code)
	}
	// Kyce's strict names never take a key.
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: port, Bearer: "secret-of-anna", Owner: "anna", DesktopKey: renewed, Strict: true}})
	if w := do("nod-a1b2.nas.local", "fetch", renewed, nil); w.Code != http.StatusForbidden {
		t.Errorf("strict name with a key: %d", w.Code)
	}
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: port, Bearer: "secret-of-anna", Owner: "anna", DesktopKey: renewed}})
	// A browser's pass wins over a Bearer it may bring; its page gets the bridge.
	token, _ := f.access.EnterToken("anna", "nod-a1b2", auth.SessionID(f.logins["anna"]))
	enter := httptest.NewRequest("GET", "https://nod-a1b2.nas.local"+EnterPath+"?t="+url.QueryEscape(token), nil)
	enter.RemoteAddr = "192.168.1.5:40000"
	ew := httptest.NewRecorder()
	f.h.ServeHTTP(ew, enter)
	pass := ew.Result().Cookies()
	if len(pass) != 1 {
		t.Fatalf("enter: %d", ew.Code)
	}
	seen = nil
	if w := do("nod-a1b2.nas.local", "page", "guessed", pass[0]); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), PersonalDesktopPath) || seen[0] != "Bearer secret-of-anna" {
		t.Errorf("pass with a wrong Bearer: %d %v", w.Code, seen)
	}
	// Wrong keys slow the address down: after five, even the right key waits.
	addr = 77
	for range 5 {
		do("nod-a1b2.nas.local", "fetch", "guess", nil)
	}
	w := do("nod-a1b2.nas.local", "fetch", renewed, nil)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Errorf("after five wrong keys: %d", w.Code)
	}
	// Another address is not slowed down.
	addr = 78
	if w := do("nod-a1b2.nas.local", "fetch", renewed, nil); w.Code != http.StatusOK {
		t.Errorf("another address: %d", w.Code)
	}
}

// The desktop app's WebSocket and server-sent events with the key; Nod gets
// its own token on both.
func TestPersonalDesktopStreams(t *testing.T) {
	f := newGateFixture(t)
	f.access.Owner = func(app string) (string, bool) { return "anna", app == "nod-a1b2" }
	port := upstreamPort(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-of-anna" {
			http.Error(w, "Enter your server authentication token.", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/events" {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: hello\n\n")
			http.NewResponseController(w).Flush()
			<-r.Context().Done()
			return
		}
		if r.Header.Get("Upgrade") != "websocket" {
			http.Error(w, "no upgrade", http.StatusBadRequest)
			return
		}
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		rw.Flush()
		line, _ := rw.ReadString('\n')
		rw.WriteString("echo " + line)
		rw.Flush()
	})
	const key = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: port, Bearer: "secret-of-anna", Owner: "anna", DesktopKey: key}})
	front := httptest.NewServer(f.h)
	defer front.Close()

	// Server-sent events.
	req, _ := http.NewRequest("GET", front.URL+"/api/events?account=anna", nil)
	req.Host = "nod-a1b2.nas.local"
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "text/event-stream")
	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	res.Body.Close()
	if res.StatusCode != http.StatusOK || line != "data: hello\n" {
		t.Fatalf("events: %d %q %v", res.StatusCode, line, err)
	}

	// WebSocket, and a WebSocket with a wrong key.
	for _, c := range []struct {
		key  string
		want int
	}{{key, http.StatusSwitchingProtocols}, {"wrong", http.StatusUnauthorized}} {
		conn, err := net.Dial("tcp", strings.TrimPrefix(front.URL, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(conn, "GET /ws HTTP/1.1\r\nHost: nod-a1b2.nas.local\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nAuthorization: Bearer "+c.key+"\r\n\r\n")
		reader := bufio.NewReader(conn)
		res, err := http.ReadResponse(reader, nil)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != c.want {
			t.Fatalf("websocket with %q: %d", c.key, res.StatusCode)
		}
		if c.want == http.StatusSwitchingProtocols {
			io.WriteString(conn, "hello\n")
			if line, err := reader.ReadString('\n'); err != nil || line != "echo hello\n" {
				t.Fatalf("websocket: %q %v", line, err)
			}
		}
		conn.Close()
	}
}
