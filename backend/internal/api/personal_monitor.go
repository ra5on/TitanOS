package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/storage"
)

// 1.83 (AP G): monitoring rules of the personal Agent. An owner or
// administrator keeps rules (thresholds, states, SMART trends, RAID,
// containers, log patterns) in the account file; titand evaluates them
// every minute in RAM (personal_monitor_eval.go), alarms by push and, on
// request, lets the Agent analyse the cause in a run without the person.
// Users never get the rules, the routes or the tools.

const (
	personalMonitorRulesMax = 50
	personalMonitorTitleMax = 80
	personalMonitorMinutes  = 24 * 60
)

// personalMonitorMetric describes what a metric of a rule can be.
type personalMonitorMetric struct {
	// Unit of the value ("%", "°C", "" for a number or a count).
	Unit string
	// Max bounds the threshold (0: 1e6).
	Max float64
	// Attrs are the values to pick (first: default); none: one value.
	Attrs []string
	// States are the states of a state metric (op in / not_in).
	States []string
	// Target: "", volume, disk, container, pattern (required).
	Target string
	// Event: a value that comes and goes (log lines): no "wieder in
	// Ordnung" and no flapping.
	Event bool
}

var personalMonitorMetrics = map[string]personalMonitorMetric{
	"cpu":        {Unit: "%", Max: 100},
	"ram":        {Unit: "%", Max: 100},
	"swap":       {Unit: "%", Max: 100},
	"load":       {Max: 10000},
	"disk_used":  {Unit: "%", Max: 100, Target: "volume"},
	"disk_temp":  {Unit: "°C", Max: 150, Target: "disk"},
	"smart_attr": {Attrs: []string{"defects", "reallocated", "pending", "uncorrectable", "crc", "media_errors", "wear"}, Target: "disk"},
	"raid_state": {Target: "volume", States: []string{storage.VolumeDegraded, storage.VolumeRebuilding, storage.VolumeFailed, storage.VolumeMissing,
		storage.VolumeSyncing, storage.VolumeChecking, storage.VolumeReshaping, storage.VolumeOK}},
	"container_state": {Attrs: []string{"state", "restarts"}, Target: "container",
		States: []string{"running", "exited", "created", "restarting", "paused", "dead", "removing"}},
	"log_pattern": {Target: "pattern", Event: true},
	"ups":         {Attrs: []string{"battery", "charge"}, Max: 100},
}

// personalMonitorStateMetric: the rule compares a state with States.
func personalMonitorStateMetric(r pa.MonitorRule) bool {
	return r.Metric == "raid_state" || r.Metric == "container_state" && r.Attr == "state"
}

// personalMonitorDefaultTitle names a rule the person did not name.
func personalMonitorDefaultTitle(r pa.MonitorRule) string {
	titles := map[string]string{"cpu": "CPU-Last", "ram": "Arbeitsspeicher", "swap": "Auslagerung", "load": "Systemlast", "disk_used": "Volume-Belegung",
		"disk_temp": "Platten-Temperatur", "smart_attr": "SMART", "raid_state": "RAID-Zustand", "container_state": "Container", "log_pattern": "Protokoll", "ups": "USV"}
	t := titles[r.Metric]
	if r.Target != "" {
		t += " " + r.Target
	}
	return personalLimitText(t, personalMonitorTitleMax)
}

var personalMonitorTargetPattern = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._:@+/-]{0,127}$`)

// personalMonitorCheck puts a rule in order (defaults) and checks it.
func personalMonitorCheck(r *pa.MonitorRule) error {
	m, ok := personalMonitorMetrics[r.Metric]
	if !ok {
		return errPersonalInvalid
	}
	r.Title, r.Target = strings.TrimSpace(r.Title), strings.TrimSpace(r.Target)
	if r.Title == "" {
		r.Title = personalMonitorDefaultTitle(*r)
	}
	if utf8.RuneCountInString(r.Title) > personalMonitorTitleMax || !utf8.ValidString(r.Title) || strings.IndexFunc(r.Title, unicode.IsControl) >= 0 {
		return errPersonalInvalid
	}
	switch {
	case len(m.Attrs) == 0 && r.Attr != "":
		return errPersonalInvalid
	case len(m.Attrs) > 0 && r.Attr == "":
		r.Attr = m.Attrs[0]
	case len(m.Attrs) > 0 && !slices.Contains(m.Attrs, r.Attr):
		return errPersonalInvalid
	}
	switch m.Target {
	case "":
		if r.Target != "" {
			return errPersonalInvalid
		}
	case "pattern":
		if n := utf8.RuneCountInString(r.Target); n < 3 || n > 100 || strings.IndexFunc(r.Target, unicode.IsControl) >= 0 {
			return errPersonalInvalid
		}
	default:
		if r.Target != "" && !personalMonitorTargetPattern.MatchString(r.Target) {
			return errPersonalInvalid
		}
	}
	if personalMonitorStateMetric(*r) {
		if r.Op == "" {
			r.Op = "in"
			if r.Metric == "container_state" {
				r.Op = "not_in"
			}
		}
		if r.Op != "in" && r.Op != "not_in" {
			return errPersonalInvalid
		}
		if len(r.States) == 0 {
			if r.Metric == "container_state" {
				r.States = []string{"running"}
			} else {
				r.States = []string{storage.VolumeDegraded, storage.VolumeFailed, storage.VolumeMissing}
			}
		}
		slices.Sort(r.States)
		r.States = slices.Compact(r.States)
		for _, st := range r.States {
			if !slices.Contains(m.States, st) {
				return errPersonalInvalid
			}
		}
		r.Threshold, r.Hysteresis, r.Days = 0, 0, 0
	} else {
		if len(r.States) > 0 {
			return errPersonalInvalid
		}
		if r.Op == "" {
			r.Op = ">"
		}
		switch r.Op {
		case ">", ">=", "<", "<=":
			r.Days = 0
		case "rise":
			if r.Metric != "smart_attr" {
				return errPersonalInvalid
			}
			if r.Days == 0 {
				r.Days = 7
			}
			if r.Days < 1 || r.Days > 30 {
				return errPersonalInvalid
			}
		default:
			return errPersonalInvalid
		}
		limit := m.Max
		if r.Metric == "ups" && r.Attr == "battery" {
			limit = 1
		}
		if limit == 0 {
			limit = 1e6
		}
		if math.IsNaN(r.Threshold) || math.IsInf(r.Threshold, 0) || r.Threshold < 0 || r.Threshold > limit {
			return errPersonalInvalid
		}
		if math.IsNaN(r.Hysteresis) || math.IsInf(r.Hysteresis, 0) || r.Hysteresis < 0 || r.Hysteresis > limit {
			return errPersonalInvalid
		}
	}
	if r.Severity == "" {
		r.Severity = "warn"
	}
	if r.Severity != "info" && r.Severity != "warn" && r.Severity != "crit" {
		return errPersonalInvalid
	}
	if r.Action == "notify" {
		r.Action = ""
	}
	if r.Action != "" && r.Action != "agent_run" {
		return errPersonalInvalid
	}
	if r.ForMinutes < 0 || r.ForMinutes > personalMonitorMinutes || r.Cooldown < 0 || r.Cooldown > personalMonitorMinutes {
		return errPersonalInvalid
	}
	if q := r.Maintenance; q != nil {
		if q.From == "" && q.To == "" {
			r.Maintenance = nil
		} else if !personalClockOK(q.From) || !personalClockOK(q.To) || q.From == q.To {
			return errPersonalInvalid
		}
	}
	return nil
}

// personalMonitorCooldown is the least time between two alarms of a rule
// and target: Cooldown, else 60 minutes, for crit 15.
func personalMonitorCooldown(r pa.MonitorRule) time.Duration {
	switch {
	case r.Cooldown > 0:
		return time.Duration(r.Cooldown) * time.Minute
	case r.Severity == "crit":
		return 15 * time.Minute
	}
	return 60 * time.Minute
}

// personalMonitorInput is a new rule or the fields of a change; nil keeps.
type personalMonitorInput struct {
	Template     string         `json:"template,omitempty"`
	Title        *string        `json:"title,omitempty"`
	Metric       *string        `json:"metric,omitempty"`
	Target       *string        `json:"target,omitempty"`
	Attr         *string        `json:"attr,omitempty"`
	Op           *string        `json:"op,omitempty"`
	Threshold    *float64       `json:"threshold,omitempty"`
	States       *[]string      `json:"states,omitempty"`
	Days         *int           `json:"days,omitempty"`
	ForMinutes   *int           `json:"forMinutes,omitempty"`
	Severity     *string        `json:"severity,omitempty"`
	Cooldown     *int           `json:"cooldown,omitempty"`
	Hysteresis   *float64       `json:"hysteresis,omitempty"`
	QuietAllowed *bool          `json:"quietAllowed,omitempty"`
	Action       *string        `json:"action,omitempty"`
	Paused       *bool          `json:"paused,omitempty"`
	PauseHours   *int           `json:"pauseHours,omitempty"`
	Maintenance  *pa.QuietHours `json:"maintenance,omitempty"`
}

// apply writes the given fields into r. A change of metric starts over
// from the defaults of the new metric.
func (in personalMonitorInput) apply(r *pa.MonitorRule, now time.Time) error {
	if in.Metric != nil && *in.Metric != r.Metric {
		*r = pa.MonitorRule{ID: r.ID, Title: r.Title, Metric: *in.Metric, Severity: r.Severity, Action: r.Action, Created: r.Created, Template: r.Template}
	}
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&r.Title, in.Title)
	set(&r.Target, in.Target)
	set(&r.Attr, in.Attr)
	set(&r.Op, in.Op)
	set(&r.Severity, in.Severity)
	set(&r.Action, in.Action)
	if in.Threshold != nil {
		r.Threshold = *in.Threshold
	}
	if in.States != nil {
		r.States = slices.Clone(*in.States)
	}
	if in.Days != nil {
		r.Days = *in.Days
	}
	if in.ForMinutes != nil {
		r.ForMinutes = *in.ForMinutes
	}
	if in.Cooldown != nil {
		r.Cooldown = *in.Cooldown
	}
	if in.Hysteresis != nil {
		r.Hysteresis = *in.Hysteresis
	}
	if in.QuietAllowed != nil {
		r.QuietAllowed = *in.QuietAllowed
	}
	if in.Paused != nil {
		r.Paused = *in.Paused
		if !r.Paused {
			r.PausedUntil = time.Time{}
		}
	}
	if in.PauseHours != nil {
		switch h := *in.PauseHours; {
		case h == 0:
			r.PausedUntil = time.Time{}
		case h < 0 || h > 24*30:
			return errPersonalInvalid
		default:
			r.PausedUntil = now.Add(time.Duration(h) * time.Hour).UTC()
		}
	}
	if in.Maintenance != nil {
		q := *in.Maintenance
		r.Maintenance = &q
	}
	return nil
}

// ---------- templates (G.4) ----------

// personalMonitorTemplate is a ready rule. The numbers are suggestions
// (not measured); the person changes them. The task templates of AP H
// (personal_templates.go) name them in Rules: an administrator creates
// them along with a watcher task.
type personalMonitorTemplate struct {
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	TitleEN    string         `json:"titleEn"`
	Suggestion bool           `json:"suggestion"`
	Rule       pa.MonitorRule `json:"rule"`
}

var personalMonitorTemplates = []personalMonitorTemplate{
	{ID: "cpu-high", Title: "CPU über 90 % für 10 Minuten", TitleEN: "CPU above 90 % for 10 minutes",
		Rule: pa.MonitorRule{Title: "CPU hoch", Metric: "cpu", Op: ">", Threshold: 90, ForMinutes: 10, Severity: "warn", Hysteresis: 5}},
	{ID: "ram-high", Title: "Arbeitsspeicher über 90 % für 10 Minuten", TitleEN: "Memory above 90 % for 10 minutes",
		Rule: pa.MonitorRule{Title: "Arbeitsspeicher knapp", Metric: "ram", Op: ">", Threshold: 90, ForMinutes: 10, Severity: "warn", Hysteresis: 5}},
	{ID: "volume-85", Title: "Volume über 85 % belegt", TitleEN: "Volume more than 85 % full",
		Rule: pa.MonitorRule{Title: "Volume fast voll", Metric: "disk_used", Op: ">", Threshold: 85, ForMinutes: 5, Severity: "warn", Hysteresis: 2}},
	{ID: "volume-95", Title: "Volume über 95 % belegt", TitleEN: "Volume more than 95 % full",
		Rule: pa.MonitorRule{Title: "Volume voll", Metric: "disk_used", Op: ">", Threshold: 95, ForMinutes: 5, Severity: "crit", Hysteresis: 1}},
	{ID: "disk-hot", Title: "Platte wärmer als 55 °C", TitleEN: "Disk warmer than 55 °C",
		Rule: pa.MonitorRule{Title: "Platte heiß", Metric: "disk_temp", Op: ">", Threshold: 55, ForMinutes: 5, Severity: "warn", Hysteresis: 3}},
	{ID: "smart-defects", Title: "SMART: defekte oder wartende Sektoren", TitleEN: "SMART: reallocated or pending sectors",
		Rule: pa.MonitorRule{Title: "SMART-Sektoren", Metric: "smart_attr", Attr: "defects", Op: ">", Threshold: 0, Severity: "warn"}},
	{ID: "smart-rise", Title: "SMART: neue defekte Sektoren in 7 Tagen", TitleEN: "SMART: new bad sectors within 7 days",
		Rule: pa.MonitorRule{Title: "SMART-Anstieg", Metric: "smart_attr", Attr: "defects", Op: "rise", Days: 7, Threshold: 0, Severity: "crit"}},
	{ID: "raid-degraded", Title: "RAID beeinträchtigt oder ausgefallen", TitleEN: "RAID degraded or failed",
		Rule: pa.MonitorRule{Title: "RAID beeinträchtigt", Metric: "raid_state", Op: "in", States: []string{storage.VolumeDegraded, storage.VolumeFailed, storage.VolumeMissing}, Severity: "crit"}},
	{ID: "raid-rebuild", Title: "RAID wird neu aufgebaut", TitleEN: "RAID is rebuilding",
		Rule: pa.MonitorRule{Title: "RAID-Neuaufbau", Metric: "raid_state", Op: "in", States: []string{storage.VolumeRebuilding}, Severity: "info"}},
	{ID: "container-down", Title: "Container läuft nicht (5 Minuten)", TitleEN: "Container not running (5 minutes)",
		Rule: pa.MonitorRule{Title: "Container gestoppt", Metric: "container_state", Attr: "state", Op: "not_in", States: []string{"running"}, ForMinutes: 5, Severity: "warn"}},
	{ID: "container-loop", Title: "Container startet ständig neu (3-mal in 10 Minuten)", TitleEN: "Container restarting (3 times in 10 minutes)",
		Rule: pa.MonitorRule{Title: "Neustartschleife", Metric: "container_state", Attr: "restarts", Op: ">=", Threshold: 3, Severity: "warn"}},
	{ID: "log-io", Title: "Protokoll: „I/O error“", TitleEN: "Log: “I/O error”",
		Rule: pa.MonitorRule{Title: "E/A-Fehler", Metric: "log_pattern", Target: "I/O error", Op: ">", Severity: "warn"}},
	{ID: "log-oom", Title: "Protokoll: „Out of memory“", TitleEN: "Log: “Out of memory”",
		Rule: pa.MonitorRule{Title: "Speicher erschöpft", Metric: "log_pattern", Target: "Out of memory", Op: ">", Severity: "warn"}},
	{ID: "log-segfault", Title: "Protokoll: „segfault“", TitleEN: "Log: “segfault”",
		Rule: pa.MonitorRule{Title: "Programmabsturz", Metric: "log_pattern", Target: "segfault", Op: ">", Severity: "info"}},
}

func init() {
	for i := range personalMonitorTemplates {
		personalMonitorTemplates[i].Suggestion = true
		r := personalMonitorTemplates[i].Rule
		if err := personalMonitorCheck(&r); err != nil {
			panic("invalid monitor template " + personalMonitorTemplates[i].ID)
		}
		personalMonitorTemplates[i].Rule = r
	}
}

func personalMonitorTemplateByID(id string) (personalMonitorTemplate, bool) {
	for _, t := range personalMonitorTemplates {
		if t.ID == id {
			return t, true
		}
	}
	return personalMonitorTemplate{}, false
}

// ---------- changes (routes and the Agent's tools) ----------

// personalMonitorCreate adds a rule from a template and/or fields.
func personalMonitorCreate(a *personalAccount, in personalMonitorInput, now time.Time) (pa.MonitorRule, error) {
	if len(a.MonitorRules) >= personalMonitorRulesMax {
		return pa.MonitorRule{}, errPersonalFull
	}
	var r pa.MonitorRule
	if in.Template != "" {
		t, ok := personalMonitorTemplateByID(in.Template)
		if !ok {
			return r, errPersonalInvalid
		}
		r = t.Rule
		r.States = slices.Clone(t.Rule.States)
		r.Template = t.ID
	} else if in.Metric == nil {
		return r, errPersonalInvalid
	}
	if err := in.apply(&r, now); err != nil {
		return r, err
	}
	if err := personalMonitorCheck(&r); err != nil {
		return r, err
	}
	r.ID, r.Created = personalID()[:16], now.UTC()
	a.MonitorRules = append(a.MonitorRules, r)
	return r, nil
}

func personalMonitorUpdate(a *personalAccount, id string, in personalMonitorInput, now time.Time) (pa.MonitorRule, error) {
	i := slices.IndexFunc(a.MonitorRules, func(r pa.MonitorRule) bool { return r.ID == id })
	if i < 0 {
		return pa.MonitorRule{}, errPersonalMissing
	}
	if in.Template != "" {
		return pa.MonitorRule{}, errPersonalInvalid
	}
	r := a.MonitorRules[i]
	r.States = slices.Clone(r.States)
	if err := in.apply(&r, now); err != nil {
		return r, err
	}
	if err := personalMonitorCheck(&r); err != nil {
		return r, err
	}
	r.Updated = now.UTC()
	a.MonitorRules[i] = r
	return r, nil
}

func personalMonitorDelete(a *personalAccount, id string) (pa.MonitorRule, error) {
	i := slices.IndexFunc(a.MonitorRules, func(r pa.MonitorRule) bool { return r.ID == id })
	if i < 0 {
		return pa.MonitorRule{}, errPersonalMissing
	}
	r := a.MonitorRules[i]
	a.MonitorRules = slices.Delete(a.MonitorRules, i, i+1)
	return r, nil
}

// ---------- routes ----------

func (s *Server) registerPersonalMonitor(mux *routeMux) {
	g := s.guards()
	// Owners and administrators only, in their browser session.
	admin := func(h http.HandlerFunc) http.HandlerFunc { return g.admin(g.clusterLocal(g.browserOnly(h))) }
	mux.HandleFunc("GET /api/v1/personal-agent/monitor/rules", admin(s.personalMonitorRules))
	mux.HandleFunc("POST /api/v1/personal-agent/monitor/rules", admin(s.personalMonitorRules))
	mux.HandleFunc("PUT /api/v1/personal-agent/monitor/rules/{id}", admin(s.personalMonitorRule))
	mux.HandleFunc("DELETE /api/v1/personal-agent/monitor/rules/{id}", admin(s.personalMonitorRule))
	mux.HandleFunc("POST /api/v1/personal-agent/monitor/rules/{id}/test", admin(s.personalMonitorTestRoute))
	mux.HandleFunc("GET /api/v1/personal-agent/monitor/state", admin(s.personalMonitorStateRoute))
	mux.HandleFunc("GET /api/v1/personal-agent/monitor/templates", admin(func(w http.ResponseWriter, r *http.Request) {
		personalRespond(w, personalMonitorTemplates, nil)
	}))
}

func (s *Server) personalMonitorRules(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if r.Method == http.MethodGet {
		var rules []pa.MonitorRule
		err := s.personalTxn(u, false, func(a *personalAccount) error {
			rules = slices.Clone(a.MonitorRules)
			return nil
		})
		if rules == nil {
			rules = []pa.MonitorRule{}
		}
		personalRespond(w, rules, err)
		return
	}
	var in personalMonitorInput
	if !readPersonalJSON(w, r, &in) {
		return
	}
	var out pa.MonitorRule
	err := s.personalTxn(u, true, func(a *personalAccount) error {
		var err error
		out, err = personalMonitorCreate(a, in, s.personalNow())
		return err
	})
	personalRespond(w, out, err)
}

func (s *Server) personalMonitorRule(w http.ResponseWriter, r *http.Request) {
	u, id := currentUser(r), r.PathValue("id")
	var in personalMonitorInput
	if r.Method == http.MethodPut && !readPersonalJSON(w, r, &in) {
		return
	}
	var out pa.MonitorRule
	err := s.personalTxn(u, true, func(a *personalAccount) error {
		var err error
		if r.Method == http.MethodDelete {
			out, err = personalMonitorDelete(a, id)
		} else {
			out, err = personalMonitorUpdate(a, id, in, s.personalNow())
		}
		return err
	})
	personalRespond(w, out, err)
}

// personalMonitorTestRoute sends a test alarm of a rule through
// personalPush, marked as a test; nothing of the rule's state changes.
func (s *Server) personalMonitorTestRoute(w http.ResponseWriter, r *http.Request) {
	u, id := currentUser(r), r.PathValue("id")
	var rule pa.MonitorRule
	var english bool
	var prefs pa.NoticePrefs
	err := s.personalTxn(u, false, func(a *personalAccount) error {
		i := slices.IndexFunc(a.MonitorRules, func(x pa.MonitorRule) bool { return x.ID == id })
		if i < 0 {
			return errPersonalMissing
		}
		rule, english, prefs = a.MonitorRules[i], personalAccountEnglish(a, ""), a.Settings.Notifications
		return nil
	})
	if err != nil {
		personalRespond(w, nil, err)
		return
	}
	out := struct {
		Sent bool `json:"sent"`
		// Off: the switch "Alarme" (Einstellungen › Mitteilungen) is off.
		Off bool `json:"off,omitempty"`
	}{}
	if !personalPushOn(prefs, personalPushAlarm) {
		out.Off = true
		personalRespond(w, out, nil)
		return
	}
	item := personalMonitorItem{Kind: "test", Rule: rule, Title: rule.Title, Severity: rule.Severity}
	out.Sent = s.personalPush(u, personalMonitorPushOf([]personalMonitorItem{item}, english, false))
	personalRespond(w, out, nil)
}

// ---------- the Agent's tools ----------

// personalMonitorModelTools are monitor_rule_list/create/update/delete
// (capabilities nas.monitor.read and nas.monitor.change) and the reads
// metrics_now, metrics_history, smart_history, raid_status and
// container_health (nas.system/storage/docker.read). Owners and
// administrators only: their capabilities are of the NAS (personalNASCap)
// and every tool checks the role again.
func (s *Server) personalMonitorModelTools(u auth.User) []*personalModelTool {
	if !u.Role.CanAdminister() {
		return nil
	}
	read := func(f func(context.Context, auth.User, json.RawMessage) (any, error)) func(context.Context, auth.User, json.RawMessage) (string, error) {
		return func(ctx context.Context, u auth.User, args json.RawMessage) (string, error) {
			if !s.personalFresh(u).Role.CanAdminister() {
				return "", errPersonalDenied
			}
			if len(args) == 0 || string(args) == "null" {
				args = json.RawMessage(`{}`)
			}
			out, err := f(ctx, u, args)
			if err != nil {
				return "", err
			}
			data, err := json.Marshal(out)
			return personalLimitText(string(data), 12000), err
		}
	}
	metricEnum := map[string]any{"type": "string", "enum": slices.Sorted(func(yield func(string) bool) {
		for k := range personalMonitorMetrics {
			if !yield(k) {
				return
			}
		}
	})}
	ruleProps := func() map[string]any {
		return map[string]any{
			"title":     map[string]any{"type": "string", "maxLength": personalMonitorTitleMax},
			"metric":    metricEnum,
			"target":    map[string]any{"type": "string", "maxLength": 128, "description": "Volume, Platte, Container oder (log_pattern) der Text; leer: alle."},
			"attr":      map[string]any{"type": "string", "description": "smart_attr: defects|reallocated|pending|uncorrectable|crc|media_errors|wear; container_state: state|restarts; ups: battery|charge"},
			"op":        map[string]any{"type": "string", "enum": []string{">", ">=", "<", "<=", "in", "not_in", "rise"}},
			"threshold": map[string]any{"type": "number"}, "states": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 8},
			"days": map[string]any{"type": "integer", "minimum": 1, "maximum": 30}, "forMinutes": map[string]any{"type": "integer", "minimum": 0, "maximum": personalMonitorMinutes},
			"severity": map[string]any{"type": "string", "enum": []string{"info", "warn", "crit"}},
			"cooldown": map[string]any{"type": "integer", "minimum": 0, "maximum": personalMonitorMinutes}, "hysteresis": map[string]any{"type": "number", "minimum": 0},
			"action": map[string]any{"type": "string", "enum": []string{"notify", "agent_run"}}, "paused": map[string]any{"type": "boolean"},
			"pauseHours": map[string]any{"type": "integer", "minimum": 0, "maximum": 720},
		}
	}
	create := ruleProps()
	create["template"] = map[string]any{"type": "string", "enum": slices.Collect(func(yield func(string) bool) {
		for _, t := range personalMonitorTemplates {
			if !yield(t.ID) {
				return
			}
		}
	})}
	update := ruleProps()
	update["id"] = map[string]any{"type": "string", "minLength": 1, "maxLength": 32}
	ids := map[string]any{"id": map[string]any{"type": "string", "minLength": 1, "maxLength": 32}}
	change := func(name string) *personalModelTool {
		mt := &personalModelTool{Name: name, Cap: personalMonitorChange, Area: "monitor", Change: true}
		mt.plan = func(ctx context.Context, u auth.User, prompt string, args json.RawMessage) (personalPlanned, error) {
			return s.personalMonitorPlan(u, name, prompt, args)
		}
		mt.do = func(ctx context.Context, u auth.User, planned personalPlanned) (string, error) {
			return s.personalMonitorDo(u, name, planned)
		}
		return mt
	}
	c, up, del := change("monitor_rule_create"), change("monitor_rule_update"), change("monitor_rule_delete")
	c.Description = `Überwachungsregel anlegen (Alarm per Push; action agent_run: der Agent analysiert danach die Ursache). Vorlage mit template oder eigene Werte. Beispiel: {"title":"Volume voll","metric":"disk_used","op":">","threshold":90}`
	c.Params = schema(create)
	up.Description = `Überwachungsregel ändern (nur genannte Felder), id aus monitor_rule_list. Beispiel: {"id":"abc","threshold":95}`
	up.Params = schema(update, "id")
	del.Description = `Überwachungsregel löschen, id aus monitor_rule_list. Beispiel: {"id":"abc"}`
	del.Params = schema(ids, "id")
	hours := map[string]any{"type": "integer", "minimum": 1, "maximum": 720}
	return []*personalModelTool{
		{Name: "monitor_rule_list", Cap: personalMonitorRead, Area: "monitor", Params: schema(nil),
			Description: "Eigene Überwachungsregeln mit id, Schwelle und Zustand (ok, pending, firing). Beispiel: {}",
			read: read(func(_ context.Context, u auth.User, _ json.RawMessage) (any, error) {
				return s.personalMonitorListOut(u)
			})},
		c, up, del,
		{Name: "metrics_now", Cap: "nas.system.read", Area: "system", Params: schema(nil),
			Description: "Jetzt: CPU, Arbeitsspeicher, Auslagerung, Systemlast, Temperaturen. Beispiel: {}",
			read: read(func(ctx context.Context, _ auth.User, _ json.RawMessage) (any, error) {
				return s.personalMetricsNow(ctx), nil
			})},
		{Name: "metrics_history", Cap: "nas.system.read", Area: "system",
			Params: schema(map[string]any{"metric": map[string]any{"type": "string", "enum": []string{"cpu", "ram", "swap", "load", "disk_used", "disk_temp"}},
				"target": map[string]any{"type": "string", "maxLength": 128}, "hours": hours}, "metric"),
			Description: `Verlauf einer Messgröße: min, Mittel, max, Trend je Stunde. Beispiel: {"metric":"cpu","hours":24}`,
			read:        read(s.personalMetricsHistory)},
		{Name: "smart_history", Cap: "nas.storage.read", Area: "storage",
			Params:      schema(map[string]any{"disk": map[string]any{"type": "string", "maxLength": 64}}),
			Description: `SMART je Platte: defekte, wartende Sektoren, CRC, Temperatur, Verschleiß jetzt und Änderung über 30/90/365 Tage. Beispiel: {"disk":"sda"}`,
			read:        read(s.personalSmartHistory)},
		{Name: "raid_status", Cap: "nas.storage.read", Area: "storage", Params: schema(nil),
			Description: "Volumes mit RAID-Zustand, beeinträchtigt, Neuaufbau mit Fortschritt, Mitglieder. Beispiel: {}",
			read: read(func(ctx context.Context, _ auth.User, _ json.RawMessage) (any, error) {
				return s.personalRaidStatus(ctx)
			})},
		{Name: "container_health", Cap: "nas.docker.read", Area: "docker", Params: schema(nil),
			Description: "Container mit Zustand, Gesundheit, Exit-Code und Neustarts der letzten 10 Minuten. Beispiel: {}",
			read: read(func(ctx context.Context, _ auth.User, _ json.RawMessage) (any, error) {
				return s.personalContainerHealth(ctx), nil
			})},
	}
}

const (
	personalMonitorRead   = "nas.monitor.read"
	personalMonitorChange = "nas.monitor.change"
)

// personalMonitorCall is what monitor_rule_create/update/delete carry.
type personalMonitorCall struct {
	ID string `json:"id,omitempty"`
	personalMonitorInput
}

// personalMonitorPlan checks a change and words it (read only). Old is
// the rule as it is: a change of it in between makes the approval stale.
func (s *Server) personalMonitorPlan(u auth.User, name, prompt string, args json.RawMessage) (personalPlanned, error) {
	if !s.personalFresh(u).Role.CanAdminister() {
		return personalPlanned{}, errPersonalDenied
	}
	var call personalMonitorCall
	dec := json.NewDecoder(strings.NewReader(string(args)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&call); err != nil {
		return personalPlanned{}, fmt.Errorf("arguments: %w", err)
	}
	en := personalEnglishOf(prompt)
	var summary, old string
	err := s.personalTxn(u, false, func(a *personalAccount) error {
		now := s.personalNow()
		switch name {
		case "monitor_rule_create":
			if call.ID != "" {
				return errPersonalInvalid
			}
			r, err := personalMonitorCreate(a, call.personalMonitorInput, now)
			if err != nil {
				return err
			}
			summary = pick(en, "Überwachungsregel anlegen: ", "Create monitoring rule: ") + personalMonitorRuleText(r, en)
		case "monitor_rule_update":
			i := slices.IndexFunc(a.MonitorRules, func(r pa.MonitorRule) bool { return r.ID == call.ID })
			if i < 0 {
				return errPersonalMissing
			}
			old = personalDigest(a.MonitorRules[i])
			r, err := personalMonitorUpdate(a, call.ID, call.personalMonitorInput, now)
			if err != nil {
				return err
			}
			summary = pick(en, "Überwachungsregel ändern: ", "Change monitoring rule: ") + personalMonitorRuleText(r, en)
		case "monitor_rule_delete":
			r, err := personalMonitorDelete(a, call.ID)
			if err != nil {
				return err
			}
			old = personalDigest(r)
			summary = pick(en, "Überwachungsregel löschen: ", "Delete monitoring rule: ") + personalMonitorRuleText(r, en)
		default:
			return errPersonalInvalid
		}
		return nil // a read: nothing is saved
	})
	if err != nil {
		return personalPlanned{}, err
	}
	planned, _ := json.Marshal(map[string]any{"call": call, "old": old})
	return personalPlanned{Summary: summary, Args: planned, English: en}, nil
}

// personalMonitorDo saves the approved change, only if the rule is still
// as it was when it was approved.
func (s *Server) personalMonitorDo(u auth.User, name string, planned personalPlanned) (string, error) {
	if !s.personalFresh(u).Role.CanAdminister() {
		return "", errPersonalDenied
	}
	var p struct {
		Call personalMonitorCall `json:"call"`
		Old  string              `json:"old"`
	}
	if err := json.Unmarshal(planned.Args, &p); err != nil {
		return "", err
	}
	var out pa.MonitorRule
	err := s.personalTxn(u, true, func(a *personalAccount) error {
		now := s.personalNow()
		if name != "monitor_rule_create" {
			i := slices.IndexFunc(a.MonitorRules, func(r pa.MonitorRule) bool { return r.ID == p.Call.ID })
			if i < 0 {
				return errPersonalMissing
			}
			if personalDigest(a.MonitorRules[i]) != p.Old {
				return errPersonalConflict
			}
		}
		var err error
		switch name {
		case "monitor_rule_create":
			out, err = personalMonitorCreate(a, p.Call.personalMonitorInput, now)
		case "monitor_rule_update":
			out, err = personalMonitorUpdate(a, p.Call.ID, p.Call.personalMonitorInput, now)
		default:
			out, err = personalMonitorDelete(a, p.Call.ID)
		}
		return err
	})
	if err != nil {
		return "", errors.Join(pa.ErrNoEffect, err)
	}
	data, _ := json.Marshal(map[string]any{"id": out.ID, "title": out.Title})
	return string(data), nil
}

// personalMonitorRuleText is a rule in one line: "CPU hoch: cpu > 90 %
// für 10 min (Warnung)".
func personalMonitorRuleText(r pa.MonitorRule, en bool) string {
	var b strings.Builder
	b.WriteString(r.Title + ": " + r.Metric)
	if r.Attr != "" {
		b.WriteString(" " + r.Attr)
	}
	if r.Target != "" {
		b.WriteString(" (" + r.Target + ")")
	}
	unit := personalMonitorMetrics[r.Metric].Unit
	switch r.Op {
	case "in", "not_in":
		word := " in "
		if r.Op == "not_in" {
			word = pick(en, " nicht in ", " not in ")
		}
		b.WriteString(word + strings.Join(r.States, ", "))
	case "rise":
		fmt.Fprintf(&b, pick(en, " steigt um mehr als %s in %d Tagen", " rises by more than %s within %d days"), personalMonitorNumber(r.Threshold), r.Days)
	default:
		b.WriteString(" " + r.Op + " " + personalMonitorNumber(r.Threshold))
		if unit != "" {
			b.WriteString(" " + unit)
		}
	}
	if r.ForMinutes > 0 {
		fmt.Fprintf(&b, pick(en, " für %d min", " for %d min"), r.ForMinutes)
	}
	b.WriteString(" (" + personalMonitorSeverityWord(r.Severity, en) + ")")
	if r.Action == "agent_run" {
		b.WriteString(pick(en, ", mit Analyse durch den Agenten", ", analysed by the Agent"))
	}
	if r.Paused {
		b.WriteString(pick(en, ", pausiert", ", paused"))
	}
	return b.String()
}

func personalMonitorNumber(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

func personalMonitorSeverityWord(sev string, en bool) string {
	switch sev {
	case "crit":
		return pick(en, "kritisch", "critical")
	case "info":
		return pick(en, "Hinweis", "notice")
	}
	return pick(en, "Warnung", "warning")
}
