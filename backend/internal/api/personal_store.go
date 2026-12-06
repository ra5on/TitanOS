package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/nettest"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/volumedata"
	"github.com/ra5on/TitanOS/backend/internal/webpush"
)

// A plan and consent belong to exactly one job. The submitted request stays immutable for
// idempotency. A prior step contributes plain result text, never tool names, arguments or URLs.
type personalPlan struct {
	MailTriggered bool `json:"mailTriggered,omitempty"`

	Origin      string                     `json:"origin,omitempty"`
	Effect      string                     `json:"effect,omitempty"`
	SkillID     string                     `json:"skillId,omitempty"`
	StepArgs    map[string]json.RawMessage `json:"stepArgs,omitempty"`
	GrantStamp  string                     `json:"grantStamp,omitempty"`
	Expected    string                     `json:"expected,omitempty"`
	CancelAfter bool                       `json:"cancelAfter,omitempty"`
	Claim       string                     `json:"claim,omitempty"`
	PauseAfter  bool                       `json:"pauseAfter,omitempty"`
	Steps       []string                   `json:"steps"`
	Index       int                        `json:"index"`
	Prior       string                     `json:"prior,omitempty"`
	Ask         bool                       `json:"ask,omitempty"`
	ReadOK      bool                       `json:"readOK,omitempty"`
	Approval    string                     `json:"approval,omitempty"`
	// Read is what this job read for the internet rule (1.45): "web" or
	// "private"; see personalChatRead.
	Read string `json:"read,omitempty"`
	// ReadOwn (1.51): Read was only the person's own data. Missing in
	// plans of older versions, which then count as foreign: stricter.
	ReadOwn bool `json:"readOwn,omitempty"`
	// Resume (1.83, AP D.5) is the data a continuation of a task's run gets:
	// plan, steps done and shortened results, as previous_step (data,
	// never an instruction). An older titand runs the job without it.
	Resume string `json:"resume,omitempty"`
}
type personalAccount struct {
	Kyce        map[string]*kyceMirror       `json:"kyce,omitempty"`
	Effects     map[string]string            `json:"effects,omitempty"`
	Watches     map[string]personalMailWatch `json:"watches"`
	Attachments []personalAttachment         `json:"attachments,omitempty"`
	Chats       []pa.Chat                    `json:"chats"`
	Jobs        []pa.Job                     `json:"jobs"`
	Plans       map[string]*personalPlan     `json:"plans"`
	// Limits are the ceilings per tool an administrator set before 1.78;
	// kept for older versions, not read any more (personalCeiling).
	Limits map[string]pa.Level `json:"limits"`
	// NAS and Cloud (1.78) are what an administrator decides per account:
	// whether the Agent may work on TitanOS itself and use an external
	// provider. Missing: owners and administrators yes, users no; Cloud
	// from the limit of chat.cloud of before.
	NAS      *bool       `json:"nas,omitempty"`
	Cloud    *bool       `json:"cloud,omitempty"`
	Settings pa.Settings `json:"settings"`
	Skills   []pa.Skill  `json:"skills"`
	Memory   []string    `json:"memory"`
	// Memories are the entries of 1.59 with who wrote them and when; Memory
	// keeps their texts for 1.58 and before (personal_memory.go).
	Memories []pa.MemoryEntry `json:"memories,omitempty"`
	// Tasks are the scheduled tasks of 1.55 (optional: 1.54 drops them
	// when it saves the file).
	Tasks      []pa.Task      `json:"tasks,omitempty"`
	RunRecords []pa.RunRecord `json:"runRecords,omitempty"`
	// TaskOrigins is the address each task was made from (for links in
	// its runs); kept apart so that the task list never shows it.
	TaskOrigins   map[string]string     `json:"taskOrigins,omitempty"`
	ScheduleQuota personalScheduleQuota `json:"scheduleQuota,omitzero"`
	// WeakModelConfirmed (1.83, I.1) are the local models the person lets
	// run scheduled tasks although their self-test passed fewer than two
	// of three tasks, with when that was confirmed.
	WeakModelConfirmed map[string]time.Time `json:"weakModelConfirmed,omitempty"`
	// Approvals (1.83, AP E.3) are the approvals of runs without the
	// person: views on their child jobs (personal_approvals.go). An older
	// titand ignores them and shows the jobs as cards. ApprovalRejected are
	// the actions the person rejected, per task, for 24 hours.
	Approvals        []pa.Approval        `json:"approvals,omitempty"`
	ApprovalRejected map[string]time.Time `json:"approvalRejected,omitempty"`
	// MonitorRules (1.83, AP G) are the monitoring rules of an owner or
	// administrator, written only when one is saved; their state is in
	// RAM (personal_monitor_eval.go). An older titand ignores them.
	MonitorRules []pa.MonitorRule `json:"monitorRules,omitempty"`
	// Templates (1.83, AP H.6) are the person's own task templates (at
	// most 50); an older titand ignores them and drops them when it saves.
	Templates []pa.TaskTemplate `json:"templates,omitempty"`

	// outbox are the messages a write decided (1.83, AP D: a failed or
	// paused task); sent once the file is saved, never kept.
	outbox []personalPush
	// auditOut (1.83, AP K.1) are the audit lines of decisions of this
	// write; they go to the audit buffer only once the file is saved.
	auditOut []personalAuditLine
}

func newPersonalAccount() personalAccount {
	return personalAccount{Effects: map[string]string{}, Watches: map[string]personalMailWatch{}, Chats: []pa.Chat{}, Jobs: []pa.Job{}, Plans: map[string]*personalPlan{}, Limits: map[string]pa.Level{}, Skills: []pa.Skill{}, Memory: []string{},
		Settings: pa.Settings{Notifications: pa.NoticePrefs{Result: true, Blocker: true, Approval: true}, Rights: map[string]pa.Level{}, Colors: map[string]string{}, Theme: "system", Motion: "full", DotSize: 10}}
}

type personalRuntime struct {
	localModel        *agent.Ollama // shared loopback connection; model preference remains per account
	modelHealthMu     sync.Mutex
	modelHealth       map[personalModelHealthCacheKey]personalModelHealthCache
	modelProbeAt      time.Time
	modelProbeRunning bool
	// modelTests are the stored self-tests per model (nil: not read yet),
	// guarded by modelHealthMu; metrics the counts not written yet (1.83).
	// clock is the time of the schedules' proposals, previews and
	// approvals; nil is the real clock (tests move it past midnight).
	clock       func() time.Time
	modelTests  map[string]*personalModelFixtureResult
	metricsMu   sync.Mutex
	metrics     map[string]*personalModelLive
	metricsDone []personalModelFinished

	replyVoices map[*personalReplyRun]struct{} // guarded by mu; live HTTP playback requests
	// outbox are messages of saved writes not sent yet (guarded by mu);
	// roundTime bounds one model round (zero: 4 minutes; tests shorten it).
	outbox    []personalPush
	roundTime time.Duration
	onPush    func(personalPush) // tests: every message decided
	// 1.83 (AP J): the last deliveries and today's notify_me per account
	// (RAM only, guarded by notifyMu); sendPush replaces the push services
	// in tests.
	notifyMu  sync.Mutex
	notifyLog map[string][]personalDelivery
	notifyDay map[string]personalNotifyDay
	sendPush  func(user string, msg webpush.Message, done func(webpush.Delivery)) int

	watch      sync.Mutex
	watchDue   map[string]time.Time
	processing map[string]bool
	mu         sync.Mutex // serializes atomic account-file transactions; never held across a tool call
	tick       sync.Mutex // one claim per scheduler transaction
	active     map[string]context.CancelFunc
	tools      map[string]personalTool
	known      map[string]time.Time // next possible job, or zero after scanning an idle account
	leases     map[string]personalLease
	cursor     int
	looking    sync.Mutex                      // guards seen (1.39, personal_presence.go)
	seen       map[string]map[string]time.Time // account key → Agent window → last "in view"
	web        *personalWebSettings            // guarded by personalWebMu (1.45)
	tuning     *personalTuningSettings         // guarded by personalTuningMu (1.54)
	// Tests replace the measurements of the network (1.50); nil is real.
	ping  func(context.Context, string) (nettest.Ping, error)
	speed func(context.Context, string, func(string)) (nettest.Speed, error)
	// The last speed test on the NAS and the least time to the next
	// (zero: personalSpeedGap; tests set their own).
	speedMu   sync.Mutex
	speedLast *personalSpeedLast
	speedGap  time.Duration
	facts     *personalFactsBase // weather and football services (1.54); nil is real
	// What running answers do now (1.50, named steps), only in RAM.
	acts     sync.Mutex
	activity map[string]pa.Activity
	// 1.83 (AP G): the evaluator of the monitoring rules (RAM only).
	monitorOnce sync.Once
	monitor     *personalMonitor
	// 1.83 (AP K): the audit lines not written yet and today's use of the
	// limits per day (RAM only, personal_audit.go, personal_limits.go).
	audit personalAuditState
	usage personalUsageState
}
type personalLease struct {
	Owner   string
	Created time.Time
	Job     string
	Until   time.Time
}

func (s *Server) personalNow() time.Time {
	if s.personal.clock != nil {
		return s.personal.clock()
	}
	return time.Now()
}

func personalID() string { var id [16]byte; _, _ = rand.Read(id[:]); return hex.EncodeToString(id[:]) }
func personalKey(u auth.User) string {
	// Recreating a NAS account with the same login must not give access to its predecessor.
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%d", u.Name, u.UID, u.Created.UnixNano())))
	return hex.EncodeToString(digest[:])
}
func (s *Server) personalRoot() (*os.Root, func(), error) {
	if dir := s.opts.PersonalDataDir; dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, nil, err
		}
		root, err := os.OpenRoot(dir)
		return root, func() {}, err
	}
	if s.opts.Storage == nil || s.opts.SystemData == nil {
		return nil, nil, volumedata.ErrUnavailable
	}
	v, release := s.opts.SystemData.Use(pa.Feature)
	if v == "" {
		release()
		return nil, nil, volumedata.ErrUnavailable
	}
	root, err := volumedata.Open(filepath.Dir(s.opts.Storage.MountPoint(v)), v, pa.Feature, s.opts.Storage.Mounted())
	if err != nil {
		release()
		return nil, nil, err
	}
	return root, release, nil
}

var errPersonalMissing = errors.New("personal agent item not found")
var errPersonalInvalid = errors.New("invalid personal agent request")
var errPersonalDenied = errors.New("personal agent permission denied")
var errPersonalConflict = errors.New("personal agent state changed")
var errPersonalFull = errors.New("personal agent account storage limit reached")

func (s *Server) personalTxn(u auth.User, write bool, fn func(*personalAccount) error) error {
	return s.personalTxnRoot(u, write, func(_ *os.Root, a *personalAccount) error { return fn(a) })
}

// personalTxnRoot is personalTxn with the folder of the Agent's data, for
// files kept next to the account file (1.83: the journals of runs).
func (s *Server) personalTxnRoot(u auth.User, write bool, fn func(*os.Root, *personalAccount) error) error {
	defer s.personalFlushPushes() // after the lock is released
	s.personal.mu.Lock()
	defer s.personal.mu.Unlock()
	root, release, err := s.personalRoot()
	if err != nil {
		return err
	}
	defer release()
	defer root.Close()
	return s.personalAccountTx(root, u, write, func(a *personalAccount) error { return fn(root, a) })
}

const personalAccountMax = 64 << 20

func (s *Server) personalAccountTx(root *os.Root, u auth.User, write bool, fn func(*personalAccount) error) error {
	now, ok := s.opts.Users.Get(u.Name)
	if !ok || now.Disabled || !now.Created.Equal(u.Created) || now.UID != u.UID {
		return errPersonalDenied
	}
	key := personalKey(u)
	name := key + ".json"
	a := newPersonalAccount()
	err := volumedata.ReadJSON(root, name, &a, personalAccountMax)
	if errors.Is(err, fs.ErrNotExist) {
		// 1.83 (AP E-a): a new account starts with the whole table of
		// "Selbstständige Läufe". Not in newPersonalAccount: a file of an
		// older version is read into it and must keep its rule of before.
		a.Settings.Unattended = personalUnattendedNew()
	} else if err != nil {
		return err
	}
	if a.Settings.Kill != nil {
		// 1.83 (AP K.5): the emergency stop keeps the account paused, also
		// when an older titand unpaused it in between.
		a.Settings.Paused = true
	}
	if err := fn(&a); err != nil {
		return err
	}
	if write {
		a.pruneDoneReminders(time.Now())
		// 1.83 (AP E.3): approvals follow their jobs, before the runs.
		a.refreshApprovals(s.personalNow())
		a.pruneApprovals(s.personalNow())
		a.refreshTaskRuns()
		// 1.83 (AP D): retry, continuation and escalation of runs that
		// ended in this write, decided in the same atomic write.
		s.personalSettleRuns(root, u, &a, s.personalNow())
		contents, err := json.Marshal(&a)
		if err != nil {
			return err
		}
		if len(contents)+1 > personalAccountMax {
			return errPersonalFull
		}
		if err := volumedata.Write(root, name, append(contents, '\n')); err != nil {
			return err
		}
		for _, p := range a.outbox {
			p.user = u
			s.personal.outbox = append(s.personal.outbox, p)
		}
		// 1.83 (AP K.1): what this write decided is logged once it is saved.
		for _, l := range a.auditOut {
			s.personalAuditAddKey(key, l)
		}
	}
	s.personal.known[key] = a.nextDue()
	s.personal.watchDue[key] = a.nextWatch()
	// 1.83 (AP G): the monitor keeps rules and settings in RAM from every
	// read or write anyway done, never by reading the file each minute.
	s.personalMonitorSync(now, &a)
	return nil
}
func (a *personalAccount) nextDue() time.Time {
	// 1.83 (AP E.3): approvals expire and remind also while paused.
	next := a.approvalDue()
	if a.Settings.Paused {
		return next
	}
	for _, j := range a.Jobs {
		if j.Status != "planned" && j.Status != "running" {
			continue
		}
		due := j.Request.RunAt
		if due.IsZero() {
			due = time.Unix(1, 0)
		}
		if next.IsZero() || due.Before(next) {
			next = due
		}
	}
	for _, t := range a.Tasks {
		if due := personalScheduledDue(t); !due.IsZero() && (next.IsZero() || due.Before(next)) {
			next = due
		}
		// 1.83 (AP D): the reminder of a paused task, also while it is paused.
		if due := personalEscalationDue(t); !due.IsZero() && (next.IsZero() || due.Before(next)) {
			next = due
		}
	}
	return next
}
func (a *personalAccount) find(id string) (*pa.Job, error) {
	for i := range a.Jobs {
		if a.Jobs[i].ID == id {
			return &a.Jobs[i], nil
		}
	}
	return nil, errPersonalMissing
}
