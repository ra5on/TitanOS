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
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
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

// upstreamProxy forwards to the app with its token and its public name.
func upstreamProxy(target *url.URL, host, bearer string) http.Handler {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = host
			r.Out.Header.Set("Authorization", "Bearer "+bearer)
		},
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
		Handler:           upstreamProxy(target, c.UpstreamHost, c.UpstreamBearer),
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
