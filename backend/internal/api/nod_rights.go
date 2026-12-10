package api

// The rights of an account's Nod (owner 10.12.2026, docs/NOD.md "Rechte"):
// the model of Kyce's rights (kyce_app_rights.go) with a store of its own,
// so that Kyce for Android and Nod never share a choice. An administrator
// sets per account and area the ceiling (never, read, read and write) and
// may switch single kinds of action off; below it the person chooses per
// area and kind of action allow (auto), ask or never. Ab Werk: reading is
// allowed, every change, sending and deleting and every action of an
// administrator's area asks. Ask means: the MCP call waits for the
// person's approval in TitanOS (notification and approval card), whatever
// Nod's own trust check decided.
//
// The rights live in /config/system/kyce-app.json under "nod" (read once,
// kept in RAM, written only when someone saves).

import (
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// nodAreas are the areas of Nod's rights. Docker, VMs and the system exist
// only for owners and administrators.
var nodAreas = []kyceArea{
	{ID: "files", Default: kyceWrite, Write: true},
	{ID: "mail", Default: kyceWrite, Write: true},
	{ID: "calendar", Default: kyceWrite, Write: true},
	{ID: "contacts", Default: kyceWrite, Write: true},
	{ID: "reminders", Default: kyceWrite, Write: true},
	{ID: "notes", Default: kyceWrite, Write: true},
	{ID: "notify", Default: kyceWrite, Write: true},
	{ID: "web", Default: kyceRead},
	{ID: "help", Default: kyceRead},
	{ID: "home", Admin: true, Default: kyceWrite, Write: true},
	{ID: "docker", Admin: true, Default: kyceWrite, Write: true},
	{ID: "vms", Admin: true, Default: kyceWrite, Write: true},
	{ID: "system", Admin: true, Default: kyceWrite, Write: true},
}

func nodAreaByID(id string) (kyceArea, bool) {
	for _, a := range nodAreas {
		if a.ID == id {
			return a, true
		}
	}
	return kyceArea{}, false
}

// nodAreaActions are the kinds of action an area of Nod has.
func nodAreaActions(a kyceArea) []string {
	switch a.ID {
	case "notify":
		return []string{kyceActSend}
	case "mail", "calendar":
		return []string{kyceActRead, kyceActWrite, kyceActSend, kyceActDelete}
	case "files", "contacts", "reminders":
		return []string{kyceActRead, kyceActWrite, kyceActDelete}
	}
	if a.Write {
		return []string{kyceActRead, kyceActWrite}
	}
	return []string{kyceActRead}
}

// nodAreaOf is the area of a tool of the layer for Nod ("" none).
func nodAreaOf(t *personalModelTool) string {
	switch {
	case t.Name == "notify":
		return "notify"
	case strings.HasPrefix(t.Cap, "nas.docker."):
		return "docker"
	case strings.HasPrefix(t.Cap, "nas.vms."):
		return "vms"
	}
	switch area := kyceAreaOfCap(t.Cap); area {
	case "nas.view", "nas.control":
		return "system"
	default:
		return area
	}
}

// nodToolAction is the kind of action of a tool within its area: an area
// without deleting (Docker, VMs, system, notes) counts a delete as change.
func nodToolAction(t *personalModelTool, area string) string {
	if area == "notify" {
		return kyceActSend
	}
	act := kyceToolAction(t)
	a, _ := nodAreaByID(area)
	if !slices.Contains(nodAreaActions(a), act) {
		return kyceActWrite
	}
	return act
}

func (s *Server) nodRightsOf(u auth.User) (kyceAccountRights, bool) {
	r, ok := s.kyceApp().Nod[u.Name]
	return r, ok && r.Created.Equal(u.Created)
}

// nodCeiling is the ceiling of an area for an account's Nod now.
func (s *Server) nodCeiling(u auth.User, areaID string) kyceLevel {
	a, ok := nodAreaByID(areaID)
	if !ok || a.Admin && !u.Role.CanAdminister() {
		return kyceNever
	}
	level := a.Default
	if r, ok := s.nodRightsOf(u); ok {
		if l, ok := r.Areas[areaID]; ok && l.valid() {
			level = l
		}
	}
	if level == kyceWrite && !a.Write {
		level = kyceRead
	}
	return level
}

// nodChoice is what Nod does for an action in an area: never, ask or auto,
// never above the administrator's ceiling.
func (s *Server) nodChoice(u auth.User, areaID, action string) string {
	a, ok := nodAreaByID(areaID)
	if !ok || !slices.Contains(nodAreaActions(a), action) {
		return "never"
	}
	ceiling := s.nodCeiling(u, areaID)
	// Notify has only "send": the area at write allows it.
	if ceiling == kyceNever || action != kyceActRead && ceiling != kyceWrite {
		return "never"
	}
	r, _ := s.nodRightsOf(u)
	if r.Areas[areaID+":"+action] == kyceNever {
		return "never"
	}
	pick := func(action string) string {
		if c := r.Person[areaID+":"+action]; c == "ask" || c == "never" || c == "auto" {
			return c
		}
		if action == kyceActRead {
			return "auto"
		}
		return "ask"
	}
	if action != kyceActRead && slices.Contains(nodAreaActions(a), kyceActRead) && pick(kyceActRead) == "never" {
		return "never"
	}
	return pick(action)
}

// nodScopes are the scopes of the Nod's token: mcp and those of the areas
// its rights reach at all (the tools check the rights on every call).
func (s *Server) nodScopes(u auth.User) []string {
	scopes := map[string]bool{"mcp": true}
	scopeOf := map[string]string{"files": "files", "mail": "pim", "calendar": "pim", "contacts": "pim", "reminders": "pim", "notes": "pim",
		"docker": "docker", "vms": "vms", "home": "system", "system": "system", "notify": "system", "web": "system", "help": "system"}
	for _, a := range nodAreas {
		base := scopeOf[a.ID]
		for _, act := range nodAreaActions(a) {
			if s.nodChoice(u, a.ID, act) == "never" {
				continue
			}
			kind := "write"
			if act == kyceActRead || base == "system" && (a.ID == "notify" || a.ID == "web" || a.ID == "help") {
				kind = "read"
			}
			scopes[base+":"+kind] = true
		}
	}
	out := []string{}
	for scope := range scopes {
		if slices.Contains(auth.TokenScopes, scope) && (!auth.AdminScope(scope) || u.Role.CanAdminister()) {
			out = append(out, scope)
		}
	}
	slices.Sort(out)
	return out
}

type nodAreaView struct {
	ID      string             `json:"id"`
	Admin   bool               `json:"admin"`
	Write   bool               `json:"write"`
	Ceiling kyceLevel          `json:"ceiling"`
	Actions []kyceActionChoice `json:"actions"`
	// Off are the kinds of action the administrator switched off.
	Off []string `json:"off,omitempty"`
}

func (s *Server) nodRightsView(u auth.User) []nodAreaView {
	r, _ := s.nodRightsOf(u)
	out := []nodAreaView{}
	for _, a := range nodAreas {
		if a.Admin && !u.Role.CanAdminister() {
			continue
		}
		v := nodAreaView{ID: a.ID, Admin: a.Admin, Write: a.Write, Ceiling: s.nodCeiling(u, a.ID)}
		for _, act := range nodAreaActions(a) {
			v.Actions = append(v.Actions, kyceActionChoice{act, s.nodChoice(u, a.ID, act)})
			if r.Areas[a.ID+":"+act] == kyceNever {
				v.Off = append(v.Off, act)
			}
		}
		out = append(out, v)
	}
	return out
}

// nodRightsSaved brings the scopes of the Nod's token in line.
func (s *Server) nodRightsSaved(u auth.User) {
	if s.opts.Nod == nil {
		return
	}
	id := s.opts.Nod.TokenID(u.Name)
	if id == "" {
		return
	}
	if err := s.tokens.SetScopes(u, id, s.nodScopes(u)); err != nil {
		slog.Warn("nod: token scopes not updated", "account", u.Name, "err", err)
	}
}

// handleUserNodRights is GET/PUT /api/v1/users/{name}/nod/rights: the
// administrator's ceilings for an account's Nod ({areas: {id: level,
// "id:action": "never"}}).
func (s *Server) handleUserNodRights(w http.ResponseWriter, r *http.Request) {
	account, ok := s.opts.Users.Get(r.PathValue("name"))
	if !ok {
		writeError(w, http.StatusNotFound, "user_not_found", "no such account")
		return
	}
	if r.Method == http.MethodPut {
		if account.Role == auth.RoleOwner && currentUser(r).Role != auth.RoleOwner {
			writeError(w, http.StatusForbidden, "forbidden", "only an owner changes an owner")
			return
		}
		var body struct {
			Areas map[string]kyceLevel `json:"areas"`
		}
		if !readJSON(w, r, &body) {
			return
		}
		for key, l := range body.Areas {
			id, action, perAction := strings.Cut(key, ":")
			a, ok := nodAreaByID(id)
			if !ok || perAction && (!slices.Contains(nodAreaActions(a), action) || l != kyceNever) ||
				!perAction && (!l.valid() || l == kyceWrite && !a.Write || a.Admin && l != kyceNever && !account.Role.CanAdminister()) {
				writeError(w, http.StatusBadRequest, "invalid_nod_rights", "invalid level for "+key)
				return
			}
		}
		err := s.kyceAppSave(func(v *kyceAppSettings) {
			if v.Nod == nil {
				v.Nod = map[string]kyceAccountRights{}
			}
			cur, ok := v.Nod[account.Name]
			if !ok || !cur.Created.Equal(account.Created) {
				cur = kyceAccountRights{Created: account.Created}
			}
			cur.Areas = body.Areas
			v.Nod[account.Name] = cur
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "config_write_failed", err.Error())
			return
		}
		s.nodRightsSaved(account)
		slog.Info("Nod rights of an account changed", "account", account.Name, "by", currentUser(r).Name, "ip", remoteIP(r))
	}
	writeJSON(w, http.StatusOK, map[string]any{"areas": s.nodRightsView(account)})
}

// handleNodRightsMine is GET/PUT /api/v1/nod/rights: the person's choices
// for their Nod ({choices: {"area:action": "auto"|"ask"|"never"}}).
func (s *Server) handleNodRightsMine(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if r.Method == http.MethodPut {
		var in struct {
			Choices map[string]string `json:"choices"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		for key, c := range in.Choices {
			id, action, _ := strings.Cut(key, ":")
			a, ok := nodAreaByID(id)
			if !ok || !slices.Contains(nodAreaActions(a), action) || c != "auto" && c != "ask" && c != "never" {
				writeError(w, http.StatusBadRequest, "invalid_nod_rights", "unknown area, action or choice")
				return
			}
		}
		err := s.kyceAppSave(func(v *kyceAppSettings) {
			if v.Nod == nil {
				v.Nod = map[string]kyceAccountRights{}
			}
			cur, ok := v.Nod[u.Name]
			if !ok || !cur.Created.Equal(u.Created) {
				cur = kyceAccountRights{Created: u.Created}
			}
			person := map[string]string{}
			for key, c := range in.Choices {
				person[key] = c
			}
			cur.Person = person
			v.Nod[u.Name] = cur
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "config_write_failed", "could not save")
			return
		}
		s.nodRightsSaved(u)
	}
	has := s.opts.Nod != nil && s.opts.Nod.Has(u.Name)
	writeJSON(w, http.StatusOK, map[string]any{"areas": s.nodRightsView(u), "nod": has})
}
