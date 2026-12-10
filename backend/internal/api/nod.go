package api

import (
	"errors"
	"net/http"

	"github.com/ra5on/TitanOS/backend/internal/nod"
)

// Nod je Konto (PLAN §149, docs/NOD.md): an administrator gives an account
// its own Nod in the account's settings; the account opens it from its
// dock. The routes are for the web UI only (not in publicRoutes, not in
// the tool catalog of MCP or the Agent).

func (s *Server) registerNod(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/nod", s.requireAdmin(s.handleNod))
	mux.HandleFunc("POST /api/v1/nod/update", s.requireAdmin(s.handleNodUpdate))
	mux.HandleFunc("GET /api/v1/users/{name}/nod", s.requireAdmin(s.handleUserNod))
	mux.HandleFunc("PUT /api/v1/users/{name}/nod", s.requireAdmin(s.handleUserNodSet))
	mux.HandleFunc("POST /api/v1/users/{name}/nod/retry", s.requireAdmin(s.handleUserNodRetry))
	mux.HandleFunc("GET /api/v1/nod/mine", s.requireUser(s.handleNodMine))
	// Rights of Nod (1.98, nod_rights.go): the administrator's ceilings
	// and the person's choices, only from a browser session of TitanOS.
	g := s.guards()
	mux.HandleFunc("GET /api/v1/users/{name}/nod/rights", g.admin(g.clusterLocal(g.browserOnly(s.handleUserNodRights))))
	mux.HandleFunc("PUT /api/v1/users/{name}/nod/rights", g.admin(g.clusterLocal(g.browserOnly(kyceFromTitanOS(s.handleUserNodRights)))))
	person := func(h http.HandlerFunc) http.HandlerFunc {
		return g.user(g.clusterLocal(g.browserOnly(kyceFromTitanOS(h))))
	}
	mux.HandleFunc("GET /api/v1/nod/rights", person(s.handleNodRightsMine))
	mux.HandleFunc("PUT /api/v1/nod/rights", person(s.handleNodRightsMine))
}

// wireNod hands the manager what only the server has: the API tokens of
// the accounts and the MCP answer on a Nod's own name.
func (s *Server) wireNod() {
	m := s.opts.Nod
	if m == nil {
		return
	}
	m.Token = func(name string) (string, string, error) {
		user, ok := s.opts.Users.Get(name)
		if !ok {
			return "", "", nod.ErrNoAccount
		}
		// 1.98 (owner 10.12.2026): the scopes follow the rights of Nod
		// (nod_rights.go), administrators' areas included; every call is
		// checked against those rights again and asks the person where
		// they say ask. The token works only at the MCP server, never on
		// the REST API.
		token, plain, err := s.tokens.CreateAgent(user, "Nod", "nod", s.nodScopes(user))
		return token.ID, plain, err
	}
	m.Revoke = func(name, id string) {
		_ = s.tokens.Revoke(name, id)
	}
	m.TokenValid = func(name, id string) bool {
		user, ok := s.opts.Users.Get(name)
		if !ok {
			return false
		}
		for _, token := range s.tokens.List(user) {
			if token.ID == id {
				// A token of a Nod before 1.98 has no agent mark and
				// fixed scopes: it is replaced.
				return token.MCPOnly && token.Agent == "nod"
			}
		}
		return false
	}
	if s.opts.AppProxy != nil {
		s.opts.AppProxy.PersonalMCP = s.nodMCP
	}
}

// nodMCP answers TitanOS's MCP on a Nod's name: only a token of the
// account the Nod belongs to.
func (s *Server) nodMCP(w http.ResponseWriter, r *http.Request, owner string) {
	if _, user, failed := s.tokensArea().tokenAccount(r.Header.Get("Authorization")); failed == nil && user.Name != owner {
		writeError(w, http.StatusForbidden, "token_account", "this name takes only tokens of its account")
		return
	}
	s.handleMCP(w, r)
}

func nodError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, nod.ErrNotReady):
		writeError(w, http.StatusConflict, "nod_not_ready", "this release has no Nod images yet")
	case errors.Is(err, nod.ErrNoDocker):
		writeError(w, http.StatusConflict, "nod_no_docker", "Docker must run for Nod")
	case errors.Is(err, nod.ErrNoProxy):
		writeError(w, http.StatusConflict, "nod_no_proxy", "the HTTPS names for apps must be on for Nod")
	case errors.Is(err, nod.ErrExists):
		writeError(w, http.StatusConflict, "nod_exists", "the account has a Nod")
	case errors.Is(err, nod.ErrUnknown):
		writeError(w, http.StatusNotFound, "nod_unknown", "the account has no Nod")
	case errors.Is(err, nod.ErrModel):
		writeError(w, http.StatusBadRequest, "nod_model", "invalid model setting")
	case errors.Is(err, nod.ErrBusy):
		writeError(w, http.StatusConflict, "nod_busy", "a Nod is being changed")
	case errors.Is(err, nod.ErrMemory):
		writeError(w, http.StatusConflict, "nod_memory", "not enough free memory for one more Nod (1 GB)")
	case errors.Is(err, nod.ErrDisk):
		writeError(w, http.StatusConflict, "nod_disk", "not enough free space on Docker's volume for one more Nod")
	case errors.Is(err, nod.ErrNoAccount):
		writeError(w, http.StatusNotFound, "not_found", "no such account")
	default:
		writeError(w, http.StatusServiceUnavailable, "nod_unavailable", err.Error())
	}
}

// nodReady is what an administrator needs to know before switching Nod on.
func (s *Server) nodReady(r *http.Request) map[string]any {
	m := s.opts.Nod
	v := nod.Pinned()
	if m != nil {
		v = m.Pinned()
	}
	out := map[string]any{"ready": v.Ready(), "version": v.Version, "tag": v.Tag, "mcp": s.mcpSettings().Enabled}
	out["available"] = m != nil
	if m == nil {
		return out
	}
	out["docker"] = m.DockerRoot() != ""
	proxy := false
	if s.opts.AppProxy != nil {
		proxy = !s.opts.AppProxy.Settings().Off
	}
	out["proxy"] = proxy
	if network, host, ok := m.Engine.Ollama(r.Context()); ok {
		out["ollama"] = map[string]string{"network": network, "host": host}
	}
	return out
}

func (s *Server) handleNod(w http.ResponseWriter, r *http.Request) {
	out := s.nodReady(r)
	accounts := []nod.Status{}
	if s.opts.Nod != nil {
		accounts = s.opts.Nod.List(r.Context(), true)
	}
	out["accounts"] = accounts
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleNodUpdate(w http.ResponseWriter, r *http.Request) {
	if s.opts.Nod == nil {
		writeError(w, http.StatusNotFound, "nod_unavailable", "Nod is not available")
		return
	}
	if err := s.opts.Nod.Update(); err != nil {
		nodError(w, err)
		return
	}
	s.handleNod(w, r)
}

func (s *Server) handleUserNod(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, ok := s.opts.Users.Get(name); !ok {
		writeError(w, http.StatusNotFound, "not_found", "no such account")
		return
	}
	out := s.nodReady(r)
	if s.opts.Nod != nil {
		if status, ok := s.opts.Nod.Status(r.Context(), name, true); ok {
			out["nod"] = status
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleUserNodSet switches an account's Nod on ({enabled: true, model,
// enableMCP}) or off ({enabled: false, purge}).
func (s *Server) handleUserNodSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled   bool      `json:"enabled"`
		Model     nod.Model `json:"model"`
		EnableMCP bool      `json:"enableMCP"`
		Purge     bool      `json:"purge"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	name := r.PathValue("name")
	user, ok := s.opts.Users.Get(name)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "no such account")
		return
	}
	m := s.opts.Nod
	if m == nil {
		writeError(w, http.StatusNotFound, "nod_unavailable", "Nod is not available")
		return
	}
	if !in.Enabled {
		if err := m.Disable(name, in.Purge); err != nil {
			nodError(w, err)
			return
		}
		s.handleUserNod(w, r)
		return
	}
	if user.Disabled {
		writeError(w, http.StatusConflict, "account_locked", "a locked account gets no Nod")
		return
	}
	if err := m.Ready(); err != nil {
		nodError(w, err)
		return
	}
	if s.opts.AppProxy == nil || s.opts.AppProxy.Settings().Off {
		nodError(w, nod.ErrNoProxy)
		return
	}
	// Nod reaches the NAS through TitanOS's MCP server: switched on here
	// only when the administrator said so in the dialog, and only once
	// the Nod could be switched on (its setup comes minutes later).
	mcpOff := !s.mcpSettings().Enabled
	if mcpOff && !in.EnableMCP {
		writeError(w, http.StatusConflict, "nod_mcp_off", "Nod needs the MCP server")
		return
	}
	if err := m.Enable(name, in.Model); err != nil {
		nodError(w, err)
		return
	}
	if mcpOff {
		if err := s.setMCPEnabled(true); err != nil {
			writeError(w, http.StatusServiceUnavailable, "config_unavailable", err.Error())
			return
		}
	}
	s.handleUserNod(w, r)
}

// handleUserNodRetry starts a failed Nod again at once.
func (s *Server) handleUserNodRetry(w http.ResponseWriter, r *http.Request) {
	if s.opts.Nod == nil {
		writeError(w, http.StatusNotFound, "nod_unavailable", "Nod is not available")
		return
	}
	if err := s.opts.Nod.Retry(r.PathValue("name")); err != nil {
		nodError(w, err)
		return
	}
	s.handleUserNod(w, r)
}

// handleNodMine is the account's own Nod, for its dock: {nod: {state,
// app, url}} or no nod.
func (s *Server) handleNodMine(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	if s.opts.Nod != nil {
		if status, ok := s.opts.Nod.Status(r.Context(), currentUser(r).Name, false); ok {
			// 1.80: url exactly while the desktop lists it (also starting).
			url := ""
			if a, listed := nodApp(status); listed {
				url = a.URL
			}
			out["nod"] = map[string]any{"state": status.State, "app": status.App, "url": url, "model": status.Model.Kind}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// setMCPEnabled switches the MCP server on or off, its tools unchanged.
func (s *Server) setMCPEnabled(on bool) error {
	m := &s.mcp
	m.mu.Lock()
	defer m.mu.Unlock()
	s.mcpLoadLocked()
	next := mcpSettings{Enabled: on, Tools: m.settings.Tools}
	if err := s.toolEnv().store.WriteJSON(mcpSettingsFile, next); err != nil {
		return err
	}
	m.settings, m.loaded = next, true
	return nil
}

// nodForgetUser takes a deleted account's Nod with its data.
func (s *Server) nodForgetUser(name string) {
	if s.opts.Nod != nil {
		s.opts.Nod.Forget(name)
	}
}

// nodMine is the account's own Nod for its desktop: running, or coming up
// (1.80: the dock keeps it as "starting"; nodApp in app_access.go).
func (s *Server) nodMine(r *http.Request) (dockerApp, bool) {
	if s.opts.Nod == nil {
		return dockerApp{}, false
	}
	status, ok := s.opts.Nod.Status(r.Context(), currentUser(r).Name, false)
	if !ok {
		return dockerApp{}, false
	}
	return nodApp(status)
}
