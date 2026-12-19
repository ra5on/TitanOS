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
//
// 2.02: addresses are the ones of the desktop app's own port (owner
// 11.12.2026: the name needed DNS Windows does not have), best first:
// the NAS's address the person reached TitanOS with, its address in the
// home network, in Tailscale and NetBird, then names whose certificate
// Windows trusts without anything installed (appproxy.DesktopAddresses).
// The name of the Nod stays as "address" for older pages.
//
// 2.03 (owner 11.12.2026): only Tailscale's name of the NAS with Tailscale's
// certificate is offered; "tailscale" tells the page why there is none
// ("missing": no Tailscale on the NAS or not connected, "https": its HTTPS
// certificate is off or not there yet, "ok").
func (s *Server) nodDesktopOut(r *http.Request, info nod.DesktopInfo) map[string]any {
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
	if s.opts.NodDesktopPort != nil {
		if port, open, problem := s.opts.NodDesktopPort(); port > 0 {
			out["port"], out["portOpen"] = port, open
			if problem != "" {
				out["portProblem"] = problem
			}
			var tailnet []string
			if s.opts.Certificate != nil {
				tailnet, _ = s.opts.Certificate.TrustedNames()
			}
			out["addresses"] = appproxy.DesktopAddresses(port, tailnet)
			out["tailscale"] = s.nodDesktopTailscale()
		}
	}
	return out
}

// nodDesktopTailscale is the state of Tailscale for the desktop app.
func (s *Server) nodDesktopTailscale() map[string]any {
	out := map[string]any{"state": "missing"}
	if s.opts.Tailscale == nil {
		return out
	}
	st := s.opts.Tailscale.Status()
	if st.Name != "" {
		out["name"] = st.Name
	}
	switch {
	case !st.Active || st.State != "Running":
	case st.HTTPS.State != "ok":
		out["state"] = "https"
	default:
		out["state"] = "ok"
	}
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
		writeJSON(w, http.StatusOK, s.nodDesktopOut(r, m.Desktop(user)))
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
	writeJSON(w, http.StatusOK, s.nodDesktopOut(r, info))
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
	writeJSON(w, http.StatusOK, s.nodDesktopOut(r, info))
}

func nodDesktopError(w http.ResponseWriter, err error) {
	if errors.Is(err, nod.ErrDesktopOff) {
		writeError(w, http.StatusConflict, "nod_desktop_off", "the desktop access is off")
		return
	}
	nodError(w, err)
}
