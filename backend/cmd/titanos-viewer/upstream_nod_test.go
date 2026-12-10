package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// statusRecorder keeps the status a handler wrote.
type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.code == 0 {
		r.code = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.code == 0 {
		r.code = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

// Flush keeps server-sent events streaming through the recorder.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets the proxy take over the connection for a WebSocket.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// TestUpstreamRealNod (1.99) opens a real Nod server through the agent's
// proxy in a real Chromium with the agent's flags, as the remote view does
// for an account's Nod:
//
//	TITANOS_CHROMIUM=/path/to/chrome
//	TITANOS_NOD_UPSTREAM=http://<address of the Nod server>:4310
//	TITANOS_NOD_BEARER=<NOD_AUTH_TOKEN of that Nod>
//	TITANOS_NOD_HOST=nod-<id>.<name> (its NOD_PUBLIC_URL without https://)
//
// It checks that the page and Nod's own script load, that every request to
// Nod's API passes its access check (src/server/access.ts: host, origin,
// bearer) and that the bridge script of the view is in the page.
func TestUpstreamRealNod(t *testing.T) {
	bin, upstream, bearer, host := os.Getenv("TITANOS_CHROMIUM"), os.Getenv("TITANOS_NOD_UPSTREAM"), os.Getenv("TITANOS_NOD_BEARER"), os.Getenv("TITANOS_NOD_HOST")
	if bin == "" || upstream == "" || bearer == "" || host == "" {
		t.Skip("TITANOS_CHROMIUM, TITANOS_NOD_UPSTREAM, TITANOS_NOD_BEARER and TITANOS_NOD_HOST not set")
	}
	c := config{URL: "https://" + host + "/"}
	if err := upstreamConfig(&c, upstream, bearer); err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse(c.Upstream)
	if err != nil {
		t.Fatal(err)
	}
	// The listener of startUpstream, with the real handler, recording the
	// status of every answer.
	cert, pin, err := selfCertificate(host)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	seen := map[string]int{}
	handler := upstreamHandler(target, c.UpstreamHost, c.UpstreamBearer)
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := &statusRecorder{ResponseWriter: w}
			handler.ServeHTTP(rec, r)
			mu.Lock()
			seen[r.Method+" "+r.URL.Path] = rec.code
			mu.Unlock()
		}),
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}},
	}
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	t.Cleanup(func() { _ = srv.Close() })
	c.TrustKey, c.HostRules = pin, fmt.Sprintf("MAP %s %s", host, ln.Addr().String())

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	args := chromeArgs(c, 1280, 800, 1)
	// The agent's flags without the kiosk window, headless here.
	flags := []string{"--headless=new", "--user-data-dir=" + t.TempDir(), "--virtual-time-budget=20000", "--dump-dom"}
	for _, a := range args[1 : len(args)-1] {
		if a == "--kiosk" || strings.HasPrefix(a, "--user-data-dir=") || strings.HasPrefix(a, "--ozone-platform=") {
			continue
		}
		flags = append(flags, a)
	}
	if !strings.Contains(strings.Join(flags, " "), "--no-sandbox") {
		flags = append(flags, "--no-sandbox")
	}
	var out []byte
	if pw := os.Getenv("PLAYWRIGHT_MODULE"); pw != "" {
		// With Playwright the page gets real time to start (Nod's script
		// asks its API after the first render); it prints the page's
		// console errors and its text.
		var launch []string
		for _, f := range flags {
			if f != "--dump-dom" && !strings.HasPrefix(f, "--virtual-time-budget=") && !strings.HasPrefix(f, "--user-data-dir=") && f != "--headless=new" {
				launch = append(launch, f)
			}
		}
		cmd := exec.CommandContext(ctx, "node", "--input-type=module", "-e", realNodScript)
		cmd.Env = append(os.Environ(), "PW="+pw, "CHROME="+bin, "URL="+args[len(args)-1], "ARGS="+strings.Join(launch, "\n"))
		out, err = cmd.CombinedOutput()
		t.Logf("playwright:\n%s", out)
		if err != nil {
			t.Fatalf("playwright: %v", err)
		}
	} else if out, err = exec.CommandContext(ctx, bin, append(flags, args[len(args)-1])...).Output(); err != nil {
		t.Fatalf("chromium: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("%d %s", seen[k], k)
	}
	if seen["GET /"] != http.StatusOK {
		t.Errorf("page: %d", seen["GET /"])
	}
	if seen["GET "+shimPath] != http.StatusOK {
		t.Errorf("bridge script not loaded: %d", seen["GET "+shimPath])
	}
	api := 0
	for k, code := range seen {
		if strings.Contains(k, " /api/") {
			api++
			if code == http.StatusUnauthorized || code == http.StatusForbidden {
				t.Errorf("Nod refused %s: %d", k, code)
			}
		}
	}
	if api == 0 {
		t.Errorf("the page asked Nod's API nothing: %v", keys)
	}
	if !strings.Contains(string(out), shimPath) && !strings.Contains(string(out), "nodDesktop=true") {
		t.Errorf("bridge not in the page")
	}
	body := string(out)
	if i := strings.Index(body, "<body"); i >= 0 {
		body = body[i:]
	}
	t.Logf("page: %.3000s", body)
}

// realNodScript opens the page in Chromium with the agent's flags, gives
// Nod 15 seconds, presses the first button of its onboarding and prints the console errors, failed requests, whether
// the bridge is there and the page's text.
const realNodScript = `
const { chromium } = await import(process.env.PW);
const browser = await chromium.launch({ executablePath: process.env.CHROME, args: process.env.ARGS.split("\n") });
const page = await browser.newPage();
page.on("console", (m) => { if (m.type() === "error" || m.type() === "warning") console.log("console", m.type(), m.text()); });
page.on("pageerror", (e) => console.log("pageerror", e.message));
page.on("requestfailed", (r) => console.log("requestfailed", r.url(), r.failure()?.errorText));
page.on("websocket", (ws) => { console.log("websocket", ws.url()); ws.on("close", () => console.log("websocket closed", ws.url())); ws.on("socketerror", (e) => console.log("websocket error", e)); });
await page.goto(process.env.URL, { waitUntil: "load", timeout: 30000 });
await page.waitForTimeout(15000);
console.log("nodDesktop=" + (await page.evaluate(() => typeof window.nodDesktop?.openExternal === "function")));
console.log("location=" + page.url());
console.log("text:\n" + (await page.evaluate(() => document.body.innerText)).slice(0, 1500));
// One step further, as a person would: the onboarding's first button.
const start = page.getByRole("button", { name: /get started|los geht/i });
if (await start.count()) {
  await start.first().click();
  await page.waitForTimeout(5000);
  console.log("after start=" + page.url());
  console.log("text:\n" + (await page.evaluate(() => document.body.innerText)).slice(0, 800));
}
await page.screenshot({ path: process.env.SHOT || "/dev/null" }).catch(() => {});
await browser.close();
`
