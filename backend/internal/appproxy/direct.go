package appproxy

// Direct windows (PLAN 75-14, "wie bei Kasm Workspaces"): an app that
// brings its own desktop stream (jlesage/noVNC, linuxserver Selkies,
// KasmVNC) is framed by the web UI under its own HTTPS name instead of
// being shown through Chromium on the NAS. The window only works when the
// browser reaches that name, which it can only find out by trying: the
// enter page tells the window by postMessage that it arrived; no message
// in time and the window falls back to the remote view. Since 1.80 the
// page first asks the app itself: only an app that answers is "reached";
// one that does not answer yet (Nod while it starts) is reported as such,
// so the window can say so and try again instead of showing a proxy error.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"html"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DirectHost is the app's name under the suffix the web UI is reached by
// (the browser resolves and trusts that one); false when the UI is reached
// another way (an IP address, a tunnel's own name).
func (m *Manager) DirectHost(app, uiHost string) (string, bool) {
	route, ok := m.Route(app)
	if !ok {
		return "", false
	}
	uiHost = hostOnly(uiHost)
	for _, suffix := range m.Suffixes() {
		if uiHost == suffix || strings.HasSuffix(uiHost, "."+suffix) {
			host := route.Name + "." + suffix
			// 2.00: an account's name (Nod) answers only under the one
			// address it was started with (NOD_PUBLIC_URL, URL): Nod
			// refuses any other Host and Origin. Under another suffix the
			// window takes the remote view.
			if _, mine := m.personalFor(app); mine && host != hostOnly(strings.TrimPrefix(m.URL(app), "https://")) {
				return "", false
			}
			return host, true
		}
	}
	return "", false
}

// FrameSources are the origins the web UI may frame: the apps' names
// under every suffix, never more.
func (m *Manager) FrameSources() []string {
	port := ""
	if m.HTTPSPort != 0 && m.HTTPSPort != 443 {
		port = ":" + strconv.Itoa(m.HTTPSPort)
	}
	var out []string
	for _, suffix := range m.Suffixes() {
		out = append(out, "https://*."+suffix+port)
	}
	return out
}

// enteredFrame answers the enter page of a direct window: it tells the
// window (only the web UI's origins) whether the app answers; only then it
// goes on to the app's start page. An app that does not answer yet stays
// on this page, so the window shows its own hint, not the proxy's error.
func (m *Manager) enteredFrame(w http.ResponseWriter, ok bool, page string) {
	nonce := make([]byte, 16)
	rand.Read(nonce)
	n := base64.RawStdEncoding.EncodeToString(nonce)
	origins := m.frameOrigins()
	list, _ := json.Marshal(origins)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+n+"'; base-uri 'none'; form-action 'none'; "+frameAncestors(origins))
	w.WriteHeader(http.StatusOK)
	target, _ := json.Marshal(page)
	message, next := `{ type: 'titanos-direct', ok: true }`, `location.replace(`+string(target)+`);`
	if !ok {
		message, next = `{ type: 'titanos-direct', ok: false, reason: 'no_answer' }`, ``
	}
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><script nonce="` + html.EscapeString(n) + `">` +
		`for (const o of ` + string(list) + `) { try { parent.postMessage(` + message + `, o); } catch (e) {} }` +
		next + `</script>`))
}

// directProbe bounds the look at the app for the enter page; the window
// waits DIRECT_WAIT_MS (8 s) in all, the TLS check of handlerFor included.
const directProbe = 2 * time.Second

// answers tells whether an app answers HTTP now, asked by the name it is
// opened under (host). A connection alone does not count: Docker's port
// forwarding takes it before the app inside listens. Any answer but a
// gateway error counts (Nod's 401 without its token too); the app's token
// is never sent.
func (m *Manager) answers(ctx context.Context, app, host string) bool {
	route, ok := m.Route(app)
	if !ok {
		return false
	}
	handler := m.handlerFor("app:"+app, route)
	if !handler.probed {
		return false // nothing listens on the port yet
	}
	return probeApp(ctx, m.transportFor(handler.target), handler.target, host)
}

// probeApp asks the app behind a route for its start page; replaced in
// tests.
var probeApp = func(ctx context.Context, transport http.RoundTripper, route Route, host string) bool {
	ctx, cancel := context.WithTimeout(ctx, directProbe)
	defer cancel()
	scheme, target := route.Scheme, route.Host
	if scheme == "" {
		scheme = "http"
	}
	if target == "" {
		target = "127.0.0.1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, scheme+"://"+net.JoinHostPort(target, strconv.Itoa(route.Port))+"/", nil)
	if err != nil {
		return false
	}
	req.Host = hostOnly(host)
	req.Header.Set("Accept", "text/html")
	res, err := transport.RoundTrip(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	switch res.StatusCode {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return false
	}
	return true
}

// directQuery marks the enter address of a direct window.
const directQuery = "frame"
