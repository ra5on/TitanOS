package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/ra5on/TitanOS/backend/internal/appproxy"
	"github.com/ra5on/TitanOS/backend/internal/nod"
)

// Nod's desktop app (2.01, owner 10.12.2026; nod/desktop.go, docs/NOD.md
// "Desktop-App"): the account itself switches the access of the app on or
// off, renews its key and reads address and key to copy. Only the account
// itself, only from a browser session of TitanOS (not in publicRoutes, not
// over MCP); no administrator sees another account's key.

// nodDesktopOut is what the page needs: the access and what the guide
// names (the NAS's address for a hosts line, whether the certificate
// authority can be downloaded).
func (s *Server) nodDesktopOut(info nod.DesktopInfo) map[string]any {
	out := map[string]any{"nod": info.Nod, "enabled": info.Enabled}
	if info.Address != "" {
		out["address"], out["host"] = info.Address, info.Host
		out["local"] = strings.HasSuffix(info.Host, ".local")
	}
	if info.Enabled {
		out["key"] = info.Key
		out["since"] = info.Since
	}
	if ip := appproxy.PrimaryIPv4(); ip != "" {
		out["ip"] = ip
	}
	ca := false
	if s.opts.Certificate != nil {
		_, ca = s.opts.Certificate.CAInfo()
	}
	out["ca"] = ca
	return out
}

// handleNodDesktop is GET/PUT /api/v1/nod/desktop ({enabled}).
func (s *Server) handleNodDesktop(w http.ResponseWriter, r *http.Request) {
	m := s.opts.Nod
	if m == nil {
		writeError(w, http.StatusNotFound, "nod_unavailable", "Nod is not available")
		return
	}
	user := currentUser(r).Name
	if r.Method != http.MethodPut {
		writeJSON(w, http.StatusOK, s.nodDesktopOut(m.Desktop(user)))
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "enabled is required")
		return
	}
	info, err := m.SetDesktop(user, *in.Enabled)
	if err != nil {
		nodDesktopError(w, err)
		return
	}
	slog.Info("Nod desktop access set", "user", user, "enabled", *in.Enabled, "ip", remoteIP(r))
	writeJSON(w, http.StatusOK, s.nodDesktopOut(info))
}

// handleNodDesktopRenew is POST /api/v1/nod/desktop/renew: a new key, the
// old one stops at once.
func (s *Server) handleNodDesktopRenew(w http.ResponseWriter, r *http.Request) {
	m := s.opts.Nod
	if m == nil {
		writeError(w, http.StatusNotFound, "nod_unavailable", "Nod is not available")
		return
	}
	user := currentUser(r).Name
	info, err := m.RenewDesktop(user)
	if err != nil {
		nodDesktopError(w, err)
		return
	}
	slog.Info("Nod desktop key renewed", "user", user, "ip", remoteIP(r))
	writeJSON(w, http.StatusOK, s.nodDesktopOut(info))
}

func nodDesktopError(w http.ResponseWriter, err error) {
	if errors.Is(err, nod.ErrDesktopOff) {
		writeError(w, http.StatusConflict, "nod_desktop_off", "the desktop access is off")
		return
	}
	nodError(w, err)
}
