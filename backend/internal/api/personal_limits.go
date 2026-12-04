package api

import (
	"net/http"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.83 (AP K.3): limits per account and day (zone of the NAS), all set by
// the person, all suggestions (not measured): runs without the person
// (200), tool calls of all answers (2000), notify_me (20, AP J), schedules
// the Agent creates (10, AP C), open approvals (20 per run, 50 per account,
// AP E-b) and mails to send (20, AP F). A run over a limit ends failed
// with day_limit and one failure push; an answer of a chat over the limit
// of tool calls gets the refusal as the result of the call.
//
// The counters of runs and tool calls live in RAM only (like the one of
// notify_me): a restart of titand begins the day anew. Nothing is written
// for them; schedules and mails are counted from the account file.
const (
	personalDayRuns     = 200
	personalDayRunsMax  = 1000
	personalDayCalls    = 2000
	personalDayCallsMax = 10000
)

// errPersonalDayLimit ends a run over a limit per day (failed, day_limit).
const errPersonalDayLimit personalFailure = "day_limit"

// personalUsageState counts today's runs and tool calls per account.
type personalUsageState struct {
	mu   sync.Mutex
	days map[string]*personalUsageDay
}

type personalUsageDay struct {
	day   string
	runs  map[string]bool // run ids counted today
	calls int
}

func personalDayRunsOf(v pa.Settings) int {
	if v.Limits != nil && v.Limits.Runs >= 1 && v.Limits.Runs <= personalDayRunsMax {
		return v.Limits.Runs
	}
	return personalDayRuns
}

func personalDayCallsOf(v pa.Settings) int {
	if v.Limits != nil && v.Limits.ToolCalls >= 1 && v.Limits.ToolCalls <= personalDayCallsMax {
		return v.Limits.ToolCalls
	}
	return personalDayCalls
}

// usageDay is today's counter of an account; under u.mu.
func (s *Server) usageDay(key string) *personalUsageDay {
	u := &s.personal.usage
	day := s.personalNow().In(s.personalZone()).Format(time.DateOnly)
	if u.days == nil {
		u.days = map[string]*personalUsageDay{}
	}
	d := u.days[key]
	if d == nil || d.day != day {
		d = &personalUsageDay{day: day, runs: map[string]bool{}}
		u.days[key] = d
	}
	return d
}

// personalDayRun counts a run of today once (its attempts, continuations
// within the same record and restarts are one run); false: the limit is
// reached and this run may not start.
func (s *Server) personalDayRun(key string, v pa.Settings, runID string) bool {
	u := &s.personal.usage
	u.mu.Lock()
	defer u.mu.Unlock()
	d := s.usageDay(key)
	if d.runs[runID] {
		return true
	}
	if len(d.runs) >= personalDayRunsOf(v) {
		return false
	}
	d.runs[runID] = true
	return true
}

// personalDayCall counts one tool call; false: today's limit is reached.
func (s *Server) personalDayCall(key string, v pa.Settings) bool {
	u := &s.personal.usage
	u.mu.Lock()
	defer u.mu.Unlock()
	d := s.usageDay(key)
	if d.calls >= personalDayCallsOf(v) {
		return false
	}
	d.calls++
	return true
}

// personalDayUsed is today's count of runs and tool calls of an account.
func (s *Server) personalDayUsed(key string) (runs, calls int) {
	u := &s.personal.usage
	u.mu.Lock()
	defer u.mu.Unlock()
	d := s.usageDay(key)
	return len(d.runs), d.calls
}

// personalUsageItem is one limit with today's use (GET …/usage).
type personalUsageItem struct {
	ID      string `json:"id"`
	Used    int    `json:"used"`
	Limit   int    `json:"limit"`
	Default int    `json:"default"`
	Min     int    `json:"min"`
	Max     int    `json:"max"`
	// Per says what the limit counts per: "day", "run" or "account" (open
	// approvals at a time).
	Per string `json:"per"`
	// RAM: the counter lives in RAM; a restart begins it anew.
	RAM bool `json:"ram,omitempty"`
}

// personalUsage is the answer of GET …/usage.
type personalUsage struct {
	Day   string              `json:"day"`
	Items []personalUsageItem `json:"items"`
}

// personalUsageRoute is GET /api/v1/personal-agent/usage: the limits of the
// own account with today's use (Einstellungen › Persönliche Rechte ›
// Limits). It reads, it never writes.
func (s *Server) personalUsageRoute(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	out, err := s.personalUsageOf(u)
	personalRespond(w, out, err)
}

func (s *Server) personalUsageOf(u auth.User) (personalUsage, error) {
	now := s.personalNow()
	zone := s.personalZone()
	day := now.In(zone).Format(time.DateOnly)
	key := personalKey(u)
	runs, calls := s.personalDayUsed(key)
	notified := s.personalNotifyUsed(key, now) // its own lock, never inside the account's
	var out personalUsage
	err := s.personalTxn(u, false, func(a *personalAccount) error {
		v := a.Settings
		auto := personalUnattendedOf(v)
		schedules := 0
		if a.ScheduleQuota.Day == day {
			schedules = a.ScheduleQuota.Count
		}
		openAccount, openRun := 0, 0
		perRun := map[string]int{}
		for _, ap := range a.Approvals {
			if personalApprovalOpen(ap.State) {
				openAccount++
				perRun[ap.RunID]++
				openRun = max(openRun, perRun[ap.RunID])
			}
		}
		out = personalUsage{Day: day, Items: []personalUsageItem{
			{ID: "runs", Used: runs, Limit: personalDayRunsOf(v), Default: personalDayRuns, Min: 1, Max: personalDayRunsMax, Per: "day", RAM: true},
			{ID: "toolCalls", Used: calls, Limit: personalDayCallsOf(v), Default: personalDayCalls, Min: 1, Max: personalDayCallsMax, Per: "day", RAM: true},
			{ID: "notify", Used: notified, Limit: personalNotifyDailyOf(v.Notifications), Default: personalNotifyDaily, Min: 1, Max: personalNotifyDailyMax, Per: "day", RAM: true},
			{ID: "schedules", Used: schedules, Limit: personalScheduleLimitOf(v), Default: personalScheduleDailyMax, Min: 1, Max: personalScheduleDayMax, Per: "day"},
			{ID: "mailSends", Used: personalMailSendsToday(a, now, zone), Limit: personalMailSendsLimit(v), Default: personalMailSendsDay, Min: 1, Max: personalMailSendsDayMax, Per: "day"},
			{ID: "pendingRun", Used: openRun, Limit: auto.MaxPending, Default: personalMaxPendingRun, Min: 1, Max: personalMaxPendingRunMax, Per: "run"},
			{ID: "pendingAccount", Used: openAccount, Limit: auto.MaxPendingAccount, Default: personalMaxPendingAccount, Min: 1, Max: personalMaxPendingAccountMax, Per: "account"},
		}}
		return nil
	})
	return out, err
}
