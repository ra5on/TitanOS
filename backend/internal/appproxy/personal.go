package appproxy

// Names of one account (PLAN §149, Nod): titand gives an account's Nod a
// name of its own (nod-<id>), in RAM only like the automatic names. Unlike
// an app's name it is not guarded on page loads alone: every request –
// pages, fetch, WebSocket, server-sent events – needs the pass of exactly
// the account it belongs to, because the proxy hands the app that
// account's access token (Authorization: Bearer). Without the pass the
// request never reaches the app and the token never leaves titand. No
// owner or administrator of the NAS gets in (appaccess.Manager.Owner).

import (
	"maps"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
)

// Personal is what the proxy needs to know of an account's name.
type Personal struct {
	// Port is the app's port on 127.0.0.1.
	Port int
	// Bearer is the app's own access token, sent only with the owner's pass.
	Bearer string
	// Owner is the account the name belongs to.
	Owner string
	// Host is the app's address when it is not on 127.0.0.1: a Kyce
	// instance sits on an internal Docker network that publishes no port,
	// so the proxy dials its container address (docs/KYCE-APP.md, until 1.93).
	Host string
	// Strict leaves out what Nod needs and nothing else may have: no MCP
	// answer on the name and no sign-in callback without the pass, so
	// every request needs the owner's pass (Kyce).
	Strict bool
	// DesktopKey lets Nod's desktop app in with "Authorization: Bearer
	// <key>" while the account's desktop access is on ("" off; 2.01,
	// personal_desktop.go).
	DesktopKey string
}

// PersonalMCPPath is where a personal name answers TitanOS's MCP itself
// (nod.MCPPath): the app reaches the NAS there with a token of its owner,
// through the firewall's "apps" like every app, never through the app.
const PersonalMCPPath = "/.titanos/mcp"

// PersonalCallbackPath is where an app's sign-in comes back to Nod
// (Composio, after Google or Microsoft). It lands in the browser of the
// device that signed in, which has no pass for the name (owner 03.12.2026:
// "Ich muss mich connecten können", approved to let it through). Nod
// checks the one-time secret state there itself; only GET, only this
// path, and the name stays reachable from the home network only.
const PersonalCallbackPath = "/api/apps/callback"

// PersonalCallbackPaths are the sign-ins that come back to Nod in a tab of
// the person's browser without the pass (1.98: also a model provider's,
// e.g. OpenRouter; Nod checks its state and PKCE there).
var PersonalCallbackPaths = []string{PersonalCallbackPath, "/api/models/oauth/callback"}

// personalBridgePath is Nod's page for connecting an app through its
// broker (src/server/integration-browser-hosted.ts): Nod hands the address
// to openExternal, the person's browser opens it (GET) and the page posts
// its key to the same address (POST). Like the callbacks it opens on a
// device that may have no pass for the name (a phone that only used the
// remote view, 1.99); Nod lets it through without its token and checks
// the one-time capability in the path itself (32 random bytes, ten
// minutes, one attempt).
var personalBridgePath = regexp.MustCompile(`^/api/apps/connect/[A-Za-z0-9_-]{43}$`)

// personalBridge tells whether a request of a personal name is Nod's
// bridge page: GET or POST, exactly that path, no query. It goes to Nod
// without the pass and without the app's token (proxy.go).
func personalBridge(p Personal, r *http.Request) bool {
	return !p.Strict && r.URL.RawPath == "" && r.URL.RawQuery == "" &&
		(r.Method == http.MethodGet || r.Method == http.MethodPost) && personalBridgePath.MatchString(r.URL.Path)
}

// personalGatekeeper is the gate of personal names: the pass of a browser
// and the account it was made for (appaccess.Manager.AdmitUser).
type personalGatekeeper interface {
	AdmitUser(cookie, app string) (string, bool)
}

// SetPersonal sets the names of single accounts (app → port and token).
// An app of the same name in proxy.json or among the automatic names
// gives way. Only a change publishes the names anew.
func (m *Manager) SetPersonal(apps map[string]Personal) {
	m.mu.Lock()
	routes := map[string]Route{}
	for app, p := range apps {
		if !appRE.MatchString(app) || p.Port < 1 || p.Port > 65535 || p.Host == "" && slices.Contains(m.Reserved, p.Port) || p.Bearer == "" {
			continue
		}
		if p.Host != "" {
			// Only an address on this NAS's Docker networks, never a name.
			if addr, err := netip.ParseAddr(p.Host); err != nil || !addr.Is4() || !addr.IsPrivate() && !addr.IsLoopback() {
				continue
			}
		}
		routes[app] = Route{Enabled: true, Name: DNSLabel(app), Host: p.Host, Port: p.Port, LocalOnly: true}
	}
	same := maps.EqualFunc(routes, m.personalRoutes, func(a, b Route) bool { return a.Name == b.Name && a.Port == b.Port && a.Host == b.Host })
	m.personal = maps.Clone(apps)
	m.personalRoutes = routes
	if !same {
		m.proxies = map[string]*appHandler{}
		m.recomputeAuto()
	}
	m.mu.Unlock()
	if !same {
		m.changed()
	}
}

// personalFor returns the personal name of an app.
func (m *Manager) personalFor(app string) (Personal, bool) {
	if app == "" {
		return Personal{}, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if _, ok := m.personalRoutes[app]; !ok {
		return Personal{}, false
	}
	p, ok := m.personal[app]
	return p, ok
}

// personalGate lets a request of a personal name through only with a
// valid pass of its account, or (2.01) with the key of Nod's desktop app
// while that is on; it answers the others itself and returns nil. The
// request it returns may carry the mark of the desktop app.
func (m *Manager) personalGate(w http.ResponseWriter, r *http.Request, app string) *http.Request {
	p, _ := m.personalFor(app)
	if r.URL.Path == PersonalMCPPath && !p.Strict {
		if m.PersonalMCP == nil || p.Owner == "" {
			http.NotFound(w, r)
			return nil
		}
		in := r.Clone(r.Context())
		in.URL.Path, in.URL.RawPath = "/mcp", ""
		in.RequestURI = ""
		m.PersonalMCP(w, in, p.Owner)
		return nil
	}
	if !p.Strict && r.Method == http.MethodGet && slices.Contains(PersonalCallbackPaths, r.URL.Path) && r.URL.RawPath == "" {
		return r
	}
	gate, ok := m.Access.(personalGatekeeper)
	if m.Access == nil || !ok {
		http.Error(w, "This name is not available.", http.StatusForbidden)
		return nil
	}
	if r.URL.Path == EnterPath {
		m.enter(w, r, app)
		return nil
	}
	if cookie, err := r.Cookie(gateCookie); err == nil {
		if _, ok := gate.AdmitUser(cookie.Value, app); ok {
			return r
		}
	}
	if p.DesktopKey != "" && !p.Strict {
		if key := bearer(r); key != "" {
			return m.desktopGate(w, r, app, p, key)
		}
	}
	if pageLoad(r) {
		m.refuse(w, r, app)
		return nil
	}
	http.Error(w, "Sign in to TitanOS and open this app from there.", http.StatusForbidden)
	return nil
}
