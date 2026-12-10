package main

// 1.72 (owner: Nod "wie Bambu Lab" in a window of its own): an app of one
// account that answers only under its public name and only with its own
// bearer token (Nod checks Host, Origin and Authorization). titand cannot
// hand the view a way to the app proxy, so the agent is that proxy here:
// Chromium opens https://<name>/, a host rule sends the name to this
// listener on 127.0.0.1, which shows a certificate of its own (Chromium
// trusts exactly its key, --ignore-certificate-errors-spki-list) and passes
// every request – pages, fetch, WebSocket, server-sent events – to the app
// on the view's network, with the token. The token never reaches the
// browser: it is added here, on the way out.

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/viewer/proto"
)

// upstreamConfig reads VIEWER_UPSTREAM (http://<address>:<port>, the app
// on the view's network) and VIEWER_UPSTREAM_BEARER; the public name is
// the host of VIEWER_URL, which must then be https://<name>/.
func upstreamConfig(c *config, raw, bearer string) error {
	if raw == "" {
		if bearer != "" {
			return errors.New("VIEWER_UPSTREAM_BEARER without VIEWER_UPSTREAM")
		}
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("VIEWER_UPSTREAM must be http://<address>:<port>")
	}
	if _, port, err := net.SplitHostPort(u.Host); err != nil || port == "" {
		return errors.New("VIEWER_UPSTREAM needs a port")
	}
	if len(bearer) < 16 || strings.IndexFunc(bearer, func(r rune) bool { return r <= ' ' || r > '~' }) >= 0 {
		return errors.New("VIEWER_UPSTREAM_BEARER missing or invalid")
	}
	app, err := url.Parse(c.URL)
	if err != nil || app.Scheme != "https" || !proto.ValidHost(app.Host) {
		return errors.New("with VIEWER_UPSTREAM, VIEWER_URL must be https://<name>/")
	}
	c.Upstream, c.UpstreamBearer, c.UpstreamHost = u.Scheme+"://"+u.Host, bearer, app.Host
	return nil
}

// 1.80 (owner: "ich wollte in Nod Google Mail verbinden … das muss
// gehen"): Nod opens the sign-in of an app (Composio, Google, Microsoft)
// in a window of its own, which the view's browser may not open (the
// policy allows only Nod, the network has no way out). Nod's desktop app
// gives it window.nodDesktop.openExternal instead; Nod then opens the
// sign-in through it and asks every few seconds whether the connection
// stands. The agent gives the pages that function: it asks the browser of
// the account (proto.Open) to open the page on its own device.
const (
	shimPath = "/.titanos-viewer/desktop.js"
	openPath = "/.titanos-viewer/open"
)

// shimScript is Nod's bridge of its desktop app with openExternal and the
// functions Nod calls unasked; Nod still sees a browser (no settings, no
// local runtime).
const shimScript = `(() => {
  if (window.nodDesktop) return;
  const send = (address) =>
    fetch('` + openPath + `', { method: 'POST', headers: { 'Content-Type': 'text/plain' }, body: String(address) }).then(() => undefined);
  // 1.98: what leaves Nod goes to the browser of the account, never to the
  // view's own browser, whose policy allows only Nod: links to other
  // sites (also in a new tab) and windows Nod opens.
  const outside = (address) => {
    try {
      const u = new URL(String(address), location.href);
      return (u.protocol === 'https:' || u.protocol === 'http:') && u.origin !== location.origin ? u.href : '';
    } catch {
      return '';
    }
  };
  // 1.99: Nod's page calls some functions of its bridge without asking
  // whether they exist (src/web/lib/desktop.ts: onPreferences,
  // getPreferences, setTheme, onOpenSettings); without them its script
  // stops and the page stays empty. They do nothing here; getSettings
  // stays missing, so Nod still takes this for a browser.
  const none = () => () => {};
  window.nodDesktop = {
    openExternal: send,
    onPreferences: none,
    onOpenSettings: none,
    getPreferences: () => Promise.resolve(undefined),
    setTheme: () => Promise.resolve(undefined),
  };
  const nativeOpen = window.open.bind(window);
  window.open = (address, ...rest) => {
    const href = address === undefined ? '' : outside(address);
    if (href) {
      send(href);
      return null;
    }
    return nativeOpen(address, ...rest);
  };
  document.addEventListener('click', (event) => {
    if (event.defaultPrevented || event.button > 1) return;
    const a = event.target instanceof Element ? event.target.closest('a[href]') : null;
    if (!a || a.hasAttribute('download')) return;
    const href = outside(a.href);
    if (!href) return;
    event.preventDefault();
    send(href);
  }, true);
})();
`

// openRequests are the pages to open on the account's device; the client
// sends them on (client.go). Full: the request is dropped.
var openRequests = make(chan string, 4)

// upstreamHandler is the proxy with the bridge for sign-ins.
func upstreamHandler(target *url.URL, host, bearer string) http.Handler {
	proxy := upstreamProxy(target, host, bearer)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case shimPath:
			h := w.Header()
			h.Set("Content-Type", "text/javascript; charset=utf-8")
			h.Set("Cache-Control", "no-store")
			h.Set("X-Content-Type-Options", "nosniff")
			_, _ = io.WriteString(w, shimScript)
		case openPath:
			// Only the page itself: same origin, POST.
			if r.Method != http.MethodPost || r.Header.Get("Origin") != "https://"+host {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			body, err := io.ReadAll(io.LimitReader(r.Body, 4097))
			address, ok := proto.OpenURL(strings.TrimSpace(string(body)))
			if err != nil || !ok {
				http.Error(w, "only https addresses", http.StatusBadRequest)
				return
			}
			select {
			case openRequests <- address:
			default:
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			proxy.ServeHTTP(w, r)
		}
	})
}

// injectShim puts the bridge's script into an HTML page of the app, first
// thing in <head>.
func injectShim(res *http.Response) error {
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") || res.Header.Get("Content-Encoding") != "" {
		return nil
	}
	page, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	res.Body.Close()
	if err != nil {
		return err
	}
	tag := []byte(`<script src="` + shimPath + `"></script>`)
	// After <head …>, else after the doctype (a script before it would put
	// the page into quirks mode), else first.
	at := 0
	start := bytes.ToLower(page[:min(len(page), 4096)])
	for _, mark := range [][]byte{[]byte("<head"), []byte("<!doctype")} {
		if i := bytes.Index(start, mark); i >= 0 {
			if j := bytes.IndexByte(page[i:], '>'); j >= 0 {
				at = i + j + 1
				break
			}
		}
	}
	page = append(page[:at:at], append(tag, page[at:]...)...)
	res.Body = io.NopCloser(bytes.NewReader(page))
	res.ContentLength = int64(len(page))
	res.Header.Set("Content-Length", strconv.Itoa(len(page)))
	return nil
}

// upstreamProxy forwards to the app with its token and its public name.
func upstreamProxy(target *url.URL, host, bearer string) http.Handler {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = host
			r.Out.Header.Set("Authorization", "Bearer "+bearer)
			// Uncompressed pages, so the bridge can go into them (the
			// transport asks for gzip itself and unpacks it).
			r.Out.Header.Del("Accept-Encoding")
		},
		ModifyResponse: injectShim,
		// Server-sent events and streamed answers go on at once.
		FlushInterval: -1,
		ErrorLog:      log.New(log.Writer(), "titanos-viewer: upstream: ", log.LstdFlags),
	}
}

// selfCertificate makes a key and a certificate for the name, valid for
// the life of the container; pin is the base64 SHA-256 of its public key.
func selfCertificate(name string) (tls.Certificate, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, "", err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: name},
		DNSNames:     []string{name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(400 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	sum := sha256.Sum256(spki)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, base64.StdEncoding.EncodeToString(sum[:]), nil
}

// startUpstream listens on 127.0.0.1 and returns the address, the pin of
// its key and the host rule for Chromium.
func startUpstream(ctx context.Context, c config) (pin, rule string, err error) {
	target, err := url.Parse(c.Upstream)
	if err != nil {
		return "", "", err
	}
	name := c.UpstreamHost
	if h, _, err := net.SplitHostPort(name); err == nil {
		name = h
	}
	cert, pin, err := selfCertificate(name)
	if err != nil {
		return "", "", err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", err
	}
	srv := &http.Server{
		Handler:           upstreamHandler(target, c.UpstreamHost, c.UpstreamBearer),
		ReadHeaderTimeout: 10 * time.Second,
		// HTTP/1.1 only: WebSocket stays an Upgrade the proxy passes on
		// (no WebSocket over HTTP/2).
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}},
	}
	go func() {
		if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("upstream: %v", err)
		}
	}()
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	// Only this name goes to the listener; Chromium resolves nothing else
	// (the policy allows only this origin, the network has no way out).
	return pin, fmt.Sprintf("MAP %s %s", name, ln.Addr().String()), nil
}
