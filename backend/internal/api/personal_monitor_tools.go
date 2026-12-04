package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/monitoring"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/smarthistory"
	"github.com/ra5on/TitanOS/backend/internal/storage"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// 1.83 (AP G.1): the Agent's reading tools of the monitoring and the view
// of the rules' state (GET …/monitor/state, the page Aufträge ›
// Überwachung). Everything from RAM or the collectors that exist; the
// SMART history and the optional monitoring history are files on a volume
// and are read only when a tool asks, never in a cycle.

func errorsIsAny(err error, targets ...error) bool {
	for _, t := range targets {
		if errors.Is(err, t) {
			return true
		}
	}
	return false
}

// ---------- the state of the rules ----------

type personalMonitorTargetView struct {
	Target   string                  `json:"target,omitempty"`
	Phase    string                  `json:"phase"` // ok, pending, firing
	Since    time.Time               `json:"since,omitzero"`
	Known    bool                    `json:"known"`
	Value    float64                 `json:"value"`
	State    string                  `json:"state,omitempty"`
	Text     string                  `json:"text"`
	Held     string                  `json:"held,omitempty"`
	Covered  string                  `json:"covered,omitempty"`
	Flapping bool                    `json:"flapping,omitempty"`
	Spark    []personalMonitorSample `json:"spark,omitempty"`
}

type personalMonitorRuleView struct {
	Rule pa.MonitorRule `json:"rule"`
	// Status: ok, pending, firing (the worst target), paused, settle
	// (after the start), off (the account may not work on TitanOS),
	// unknown (no value yet).
	Status  string                      `json:"status"`
	Targets []personalMonitorTargetView `json:"targets"`
}

type personalMonitorView struct {
	Started time.Time                 `json:"started,omitzero"`
	Last    time.Time                 `json:"last,omitzero"`
	Settled bool                      `json:"settled"`
	Series  int                       `json:"series"`
	Rules   []personalMonitorRuleView `json:"rules"`
}

// personalMonitorViewOf is the state of the account's rules from RAM;
// rules come from the account file the caller just read.
func (s *Server) personalMonitorViewOf(u auth.User, rules []pa.MonitorRule, nasOK, en bool, sparkMinutes int) personalMonitorView {
	m := s.personalMonitorRT()
	now := s.personalNow()
	m.mu.Lock()
	defer m.mu.Unlock()
	key := personalKey(u)
	v := personalMonitorView{Started: m.started, Last: m.last, Series: len(m.ring.series), Rules: []personalMonitorRuleView{}}
	v.Settled = !m.started.IsZero() && m.last.Sub(m.started) >= personalMonitorSettle
	rank := map[string]int{"ok": 1, "pending": 2, "firing": 3}
	for _, r := range rules {
		rv := personalMonitorRuleView{Rule: r, Targets: []personalMonitorTargetView{}}
		worst := 0
		for k, st := range m.states {
			if !strings.HasPrefix(k, key+"|"+r.ID+"|") {
				continue
			}
			tv := personalMonitorTargetView{Target: st.Target, Phase: st.Phase, Known: st.Point.Known, Value: st.Point.Value, State: st.Point.State,
				Text: personalMonitorValueText(r, st.Point, en), Held: st.Held, Covered: st.CoveredBy, Flapping: st.Flapping}
			switch st.Phase {
			case "pending":
				tv.Since = st.PendingSince
			case "firing":
				tv.Since = st.Firing
			}
			if sparkMinutes > 0 {
				tv.Spark = m.ring.points(st.Point.Key, now.Add(-time.Duration(sparkMinutes)*time.Minute), now)
			}
			rv.Targets = append(rv.Targets, tv)
			if tv.Known {
				worst = max(worst, rank[st.Phase])
			}
		}
		slices.SortFunc(rv.Targets, func(a, b personalMonitorTargetView) int { return strings.Compare(a.Target, b.Target) })
		switch {
		case !nasOK:
			rv.Status = "off"
		case personalMonitorPaused(r, now):
			rv.Status = "paused"
		case !v.Settled && worst == 0:
			rv.Status = "settle"
		case worst == 3:
			rv.Status = "firing"
		case worst == 2:
			rv.Status = "pending"
		case worst == 1:
			rv.Status = "ok"
		default:
			rv.Status = "unknown"
		}
		v.Rules = append(v.Rules, rv)
	}
	return v
}

func (s *Server) personalMonitorStateRoute(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var rules []pa.MonitorRule
	var nasOK, en bool
	err := s.personalTxn(u, false, func(a *personalAccount) error {
		rules, nasOK, en = slices.Clone(a.MonitorRules), personalNASAllowed(a, s.personalFresh(u)), personalAccountEnglish(a, "")
		return nil
	})
	if err != nil {
		personalRespond(w, nil, err)
		return
	}
	minutes := 60
	if v, err := strconv.Atoi(r.URL.Query().Get("minutes")); err == nil && v >= 0 && v <= personalMonitorRingLen {
		minutes = v
	}
	personalRespond(w, s.personalMonitorViewOf(u, rules, nasOK, en, minutes), nil)
}

// personalMonitorListOut is monitor_rule_list: the rules with their state.
func (s *Server) personalMonitorListOut(u auth.User) (any, error) {
	var rules []pa.MonitorRule
	var nasOK, en bool
	err := s.personalTxn(u, false, func(a *personalAccount) error {
		rules, nasOK, en = slices.Clone(a.MonitorRules), personalNASAllowed(a, s.personalFresh(u)), personalAccountEnglish(a, "")
		return nil
	})
	if err != nil {
		return nil, err
	}
	type row struct {
		ID      string   `json:"id"`
		Rule    string   `json:"rule"`
		Status  string   `json:"status"`
		Firing  []string `json:"firing,omitempty"`
		Pending []string `json:"pending,omitempty"`
	}
	out := []row{}
	for _, rv := range s.personalMonitorViewOf(u, rules, nasOK, en, 0).Rules {
		x := row{ID: rv.Rule.ID, Rule: personalMonitorRuleText(rv.Rule, en), Status: rv.Status}
		for _, t := range rv.Targets {
			switch t.Phase {
			case "firing":
				x.Firing = append(x.Firing, strings.TrimSpace(t.Target+" "+t.Text))
			case "pending":
				x.Pending = append(x.Pending, strings.TrimSpace(t.Target+" "+t.Text))
			}
		}
		out = append(out, x)
	}
	return map[string]any{"rules": out, "max": personalMonitorRulesMax}, nil
}

// ---------- metrics_now ----------

func (s *Server) personalMetricsNow(ctx context.Context) map[string]any {
	src := s.personalMonitorRT().src
	out := map[string]any{}
	if src.System == nil {
		out["note"] = "Systemwerte sind nicht verfügbar."
		return out
	}
	sys, ok := src.System()
	if !ok {
		out["note"] = "Systemwerte sind nicht verfügbar."
		return out
	}
	out["cpuPercent"] = round2(sys.CPU)
	out["ram"] = map[string]any{"usedPercent": personalMonitorPct(sys.RAMTotal-min(sys.RAMAvailable, sys.RAMTotal), sys.RAMTotal), "totalBytes": sys.RAMTotal, "availableBytes": sys.RAMAvailable}
	out["swap"] = map[string]any{"usedPercent": personalMonitorPct(sys.SwapTotal-min(sys.SwapFree, sys.SwapTotal), sys.SwapTotal), "totalBytes": sys.SwapTotal}
	if sys.LoadKnown {
		out["load"] = map[string]float64{"1m": sys.Load[0], "5m": sys.Load[1], "15m": sys.Load[2]}
	}
	var temps []map[string]any
	for _, t := range sys.Temps {
		if t.Celsius == nil || strings.HasPrefix(t.Chip, "drivetemp") || strings.HasPrefix(t.Chip, "nvme") {
			continue // disks: storage_overview, smart_history
		}
		temps = append(temps, map[string]any{"sensor": strings.TrimSpace(t.Chip + " " + t.Label), "celsius": round2(*t.Celsius)})
	}
	if len(temps) > 0 {
		out["temperatures"] = temps
	}
	if src.UPS != nil {
		if u, ok := src.UPS(); ok {
			out["ups"] = map[string]any{"onBattery": u.OnBattery, "chargePercent": u.Charge, "runtimeSeconds": u.Runtime}
		}
	}
	return out
}

// ---------- metrics_history ----------

func (s *Server) personalMetricsHistory(ctx context.Context, _ auth.User, args json.RawMessage) (any, error) {
	var req struct {
		Metric string `json:"metric"`
		Target string `json:"target"`
		Hours  int    `json:"hours"`
	}
	if err := toolcatalog.DecodeArgs(args, &req); err != nil {
		return nil, err
	}
	switch req.Metric {
	case "cpu", "ram", "swap", "load", "disk_used", "disk_temp":
	default:
		return nil, toolcatalog.Errorf("metric must be cpu, ram, swap, load, disk_used or disk_temp")
	}
	if req.Hours == 0 {
		req.Hours = 24
	}
	if req.Hours < 1 || req.Hours > 720 {
		return nil, toolcatalog.Errorf("hours must be 1 to 720")
	}
	now := s.personalNow()
	out := map[string]any{"metric": req.Metric, "hours": req.Hours}
	// The Agent's own ring: minutes of the last 24 hours of what a rule
	// watches.
	m := s.personalMonitorRT()
	m.mu.Lock()
	ram := map[string]personalMonitorStats{}
	for k := range m.ring.series {
		if !strings.HasPrefix(k, req.Metric+"||") {
			continue
		}
		target := strings.TrimPrefix(k, req.Metric+"||")
		label := target
		for _, st := range m.states {
			if st.Point.Key == k && st.Target != "" {
				label = st.Target
			}
		}
		if req.Target != "" && !strings.EqualFold(label, req.Target) && !strings.EqualFold(target, req.Target) {
			continue
		}
		if stats, ok := personalMonitorStatsOf(m.ring.points(k, now.Add(-time.Duration(req.Hours)*time.Hour), now)); ok {
			ram[personalMonitorOr(label, req.Metric)] = stats
		}
	}
	m.mu.Unlock()
	if len(ram) > 0 {
		out["ram"] = ram
	} else {
		out["ramNote"] = "Der Agent sammelt Minutenwerte nur für Messgrößen, die eine Überwachungsregel beobachtet (höchstens 24 Stunden)."
	}
	// The optional, longer history on a volume (Einstellungen › Monitoring).
	mon := s.opts.Monitoring
	switch {
	case mon == nil || !mon.Status().Settings.Enabled:
		out["historyNote"] = "Verlauf ist nicht eingeschaltet (Einstellungen › Monitoring)."
	case req.Metric != "cpu" && req.Metric != "ram" && req.Metric != "disk_used":
		out["historyNote"] = "Diese Messgröße steht nicht im Verlauf."
	default:
		span := 24
		if req.Hours > 24 {
			span = 168
		}
		if req.Hours > 168 {
			span = 720
		}
		samples, err := mon.History(ctx, span)
		if err != nil {
			out["historyNote"] = "Verlauf nicht lesbar: " + personalLimitText(err.Error(), 200)
			break
		}
		from := now.Add(-time.Duration(req.Hours) * time.Hour)
		series := map[string][]personalMonitorSample{}
		for _, x := range samples {
			if x.At.Before(from) {
				continue
			}
			switch req.Metric {
			case "cpu":
				series["cpu"] = append(series["cpu"], personalMonitorSample{At: x.At, Value: x.CPU})
			case "ram":
				series["ram"] = append(series["ram"], personalMonitorSample{At: x.At, Value: personalMonitorPct(x.RAMTotal-min(x.RAMAvailable, x.RAMTotal), x.RAMTotal)})
			default:
				for _, v := range x.Volumes {
					if req.Target == "" || strings.EqualFold(v.Name, req.Target) {
						series[v.Name] = append(series[v.Name], personalMonitorSample{At: x.At, Value: personalMonitorPct(v.Used, v.Total)})
					}
				}
			}
		}
		hist := map[string]personalMonitorStats{}
		for k, list := range series {
			if st, ok := personalMonitorStatsOf(list); ok {
				hist[k] = st
			}
		}
		out["history"] = hist
		if req.Metric == "disk_used" {
			var trends []monitoring.Trend
			for _, t := range monitoring.CapacityTrends(samples, now) {
				if req.Target == "" || strings.EqualFold(t.Volume, req.Target) {
					trends = append(trends, t)
				}
			}
			out["capacity"] = trends
		}
	}
	return out, nil
}

// ---------- smart_history ----------

func (s *Server) personalSmartHistory(ctx context.Context, _ auth.User, args json.RawMessage) (any, error) {
	var req struct {
		Disk string `json:"disk"`
	}
	if err := toolcatalog.DecodeArgs(args, &req); err != nil {
		return nil, err
	}
	src := s.personalMonitorRT().src
	if src.Smart == nil {
		return map[string]any{"note": "SMART ist hier nicht verfügbar."}, nil
	}
	reports, err := src.Smart(ctx)
	if err != nil {
		return nil, err
	}
	now := s.personalNow().In(s.personalZone())
	attrs := []string{"reallocated", "pending", "uncorrectable", "crc", "media_errors", "wear"}
	var disks []map[string]any
	for _, rep := range reports {
		if rep.Role == storage.RoleStick || req.Disk != "" && !strings.EqualFold(rep.Disk, req.Disk) && !strings.EqualFold(rep.Serial, req.Disk) {
			continue
		}
		d := map[string]any{"disk": rep.Disk, "model": rep.Model, "serial": rep.Serial, "state": rep.State, "sleeping": rep.Sleeping}
		cur := map[string]float64{}
		for _, a := range attrs {
			if v, ok := personalSmartAttr(rep.Values, a); ok {
				cur[a] = v
			}
		}
		if rep.Values != nil && rep.Values.TemperatureC != nil {
			cur["temperatureC"] = float64(*rep.Values.TemperatureC)
		}
		d["now"] = cur
		if src.SmartHistory != nil {
			hist, err := src.SmartHistory(rep)
			switch {
			case err != nil:
				d["historyNote"] = "SMART-Verlauf nicht lesbar."
			case len(hist) == 0:
				d["historyNote"] = "Noch kein SMART-Verlauf (wird einmal am Tag gesammelt)."
			default:
				d["historyDays"], d["historySince"] = len(hist), hist[0].Day
				change := map[string]map[string]float64{}
				for _, days := range []int{30, 90, 365} {
					from := now.AddDate(0, 0, -days).Format(time.DateOnly)
					i := slices.IndexFunc(hist, func(x smarthistory.Sample) bool { return x.Day >= from })
					if i < 0 {
						continue
					}
					c := map[string]float64{}
					for _, a := range attrs {
						old, ok1 := personalSmartSampleAttr(hist[i], a)
						v, ok2 := cur[a]
						if !ok2 {
							v, ok2 = personalSmartSampleAttr(hist[len(hist)-1], a)
						}
						if ok1 && ok2 {
							c[a] = v - old
						}
					}
					if t := hist[i].TemperatureC; t != nil {
						if v, ok := cur["temperatureC"]; ok {
							c["temperatureC"] = v - float64(*t)
						}
					}
					change[strconv.Itoa(days)+"d"] = c
				}
				d["change"] = change
			}
		}
		disks = append(disks, d)
	}
	if req.Disk != "" && len(disks) == 0 {
		return nil, toolcatalog.Errorf("no disk %q; storage_overview shows the disks", req.Disk)
	}
	return map[string]any{"disks": disks}, nil
}

// ---------- raid_status ----------

func (s *Server) personalRaidStatus(ctx context.Context) (any, error) {
	src := s.personalMonitorRT().src
	if src.Storage == nil {
		return map[string]any{"note": "Der Speicher ist hier nicht verfügbar."}, nil
	}
	st, err := src.Storage(ctx)
	if err != nil {
		return nil, err
	}
	vols := []map[string]any{}
	for _, v := range st.Volumes {
		x := map[string]any{"name": v.Name, "level": v.Level, "filesystem": v.Filesystem, "state": v.State, "mounted": v.Mounted,
			"degraded": v.State == storage.VolumeDegraded || v.State == storage.VolumeFailed, "rebuilding": v.State == storage.VolumeRebuilding,
			"raidDisks": v.RaidDisks, "members": v.Members}
		if v.SizeBytes > 0 {
			x["usedPercent"] = personalMonitorPct(v.UsedBytes, v.SizeBytes)
		}
		if v.Sync != nil {
			x["sync"] = map[string]any{"percent": round2(v.Sync.Percent), "remainingSeconds": v.Sync.RemainingSeconds, "bytesPerSecond": v.Sync.SpeedBytesPerSecond}
		}
		if v.Mismatches > 0 {
			x["mismatches"] = v.Mismatches
		}
		vols = append(vols, x)
	}
	return map[string]any{"volumes": vols}, nil
}

// ---------- container_health ----------

var personalExitCode = regexp.MustCompile(`^Exited \((-?\d+)\)`)

func personalContainerHealthOf(status string) (health string, exit *int) {
	switch {
	case strings.Contains(status, "(unhealthy)"):
		health = "unhealthy"
	case strings.Contains(status, "(healthy)"):
		health = "healthy"
	case strings.Contains(status, "(health: starting)"):
		health = "starting"
	}
	if m := personalExitCode.FindStringSubmatch(status); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			exit = &n
		}
	}
	return health, exit
}

func (s *Server) personalContainerHealth(ctx context.Context) any {
	mon := s.personalMonitorRT()
	if mon.src.Docker == nil {
		return map[string]any{"note": "Docker ist aus oder hier nicht verfügbar."}
	}
	st, ok := mon.src.Docker(ctx)
	if !ok {
		return map[string]any{"note": "Docker antwortet nicht."}
	}
	out := []map[string]any{}
	mon.mu.Lock()
	defer mon.mu.Unlock()
	for _, c := range st.Containers {
		health, exit := personalContainerHealthOf(c.StatusText)
		x := map[string]any{"name": c.Name, "app": c.App, "state": c.State, "since": c.Since, "status": c.StatusText}
		if health != "" {
			x["health"] = health
		}
		if exit != nil {
			x["exitCode"] = *exit
		}
		if seen := mon.containers[c.Name]; seen != nil {
			x["restarts10m"] = len(seen.restarts)
		}
		out = append(out, x)
	}
	return map[string]any{"containers": out, "note": "restarts10m nur für Container, die eine Überwachungsregel beobachtet."}
}
