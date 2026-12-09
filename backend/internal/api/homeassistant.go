package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/homeassistant"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// Home Assistant: the connection (owners and administrators), the notify
// services for one's own messages, and service calls for the assistant.
// The token never leaves the NAS; see package homeassistant.

func writeHAError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, homeassistant.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid_ha_settings", err.Error())
	case errors.Is(err, homeassistant.ErrOff):
		writeError(w, http.StatusConflict, "ha_off", err.Error())
	case errors.Is(err, homeassistant.ErrNotAllowed):
		writeError(w, http.StatusForbidden, "ha_not_allowed", err.Error())
	case errors.Is(err, homeassistant.ErrMCPMissing):
		writeError(w, http.StatusBadGateway, "ha_mcp_missing", err.Error())
	case errors.Is(err, homeassistant.ErrUnreachable):
		writeError(w, http.StatusBadGateway, "ha_unreachable", err.Error())
	case errors.Is(err, homeassistant.ErrNotLoaded):
		writeError(w, http.StatusServiceUnavailable, "config_unavailable", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	}
}

// haRequest is the connection a request is about, or nil after an answer.
func (hass haArea) haRequest(w http.ResponseWriter, r *http.Request) *homeassistant.Manager {
	if !hass.haReady(w) {
		return nil
	}
	ha := hass.haOf(r)
	if ha == nil {
		writeError(w, http.StatusNotFound, "ha_connection_missing", homeassistant.ErrNoConnection.Error())
	}
	return ha
}

func (hass haArea) haReady(w http.ResponseWriter) bool {
	if hass.home == nil {
		writeError(w, http.StatusNotFound, "ha_off", "Home Assistant is not available")
		return false
	}
	return true
}

func (hass haArea) handleHASettings(w http.ResponseWriter, r *http.Request) {
	ha := hass.haRequest(w, r)
	if ha == nil {
		return
	}
	settings, set := ha.Settings()
	watching, watchError := ha.WatchStatus()
	publishing, mqttError := ha.MQTTStatus()
	writeJSON(w, http.StatusOK, map[string]any{"settings": settings, "tokenSet": set["token"], "mqttPasswordSet": set["mqtt"], "domains": homeassistant.Domains(), "agentDomains": homeassistant.AgentDomains(),
		"diagnostics": ha.Diagnostics(), "sensorGroups": homeassistant.SensorGroups, "commandGroups": homeassistant.CommandGroups, "mqttDevices": hass.HASnapshot(r.Context()).Telemetry,
		"status": map[string]any{"watching": watching, "watchError": watchError, "mqtt": publishing, "mqttError": mqttError}})
}

func (hass haArea) handleHASettingsChange(w http.ResponseWriter, r *http.Request) {
	ha := hass.haRequest(w, r)
	if ha == nil {
		return
	}
	var req struct {
		homeassistant.Settings
		ClearSecrets []string `json:"clearSecrets"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	// Buttons and Assist act for an owner or administrator only.
	if req.Account != "" {
		if u, ok := hass.users.Get(req.Account); !ok || !u.Role.CanAdminister() {
			writeError(w, http.StatusBadRequest, "invalid_ha_settings", "the account must be an owner or administrator")
			return
		}
	}
	if err := ha.SetSettings(req.Settings, req.ClearSecrets...); err != nil {
		writeHAError(w, err)
		return
	}
	slog.Info("Home Assistant settings changed", "by", currentUser(r).Name, "ip", remoteIP(r))
	hass.handleHASettings(w, r)
}

func (hass haArea) handleHACheck(w http.ResponseWriter, r *http.Request) {
	ha := hass.haRequest(w, r)
	if ha == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	// The way Kyce uses is checked (1.97): the MCP server of Home
	// Assistant, or the REST API as before.
	if ha.UsesMCP() {
		status, err := ha.CheckMCP(ctx)
		if err != nil {
			writeHACheckError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"via": homeassistant.ViaMCP, "server": status.Server, "version": status.Version, "tools": status.Tools})
		return
	}
	status, err := ha.Check(ctx)
	if err != nil {
		writeHACheckError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"via": homeassistant.ViaAPI, "version": status.Version, "location": status.Location})
}

// haCheckCodes name the cause of a failed check, so that the page can say
// it in words (1.97); the message keeps the technical detail.
var haCheckCodes = map[homeassistant.Problem]string{
	homeassistant.ProblemMCPMissing:  "ha_mcp_missing",
	homeassistant.ProblemToken:       "ha_token_refused",
	homeassistant.ProblemCertificate: "ha_certificate",
	homeassistant.ProblemTimeout:     "ha_timeout",
	homeassistant.ProblemUnreachable: "ha_unreachable",
}

func writeHACheckError(w http.ResponseWriter, err error) {
	if code, ok := haCheckCodes[homeassistant.Classify(err)]; ok {
		writeError(w, http.StatusBadGateway, code, err.Error())
		return
	}
	writeHAError(w, err)
}

// handleHAEntities lists every entity for choosing what to release, or with
// ?released=1 only the released ones (for automations).
func (hass haArea) handleHAEntities(w http.ResponseWriter, r *http.Request) {
	ha := hass.haRequest(w, r)
	if ha == nil {
		return
	}
	states, err := ha.States(r.Context(), r.URL.Query().Get("released") == "1")
	if err != nil {
		writeHAError(w, err)
		return
	}
	type entity struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Area   string `json:"area,omitempty"`
		State  string `json:"state"`
		Domain string `json:"domain"`
	}
	list := make([]entity, 0, len(states))
	for _, st := range states {
		domain, _, _ := strings.Cut(st.EntityID, ".")
		list = append(list, entity{st.EntityID, st.Name(), st.Area, st.State, domain})
	}
	writeJSON(w, http.StatusOK, map[string]any{"entities": list})
}

// handleHANotifyServices lists notify services, for choosing one's own phone.
func (hass haArea) handleHANotifyServices(w http.ResponseWriter, r *http.Request) {
	ha := hass.haRequest(w, r)
	if ha == nil {
		return
	}
	// The connections to choose from, by name only: this route is for
	// every account (its own phone).
	type choice struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	choices := []choice{}
	for _, m := range hass.hub().Active() {
		choices = append(choices, choice{m.ID(), m.Name()})
	}
	services, err := ha.NotifyServices(r.Context())
	if err != nil && len(choices) > 0 && r.URL.Query().Get("connection") == "" {
		// The first one is empty or away; the others can still be chosen.
		writeJSON(w, http.StatusOK, map[string]any{"services": []string{}, "connections": choices})
		return
	}
	if err != nil {
		writeHAError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"services": services, "connections": choices})
}

type haCall struct {
	Domain   string         `json:"domain"`
	Service  string         `json:"service"`
	Entities []string       `json:"entities"`
	Data     map[string]any `json:"data,omitempty"`
	// Connection is the Home Assistant connection; empty is the first one.
	Connection string `json:"connection,omitempty"`
}

// handleHACall calls a service for released entities. The assistant's
// action ha_call ends here; the release is checked again.
func (hass haArea) handleHACall(w http.ResponseWriter, r *http.Request) {
	if !hass.haReady(w) {
		return
	}
	var req haCall
	if !readJSON(w, r, &req) {
		return
	}
	if q := r.URL.Query().Get("connection"); q != "" && req.Connection == "" {
		req.Connection = q
	}
	ha := hass.haConnection(req.Connection)
	if ha == nil {
		writeError(w, http.StatusNotFound, "ha_connection_missing", homeassistant.ErrNoConnection.Error())
		return
	}
	before := hass.beforeHAUndo(r.Context(), ha, req)
	changed, err := ha.Call(r.Context(), req.Domain, req.Service, req.Entities, req.Data)
	if err != nil {
		writeHAError(w, err)
		return
	}
	slog.Info("Home Assistant service called", "service", req.Domain+"."+req.Service, "entities", strings.Join(req.Entities, ","), "by", currentUser(r).Name, "ip", remoteIP(r))
	type entity struct {
		ID    string `json:"id"`
		State string `json:"state"`
	}
	list := []entity{}
	for _, st := range changed {
		if !slices.Contains(req.Entities, st.EntityID) {
			continue
		}
		list = append(list, entity{st.EntityID, st.State})
	}
	writeJSON(w, http.StatusOK, map[string]any{"changed": list, "undoReceipt": hass.afterHAUndo(r.Context(), ha, currentUser(r), req, before)})
}

// haTools are the assistant's tools for Home Assistant, only for owners and
// administrators and only while a server is set up.
// haNothingReleased is what the KI-Agent reads when its own list of
// devices is empty: without it the model only sees "no entities" and
// tells the person there are none.
// haDomainHidden is the note of ha_entities for a domain that is not
// released as a whole: its entities are not visible, so a count says
// nothing about how many there are (1.09).
func haDomainHidden(agentList bool, domain string, single int) string {
	where := "Einstellungen › KI-Agent › Home Assistant › Gerätearten, \"Ansehen\" (or \"Alles\")"
	if !agentList {
		where = "Einstellungen › Home Assistant › Geräte für MCP freigeben"
	}
	text := "NOT RELEASED: the domain " + domain + " is not released to you, so its entities are not visible. This is no count: do not say there are none. Tell the person you have no right to see them and that they can release them under " + where + "."
	if single > 0 {
		text += " Only the single entities listed are released."
	}
	return text
}

const haNothingReleased = "No Home Assistant device is released for the KI-Agent yet. Tell the person to release devices under Einstellungen › KI-Agent › Home Assistant › Geräte für den Agenten (\"Alles\" or a selection)."

func (hass haArea) haTools(user auth.User) []toolcatalog.Tool {
	hub := hass.hub()
	if hub == nil || len(hub.Active()) == 0 || !user.Role.CanAdminister() {
		return nil
	}
	// With several connections every tool takes "connection"; without it,
	// it is the first one, as before.
	several := len(hub.All()) > 1
	props := func(p map[string]any) map[string]any {
		if several {
			if p == nil {
				p = map[string]any{}
			}
			p["connection"] = hass.haConnectionProperty()
		}
		return p
	}
	on := func(f func(ctx context.Context, ha *homeassistant.Manager, args json.RawMessage) (any, error)) func(context.Context, json.RawMessage) (any, error) {
		return func(ctx context.Context, args json.RawMessage) (any, error) {
			ha, rest, err := hass.haConnectionArg(args)
			if err != nil {
				return nil, err
			}
			if !ha.Active() {
				return nil, homeassistant.ErrOff
			}
			if err := haWayRefuses(ctx, ha); err != nil {
				return nil, err
			}
			return f(ctx, ha, rest)
		}
	}
	return []toolcatalog.Tool{
		hass.haUndoTool(user),
		reading("ha_diagnostics", "Read the HA observer connection timeline and lost-buffer counters. Gaps are not replayed; use ha_history for bounded recorder evidence and never infer a cause from correlation alone.", haDiagnosticsSchema(props(nil)), false, on(func(ctx context.Context, ha *homeassistant.Manager, args json.RawMessage) (any, error) {
			if err := toolcatalog.DecodeArgs(args, &struct{}{}); err != nil {
				return nil, err
			}
			return ha.Diagnostics(), nil
		})),
		reading("ha_capabilities", "Inspect actual service schemas, device features, units and limits of one released entity before changing it.", schema(props(map[string]any{"entity": str("Released entity ID")}), "entity"), true, on(func(ctx context.Context, ha *homeassistant.Manager, args json.RawMessage) (any, error) {
			var q struct{ Entity string }
			if err := toolcatalog.DecodeArgs(args, &q); err != nil {
				return nil, err
			}
			return ha.Capabilities(ctx, q.Entity)
		})),
		reading("ha_entities", "Entities of Home Assistant released to TitanOS (lights, switches, sensors, automations, scripts, scenes …) with state, area, device class and an automation's last run. Only released ones are visible: with domain the result says released, and hidden:true with why when that kind is not released – then it is not a count of 0. byDomain counts what is visible per domain. Pages of 100; ha_state has all attributes of one.",
			schema(props(map[string]any{
				"domain":       str("Only this domain, e.g. light, binary_sensor, lock."),
				"device_class": str("Only this device class, e.g. window, door, garage_door, motion (comma-separated for several)."),
				"area":         str("Only entities in an area whose name contains this text."),
				"search":       str("Text in the ID or name."),
				"attributes":   map[string]any{"type": "boolean", "description": "Also all attributes (long; only when needed)."},
				"offset":       map[string]any{"type": "integer", "minimum": 0, "description": "Next page from nextOffset."},
			})), true,
			on(func(ctx context.Context, ha *homeassistant.Manager, args json.RawMessage) (any, error) {
				var q struct {
					Domain, Area, Search string
					DeviceClass          string `json:"device_class"`
					Attributes           *bool
					Offset               int
				}
				if err := toolcatalog.DecodeArgs(args, &q); err != nil {
					return nil, err
				}
				states, err := ha.States(ctx, true)
				if err != nil {
					return nil, err
				}
				// 1.10 (V5): the agent gets a short form – all attributes of
				// 100 devices were 40–150 KB and cut after a few dozen. MCP
				// keeps what it had (attributes unless asked otherwise).
				_, fromAgent := ctx.Value(agentCallKey{}).(string)
				withAttributes := !fromAgent
				if q.Attributes != nil {
					withAttributes = *q.Attributes
				}
				classes := map[string]bool{}
				for _, c := range strings.Split(q.DeviceClass, ",") {
					if c = strings.TrimSpace(strings.ToLower(c)); c != "" {
						classes[c] = true
					}
				}
				type entity struct {
					Policy        *homeassistant.EntityPolicy `json:"policy,omitempty"`
					Attributes    map[string]any              `json:"attributes,omitempty"`
					LastChanged   time.Time                   `json:"lastChanged"`
					ID            string                      `json:"id"`
					Name          string                      `json:"name"`
					State         string                      `json:"state"`
					Area          string                      `json:"area,omitempty"`
					Unit          string                      `json:"unit,omitempty"`
					DeviceClass   string                      `json:"deviceClass,omitempty"`
					LastTriggered string                      `json:"lastTriggered,omitempty"`
				}
				type mcpEntity struct {
					Policy      homeassistant.EntityPolicy `json:"policy"`
					Attributes  map[string]any             `json:"attributes"`
					LastChanged time.Time                  `json:"lastChanged"`
					ID          string                     `json:"id"`
					Name        string                     `json:"name"`
					State       string                     `json:"state"`
					Area        string                     `json:"area,omitempty"`
					Unit        string                     `json:"unit,omitempty"`
				}
				var list []entity
				byDomain := map[string]int{}
				for _, st := range states {
					domain, _, _ := strings.Cut(st.EntityID, ".")
					search := strings.ToLower(q.Search)
					class, _ := st.Attributes["device_class"].(string)
					if q.Domain != "" && domain != q.Domain || q.Area != "" && !strings.Contains(strings.ToLower(st.Area), strings.ToLower(q.Area)) ||
						len(classes) > 0 && !classes[strings.ToLower(class)] ||
						search != "" && !strings.Contains(strings.ToLower(st.EntityID+" "+st.Name()+" "+strings.Join(ha.PolicyCtx(ctx, st.EntityID).Aliases, " ")), search) {
						continue
					}
					byDomain[domain]++
					unit, _ := st.Attributes["unit_of_measurement"].(string)
					e := entity{LastChanged: st.LastChanged, ID: st.EntityID, Name: st.Name(), State: st.State, Area: st.Area, Unit: unit, DeviceClass: class}
					if p := ha.PolicyCtx(ctx, st.EntityID); len(p.Aliases) > 0 || p.ReadOnly || len(p.Services) > 0 || p.Description != "" {
						e.Policy = &p
					}
					if withAttributes {
						e.Attributes = st.Attributes
					} else if v, ok := st.Attributes["last_triggered"]; ok && v != nil {
						e.LastTriggered = fmt.Sprint(v)
					}
					list = append(list, e)
				}
				total := len(list)
				start := min(q.Offset, total)
				end := min(start+100, total)
				var page any = list[start:end]
				if !fromAgent && q.Attributes == nil && len(classes) == 0 {
					// MCP: the same entries as before 1.10.
					old := make([]mcpEntity, 0, end-start)
					for _, e := range list[start:end] {
						m := mcpEntity{ha.PolicyCtx(ctx, e.ID), e.Attributes, e.LastChanged, e.ID, e.Name, e.State, e.Area, e.Unit}
						old = append(old, m)
					}
					page = old
				}
				result := map[string]any{"entities": page, "total": total}
				if fromAgent {
					result["byDomain"] = byDomain
				}
				if end < total {
					result["cut"], result["nextOffset"] = true, end
				}
				switch {
				case total == 0 && ha.ReleasesNothing(ctx):
					result["note"] = haNothingReleased
					result["hidden"], result["why"] = true, haNothingReleased
				case q.Domain != "":
					// 1.09: a count of 0 must not stand for "not visible".
					released := ha.DomainReleased(ctx, q.Domain)
					result["released"] = released
					switch {
					case !released:
						result["hidden"], result["why"] = true, haDomainHidden(ha.OwnRelease(ctx), q.Domain, total)
					case total == 0 && q.Area == "" && q.Search == "" && len(classes) == 0:
						result["note"] = "None present: the domain " + q.Domain + " is released and Home Assistant has no entity of it."
					}
				case total == 0 && !ha.ReleasesAll(ctx):
					// A selection searched by name or room: what is not
					// released cannot be found either.
					result["note"] = "Only released kinds and entities are searched; something not released is not visible here. Ask with domain to see whether a kind is released."
				}
				return result, nil
			})),
		reading("ha_state", "One released Home Assistant entity with all attributes (brightness, temperature, …).",
			schema(props(map[string]any{"entity": str("Entity ID, e.g. light.kitchen.")}), "entity"), true,
			on(func(ctx context.Context, ha *homeassistant.Manager, args json.RawMessage) (any, error) {
				var q struct{ Entity string }
				if err := toolcatalog.DecodeArgs(args, &q); err != nil {
					return nil, err
				}
				if !ha.AllowedCtx(ctx, q.Entity) {
					if ha.ReleasesNothing(ctx) {
						return nil, toolcatalog.Errorf("%s", haNothingReleased)
					}
					return nil, homeassistant.ErrNotAllowed
				}
				return ha.State(ctx, q.Entity)
			})),
		reading("ha_history", "Read up to 24 hours of recorded states for one released entity. Returns source and timestamps, pages of 200. Recorder retention and outages can leave gaps; absence does not prove no activity.",
			schema(props(map[string]any{"entity": str("Exact released entity ID"), "start": str("RFC3339 start"), "end": str("RFC3339 end"), "offset": map[string]any{"type": "integer", "minimum": 0, "maximum": 100000}}), "entity", "start", "end"), true,
			on(func(ctx context.Context, ha *homeassistant.Manager, args json.RawMessage) (any, error) {
				var q struct {
					Entity     string
					Start, End time.Time
					Offset     int
				}
				if err := toolcatalog.DecodeArgs(args, &q); err != nil {
					return nil, err
				}
				return ha.History(ctx, q.Entity, q.Start, q.End, q.Offset)
			})),
		actionTool("ha_call", "Propose to call a Home Assistant service for released entities, e.g. light.turn_on with data {\"brightness_pct\": 50}, switch.turn_off, scene.turn_on, climate.set_temperature. All entities must belong to the service's domain.",
			props(map[string]any{
				"domain":   str("Domain of the service and the entities, e.g. light."),
				"service":  str("Service without domain, e.g. turn_on."),
				"entities": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "maxItems": 50, "description": "Entity IDs from ha_entities."},
				"data":     map[string]any{"type": "object", "description": "Service data without targets, optional."},
			}), []string{"domain", "service", "entities"},
			func(ctx context.Context, args json.RawMessage) (*toolcatalog.Action, error) {
				ha, args, err := hass.haConnectionArg(args)
				if err != nil {
					return nil, err
				}
				if err := haWayRefuses(ctx, ha); err != nil {
					return nil, err
				}
				var q struct {
					Domain, Service, Reason string
					Entities                []string
					Data                    map[string]any
				}
				if err := toolcatalog.DecodeArgs(args, &q); err != nil {
					return nil, err
				}
				level, ok := ha.CallLevel(ctx, q.Domain, q.Service)
				if !ok || !homeassistant.ValidService(q.Service) {
					return nil, homeassistant.ErrNotAllowed
				}
				for _, e := range q.Entities {
					if !strings.HasPrefix(e, q.Domain+".") || !ha.CanCallCtx(ctx, e, q.Service) {
						return nil, homeassistant.ErrNotAllowed
					}
				}
				summary := q.Domain + "." + q.Service + " → " + strings.Join(q.Entities, ", ")
				action := card("api.change", map[string]string{"summary": summary}, "POST", "/homeassistant/call", haCall{q.Domain, q.Service, q.Entities, q.Data, haConnID(ha)})
				if level == homeassistant.LevelDanger {
					return withLevel(action, toolcatalog.LevelDanger, "", ""), nil
				}
				return withLevel(action, toolcatalog.LevelNormal, "", ""), nil
			}),
	}
}

// haWayRefuses: Kyce never reaches a connection set to MCP through the
// REST tools ha_* (1.97, never mixed silently); MCP clients of TitanOS and
// the rest of TitanOS keep using the API.
func haWayRefuses(ctx context.Context, ha *homeassistant.Manager) error {
	if kyceCall(ctx) && ha.UsesMCP() {
		return toolcatalog.Errorf("this Home Assistant connection is set to MCP (Einstellungen › Home Assistant); use its tools ha_mcp_… instead of the ha_* tools")
	}
	return nil
}

// haConnID is the ID a request names a connection by: empty for the first
// one, so bodies stay as they were with one connection.
func haConnID(m *homeassistant.Manager) string {
	if m == nil || m.ID() == homeassistant.PrimaryID {
		return ""
	}
	return m.ID()
}

// haDiagnosticsSchema is no arguments, or only the connection.
func haDiagnosticsSchema(props map[string]any) map[string]any {
	if props == nil {
		return nil
	}
	return schema(props)
}
