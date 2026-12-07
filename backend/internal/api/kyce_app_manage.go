package api

// Managing the Kyce instances (docs/KYCE-APP.md "Instanz je Konto"):
// administrators install, start, stop and remove the instance of an
// account; every account stops and starts its own (the emergency stop).
// The routes are for TitanOS's own pages only: browser session, this
// node, not in publicRoutes, no MCP tool, and changes only from a page of
// TitanOS itself (kyceFromTitanOS), never from an instance's origin.

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/kyceapp"
)

// KyceManager installs and runs the instances (kyceapp.Manager; tests
// bring a fake).
type KyceManager interface {
	Ready() error
	List() []kyceapp.Status
	Status(account string) (kyceapp.Status, bool)
	Install(account string) error
	Start(account, by string) error
	Stop(account, by string) error
	Remove(account string) error
	Forget(account string)
	// Endpoint is titand's own way to the running instance (Home
	// Assistant's questions): base address and the proxy's secret.
	Endpoint(account string) (base, secret string, ok bool)
}

// kyceManageArea holds what the management routes need.
type kyceManageArea struct {
	kyce  KyceManager
	users *auth.Users
}

func (s *Server) kyceManageArea() kyceManageArea {
	return kyceManageArea{kyce: s.opts.KyceManage, users: s.opts.Users}
}

func (a kyceManageArea) register(mux *routeMux, g guards) {
	admin := func(h http.HandlerFunc) http.HandlerFunc {
		return g.admin(g.clusterLocal(g.browserOnly(kyceFromTitanOS(h))))
	}
	person := func(h http.HandlerFunc) http.HandlerFunc {
		return g.user(g.clusterLocal(g.browserOnly(kyceFromTitanOS(h))))
	}
	mux.HandleFunc("GET /api/v1/kyce-app/instances", admin(a.list))
	mux.HandleFunc("POST /api/v1/kyce-app/instances/{account}", admin(a.action))
	mux.HandleFunc("GET /api/v1/kyce-app/mine/instance", person(a.mine))
	mux.HandleFunc("POST /api/v1/kyce-app/mine/stop", person(a.mineStop))
	mux.HandleFunc("POST /api/v1/kyce-app/mine/start", person(a.mineStart))
}

func kyceManageError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, kyceapp.ErrNotReady):
		writeError(w, http.StatusConflict, "kyce_not_ready", "no pinned Kyce image in the official App Center source yet")
	case errors.Is(err, kyceapp.ErrNoDocker):
		writeError(w, http.StatusConflict, "kyce_no_docker", "Docker must run for Kyce")
	case errors.Is(err, kyceapp.ErrNoProxy):
		writeError(w, http.StatusConflict, "kyce_no_proxy", "the HTTPS names for apps must be on for Kyce")
	case errors.Is(err, kyceapp.ErrUnknown):
		writeError(w, http.StatusNotFound, "kyce_no_instance", "the account has no Kyce instance")
	case errors.Is(err, kyceapp.ErrBusy):
		writeError(w, http.StatusConflict, "kyce_busy", "the instance is being changed")
	case errors.Is(err, kyceapp.ErrMemory):
		writeError(w, http.StatusConflict, "kyce_memory", "not enough free memory for one more Kyce instance")
	case errors.Is(err, kyceapp.ErrDisk):
		writeError(w, http.StatusConflict, "kyce_disk", "not enough free disk space on the Docker volume for one more Kyce instance")
	case errors.Is(err, kyceapp.ErrLocked):
		writeError(w, http.StatusConflict, "account_locked", "the account is locked")
	case errors.Is(err, kyceapp.ErrAdminStop):
		writeError(w, http.StatusForbidden, "kyce_admin_stop", "an administrator stopped the instance")
	case errors.Is(err, kyceapp.ErrNoAccount):
		writeError(w, http.StatusNotFound, "user_not_found", "no such account")
	default:
		writeError(w, http.StatusServiceUnavailable, "kyce_unavailable", err.Error())
	}
}

func (a kyceManageArea) available(w http.ResponseWriter) bool {
	if a.kyce == nil {
		writeError(w, http.StatusServiceUnavailable, "kyce_unavailable", "Kyce instances are not available on this NAS")
		return false
	}
	return true
}

// list is GET /api/v1/kyce-app/instances: every instance with its state
// and whether new ones can be installed.
func (a kyceManageArea) list(w http.ResponseWriter, _ *http.Request) {
	out := map[string]any{"available": a.kyce != nil, "instances": []kyceapp.Status{}}
	if a.kyce != nil {
		out["instances"] = a.kyce.List()
		ready, reason := true, ""
		if err := a.kyce.Ready(); err != nil {
			ready = false
			switch {
			case errors.Is(err, kyceapp.ErrNotReady):
				reason = "kyce_not_ready"
			case errors.Is(err, kyceapp.ErrNoDocker):
				reason = "kyce_no_docker"
			case errors.Is(err, kyceapp.ErrNoProxy):
				reason = "kyce_no_proxy"
			default:
				reason = "kyce_unavailable"
			}
		}
		out["ready"] = ready
		if reason != "" {
			out["reason"] = reason
		}
	} else {
		out["ready"], out["reason"] = false, "kyce_unavailable"
	}
	writeJSON(w, http.StatusOK, out)
}

// action is POST /api/v1/kyce-app/instances/{account} with {action:
// install|start|stop|remove}. remove deletes the instance's data; the
// page confirms it with the plain dialog and sends the account's name
// itself as confirm (like deleteData of Docker apps), nobody types it.
func (a kyceManageArea) action(w http.ResponseWriter, r *http.Request) {
	if !a.available(w) {
		return
	}
	var in struct {
		Action  string `json:"action"`
		Confirm string `json:"confirm"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	name := r.PathValue("account")
	account, ok := a.users.Get(name)
	if !ok && in.Action != "remove" {
		writeError(w, http.StatusNotFound, "user_not_found", "no such account")
		return
	}
	// An administrator does not change the owner's instance (as the
	// ceilings in kyceAccountRoute).
	if ok && account.Role == auth.RoleOwner && currentUser(r).Role != auth.RoleOwner {
		writeError(w, http.StatusForbidden, "forbidden", "only an owner changes an owner")
		return
	}
	// The log names what was done to the instance, not only the account.
	switch in.Action {
	case "install", "start", "stop", "remove":
		noteTarget(r, "kyce "+in.Action)
	}
	var err error
	switch in.Action {
	case "install":
		err = a.kyce.Install(name)
	case "start":
		err = a.kyce.Start(name, kyceapp.ByAdmin)
	case "stop":
		err = a.kyce.Stop(name, kyceapp.ByAdmin)
	case "remove":
		if in.Confirm != name {
			writeError(w, http.StatusBadRequest, "kyce_confirm", "removing deletes the data: send the account's name as confirm")
			return
		}
		err = a.kyce.Remove(name)
	default:
		writeError(w, http.StatusBadRequest, "kyce_action", "action must be install, start, stop or remove")
		return
	}
	if err != nil {
		kyceManageError(w, err)
		return
	}
	slog.Info("kyce instance changed", "account", name, "action", in.Action, "by", currentUser(r).Name, "ip", remoteIP(r))
	status, _ := a.kyce.Status(name)
	writeJSON(w, http.StatusOK, map[string]any{"instance": status})
}

// mine is the account's own instance: {instance: …} or none.
func (a kyceManageArea) mine(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	if a.kyce != nil {
		if status, ok := a.kyce.Status(currentUser(r).Name); ok {
			out["instance"] = status
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// mineStop is the person's emergency stop of their own instance.
func (a kyceManageArea) mineStop(w http.ResponseWriter, r *http.Request) {
	a.mineSet(w, r, false)
}

// mineStart lifts the person's own stop; an administrator's stays.
func (a kyceManageArea) mineStart(w http.ResponseWriter, r *http.Request) {
	a.mineSet(w, r, true)
}

func (a kyceManageArea) mineSet(w http.ResponseWriter, r *http.Request, start bool) {
	if !a.available(w) {
		return
	}
	u := currentUser(r)
	var err error
	if start {
		err = a.kyce.Start(u.Name, kyceapp.ByPerson)
	} else {
		err = a.kyce.Stop(u.Name, kyceapp.ByPerson)
	}
	if err != nil {
		kyceManageError(w, err)
		return
	}
	slog.Info("kyce instance changed by its account", "account", u.Name, "start", start, "ip", remoteIP(r))
	status, _ := a.kyce.Status(u.Name)
	writeJSON(w, http.StatusOK, map[string]any{"instance": status})
}

// kyceForgetUser takes a deleted account's instance with its data.
func (s *Server) kyceForgetUser(name string) {
	if s.opts.KyceManage != nil {
		s.opts.KyceManage.Forget(name)
	}
}
