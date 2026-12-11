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
	"net/netip"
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
	// Kind: "ip" (home network), "tailscale" (the NAS's address in the
	// tailnet), "netbird", "tailnet" (its name in the tailnet, with
	// Tailscale's certificate) or "domain" (a name of Let's Encrypt).
	Kind string `json:"kind"`
	// Trusted: the certificate for it is one Windows trusts already (Let's
	// Encrypt through Tailscale or an own domain); for addresses it is the
	// one of TitanOS's authority, installed once.
	Trusted bool `json:"trusted"`
}

// interfaceIPv4 is the IPv4 address of an interface ("" none).
var interfaceIPv4 = func(name string) netip.Addr {
	iface, err := net.InterfaceByName(name)
	if err != nil || iface.Flags&net.FlagUp == 0 {
		return netip.Addr{}
	}
	addrs, _ := iface.Addrs()
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok {
			if addr, ok := netip.AddrFromSlice(ipnet.IP); ok && addr.Unmap().Is4() {
				return addr.Unmap()
			}
		}
	}
	return netip.Addr{}
}

// primaryAddr is the NAS's address in the home network.
var primaryAddr = func() netip.Addr {
	addr, _ := netip.ParseAddr(primaryIPv4())
	return addr
}

// DesktopAddresses lists the addresses of NodDesktopPort for the app,
// best first: the address the person reached TitanOS with (when it is
// the NAS's in the home network or a VPN), the NAS's address in the home
// network, its address in Tailscale and NetBird, then names with a
// certificate Windows trusts without anything installed (Tailscale's name
// of the NAS, Let's Encrypt). tailnet and domains are those names;
// wildcards are left out.
//
// opened is the name the person reached TitanOS by: when it is one of
// those trusted names, it goes first (it works on that device already).
func DesktopAddresses(opened string, local netip.Addr, port int, tailnet, domains []string) []DesktopAddress {
	out := []DesktopAddress{}
	seen := map[string]bool{}
	add := func(host, kind string, trusted bool) {
		u := "https://" + net.JoinHostPort(host, strconv.Itoa(port))
		if host == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, DesktopAddress{URL: u, Kind: kind, Trusted: trusted})
	}
	ts, nb := interfaceIPv4("tailscale0"), interfaceIPv4("wt0")
	kindOf := func(a netip.Addr) string {
		switch {
		case ts.IsValid() && a == ts:
			return "tailscale"
		case nb.IsValid() && a == nb:
			return "netbird"
		case cgnat.Contains(a):
			return "tailscale"
		}
		return "ip"
	}
	ipv4 := func(a netip.Addr) string {
		if a = a.Unmap(); !a.Is4() || a.IsLoopback() || !(a.IsPrivate() || cgnat.Contains(a)) {
			return ""
		}
		return a.String()
	}
	opened = hostOnly(opened)
	for _, list := range []struct {
		names []string
		kind  string
	}{{tailnet, "tailnet"}, {domains, "domain"}} {
		for _, name := range list.names {
			if opened != "" && strings.EqualFold(name, opened) {
				add(opened, list.kind, true)
			}
		}
	}
	add(ipv4(local), kindOf(local.Unmap()), false)
	add(ipv4(primaryAddr()), "ip", false)
	add(ipv4(ts), "tailscale", false)
	add(ipv4(nb), "netbird", false)
	for _, name := range tailnet {
		if !strings.Contains(name, "*") {
			add(strings.ToLower(name), "tailnet", true)
		}
	}
	for _, name := range domains {
		if !strings.Contains(name, "*") {
			add(strings.ToLower(name), "domain", true)
		}
	}
	return out
}

// cgnat is the shared address space Tailscale's addresses come from.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")
