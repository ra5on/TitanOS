package main

import (
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
)

// nodDesktopPort is the port of Nod's desktop app (2.02, owner 11.12.2026,
// appproxy.DesktopHandler, docs/NOD.md "Desktop-App"): https://<IP of the
// NAS>:8753 needs no name Windows would have to resolve. titand listens
// on it only while some account has the desktop access of its Nod on; off
// by default, closed again when the last one switches it off.
type nodDesktopPort struct {
	addr    string
	handler http.Handler
	tls     *tls.Config

	mu  sync.Mutex
	srv *http.Server
	err string
}

// Set opens (on) or closes the port. A port that could not be opened is
// tried again with the next call.
func (p *nodDesktopPort) Set(on bool) {
	if p == nil || p.addr == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case on && p.srv == nil:
		ln, err := net.Listen("tcp", p.addr)
		if err != nil {
			if p.err == "" {
				slog.Warn("port of Nod's desktop app not open", "addr", p.addr, "err", err)
			}
			p.err = err.Error()
			return
		}
		p.err = ""
		srv := newServer(p.addr, p.handler)
		srv.TLSConfig = p.tls
		p.srv = srv
		go func() {
			if err := srv.Serve(tls.NewListener(ln, p.tls)); err != nil && err != http.ErrServerClosed {
				slog.Warn("port of Nod's desktop app closed", "addr", p.addr, "err", err)
			}
		}()
		slog.Info("port of Nod's desktop app open", "addr", p.addr)
	case !on && p.srv != nil:
		_ = p.srv.Close()
		p.srv, p.err = nil, ""
		slog.Info("port of Nod's desktop app closed", "addr", p.addr)
	}
}

// Status is the port number, whether titand listens and why not.
func (p *nodDesktopPort) Status() (port int, open bool, problem string) {
	if p == nil || p.addr == "" {
		return 0, false, ""
	}
	_, text, _ := net.SplitHostPort(p.addr)
	port, _ = strconv.Atoi(text)
	p.mu.Lock()
	defer p.mu.Unlock()
	return port, p.srv != nil, p.err
}

// Close closes the port at shutdown.
func (p *nodDesktopPort) Close() { p.Set(false) }

// wireNodDesktop makes the port; nothing listens yet.
func (w *titand) wireNodDesktop() {
	if w.opts.dev || w.opts.nodDesktopAddr == "" || w.certs == nil || w.routes == nil {
		return
	}
	w.nodDesktop = &nodDesktopPort{
		addr:    w.opts.nodDesktopAddr,
		handler: w.routes.DesktopHandler(),
		tls: &tls.Config{
			// The certificate of the web UI for the address or name asked:
			// TitanOS's authority with the address in it, Tailscale's or
			// Let's Encrypt's for their names.
			GetCertificate: w.certs.GetCertificate,
			MinVersion:     tls.VersionTLS12,
		},
	}
}

// nodDesktopPortNumber is the port of the -nod-desktop address, 0 none.
func nodDesktopPortNumber(opts options) int {
	if opts.dev || opts.nodDesktopAddr == "" {
		return 0
	}
	_, p, err := net.SplitHostPort(opts.nodDesktopAddr)
	if err != nil {
		return 0
	}
	port, _ := strconv.Atoi(p)
	return port
}

// nodDesktopStatus is the state of the port for the API; asking also
// tries again to open a port that was busy before.
func (w *titand) nodDesktopStatus() func() (int, bool, string) {
	if w.nodDesktop == nil {
		return nil
	}
	return func() (int, bool, string) {
		w.nodDesktop.Set(w.routes.DesktopOn())
		return w.nodDesktop.Status()
	}
}
