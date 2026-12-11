package appproxy

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/appaccess"
)

// nodAccess answers like Nod's own check (src/server/access.ts, v0.10.13):
// only the Host and Origin of its NOD_PUBLIC_URL, only its own token.
func nodAccess(t *testing.T, name, token string, seen *[]string) int {
	t.Helper()
	return upstreamPort(t, func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.Host+" "+r.Header.Get("Authorization"))
		if r.Host != name {
			http.Error(w, `{"error":"This host is not permitted."}`, http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "https://"+name {
			http.Error(w, `{"error":"This origin is not permitted."}`, http.StatusForbidden)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, `{"error":"Enter your server authentication token."}`, http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/session":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"user":{"id":"`+token+`"},"settings":{"onboardingCompleted":true}}`)
		case "/away":
			http.Redirect(w, r, "https://"+name+"/settings?x=1", http.StatusFound)
		case "/elsewhere":
			http.Redirect(w, r, "https://example.org/", http.StatusFound)
		case "/api/events":
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: hello\n\n")
			http.NewResponseController(w).Flush()
			<-r.Context().Done()
		default:
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<!doctype html><html><body>Nod</body></html>")
		}
	})
}

// 2.02 (owner 11.12.2026): Nod's desktop app on https://<IP>:8753, no
// name to resolve. The key alone picks the Nod; Nod gets its name as Host
// and Origin and its own token; nothing gets in without a key.
func TestNodDesktopPort(t *testing.T) {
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
	f.m.PersonalMCP = func(http.ResponseWriter, *http.Request, string) {
		t.Error("the MCP of TitanOS answered on the desktop port")
	}
	var seen []string
	annaPort := nodAccess(t, "nod-a1b2.nas.local", "secret-of-anna", &seen)
	alexPort := nodAccess(t, "nod-c3d4.nas.local", "secret-of-alex", &seen)
	const annaKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	const alexKey = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
	h := f.m.DesktopHandler()

	// Off by default: no key anywhere, the port stays shut.
	f.m.SetPersonal(map[string]Personal{
		"nod-a1b2": {Port: annaPort, Bearer: "secret-of-anna", Owner: "anna"},
		"nod-c3d4": {Port: alexPort, Bearer: "secret-of-alex", Owner: "alex"},
	})
	if f.m.DesktopOn() {
		t.Fatal("desktop port wanted without any desktop access")
	}
	f.m.SetPersonal(map[string]Personal{
		"nod-a1b2": {Port: annaPort, Bearer: "secret-of-anna", Owner: "anna", DesktopKey: annaKey},
		"nod-c3d4": {Port: alexPort, Bearer: "secret-of-alex", Owner: "alex", DesktopKey: alexKey},
	})
	if !f.m.DesktopOn() {
		t.Fatal("desktop port not wanted with desktop access on")
	}

	remote := "192.168.1.5:40000"
	do := func(method, path, key string, header map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://192.168.1.20:8753"+path, nil)
		r.RemoteAddr = remote
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		for k, v := range header {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// checkRemoteConnection of the app: GET /api/session, 200 with user.id.
	w := do("GET", "/api/session", annaKey, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"secret-of-anna"`) {
		t.Fatalf("anna's session: %d %s", w.Code, w.Body.String())
	}
	if w := do("GET", "/api/session", alexKey, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"secret-of-alex"`) {
		t.Fatalf("alex's session: %d %s", w.Code, w.Body.String())
	}
	if seen[0] != "nod-a1b2.nas.local Bearer secret-of-anna" || seen[1] != "nod-c3d4.nas.local Bearer secret-of-alex" {
		t.Fatalf("Nod got %v", seen)
	}
	// The window's page has no bridge of TitanOS (the app brings its own).
	if w := do("GET", "/", annaKey, map[string]string{"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document", "Accept": "text/html"}); w.Code != http.StatusOK || strings.Contains(w.Body.String(), PersonalDesktopPath) {
		t.Errorf("page: %d %s", w.Code, w.Body.String())
	}
	// A fetch of the window: its Origin is the address, Nod sees its name.
	if w := do("POST", "/api/state", annaKey, map[string]string{"Origin": "https://192.168.1.20:8753"}); w.Code != http.StatusOK {
		t.Errorf("fetch with the address as Origin: %d %s", w.Code, w.Body.String())
	}
	// Any other Origin is refused before Nod.
	seen = nil
	if w := do("POST", "/api/state", annaKey, map[string]string{"Origin": "https://evil.example"}); w.Code != http.StatusForbidden {
		t.Errorf("foreign Origin: %d", w.Code)
	}
	if len(seen) != 0 {
		t.Errorf("Nod reached with a foreign Origin: %v", seen)
	}
	// A redirect back to the name stays on the address; others stay.
	if w := do("GET", "/away", annaKey, nil); w.Header().Get("Location") != "https://192.168.1.20:8753/settings?x=1" {
		t.Errorf("Location: %q", w.Header().Get("Location"))
	}
	if w := do("GET", "/elsewhere", annaKey, nil); w.Header().Get("Location") != "https://example.org/" {
		t.Errorf("foreign Location: %q", w.Header().Get("Location"))
	}
	// TitanOS's own paths of the name are not answered here: they go to
	// Nod with the key like everything else (Nod knows none of them).
	if w := do("POST", PersonalMCPPath, annaKey, nil); w.Body.String() == "" {
		t.Errorf("MCP path: %d", w.Code)
	}

	// Nothing without the key, nothing with a wrong one or Nod's token.
	seen = nil
	for _, key := range []string{"", "wrong", "secret-of-anna", strings.Repeat("A", 42)} {
		w := do("GET", "/api/session", key, nil)
		if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "<html") {
			t.Errorf("key %q: %d %s", key, w.Code, w.Body.String())
		}
	}
	if len(seen) != 0 {
		t.Fatalf("Nod reached without a valid key: %v", seen)
	}
	// Five wrong keys: 429 with Retry-After, also for the right key, but
	// only for this address.
	remote = "192.168.1.66:40000"
	for range 5 {
		do("GET", "/api/session", "wrong", nil)
	}
	w = do("GET", "/api/session", annaKey, nil)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Errorf("after five wrong keys: %d %q", w.Code, w.Header().Get("Retry-After"))
	}
	remote = "192.168.1.67:40000"
	if w := do("GET", "/api/session", annaKey, nil); w.Code != http.StatusOK {
		t.Errorf("another address after the lock: %d", w.Code)
	}
	// From the internet: refused, even with the key.
	remote = "203.0.113.9:40000"
	if w := do("GET", "/api/session", annaKey, nil); w.Code != http.StatusForbidden {
		t.Errorf("from the internet: %d", w.Code)
	}
	// Tailscale is fine.
	remote = "100.101.102.103:40000"
	if w := do("GET", "/api/session", annaKey, nil); w.Code != http.StatusOK {
		t.Errorf("from Tailscale: %d", w.Code)
	}
	// The firewall's "apps" decides first.
	f.m.Gate = func(string, bool) bool { return false }
	if w := do("GET", "/api/session", annaKey, nil); w.Code != http.StatusForbidden {
		t.Errorf("firewall shut: %d", w.Code)
	}
	f.m.Gate = nil
	// A locked account: refused.
	remote = "192.168.1.5:40000"
	f.accounts["anna"] = appaccess.Account{Name: "anna", Disabled: true}
	if w := do("GET", "/api/session", annaKey, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("locked account: %d", w.Code)
	}
	f.accounts["anna"] = appaccess.Account{Name: "anna"}
	// Renewed: the old key stops at once. Off: refused. Kyce's strict
	// names never take a key.
	const renewed = "CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC"
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: annaPort, Bearer: "secret-of-anna", Owner: "anna", DesktopKey: renewed}})
	if w := do("GET", "/api/session", annaKey, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("old key: %d", w.Code)
	}
	if w := do("GET", "/api/session", renewed, nil); w.Code != http.StatusOK {
		t.Errorf("new key: %d", w.Code)
	}
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: annaPort, Bearer: "secret-of-anna", Owner: "anna", DesktopKey: renewed, Strict: true}})
	if w := do("GET", "/api/session", renewed, nil); w.Code != http.StatusUnauthorized || f.m.DesktopOn() {
		t.Errorf("strict name: %d %v", w.Code, f.m.DesktopOn())
	}
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: annaPort, Bearer: "secret-of-anna", Owner: "anna"}})
	if w := do("GET", "/api/session", renewed, nil); w.Code != http.StatusUnauthorized || f.m.DesktopOn() {
		t.Errorf("desktop access off: %d %v", w.Code, f.m.DesktopOn())
	}

	// Server-sent events stream through the port.
	f.m.SetPersonal(map[string]Personal{"nod-a1b2": {Port: annaPort, Bearer: "secret-of-anna", Owner: "anna", DesktopKey: annaKey}})
	front := httptest.NewServer(h)
	defer front.Close()
	req, _ := http.NewRequest("GET", front.URL+"/api/events", nil)
	req.Header.Set("Authorization", "Bearer "+annaKey)
	req.Header.Set("Origin", front.URL[:len("http")]+"s"+front.URL[len("http"):])
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	res.Body.Close()
	if res.StatusCode != http.StatusOK || line != "data: hello\n" {
		t.Fatalf("events: %d %q %v", res.StatusCode, line, err)
	}
}

func TestDesktopAddresses(t *testing.T) {
	ts, nb := netip.MustParseAddr("100.70.1.2"), netip.MustParseAddr("100.90.3.4")
	oldIf, oldPrimary := interfaceIPv4, primaryAddr
	t.Cleanup(func() { interfaceIPv4, primaryAddr = oldIf, oldPrimary })
	interfaceIPv4 = func(name string) netip.Addr {
		switch name {
		case "tailscale0":
			return ts
		case "wt0":
			return nb
		}
		return netip.Addr{}
	}
	primaryAddr = func() netip.Addr { return netip.MustParseAddr("192.168.1.20") }
	urls := func(list []DesktopAddress) []string {
		var out []string
		for _, a := range list {
			out = append(out, a.Kind+" "+a.URL+map[bool]string{true: " trusted"}[a.Trusted])
		}
		return out
	}
	// Opened by the address in the home network: that one first.
	got := urls(DesktopAddresses("192.168.1.20", netip.MustParseAddr("192.168.1.20"), 8753, []string{"thor.tail1.ts.net"}, []string{"nas.example.org", "*.example.org"}))
	want := []string{
		"ip https://192.168.1.20:8753",
		"tailscale https://100.70.1.2:8753",
		"netbird https://100.90.3.4:8753",
		"tailnet https://thor.tail1.ts.net:8753 trusted",
		"domain https://nas.example.org:8753 trusted",
	}
	if !slices.Equal(got, want) {
		t.Errorf("from the home network:\n got %v\nwant %v", got, want)
	}
	// Opened through Tailscale: its address first.
	got = urls(DesktopAddresses("", ts, 8753, nil, nil))
	if len(got) != 3 || got[0] != "tailscale https://100.70.1.2:8753" || got[1] != "ip https://192.168.1.20:8753" {
		t.Errorf("from Tailscale: %v", got)
	}
	// Opened by Tailscale's name: that name first, it needs nothing.
	got = urls(DesktopAddresses("THOR.tail1.ts.net:443", ts, 8753, []string{"thor.tail1.ts.net"}, nil))
	if got[0] != "tailnet https://thor.tail1.ts.net:8753 trusted" || got[1] != "tailscale https://100.70.1.2:8753" || len(got) != 4 {
		t.Errorf("by the tailnet name: %v", got)
	}
	// Opened on the NAS itself or by a public address: never those.
	for _, local := range []string{"127.0.0.1", "203.0.113.4", "::1"} {
		got = urls(DesktopAddresses("", netip.MustParseAddr(local), 8753, nil, nil))
		if got[0] != "ip https://192.168.1.20:8753" || slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, local) }) {
			t.Errorf("opened by %s: %v", local, got)
		}
	}
}
