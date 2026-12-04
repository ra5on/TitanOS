package api

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/diagnose"
	"github.com/ra5on/TitanOS/backend/internal/docker"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/smarthistory"
	"github.com/ra5on/TitanOS/backend/internal/storage"
	"github.com/ra5on/TitanOS/backend/internal/ups"
)

// 1.83 (AP G): monitoring rules with a fake clock and injected samples.
// No real disk, Docker or journal is ever asked: every source is a fake.

type personalMonitorFake struct {
	mu        sync.Mutex
	sys       personalMonitorSystem
	storage   storage.Status
	smart     []storage.SmartReport
	hist      map[string][]smarthistory.Sample
	histReads int
	docker    docker.Status
	logs      []diagnose.Entry
	asked     map[string]int
}

func (f *personalMonitorFake) source() personalMonitorSource {
	note := func(what string) {
		if f.asked == nil {
			f.asked = map[string]int{}
		}
		f.asked[what]++
	}
	return personalMonitorSource{
		System: func() (personalMonitorSystem, bool) {
			f.mu.Lock()
			defer f.mu.Unlock()
			note("system")
			return f.sys, true
		},
		Storage: func(context.Context) (storage.Status, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			note("storage")
			return f.storage, nil
		},
		Smart: func(context.Context) ([]storage.SmartReport, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			note("smart")
			return f.smart, nil
		},
		SmartHistory: func(r storage.SmartReport) ([]smarthistory.Sample, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.histReads++
			return f.hist[r.Serial], nil
		},
		Docker: func(context.Context) (docker.Status, bool) {
			f.mu.Lock()
			defer f.mu.Unlock()
			note("docker")
			return f.docker, true
		},
		UPS: func() (ups.Status, bool) { return ups.Status{Mode: "none"}, false },
		Logs: func(_ context.Context, after string, _ time.Time) ([]diagnose.Entry, string, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			note("logs")
			out := f.logs
			f.logs = nil
			return out, "c1", nil
		},
	}
}

func (f *personalMonitorFake) set(fn func(f *personalMonitorFake)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

type personalMonitorFixture struct {
	*personalRunFixture
	fake *personalMonitorFake
	mon  *personalMonitor
}

func newPersonalMonitorFixture(t *testing.T) *personalMonitorFixture {
	t.Helper()
	f := newPersonalRunFixture(t)
	fake := &personalMonitorFake{sys: personalMonitorSystem{CPU: 10, RAMTotal: 1000, RAMAvailable: 800},
		storage: storage.Status{Volumes: []storage.Volume{{Name: "tank", State: storage.VolumeOK, Mounted: true, SizeBytes: 100, UsedBytes: 40}}}}
	m := f.ts.server.personalMonitorRT()
	m.manual, m.src = true, fake.source()
	m.started = f.clock.get().Add(-time.Hour) // settled: no restart in these tests
	return &personalMonitorFixture{personalRunFixture: f, fake: fake, mon: m}
}

func (f *personalMonitorFixture) tick(t *testing.T, n int) {
	t.Helper()
	for range n {
		f.clock.add(time.Minute)
		f.ts.server.personalMonitorTick(t.Context(), f.clock.get())
	}
}

func (f *personalMonitorFixture) alarms() []personalPush {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []personalPush
	for _, p := range f.pushes {
		if p.Kind == personalPushAlarm {
			out = append(out, p)
		}
	}
	return out
}

func (f *personalMonitorFixture) rule(t *testing.T, in map[string]any) pa.MonitorRule {
	t.Helper()
	return personalHTTP[pa.MonitorRule](t, f.ts, f.ts.client, "POST", "/monitor/rules", in)
}

func (f *personalMonitorFixture) cpu(v float64) {
	f.fake.set(func(x *personalMonitorFake) { x.sys.CPU = v })
}

func (f *personalMonitorFixture) work(t *testing.T) {
	t.Helper()
	for range 12 {
		lease, err := f.ts.server.personalClaim()
		if err != nil {
			t.Fatal(err)
		}
		if lease == "" {
			return
		}
		apply, err := f.ts.server.personalStep(t.Context(), lease, false)
		if err != nil {
			t.Fatal(err)
		}
		if apply {
			if _, err := f.ts.server.personalStep(t.Context(), lease, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Fatal("the worker did not come to rest")
}

// Acceptance: CPU at 95 % for 10 fake minutes is exactly one push, none in
// the next 30 minutes; back down, "wieder in Ordnung"; again within the
// cooldown of 60 minutes, the alarm waits for its end.
func TestPersonalMonitor183GCPUOnePushCooldownResolve(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	r := f.rule(t, map[string]any{"template": "cpu-high"})
	if r.Metric != "cpu" || r.Threshold != 90 || r.ForMinutes != 10 || r.Severity != "warn" || r.Template != "cpu-high" {
		t.Fatalf("rule from template: %+v", r)
	}
	f.cpu(95)
	f.tick(t, 10)
	if n := len(f.alarms()); n != 0 {
		t.Fatalf("alarm before 10 minutes: %d", n)
	}
	view := personalHTTP[personalMonitorView](t, f.ts, f.ts.client, "GET", "/monitor/state", nil)
	if len(view.Rules) != 1 || view.Rules[0].Status != "pending" || len(view.Rules[0].Targets[0].Spark) == 0 {
		t.Fatalf("pending: %+v", view)
	}
	f.tick(t, 1)
	alarms := f.alarms()
	if len(alarms) != 1 || !strings.Contains(alarms[0].Body, "CPU hoch") || !strings.Contains(alarms[0].Body, "95 %") || !alarms[0].High {
		t.Fatalf("alarm after 10 minutes: %+v", alarms)
	}
	fired := f.clock.get()
	f.tick(t, 30)
	if n := len(f.alarms()); n != 1 {
		t.Fatalf("second push within 30 minutes: %d", n)
	}
	// Hysteresis 5: 88 % stays firing, 50 % resolves.
	f.cpu(88)
	f.tick(t, 1)
	if n := len(f.alarms()); n != 1 {
		t.Fatalf("resolved above threshold − hysteresis: %d", n)
	}
	f.cpu(50)
	f.tick(t, 1)
	alarms = f.alarms()
	if len(alarms) != 2 || !strings.Contains(alarms[1].Body, "Wieder in Ordnung") {
		t.Fatalf("resolved: %+v", alarms)
	}
	// Again high, firing after 10 minutes but within the cooldown.
	f.cpu(97)
	for f.clock.get().Sub(fired) < 59*time.Minute {
		f.tick(t, 1)
	}
	view = personalHTTP[personalMonitorView](t, f.ts, f.ts.client, "GET", "/monitor/state", nil)
	if n := len(f.alarms()); n != 2 || view.Rules[0].Status != "firing" || view.Rules[0].Targets[0].Held != "cooldown" {
		t.Fatalf("alarm within the cooldown: %d %+v", n, view.Rules[0])
	}
	f.tick(t, 1)
	if n := len(f.alarms()); n != 3 {
		t.Fatalf("alarm after the cooldown: %d", n)
	}
}

// Flapping: three changes within 30 minutes give one message "wechselt
// häufig" (bundled), then rest until 30 calm minutes.
func TestPersonalMonitor183GFlapping(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	f.rule(t, map[string]any{"metric": "cpu", "op": ">", "threshold": 90, "title": "CPU"})
	for i := range 20 {
		f.cpu(map[bool]float64{true: 95, false: 50}[i%2 == 0])
		f.tick(t, 1)
	}
	alarms := f.alarms()
	if len(alarms) != 2 || !strings.HasPrefix(alarms[0].Body, "Warnung: CPU") || !strings.Contains(alarms[1].Body, "wechselt häufig") {
		t.Fatalf("flapping: %+v", alarms)
	}
	f.cpu(50)
	f.tick(t, 31)
	if len(f.alarms()) != 2 {
		t.Fatal("message while calming down")
	}
	f.mon.mu.Lock()
	for _, st := range f.mon.states {
		if st.Flapping {
			t.Fatal("still flapping after 30 calm minutes")
		}
	}
	f.mon.mu.Unlock()
}

// Acceptance: a rise of the reallocated sectors within 7 days is found from
// a fake smarthistory, which is read once per disk and day.
func TestPersonalMonitor183GSmartRise(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	zone := f.ts.server.personalZone()
	day := func(n int) string { return f.clock.get().In(zone).AddDate(0, 0, -n).Format(time.DateOnly) }
	u := func(v uint64) *uint64 { return &v }
	f.fake.set(func(x *personalMonitorFake) {
		x.smart = []storage.SmartReport{
			{Disk: "sda", Serial: "S1", Model: "M", Role: "data", State: "ok", Values: &storage.SmartValues{ReallocatedSectors: u(3), PendingSectors: u(0)}},
			{Disk: "sdb", Serial: "S2", Model: "M", Role: "data", State: "ok", Values: &storage.SmartValues{ReallocatedSectors: u(5), PendingSectors: u(0)}},
		}
		x.hist = map[string][]smarthistory.Sample{
			"S1": {{Day: day(10), Reallocated: u(0)}, {Day: day(6), Reallocated: u(0), Pending: u(0)}, {Day: day(1), Reallocated: u(1), Pending: u(0)}},
			"S2": {{Day: day(6), Reallocated: u(5), Pending: u(0)}, {Day: day(1), Reallocated: u(5), Pending: u(0)}},
		}
	})
	f.rule(t, map[string]any{"template": "smart-rise"})
	f.tick(t, 3)
	alarms := f.alarms()
	if len(alarms) != 1 || !strings.Contains(alarms[0].Body, "SMART-Anstieg (sda)") || !strings.Contains(alarms[0].Body, "+3 in 7 Tagen") ||
		strings.Contains(alarms[0].Body, "sdb") {
		t.Fatalf("SMART rise: %+v", alarms)
	}
	if f.fake.histReads != 2 {
		t.Fatalf("history read %d times, want once per disk and day", f.fake.histReads)
	}
}

// Acceptance: RAID degraded alarms at once (ForMinutes 0), crit.
func TestPersonalMonitor183GRaidAtOnce(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	r := f.rule(t, map[string]any{"template": "raid-degraded"})
	if r.ForMinutes != 0 || r.Severity != "crit" {
		t.Fatalf("template: %+v", r)
	}
	f.tick(t, 2)
	if len(f.alarms()) != 0 {
		t.Fatal("alarm while healthy")
	}
	f.fake.set(func(x *personalMonitorFake) { x.storage.Volumes[0].State = storage.VolumeDegraded })
	f.tick(t, 1)
	alarms := f.alarms()
	if len(alarms) != 1 || !alarms[0].High || !strings.Contains(alarms[0].Body, "Kritisch: RAID beeinträchtigt (tank) – beeinträchtigt") {
		t.Fatalf("RAID alarm: %+v", alarms)
	}
	// Only what the rules need is asked.
	if f.fake.asked["docker"] != 0 || f.fake.asked["logs"] != 0 || f.fake.asked["smart"] != 0 {
		t.Fatalf("sources asked without need: %v", f.fake.asked)
	}
}

// Acceptance: with Ollama offline the alarm goes out anyway; the analysis
// run fails on its own.
func TestPersonalMonitor183GOllamaOffline(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	f.ts.server.personal.localModel, _ = agent.NewOllama("http://127.0.0.1:1")
	f.rule(t, map[string]any{"template": "raid-degraded", "action": "agent_run"})
	f.fake.set(func(x *personalMonitorFake) { x.storage.Volumes[0].State = storage.VolumeFailed })
	f.tick(t, 1)
	if n := len(f.alarms()); n != 1 {
		t.Fatalf("alarm with Ollama offline: %d", n)
	}
	var task pa.Task
	for _, x := range personalHTTP[[]pa.Task](t, f.ts, f.ts.client, "GET", "/tasks", nil) {
		if x.Repeat.Kind == "monitor" {
			task = x
		}
	}
	if task.ID == "" || task.Title != "Alarmanalyse" || !task.Next.IsZero() {
		t.Fatalf("analysis task: %+v", task)
	}
	f.work(t)
	runs := f.runs(t, task.ID)
	if len(runs) != 1 || runs[0].Trigger != "monitor" || runs[0].Status == "done" {
		t.Fatalf("analysis run: %+v", runs)
	}
	if n := len(f.alarms()); n != 1 {
		t.Fatalf("alarms: %d", n)
	}
	// At most one analysis per rule in 15 minutes.
	f.fake.set(func(x *personalMonitorFake) { x.storage.Volumes[0].State = storage.VolumeOK })
	f.tick(t, 1)
	f.fake.set(func(x *personalMonitorFake) { x.storage.Volumes[0].State = storage.VolumeFailed })
	f.tick(t, 1)
	if runs := f.runs(t, task.ID); len(runs) != 1 {
		t.Fatalf("second analysis within 15 minutes: %+v", runs)
	}
}

// Acceptance: agent_run gives an analysis and an approval for a change,
// never the change itself – even with every class on "Selbstständig".
func TestPersonalMonitor183GAnalysisProposesOnly(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	auto := map[string]string{"read": "auto", "own_low": "auto", "own_change": "auto", "critical": "auto"}
	personalHTTP[pa.State](t, f.ts, f.ts.client, "PUT", "/settings", map[string]any{"unattended": map[string]any{"classes": auto, "foreign": auto},
		"rights": map[string]string{personalMonitorChange: "auto", "change.free": "auto"}})
	r := f.rule(t, map[string]any{"metric": "cpu", "op": ">", "threshold": 90, "title": "CPU hoch", "action": "agent_run"})
	f.model.add(personalRunReply{body: personalCallReply("metrics_now", `{}`)},
		personalRunReply{body: personalCallReply("monitor_rule_update", `{"id":"`+r.ID+`","threshold":99}`)},
		personalRunReply{body: personalCallReply("tasks_create", `{"title":"Lüfter prüfen","due":"2026-12-10"}`)},
		personalRunReply{body: personalCallReply("notify_me", `{"text":"Analyse: ein Container rechnet seit 10 Minuten; Vorschlag wartet auf Freigabe."}`)},
		personalRunReply{body: personalTextReply("Analyse geschickt.")})
	f.cpu(96)
	f.tick(t, 1)
	if n := len(f.alarms()); n != 1 {
		t.Fatalf("alarm: %d", n)
	}
	f.work(t)
	first := f.model.requests[0]
	if !strings.Contains(first.Messages[len(first.Messages)-1].Content, "Anlass – Überwachungsregel") {
		t.Fatalf("reason missing: %+v", first.Messages)
	}
	if res := f.model.last().toolResult("monitor_rule_update"); !strings.Contains(res, "queued") {
		t.Fatalf("the change was not queued: %s", res)
	}
	aps := personalHTTP[[]personalApprovalView](t, f.ts, f.ts.client, "GET", "/approvals?state=pending", nil)
	// Also a harmless own action (own_low, at "Selbstständig") waits.
	if len(aps) != 2 || !slices.ContainsFunc(aps, func(a personalApprovalView) bool { return a.Class == pa.ClassOwnChange }) ||
		!slices.ContainsFunc(aps, func(a personalApprovalView) bool { return a.Class == pa.ClassOwnLow }) {
		t.Fatalf("approvals: %+v", aps)
	}
	if res := f.model.last().toolResult("tasks_create"); !strings.Contains(res, "queued") {
		t.Fatalf("tasks_create was not queued: %s", res)
	}
	rules := personalHTTP[[]pa.MonitorRule](t, f.ts, f.ts.client, "GET", "/monitor/rules", nil)
	if len(rules) != 1 || rules[0].Threshold != 90 {
		t.Fatalf("the rule changed without approval: %+v", rules)
	}
	f.mu.Lock()
	var kinds []string
	for _, p := range f.pushes {
		kinds = append(kinds, p.Kind)
	}
	f.mu.Unlock()
	if len(kinds) < 2 || kinds[0] != personalPushAlarm || !strings.Contains(strings.Join(kinds, ","), personalPushMessage) {
		t.Fatalf("pushes (alarm first, then the analysis): %v", kinds)
	}
}

// Rights: users get neither the routes nor the tools.
func TestPersonalMonitor183GRights(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	r := f.rule(t, map[string]any{"template": "cpu-high"})
	guest, err := f.ts.users.Create("bea", testPassword, auth.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	other := f.ts.newClient()
	if res, _ := f.ts.do(other, "POST", "/api/v1/login", credentials{Name: guest.Name, Password: testPassword}); res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	for _, c := range []struct{ method, path string }{{"GET", "/monitor/rules"}, {"POST", "/monitor/rules"}, {"PUT", "/monitor/rules/" + r.ID},
		{"DELETE", "/monitor/rules/" + r.ID}, {"GET", "/monitor/state"}, {"POST", "/monitor/rules/" + r.ID + "/test"}, {"GET", "/monitor/templates"}} {
		if code := personalStatus(t, f.ts, other, c.method, c.path, map[string]any{"template": "cpu-high"}); code != 403 {
			t.Fatalf("%s %s for a user: %d", c.method, c.path, code)
		}
	}
	for _, mt := range f.ts.server.personalModelTools(guest) {
		if strings.HasPrefix(mt.Name, "monitor_") || mt.Name == "metrics_now" || mt.Name == "smart_history" {
			t.Fatalf("tool for a user: %s", mt.Name)
		}
	}
	if err := f.ts.server.personalTxn(guest, false, func(a *personalAccount) error {
		for _, id := range []string{personalMonitorRead, personalMonitorChange} {
			if c := personalCap(f.ts.server.personal.tools[id], a, guest); c.Effective != pa.Never {
				t.Fatalf("%s for a user: %s", id, c.Effective)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Invalid rules are refused.
	for _, in := range []map[string]any{{"metric": "wetter"}, {"metric": "cpu", "threshold": 150}, {"metric": "cpu", "op": "rise"},
		{"metric": "raid_state", "states": []string{"kaputt"}}, {"metric": "log_pattern", "target": "x"}, {"metric": "cpu", "severity": "laut"}} {
		if code := personalStatus(t, f.ts, f.ts.client, "POST", "/monitor/rules", in); code != 400 {
			t.Fatalf("invalid rule %v: %d", in, code)
		}
	}
	// Test alarm: through personalPush, marked as a test.
	out := personalHTTP[map[string]bool](t, f.ts, f.ts.client, "POST", "/monitor/rules/"+r.ID+"/test", nil)
	if alarms := f.alarms(); !out["sent"] || len(alarms) != 1 || !strings.Contains(alarms[0].Title, "Test") || alarms[0].Tag != "personal-monitor-test" {
		t.Fatalf("test alarm: %v %+v", out, alarms)
	}
}

// Load: the ring stays bounded however many series and minutes come.
func TestPersonalMonitorRingBounded(t *testing.T) {
	var r personalMonitorRing
	start := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	for k := range 1000 {
		for m := range 3000 {
			r.add("s"+string(rune('a'+k%26))+strings.Repeat("x", k/26), start.Add(time.Duration(m)*time.Minute), float64(m))
		}
	}
	if len(r.series) != personalMonitorSeriesMax || r.full == 0 {
		t.Fatalf("series %d, full %d", len(r.series), r.full)
	}
	pts := r.points("sa", start, start.Add(3000*time.Minute))
	if len(pts) != personalMonitorRingLen || pts[0].Value != 3000-personalMonitorRingLen || pts[len(pts)-1].Value != 2999 {
		t.Fatalf("points %d first %v", len(pts), pts[0])
	}
	if bytes := int(unsafe.Sizeof(personalMonitorSeries{})) * len(r.series); bytes > 3<<20+512<<10 {
		t.Fatalf("ring takes %d bytes", bytes)
	}
	r.keep(map[string]bool{"sa": true})
	if len(r.series) != 1 {
		t.Fatal("series not dropped")
	}
}

// The state machine as a table: hysteresis, pending, state rules, gates.
func TestPersonalMonitor183GStateTable(t *testing.T) {
	zone := time.UTC
	start := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	f := false
	on := true
	cases := []struct {
		name   string
		rule   pa.MonitorRule
		acc    personalMonitorAccount
		values []any // float64 or string (state); nil: unknown
		want   string
	}{
		{"pending then firing", pa.MonitorRule{Metric: "cpu", Op: ">", Threshold: 90, ForMinutes: 3}, personalMonitorAccount{}, []any{95.0, 95.0, 95.0, 95.0}, "pending,pending,pending,firing:alarm"},
		{"pending broken", pa.MonitorRule{Metric: "cpu", Op: ">", Threshold: 90, ForMinutes: 3}, personalMonitorAccount{}, []any{95.0, 80.0, 95.0}, "pending,ok,pending"},
		{"hysteresis", pa.MonitorRule{Metric: "cpu", Op: ">", Threshold: 90, Hysteresis: 5}, personalMonitorAccount{}, []any{95.0, 87.0, 86.0, 85.0}, "firing:alarm,firing,firing,ok:resolved"},
		{"below with hysteresis", pa.MonitorRule{Metric: "ups", Attr: "charge", Op: "<", Threshold: 30, Hysteresis: 10}, personalMonitorAccount{}, []any{20.0, 35.0, 41.0}, "firing:alarm,firing,ok:resolved"},
		{"state in", pa.MonitorRule{Metric: "raid_state", Op: "in", States: []string{"degraded"}, Severity: "crit"}, personalMonitorAccount{}, []any{"ok", "degraded", "ok"}, "ok,firing:alarm,ok:resolved"},
		{"info: no resolved", pa.MonitorRule{Metric: "raid_state", Op: "in", States: []string{"rebuilding"}, Severity: "info"}, personalMonitorAccount{}, []any{"rebuilding", "ok"}, "firing:alarm,ok"},
		{"unknown holds", pa.MonitorRule{Metric: "cpu", Op: ">", Threshold: 90}, personalMonitorAccount{}, []any{95.0, nil, nil, 95.0}, "firing:alarm,firing,firing,firing"},
		{"maintenance holds", pa.MonitorRule{Metric: "cpu", Op: ">", Threshold: 90, Maintenance: &pa.QuietHours{From: "09:00", To: "10:02"}}, personalMonitorAccount{}, []any{95.0, 95.0, 95.0}, "firing,firing,firing:alarm"},
		{"quiet allowed holds warn", pa.MonitorRule{Metric: "cpu", Op: ">", Threshold: 90, QuietAllowed: true}, personalMonitorAccount{quiet: &pa.QuietHours{From: "09:00", To: "11:00"}}, []any{95.0}, "firing"},
		{"quiet never holds crit", pa.MonitorRule{Metric: "cpu", Op: ">", Threshold: 90, QuietAllowed: true, Severity: "crit"}, personalMonitorAccount{quiet: &pa.QuietHours{From: "09:00", To: "11:00"}}, []any{95.0}, "firing:alarm"},
		{"quiet not allowed", pa.MonitorRule{Metric: "cpu", Op: ">", Threshold: 90}, personalMonitorAccount{quiet: &pa.QuietHours{From: "09:00", To: "11:00"}}, []any{95.0}, "firing:alarm"},
		{"alarms switched off", pa.MonitorRule{Metric: "cpu", Op: ">", Threshold: 90, Action: "agent_run"}, personalMonitorAccount{prefs: pa.NoticePrefs{Alarm: &f}}, []any{95.0}, "firing:covered"},
		{"alarms switched on", pa.MonitorRule{Metric: "cpu", Op: ">", Threshold: 90}, personalMonitorAccount{prefs: pa.NoticePrefs{Alarm: &on}}, []any{95.0}, "firing:alarm"},
		{"log pattern: no resolved", pa.MonitorRule{Metric: "log_pattern", Target: "segfault", Op: ">"}, personalMonitorAccount{}, []any{2.0, 0.0, 1.0}, "firing:alarm,ok,firing"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := personalMonitorCheck(&c.rule); err != nil {
				t.Fatal(err)
			}
			m := &personalMonitor{nas: map[string]time.Time{}}
			st := &personalMonitorState{Phase: "ok"}
			var got []string
			for i, v := range c.values {
				p := personalMonitorPoint{Known: v != nil}
				switch x := v.(type) {
				case float64:
					p.Value = x
				case string:
					p.State = x
				}
				out := st.Phase
				items := m.step(&c.acc, c.rule, st, p, start.Add(time.Duration(i)*time.Minute), zone, true)
				out = st.Phase
				for _, it := range items {
					out += ":" + it.Kind
				}
				got = append(got, out)
			}
			if strings.Join(got, ",") != c.want {
				t.Fatalf("got %s, want %s", strings.Join(got, ","), c.want)
			}
		})
	}
}

// Bundling: rules firing together are one push; further ones within five
// minutes one more push at the end of them; crit never waits.
func TestPersonalMonitor183GBundling(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	f.rule(t, map[string]any{"metric": "cpu", "op": ">", "threshold": 90, "title": "CPU hoch"})
	f.rule(t, map[string]any{"metric": "ram", "op": ">", "threshold": 50, "title": "RAM knapp"})
	f.rule(t, map[string]any{"metric": "disk_used", "op": ">", "threshold": 80, "title": "Voll"})
	f.rule(t, map[string]any{"metric": "swap", "op": ">", "threshold": 50, "title": "Swap"})
	f.rule(t, map[string]any{"template": "raid-degraded"})
	f.cpu(95)
	f.fake.set(func(x *personalMonitorFake) { x.sys.RAMAvailable = 100 })
	f.tick(t, 1)
	alarms := f.alarms()
	if len(alarms) != 1 || !strings.HasPrefix(alarms[0].Body, "2 Warnungen: ") || !strings.Contains(alarms[0].Body, "CPU hoch") || !strings.Contains(alarms[0].Body, "RAM knapp") {
		t.Fatalf("together: %+v", alarms)
	}
	f.fake.set(func(x *personalMonitorFake) { x.storage.Volumes[0].UsedBytes = 90 })
	f.tick(t, 1)
	f.fake.set(func(x *personalMonitorFake) { x.sys.SwapTotal, x.sys.SwapFree = 100, 10 })
	f.tick(t, 1)
	if n := len(f.alarms()); n != 1 {
		t.Fatalf("held within five minutes: %d", n)
	}
	f.tick(t, 3)
	alarms = f.alarms()
	if len(alarms) != 2 || !strings.HasPrefix(alarms[1].Body, "2 Warnungen: ") || !strings.Contains(alarms[1].Body, "Voll (tank)") || alarms[1].Tag != alarms[0].Tag {
		t.Fatalf("bundle: %+v", alarms)
	}
	// Within the new window "wieder in Ordnung" waits; crit takes it along at once.
	f.cpu(10)
	f.tick(t, 1)
	if n := len(f.alarms()); n != 2 {
		t.Fatalf("not held: %d", n)
	}
	f.fake.set(func(x *personalMonitorFake) { x.storage.Volumes[0].State = storage.VolumeDegraded })
	f.tick(t, 1)
	alarms = f.alarms()
	if len(alarms) != 3 || !strings.Contains(alarms[2].Body, "RAID beeinträchtigt") || !strings.Contains(alarms[2].Body, "CPU hoch (wieder in Ordnung)") || !alarms[2].High {
		t.Fatalf("crit waits: %+v", alarms)
	}
}

// Deduplication: what the NAS reported itself (its bell and push) does not
// alarm a second time; another volume still does.
func TestPersonalMonitor183GDedupNAS(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	f.rule(t, map[string]any{"template": "raid-degraded"})
	f.rule(t, map[string]any{"template": "disk-hot", "forMinutes": 0})
	f.fake.set(func(x *personalMonitorFake) {
		x.storage.Volumes = append(x.storage.Volumes, storage.Volume{Name: "media", State: storage.VolumeOK, Mounted: true, SizeBytes: 10, UsedBytes: 1})
		x.storage.Disks = []storage.Disk{{Name: "sdb", Serial: "SER2", Model: "M", Role: "data", Smart: &storage.Smart{Healthy: true, TemperatureC: 40}}}
	})
	f.tick(t, 1)
	f.ts.server.personalOnEvent(notify.Message{Time: f.clock.get(), Kind: "volume_degraded", Subject: "tank"})
	f.ts.server.personalOnEvent(notify.Message{Time: f.clock.get(), Kind: "disk_hot", Subject: "sdb (M, SER2)"})
	f.fake.set(func(x *personalMonitorFake) {
		x.storage.Volumes[0].State = storage.VolumeDegraded
		x.storage.Disks[0].Smart.TemperatureC = 60
	})
	f.tick(t, 1)
	if n := len(f.alarms()); n != 0 {
		t.Fatalf("alarm beside the NAS's message: %+v", f.alarms())
	}
	view := personalHTTP[personalMonitorView](t, f.ts, f.ts.client, "GET", "/monitor/state", nil)
	covered := 0
	for _, rv := range view.Rules {
		for _, tv := range rv.Targets {
			if tv.Phase == "firing" && tv.Covered == "nas" {
				covered++
			}
		}
	}
	if covered != 2 {
		t.Fatalf("covered by the NAS: %+v", view.Rules)
	}
	f.fake.set(func(x *personalMonitorFake) { x.storage.Volumes[1].State = storage.VolumeFailed })
	f.tick(t, 1)
	if alarms := f.alarms(); len(alarms) != 1 || !strings.Contains(alarms[0].Body, "(media)") {
		t.Fatalf("another volume: %+v", alarms)
	}
}

// Restart: nothing for 5 minutes, then a crit that still holds goes out at
// once (not swallowed), one push, marked; a warning after its ForMinutes.
func TestPersonalMonitor183GRestart(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	f.rule(t, map[string]any{"template": "raid-degraded"})
	f.rule(t, map[string]any{"template": "cpu-high"})
	f.rule(t, map[string]any{"template": "volume-85", "forMinutes": 10})
	f.mon.started = time.Time{} // titand just started
	f.cpu(95)
	f.fake.set(func(x *personalMonitorFake) {
		x.storage.Volumes[0].State = storage.VolumeDegraded
		x.storage.Volumes[0].UsedBytes = 99
	})
	f.tick(t, 5)
	if n := len(f.alarms()); n != 0 {
		t.Fatalf("alarm while settling: %d", n)
	}
	f.tick(t, 1)
	alarms := f.alarms()
	if len(alarms) != 1 || !strings.HasPrefix(alarms[0].Body, "Nach dem Neustart – ") || !strings.Contains(alarms[0].Body, "RAID beeinträchtigt") {
		t.Fatalf("after settling: %+v", alarms)
	}
	f.tick(t, 20)
	alarms = f.alarms()
	if len(alarms) != 2 || !strings.Contains(alarms[1].Body, "CPU hoch") || !strings.Contains(alarms[1].Body, "Volume fast voll") || strings.Contains(alarms[1].Body, "Wieder") {
		t.Fatalf("after ForMinutes: %+v", alarms)
	}
}

// Zeitumstellung: ForMinutes and Cooldown count elapsed minutes, not the
// wall clock, on 28.03.2027 and 31.10.2027 (Europe/Berlin).
func TestPersonalMonitor183GClockChanges(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no zone data")
	}
	for _, c := range []struct {
		name        string
		start       time.Time
		fire, again string
	}{
		{"spring", time.Date(2027, 3, 28, 1, 55, 0, 0, berlin), "03:05", "04:05"},
		{"autumn", time.Date(2027, 10, 31, 0, 55, 0, 0, time.UTC), "02:05", "03:05"}, // 02:55 CEST
	} {
		t.Run(c.name, func(t *testing.T) {
			r := pa.MonitorRule{Metric: "cpu", Op: ">", Threshold: 90, ForMinutes: 10}
			if err := personalMonitorCheck(&r); err != nil {
				t.Fatal(err)
			}
			m := &personalMonitor{nas: map[string]time.Time{}}
			st := &personalMonitorState{Phase: "ok"}
			var alarms []time.Time
			for i := range 90 {
				now := c.start.Add(time.Duration(i) * time.Minute)
				v := 95.0
				if i >= 11 && i <= 40 {
					v = 10 // resolves, comes back within the cooldown (not flapping)
				}
				for _, it := range m.step(&personalMonitorAccount{}, r, st, personalMonitorPoint{Value: v, Known: true}, now, berlin, true) {
					if it.Kind == "alarm" {
						alarms = append(alarms, now)
					}
				}
			}
			if len(alarms) != 2 || alarms[0].Sub(c.start) != 10*time.Minute || alarms[1].Sub(alarms[0]) != time.Hour {
				t.Fatalf("alarms %v", alarms)
			}
			if got := alarms[0].In(berlin).Format("15:04"); got != c.fire {
				t.Fatalf("first alarm at %s, want %s", got, c.fire)
			}
			if got := alarms[1].In(berlin).Format("15:04"); got != c.again {
				t.Fatalf("after the cooldown at %s, want %s", got, c.again)
			}
		})
	}
}

// Container: not running for 5 minutes; a restart loop (3 in 10 minutes).
func TestPersonalMonitor183GContainers(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	f.rule(t, map[string]any{"template": "container-down"})
	f.rule(t, map[string]any{"template": "container-loop"})
	since := f.clock.get()
	f.fake.set(func(x *personalMonitorFake) {
		x.docker = docker.Status{Running: true, Containers: []docker.Container{{Name: "web", State: "running", Since: since}, {Name: "old", State: "exited", StatusText: "Exited (1) 2 days ago"}}}
	})
	f.tick(t, 2)
	for i := range 3 {
		f.fake.set(func(x *personalMonitorFake) {
			x.docker.Containers[0].Since = since.Add(time.Duration(i+1) * time.Minute)
		})
		f.tick(t, 1)
	}
	alarms := f.alarms()
	if len(alarms) != 1 || !strings.Contains(alarms[0].Body, "Neustartschleife (web)") || strings.Contains(alarms[0].Body, "old") {
		t.Fatalf("restart loop: %+v", alarms)
	}
	f.fake.set(func(x *personalMonitorFake) { x.docker.Containers[0].State = "exited" })
	f.tick(t, 6)
	alarms = f.alarms()
	if len(alarms) != 2 || !strings.Contains(alarms[1].Body, "Container gestoppt (web) – gestoppt") {
		t.Fatalf("container down: %+v", alarms)
	}
	health := f.ts.server.personalContainerHealth(t.Context()).(map[string]any)
	data, _ := json.Marshal(health)
	if !strings.Contains(string(data), `"exitCode":1`) {
		t.Fatalf("health: %s", data)
	}
}

// Log patterns read the journal by its cursor; a match alarms, no "wieder
// in Ordnung".
func TestPersonalMonitor183GLogPattern(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	f.rule(t, map[string]any{"template": "log-io"})
	f.tick(t, 1)
	f.fake.set(func(x *personalMonitorFake) {
		x.logs = []diagnose.Entry{{Message: "blk_update_request: I/O error, dev sdc, sector 42"}, {Message: "alles gut"}}
	})
	f.tick(t, 3)
	alarms := f.alarms()
	if len(alarms) != 1 || !strings.Contains(alarms[0].Body, "E/A-Fehler") || !strings.Contains(alarms[0].Body, "1 Treffer") {
		t.Fatalf("log: %+v", alarms)
	}
	if f.mon.logCursor != "c1" {
		t.Fatal("cursor not kept")
	}
}

// In a chat monitor_rule_create asks (Nachfragen ab Werk) and saves the
// rule only after the card is approved.
func TestPersonalMonitor183GToolCard(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	f.model.add(personalRunReply{body: personalCallReply("monitor_rule_create", `{"title":"Volume voll","metric":"disk_used","op":">","threshold":90}`)},
		personalRunReply{body: personalTextReply("Vorbereitet – bitte freigeben.")})
	j := personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/jobs", pa.Request{RequestID: "mon-1", Tool: "chat.ask", Prompt: "Warn mich, wenn ein Volume über 90 % voll ist"})
	workOne(t, f.ts.server)
	if !f.model.requests[0].offers("monitor_rule_create") {
		t.Fatal("monitor_rule_create not offered")
	}
	child := personalChild(t, f.ts, j.ID)
	workOne(t, f.ts.server)
	child = personalHTTP[pa.Job](t, f.ts, f.ts.client, "GET", "/jobs/"+child.ID, nil)
	if child.Request.Tool != personalMonitorChange || child.Status != "waiting" || child.Preview == nil || !strings.Contains(child.Preview.Text, "Volume voll: disk_used > 90 %") {
		t.Fatalf("card: %+v", child)
	}
	if rules := personalHTTP[[]pa.MonitorRule](t, f.ts, f.ts.client, "GET", "/monitor/rules", nil); len(rules) != 0 {
		t.Fatal("saved before the approval")
	}
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/jobs/"+child.ID+"/approve", map[string]string{"token": child.Token})
	workOne(t, f.ts.server)
	if rules := personalHTTP[[]pa.MonitorRule](t, f.ts, f.ts.client, "GET", "/monitor/rules", nil); len(rules) != 1 || rules[0].Threshold != 90 || rules[0].Metric != "disk_used" {
		t.Fatalf("rules after the approval: %+v", rules)
	}
	// The monitor knows it without reading the file again.
	f.mon.mu.Lock()
	n := len(f.mon.accounts[personalKey(f.user)].rules)
	f.mon.mu.Unlock()
	if n != 1 {
		t.Fatalf("RAM copy: %d rules", n)
	}
}

// The reading tools: the RAM ring, the note without the longer history,
// SMART, RAID.
func TestPersonalMonitor183GReadTools(t *testing.T) {
	f := newPersonalMonitorFixture(t)
	f.rule(t, map[string]any{"template": "cpu-high"})
	f.cpu(40)
	f.tick(t, 5)
	ctx := t.Context()
	out, err := f.ts.server.personalMetricsHistory(ctx, f.user, json.RawMessage(`{"metric":"cpu","hours":1}`))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(out)
	if !strings.Contains(string(data), "Verlauf ist nicht eingeschaltet") || !strings.Contains(string(data), `"samples":5`) || !strings.Contains(string(data), `"avg":40`) {
		t.Fatalf("metrics_history: %s", data)
	}
	u := func(v uint64) *uint64 { return &v }
	f.fake.set(func(x *personalMonitorFake) {
		x.smart = []storage.SmartReport{{Disk: "sda", Serial: "S1", Role: "data", State: "ok", Values: &storage.SmartValues{ReallocatedSectors: u(4)}}}
		x.hist = map[string][]smarthistory.Sample{"S1": {{Day: f.clock.get().AddDate(0, 0, -20).Format(time.DateOnly), Reallocated: u(1)}}}
		x.storage.Volumes[0].State = storage.VolumeRebuilding
		x.storage.Volumes[0].Sync = &storage.Sync{Percent: 42.5}
	})
	out, err = f.ts.server.personalSmartHistory(ctx, f.user, json.RawMessage(`{"disk":"sda"}`))
	data, _ = json.Marshal(out)
	if err != nil || !strings.Contains(string(data), `"30d":{"reallocated":3}`) {
		t.Fatalf("smart_history: %s %v", data, err)
	}
	out, err = f.ts.server.personalRaidStatus(ctx)
	data, _ = json.Marshal(out)
	if err != nil || !strings.Contains(string(data), `"rebuilding":true`) || !strings.Contains(string(data), `"percent":42.5`) {
		t.Fatalf("raid_status: %s %v", data, err)
	}
	now := f.ts.server.personalMetricsNow(ctx)
	if now["cpuPercent"] != 40.0 {
		t.Fatalf("metrics_now: %v", now)
	}
}
