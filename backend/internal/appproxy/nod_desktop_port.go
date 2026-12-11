package appproxy

// Nod's desktop app on a port of its own (2.02, owner 11.12.2026: "Die
// Adresse um sich von Windows mit Nod zu verbinden ist Schrott: Could not
// reach your server (ENOTFOUND)"). Under the Nod's name the app needs DNS
// for nod-<id>.<name>, which Windows does not have. On this port the
// address is https://<IP of the NAS>:<port>: no name to resolve. The
// certificate is the one of the web UI for that address (TitanOS's
// authority with the address in it, or Tailscale's or Let's Encrypt's for
// their names), the same as on port 443.
//
// What decides which Nod answers is the desktop key alone: the request
// must bring "Authorization: Bearer <key>" of an account whose desktop
// access is on; the key is compared with every key in constant time, the
// account must not be locked and must still own the Nod, wrong keys count
// per address (auth.Limiter, 429 with Retry-After). Without a key the port
// answers 401 and nothing else: no page of TitanOS, no MCP, no callback.
// Nod itself only takes the Host and Origin it was started with
// (NOD_PUBLIC_URL, Nod src/server/access.ts), so both are set to the
// Nod's name here, and a Location back to the name is turned into the
// address the app uses (else its window would leave its server and stop
// sending the key, Nod desktop/main/main.mjs trustedAppURL).

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
)

// NodDesktopPort is the port of Nod's desktop app on the NAS's addresses.
const NodDesktopPort = 8753

// DesktopOn tells whether any account has the desktop access of its Nod
// on; only then does titand listen on NodDesktopPort.
func (m *Manager) DesktopOn() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for app, p := range m.personal {
		if _, ok := m.personalRoutes[app]; ok && p.DesktopKey != "" && !p.Strict {
			return true
		}
	}
	return false
}

// desktopByKey finds the Nod a desktop key belongs to. Every key is
// compared, in constant time, whatever matched before.
func (m *Manager) desktopByKey(key string) (string, Personal, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var (
		app   string
		found Personal
		ok    bool
	)
	for name, p := range m.personal {
		if _, routed := m.personalRoutes[name]; !routed || p.DesktopKey == "" || p.Strict {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(key), []byte(p.DesktopKey)) == 1 {
			app, found, ok = name, p, true
		}
	}
	return app, found, ok
}

// DesktopHandler answers NodDesktopPort.
func (m *Manager) DesktopHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		// Like the Nod's name: through the firewall's "apps", and only
		// from the home network, Tailscale or NetBird.
		if m.Gate != nil && !m.Gate(r.RemoteAddr, true) {
			http.Error(w, "The firewall of this NAS does not let your network reach this app.", http.StatusForbidden)
			return
		}
		if !fromLocal(r.RemoteAddr) {
			http.Error(w, "This app is not reachable from your network.", http.StatusForbidden)
			return
		}
		key := bearer(r)
		if key == "" {
			http.Error(w, "This address is for Nod's desktop app only. Enter it there with your desktop key.", http.StatusUnauthorized)
			return
		}
		limiter := m.desktopLimiter()
		client := "nod-desktop:" + r.RemoteAddr
		if addr, ok := remoteIP(r.RemoteAddr); ok {
			client = "nod-desktop:" + addr.String()
		}
		if wait := limiter.RetryAfter(client); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			http.Error(w, "Too many wrong desktop keys. Try again later.", http.StatusTooManyRequests)
			return
		}
		app, p, ok := m.desktopByKey(key)
		if !ok {
			limiter.Fail(client)
			slog.Warn("app proxy: wrong key of Nod's desktop app", "port", NodDesktopPort, "ip", strings.TrimPrefix(client, "nod-desktop:"))
			http.Error(w, "This desktop key is not valid.", http.StatusUnauthorized)
			return
		}
		allower, _ := m.Access.(personalAllower)
		if allower == nil || !allower.Allows(p.Owner, app) {
			http.Error(w, "This desktop key is not valid.", http.StatusUnauthorized)
			return
		}
		limiter.Reset(client)
		routeKey := "app:" + app
		route, routed := m.routeByKey(routeKey)
		name := strings.TrimPrefix(m.URL(app), "https://")
		if !routed || name == "" {
			http.Error(w, "Nod is not available right now.", http.StatusServiceUnavailable)
			return
		}
		// The address the app uses, as its window's origin.
		own := "https://" + r.Host
		in := r.Clone(context.WithValue(r.Context(), desktopRequest{}, true))
		in.Host = name
		if origin := in.Header.Get("Origin"); origin != "" {
			if !strings.EqualFold(origin, own) {
				http.Error(w, "This origin is not permitted.", http.StatusForbidden)
				return
			}
			in.Header.Set("Origin", "https://"+name)
		}
		in.Header.Del("Referer")
		for _, h := range []string{"Tailscale-User-Login", "Tailscale-User-Name", "Tailscale-User-Profile-Pic", "Tailscale-App-Capabilities"} {
			in.Header.Del(h)
		}
		in.Header.Set("Authorization", "Bearer "+p.Bearer)
		m.handlerFor(routeKey, route).proxy.ServeHTTP(&desktopWriter{ResponseWriter: w, from: "https://" + name, to: own}, in)
	})
}

// desktopWriter turns a Location to the Nod's name into the address the
// desktop app uses.
type desktopWriter struct {
	http.ResponseWriter
	from, to string
	wrote    bool
}

func (d *desktopWriter) WriteHeader(code int) {
	if !d.wrote && code >= 200 {
		d.wrote = true
		d.location()
	}
	d.ResponseWriter.WriteHeader(code)
}

func (d *desktopWriter) location() {
	h := d.ResponseWriter.Header()
	if loc := h.Get("Location"); loc != "" {
		if rest, ok := cutOrigin(loc, d.from); ok {
			h.Set("Location", d.to+rest)
		}
	}
}

func (d *desktopWriter) Write(b []byte) (int, error) {
	if !d.wrote {
		d.WriteHeader(http.StatusOK)
	}
	return d.ResponseWriter.Write(b)
}

// Unwrap lets the reverse proxy flush streams (server-sent events) and
// take over upgraded connections.
func (d *desktopWriter) Unwrap() http.ResponseWriter { return d.ResponseWriter }

// cutOrigin is what follows an origin in an address ("" for the origin
// itself), when the address starts with exactly that origin.
func cutOrigin(loc, origin string) (string, bool) {
	if len(loc) < len(origin) || !strings.EqualFold(loc[:len(origin)], origin) {
		return "", false
	}
	rest := loc[len(origin):]
	if rest == "" || strings.HasPrefix(rest, "/") || strings.HasPrefix(rest, "?") || strings.HasPrefix(rest, "#") {
		return rest, true
	}
	return "", false
}

// DesktopAddress is one address to enter as "Server address" in Nod's
// desktop app.
type DesktopAddress struct {
	URL string `json:"url"`
	// Kind: "tailnet" (the NAS's name in the tailnet, with Tailscale's
	// certificate; 2.03 the only kind offered).
	Kind string `json:"kind"`
	// Trusted: the certificate for it is one Windows trusts already.
	Trusted bool `json:"trusted"`
}

// DesktopAddresses lists the addresses of NodDesktopPort for the app
// (2.03, owner 11.12.2026: "Verbindung zum PC per IP ging nicht, nur per
// Tailscale, sollten wir dann auch nur anzeigen"): only the NAS's names in
// the tailnet that Tailscale's certificate covers (titand serves it there
// by SNI, tlscert.Manager.GetCertificate), so the app connects without
// installing anything; wildcards are left out. Addresses in the home
// network, Tailscale's and NetBird's addresses and own domains are not
// offered any more (the port still answers them).
func DesktopAddresses(port int, tailnet []string) []DesktopAddress {
	out := []DesktopAddress{}
	seen := map[string]bool{}
	for _, name := range tailnet {
		name = strings.ToLower(strings.TrimSuffix(name, "."))
		if name == "" || strings.Contains(name, "*") || !strings.HasSuffix(name, ".ts.net") {
			continue
		}
		u := "https://" + net.JoinHostPort(name, strconv.Itoa(port))
		if !seen[u] {
			seen[u] = true
			out = append(out, DesktopAddress{URL: u, Kind: "tailnet", Trusted: true})
		}
	}
	return out
}
