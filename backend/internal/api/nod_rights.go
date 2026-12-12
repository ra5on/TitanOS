package api

// The rights of an account's Nod (owner 10.12.2026, docs/NOD.md "Rechte"):
// the model of Kyce's rights (kyce_app_rights.go) with a store of its own,
// so that Kyce for Android and Nod never share a choice. Per area and kind
// of action there are three levels, never, ask and auto (2.02, owner
// 10.12.2026: "ob er was nicht darf, ob er was darf mit Nachfragen und ob
// er das automatisch darf").
//
// 2.03 (owner 11.12.2026: "Wir haben bei Nod 2 mal Einstellung für
// Berechtigung, einmal reicht"): one set per account, set by an owner or
// administrator under Users › account › Nod (also for their own account);
// Settings › Nod only shows it. Stored as before in Max (the ceiling of
// 2.02) and Person (the person's choice of 1.98–2.02), both the same set,
// and Areas in the form before 2.02, so every older version allows no
// more. What was saved before 2.03 applies as the stricter of ceiling and
// choice (nodChoice), unchanged, until the next save writes that as the
// one set. Ab Werk: reading is auto, every change, sending and deleting
// asks. Ask means: the MCP call waits for the person's approval in TitanOS
// (notification and approval card), whatever Nod's own trust check
// decided; for reading too (nod_approvals.go).
//
// The rights live in /config/system/kyce-app.json under "nod" (read once,
// kept in RAM, written only when someone saves).

import (
	"log/slog"
	"maps"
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

// nodLevels orders the levels of an action: never < ask < auto.
var nodLevels = map[string]int{"never": 0, "ask": 1, "auto": 2}

func nodLevelValid(l string) bool { _, ok := nodLevels[l]; return ok }

// nodLower is the lower of two levels.
func nodLower(a, b string) string {
	if nodLevels[a] < nodLevels[b] {
		return a
	}
	return b
}

// nodActionMax is the administrator's ceiling of an action for an
// account's Nod: never, ask or auto. Without an entry in Max it follows
// from the ceiling of the area and the actions switched off, as before
// 2.02 (never or auto).
func (s *Server) nodActionMax(u auth.User, areaID, action string) string {
	a, ok := nodAreaByID(areaID)
	if !ok || !slices.Contains(nodAreaActions(a), action) || a.Admin && !u.Role.CanAdminister() {
		return "never"
	}
	r, _ := s.nodRightsOf(u)
	if m := r.Max[areaID+":"+action]; nodLevelValid(m) {
		return m
	}
	ceiling := s.nodCeiling(u, areaID)
	// Notify has only "send": the area at write allows it.
	if ceiling == kyceNever || action != kyceActRead && ceiling != kyceWrite || r.Areas[areaID+":"+action] == kyceNever {
		return "never"
	}
	return "auto"
}

// nodPick is the person's own choice of an action (missing: reading auto,
// everything else ask), before the ceiling.
func nodPick(r kyceAccountRights, areaID, action string) string {
	if c := r.Person[areaID+":"+action]; nodLevelValid(c) {
		return c
	}
	if action == kyceActRead {
		return "auto"
	}
	return "ask"
}

// nodChoice is what Nod does for an action in an area: never, ask or auto,
// never above the administrator's ceiling. The person's "never" for
// reading makes every other action of the area never too.
func (s *Server) nodChoice(u auth.User, areaID, action string) string {
	a, ok := nodAreaByID(areaID)
	if !ok || !slices.Contains(nodAreaActions(a), action) {
		return "never"
	}
	limit := s.nodActionMax(u, areaID, action)
	if limit == "never" {
		return "never"
	}
	r, _ := s.nodRightsOf(u)
	if action != kyceActRead && slices.Contains(nodAreaActions(a), kyceActRead) && nodPick(r, areaID, kyceActRead) == "never" {
		return "never"
	}
	return nodLower(nodPick(r, areaID, action), limit)
}

// nodScopes are the scopes of the Nod's token: mcp and those of every area
// the role of the account has (2.03: the tools check the rights on every
// call; a tool at never stays listed and refuses, so a change of the
// rights counts at once).
func (s *Server) nodScopes(u auth.User) []string {
	scopes := map[string]bool{"mcp": true}
	scopeOf := map[string]string{"files": "files", "mail": "pim", "calendar": "pim", "contacts": "pim", "reminders": "pim", "notes": "pim",
		"docker": "docker", "vms": "vms", "home": "system", "system": "system", "notify": "system", "web": "system", "help": "system"}
	for _, a := range nodAreas {
		base := scopeOf[a.ID]
		if a.Admin && !u.Role.CanAdminister() {
			continue
		}
		for _, act := range nodAreaActions(a) {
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

// nodActionView is one action of an area for the pages: what applies now
// (choice), the administrator's ceiling (max) and the person's own choice
// (pick), kept when the ceiling or "Lesen: Nie" hide it.
type nodActionView struct {
	ID     string `json:"id"`
	Choice string `json:"choice"`
	Max    string `json:"max"`
	Pick   string `json:"pick"`
}

type nodAreaView struct {
	ID      string          `json:"id"`
	Admin   bool            `json:"admin"`
	Write   bool            `json:"write"`
	Ceiling kyceLevel       `json:"ceiling"`
	Actions []nodActionView `json:"actions"`
	// Off are the kinds of action the administrator switched off in the
	// form before 2.02 (kept for older pages; max says it per action).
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
			limit := s.nodActionMax(u, a.ID, act)
			v.Actions = append(v.Actions, nodActionView{act, s.nodChoice(u, a.ID, act), limit, nodPick(r, a.ID, act)})
			if r.Areas[a.ID+":"+act] == kyceNever {
				v.Off = append(v.Off, act)
			}
		}
		out = append(out, v)
	}
	return out
}

// nodLegacyAreas is the ceiling per area in the form before 2.02 for the
// ceilings per action: an older titand (after a rollback) reads it and
// allows nothing more than the new form; only "ask" becomes the person's
// own choice there.
func nodLegacyAreas(account auth.User, max map[string]string) map[string]kyceLevel {
	out := map[string]kyceLevel{}
	for _, a := range nodAreas {
		if a.Admin && !account.Role.CanAdminister() {
			continue
		}
		acts := nodAreaActions(a)
		level := kyceNever
		for _, act := range acts {
			if max[a.ID+":"+act] == "never" {
				continue
			}
			if act != kyceActRead && a.Write {
				level = kyceWrite
			} else if level == kyceNever {
				level = kyceRead
			}
		}
		out[a.ID] = level
		if level == kyceNever {
			continue
		}
		for _, act := range acts {
			if max[a.ID+":"+act] == "never" {
				out[a.ID+":"+act] = kyceNever
			}
		}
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

// handleUserNodRights is GET/PUT /api/v1/users/{name}/nod/rights: the one
// set of rights of an account's Nod (2.03): {rights: {"area:action":
// "never"|"ask"|"auto"}}; {max: …} of 2.02 means the same; the form before
// 2.02 ({areas: {id: level, "id:action": "never"}}) still sets ceilings.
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
			// Max (2.02): the ceiling per "area:action", never, ask or
			// auto; actions not named keep theirs. Since 2.03 the one set
			// of rights, like Rights.
			Max map[string]string `json:"max"`
			// Rights (2.03): the one set per "area:action": never, ask or
			// auto; actions not named keep what applies now.
			Rights map[string]string `json:"rights"`
		}
		if !readJSON(w, r, &body) {
			return
		}
		if body.Rights != nil {
			body.Max = body.Rights
		}
		var max map[string]string
		single := body.Max != nil
		if body.Max != nil {
			max = map[string]string{}
			for key, l := range body.Max {
				id, action, _ := strings.Cut(key, ":")
				a, ok := nodAreaByID(id)
				if !ok || !slices.Contains(nodAreaActions(a), action) || !nodLevelValid(l) || a.Admin && l != "never" && !account.Role.CanAdminister() {
					writeError(w, http.StatusBadRequest, "invalid_nod_rights", "invalid level for "+key)
					return
				}
			}
			for _, a := range nodAreas {
				if a.Admin && !account.Role.CanAdminister() {
					continue
				}
				for _, act := range nodAreaActions(a) {
					key := a.ID + ":" + act
					if l, ok := body.Max[key]; ok {
						max[key] = l
					} else {
						// What applies now (the stricter of the ceiling and
						// the person's choice before 2.03): never more.
						max[key] = s.nodChoice(account, a.ID, act)
					}
				}
			}
			body.Areas = nodLegacyAreas(account, max)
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
			// The form before 2.02 replaces the ceilings per action.
			cur.Max = max
			if single {
				// 2.03: one set of rights. The person's choice is the same
				// set, so that 2.02 (the lower of both) and 1.98–2.01 (the
				// choice under the ceiling per area) allow exactly this.
				cur.Person = maps.Clone(max)
			}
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

// handleNodRightsMine is GET /api/v1/nod/rights: the rights of the
// person's own Nod to read (2.03: one set per account, set by an owner or
// administrator under Users › account › Nod; PUT is refused).
func (s *Server) handleNodRightsMine(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if r.Method == http.MethodPut {
		writeError(w, http.StatusForbidden, "nod_rights_admin", "the rights of Nod are set under Users › account › Nod")
		return
	}
	has := s.opts.Nod != nil && s.opts.Nod.Has(u.Name)
	writeJSON(w, http.StatusOK, map[string]any{"areas": s.nodRightsView(u), "nod": has, "admin": u.Role.CanAdminister()})
}
