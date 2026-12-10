package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const testBearer = "nod-token-0123456789abcdefghijklmnopqrstuvwxyz"

// fakeNod answers like Nod's access check (src/server/access.ts): only its
// public host, only its own origin, only with the token.
func fakeNod(t *testing.T, host string) *httptest.Server {
	t.Helper()
	echoed := make(chan struct{})
	var once sync.Once
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "This host is not permitted.", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "https://"+host {
			http.Error(w, "This origin is not permitted.", http.StatusForbidden)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+testBearer {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/ws" {
			c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{host}})
			if err != nil {
				return
			}
			defer c.CloseNow()
			typ, data, err := c.Read(r.Context())
			if err == nil {
				_ = c.Write(r.Context(), typ, append([]byte("echo "), data...))
				once.Do(func() { close(echoed) })
			}
			c.Close(websocket.StatusNormalClosure, "")
			return
		}
		if r.URL.Path == "/slow" {
			// Holds the page's load event until the socket answered, so
			// that --dump-dom sees its message.
			select {
			case <-echoed:
				time.Sleep(300 * time.Millisecond)
			case <-time.After(5 * time.Second):
			}
			w.Header().Set("Content-Type", "image/gif")
			w.Write([]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"))
			return
		}
		if r.URL.Path == "/plain" {
			io.WriteString(w, "kein HTML")
			return
		}
		io.WriteString(w, `<!doctype html><title>Nod</title><p id=ok>Nod da</p><p id=ws>-</p><p id=open>-</p><img src="/slow" alt=""><script>
// 1.99: like Nod's src/web/lib/desktop.ts, without asking whether these exist.
window.nodDesktop?.onPreferences(() => {});
window.nodDesktop?.onOpenSettings(() => {});
window.nodDesktop?.getPreferences()?.catch(() => {});
window.nodDesktop?.setTheme("system")?.catch(() => {});
if (typeof window.nodDesktop?.getSettings === "function") throw new Error("taken for the desktop app");
if (window.nodDesktop) window.nodDesktop.openExternal("https://accounts.google.com/o/oauth2/auth?x=1").then(() => { document.getElementById("open").textContent = "angefragt"; });
const link = document.createElement("a"); link.href = "https://example.org/quelle"; link.target = "_blank"; document.body.append(link); link.click();
window.open("https://auth.openai.com/authorize?y=2", "signin", "popup");
window.open("/intern");
const s = new WebSocket("wss://" + location.host + "/ws");
s.onopen = () => s.send("aus Chromium");
s.onmessage = (e) => { document.getElementById("ws").textContent = e.data; };
s.onerror = () => { document.getElementById("ws").textContent = "ws error"; };
</script>`)
	}))
}

func upstreamFor(t *testing.T, host string) (config, string) {
	t.Helper()
	app := fakeNod(t, host)
	t.Cleanup(app.Close)
	c := config{URL: "https://" + host + "/"}
	if err := upstreamConfig(&c, app.URL, testBearer); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	pin, rule, err := startUpstream(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	c.TrustKey, c.HostRules = pin, rule
	name, _, _ := strings.Cut(host, ":")
	if !strings.HasPrefix(rule, "MAP "+name+" 127.0.0.1:") {
		t.Fatalf("rule %q", rule)
	}
	return c, strings.TrimPrefix(rule, "MAP "+name+" ")
}

// client trusts only the pinned key and reaches the name at the listener.
func pinnedClient(c config, addr string) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true, VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			cert, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return err
			}
			sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
			if base64.StdEncoding.EncodeToString(sum[:]) != c.TrustKey {
				return io.ErrUnexpectedEOF
			}
			return nil
		}},
	}}
}

func TestUpstreamAddsTokenAndName(t *testing.T) {
	for _, host := range []string{"nod-ab12.titan.local", "nod-ab12.titan.local:8443"} {
		c, addr := upstreamFor(t, host)
		client := pinnedClient(c, addr)
		req, _ := http.NewRequest("GET", "https://"+host+"/", nil)
		req.Header.Set("Origin", "https://"+host)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !strings.Contains(string(body), "Nod da") {
			t.Fatalf("%s: %d %s", host, res.StatusCode, body)
		}
		// A token the browser sends is replaced, never passed on.
		req, _ = http.NewRequest("GET", "https://"+host+"/", nil)
		req.Header.Set("Authorization", "Bearer wrong")
		if res, err = client.Do(req); err != nil || res.StatusCode != 200 {
			t.Fatalf("own token not used: %v %v", err, res)
		}
		res.Body.Close()
		// WebSocket through the proxy, with the token.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		ws, _, err := websocket.Dial(ctx, "wss://"+host+"/ws", &websocket.DialOptions{
			HTTPClient: client, HTTPHeader: http.Header{"Origin": {"https://" + host}}})
		if err != nil {
			cancel()
			t.Fatalf("%s: websocket: %v", host, err)
		}
		ws.Write(ctx, websocket.MessageText, []byte("hallo"))
		_, data, err := ws.Read(ctx)
		ws.CloseNow()
		cancel()
		if err != nil || string(data) != "echo hallo" {
			t.Fatalf("%s: websocket echo %q %v", host, data, err)
		}
	}
}

func TestUpstreamConfig(t *testing.T) {
	good := config{URL: "https://nod-ab12.titan.local/"}
	if err := upstreamConfig(&good, "", ""); err != nil || good.Upstream != "" {
		t.Fatal("no upstream must stay off")
	}
	for _, tc := range []struct{ url, up, bearer string }{
		{"https://nod-ab12.titan.local/", "", testBearer},
		{"https://nod-ab12.titan.local/", "http://172.20.0.3", testBearer},
		{"https://nod-ab12.titan.local/", "https://172.20.0.3:4310", testBearer},
		{"https://nod-ab12.titan.local/", "http://172.20.0.3:4310/x", testBearer},
		{"https://nod-ab12.titan.local/", "http://u:p@172.20.0.3:4310", testBearer},
		{"https://nod-ab12.titan.local/", "http://172.20.0.3:4310", "short"},
		{"https://nod-ab12.titan.local/", "http://172.20.0.3:4310", testBearer + " x"},
		{"http://nod-ab12.titan.local/", "http://172.20.0.3:4310", testBearer},
		{"https://172.20.0.3:4310/", "http://172.20.0.3:4310", testBearer},
		{"https://nod.titan.local,MAP * x/", "http://172.20.0.3:4310", testBearer},
	} {
		c := config{URL: tc.url}
		if err := upstreamConfig(&c, tc.up, tc.bearer); err == nil {
			t.Errorf("accepted %+v", tc)
		}
	}
}

func TestChromeArgsHostRules(t *testing.T) {
	args := chromeArgs(config{URL: "https://nod-ab12.titan.local/", HostRules: "MAP nod-ab12.titan.local 127.0.0.1:41000"}, 800, 600, 1)
	if !slices.Contains(args, "--host-resolver-rules=MAP nod-ab12.titan.local 127.0.0.1:41000") {
		t.Fatalf("args %v", args)
	}
	for _, a := range chromeArgs(config{URL: "https://app/"}, 800, 600, 1) {
		if strings.HasPrefix(a, "--host-resolver-rules") {
			t.Fatal("host rules without upstream")
		}
	}
}

// TestUpstreamRealChromium opens the name in a real Chromium with the
// agent's flags (TITANOS_CHROMIUM=/path/to/chrome): the host rule and the
// pinned key bring the page without a certificate warning.
func TestUpstreamRealChromium(t *testing.T) {
	bin := os.Getenv("TITANOS_CHROMIUM")
	if bin == "" {
		t.Skip("TITANOS_CHROMIUM not set")
	}
	host := "nod-ab12.titan.local"
	c, _ := upstreamFor(t, host)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--headless=new", "--no-sandbox", "--disable-gpu",
		"--user-data-dir="+t.TempDir(),
		"--ignore-certificate-errors-spki-list="+c.TrustKey,
		"--host-resolver-rules="+c.HostRules,
		"--dump-dom", "https://"+host+"/").Output()
	if err != nil {
		t.Fatalf("chromium: %v", err)
	}
	if !strings.Contains(string(out), "Nod da") {
		t.Fatalf("page: %s", out)
	}
	// The page's own WebSocket, through the proxy, with the token.
	if !strings.Contains(string(out), "echo aus Chromium") {
		t.Fatalf("websocket from Chromium: %s", out)
	}
	// 1.80: Nod's sign-in goes to the account's device.
	select {
	case got := <-openRequests:
		if got != "https://accounts.google.com/o/oauth2/auth?x=1" {
			t.Errorf("open %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("no sign-in asked for: %s", out)
	}
	// 1.98: a link to another site and a window Nod opens go there too;
	// a window of Nod's own pages stays in the view.
	for _, want := range []string{"https://example.org/quelle", "https://auth.openai.com/authorize?y=2"} {
		select {
		case got := <-openRequests:
			if got != want {
				t.Errorf("open %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("not asked for %s", want)
		}
	}
	select {
	case got := <-openRequests:
		t.Errorf("own page sent to the device: %q", got)
	case <-time.After(500 * time.Millisecond):
	}
}

// 1.80: the bridge for Nod's sign-ins: its script in every page, the
// request only from the page's own origin and only for https.
func TestUpstreamSignInBridge(t *testing.T) {
	host := "nod-ab12.titan.local"
	c, addr := upstreamFor(t, host)
	client := pinnedClient(c, addr)
	get := func(path string) (int, string) {
		res, err := client.Get("https://" + host + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	if code, body := get("/"); code != 200 || !strings.HasPrefix(body, `<!doctype html><script src="/.titanos-viewer/desktop.js"></script><title>`) {
		t.Errorf("page %d %.120s", code, body)
	}
	if _, body := get("/plain"); body != "kein HTML" {
		t.Errorf("not a page: %q", body)
	}
	if code, body := get("/.titanos-viewer/desktop.js"); code != 200 || !strings.Contains(body, "openExternal") {
		t.Errorf("script %d %s", code, body)
	}
	post := func(origin, address string) int {
		req, _ := http.NewRequest("POST", "https://"+host+"/.titanos-viewer/open", strings.NewReader(address))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for len(openRequests) > 0 {
		<-openRequests
	}
	if code := post("https://"+host, "https://backend.composio.dev/s/abc"); code != http.StatusNoContent {
		t.Errorf("open: %d", code)
	}
	if got := <-openRequests; got != "https://backend.composio.dev/s/abc" {
		t.Errorf("asked %q", got)
	}
	for _, bad := range []struct{ origin, address string }{
		{"", "https://a.example/"}, {"https://evil.example", "https://a.example/"},
		{"https://" + host, "http://192.168.1.1/"}, {"https://" + host, "javascript:alert(1)"},
		{"https://" + host, "https://u:p@a.example/"}, {"https://" + host, "https://a.example/\x01x"},
	} {
		if code := post(bad.origin, bad.address); code == http.StatusNoContent {
			t.Errorf("accepted %+v", bad)
		}
	}
	if len(openRequests) != 0 {
		t.Error("a refused request was passed on")
	}
}
