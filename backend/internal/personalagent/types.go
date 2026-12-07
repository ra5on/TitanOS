// Package personalagent stores the account-scoped Agent's work independently of legacy conversations.
package personalagent

import (
	"encoding/json"
	"errors"
	"time"
)

// Feature names the private data directory used by the volume manager.
// Its identifiers follow the 12-byte volume naming contract.
const Feature = "agent-v2"

// ErrNoEffect means the adapter verified that the attempted external action had no effect.
var ErrNoEffect = errors.New("native action was rejected before any change")

type Level string

const (
	Never Level = "never"
	Ask   Level = "ask"
	Auto  Level = "auto"
)

type Source struct {
	Kind  string            `json:"kind"`
	ID    string            `json:"id"`
	Label string            `json:"label,omitempty"`
	Ref   map[string]string `json:"ref,omitempty"`
}
type Request struct {
	// Origin is assigned by the local authenticated HTTP handler for links back to selected originals.
	Origin string `json:"-"`
	// MailTriggered is set only for an observed inbox event by the broker.
	MailTriggered bool `json:"-"`
	// PreviousText is inert data from a preceding step and cannot be posted by a client.
	PreviousText string `json:"-"`
	// PreviousTool names the step PreviousText came from (1.45).
	PreviousTool string `json:"-"`
	// PreviousOwn (1.51): what the job read so far was only own data.
	PreviousOwn bool            `json:"-"`
	Tool        string          `json:"tool"`
	Prompt      string          `json:"prompt,omitempty"`
	Sources     []Source        `json:"sources,omitempty"`
	Args        json.RawMessage `json:"args,omitempty"`
	ChatID      string          `json:"chatId,omitempty"`
	RequestID   string          `json:"requestId"`
	RunAt       time.Time       `json:"runAt,omitzero"`
}
type Preview struct {
	Silent bool `json:"-"`
	// Proposals are follow-up jobs the model of chat.ask proposed (1.45);
	// the broker enqueues them only after the answer finished and passed
	// its final permission check. Never set by a client.
	Proposals []Proposal `json:"-"`
	// Read says what the answer's own tool calls read: "", "web" or
	// "private" (account data). It decides the internet rule of the chat.
	Read string `json:"-"`
	// ReadOwn (1.51): everything Read names was the person's own data –
	// calendars, contacts and reminder lists of the account, none shared
	// by another account. A change after it follows its level; after
	// foreign content the right change.free decides (PLAN 138-3).
	ReadOwn bool            `json:"-"`
	Title   string          `json:"title"`
	Text    string          `json:"text,omitempty"`
	Sources []Source        `json:"sources,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"` // renderable fields bound into the approval
}
type Result struct {
	Silent    bool            `json:"-"`
	Proposals []Proposal      `json:"-"`
	Read      string          `json:"-"`
	ReadOwn   bool            `json:"-"`
	Title     string          `json:"title"`
	Text      string          `json:"text,omitempty"`
	Sources   []Source        `json:"sources,omitempty"`
	Link      string          `json:"link,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

// Proposal is one job the model asked for: a change (always through its
// own preview and the rights of its capability) or a read that needs the
// person first, followed by chat.ask with its result.
type Proposal struct {
	Tool  string          `json:"tool"`
	Args  json.RawMessage `json:"args,omitempty"`
	Steps []string        `json:"steps"`
	// Ask forces the person's approval whatever the level says.
	Ask bool `json:"ask,omitempty"`
	// Change marks a proposed change: its preview is the approval.
	Change bool   `json:"change,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	// Approval (1.83, AP E.3): a run without the person queued this
	// action for approval; it becomes an Approval together with its job.
	// Set by the broker's loop only.
	Approval *Approval `json:"-"`
	// Audit (1.83, AP K.1) is the audit line of the decision about this
	// proposal; it is written when the proposal becomes a job (never for
	// one that is dropped). In memory only, set by the broker's loop.
	Audit any `json:"-"`
}

type Capability struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	App       string `json:"app"`
	Sensitive bool   `json:"sensitive"`
	Effective Level  `json:"effective"`
	Ceiling   Level  `json:"ceiling"`
	// Preferred is the personal level while the account chose none (1.45).
	Preferred Level  `json:"preferred,omitempty"`
	Reason    string `json:"reason,omitempty"`
	// Class (1.83, AP E.2) is the risk class: read, own_low, own_change or
	// critical. Older clients ignore it.
	Class string `json:"class,omitempty"`
	// Change says the capability writes or acts outside the answer (a
	// file, an event, a mail, a setting …): only a job that ran such a
	// step ends with the tick (1.50, PLAN §136 "Nur bei erledigten
	// Aufträgen"). Older clients ignore it.
	Change bool `json:"change,omitempty"`
}
type Audit struct {
	Time  time.Time `json:"time"`
	State string    `json:"state"`
	Tool  string    `json:"tool"`
}
type Receipt struct {
	Step  int       `json:"step"`
	Tool  string    `json:"tool"`
	Title string    `json:"title"`
	At    time.Time `json:"at"`
}
type Job struct {
	CurrentTool    string    `json:"currentTool,omitempty"` // Set from the authorized workflow step in HTTP responses.
	CompletedSteps int       `json:"completedSteps"`
	TotalSteps     int       `json:"totalSteps"`
	Audit          []Audit   `json:"audit,omitempty"`
	Receipts       []Receipt `json:"receipts,omitempty"`
	ID             string    `json:"id"`
	// Parent is the chat.ask job whose model proposed this job (1.45).
	Parent  string    `json:"parent,omitempty"`
	Request Request   `json:"request"`
	Status  string    `json:"status"` // planned, running, waiting, paused, done, failed
	Phase   string    `json:"phase"`  // queued, permission, preparing, approval, executing, complete, uncertain
	Preview *Preview  `json:"preview,omitempty"`
	Token   string    `json:"token,omitempty"`
	Result  *Result   `json:"result,omitempty"`
	Error   string    `json:"error,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Seen    bool      `json:"seen"`
	// Steps are the tools of the job's workflow, and Activity what a
	// running answer does right now (a tool inside the answer, its stage).
	// Both are set in HTTP responses only, for the named steps of the
	// path (1.50, PLAN §136); older clients ignore them.
	Steps    []string  `json:"steps,omitempty"`
	Activity *Activity `json:"activity,omitempty"`
}

// Activity is the tool a running answer calls now (1.50): the model's tool
// name, its stage where the tool reports one (speedtest: latency,
// download, upload; "done" once its result went back to the model) and a
// short detail (the host of a ping, the server of a speed test …).
type Activity struct {
	Tool   string `json:"tool"`
	Stage  string `json:"stage,omitempty"`
	Detail string `json:"detail,omitempty"`
}
type Chat struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Created time.Time `json:"created"`
	// 1.83 (AP H.3), additive: a long chat (more than 20 turns) and the
	// chat of a task with more than three runs keep a short summary
	// (at most 600 characters, made by the local model without tools) of
	// what fell out of the context; SummaryUpTo is the last job (or run of
	// the task) it covers. An older version ignores them.
	Summary     string    `json:"summary,omitempty"`
	SummaryUpTo string    `json:"summaryUpTo,omitempty"`
	SummaryAt   time.Time `json:"summaryAt,omitzero"`
	// SummaryScope is the source set of the turns it covers (as history
	// keeps them apart): only an answer with the same sources sees it.
	SummaryScope string `json:"summaryScope,omitempty"`
}
type NoticePrefs struct {
	Result   bool `json:"result"`
	Blocker  bool `json:"blocker"`
	Approval bool `json:"approval"`
	// 1.83 (AP J), all additive: Reminder and Alarm are on while nil (older
	// files); ShowContent lets a push carry the content (a summary, what
	// an approval is about), off while nil; Daily bounds the messages of
	// notify_me per day (0: 20, 1–100).
	Reminder    *bool `json:"reminder,omitempty"`
	Alarm       *bool `json:"alarm,omitempty"`
	ShowContent *bool `json:"showContent,omitempty"`
	Daily       int   `json:"daily,omitempty"`
}
type Settings struct {
	Notifications NoticePrefs       `json:"notifications"`
	Rights        map[string]Level  `json:"rights"`
	Paused        bool              `json:"paused"`
	Theme         string            `json:"theme"`  // system, light, dark
	Motion        string            `json:"motion"` // full, subtle, off
	DotSize       int               `json:"dotSize"`
	Colors        map[string]string `json:"colors"`
	// 1.54 (PLAN §142/§143), all optional so that 1.53 reads the file:
	// Sources is how many read pages must agree on a time, a result, a
	// price or news (1–5, 0 the default of 2); Profile what the Agent knows
	// about the person; RoutinesOff the Abläufe the person switched off.
	Sources     int             `json:"sources,omitempty"`
	Profile     *Profile        `json:"profile,omitempty"`
	RoutinesOff map[string]bool `json:"routinesOff,omitempty"`
	// Unattended (1.83, AP E) are the rights of runs without the person
	// (task, event, monitor, resume). Missing: the default table for runs
	// and, after foreign content, the right change.free as before; the
	// defaults "after foreign content" apply once the person saves the
	// section or for an account made from 1.83 on. Older versions ignore it.
	Unattended *Unattended `json:"unattended,omitempty"`
	// Limits (1.83) are the account's limits per day. AP F starts it with
	// the approvals of mails to send; AP K adds its own. Missing: defaults.
	Limits *DayLimits `json:"limits,omitempty"`
	// Kill (1.83, AP K.5) is the emergency stop ("Not-Aus"): set, every
	// run was cancelled, tasks and monitoring rules paused (Paused is set
	// too, so an older titand stays paused as well) and open approvals
	// cannot be approved. Only the person lifts it (POST …/kill/resume);
	// it records what it paused for "alles fortsetzen".
	Kill *KillState `json:"kill,omitempty"`
	// Shares (1.91) is what the Agent may do in each file root of the
	// account ("share/Media", "volume/tank"): none, read, create (read and
	// add new files without asking) or edit (also change files, always with
	// a card). A missing root means read. DocFolder is the folder new
	// documents go to ("share/Daten/Kyce"); there the Agent adds new files
	// without asking unless the root is none. Older versions ignore both.
	Shares    map[string]string `json:"shares,omitempty"`
	DocFolder string            `json:"docFolder,omitempty"`
}

// KillState is what the emergency stop did (1.83, AP K.5).
type KillState struct {
	At time.Time `json:"at"`
	// By is "browser" (the person's web session) or "api" (an API token
	// of the account).
	By string `json:"by,omitempty"`
	// WasPaused: "Alle pausieren" was on before; lifting the stop keeps it.
	WasPaused bool `json:"wasPaused,omitempty"`
	// Tasks and Rules are the ids the stop paused (not those the person
	// had paused before); "alles fortsetzen" continues only these.
	Tasks []string `json:"tasks,omitempty"`
	Rules []string `json:"rules,omitempty"`
}

// DayLimits are limits per account and day (zone of the NAS); zero is the
// default. MailSends bounds the mails the Agent proposes to send per day
// (approvals and cards of mail_send), 1–100, default 20. Runs (1.83, AP
// K.3) bounds the runs without the person per day (1–1000, default 200),
// ToolCalls the tool calls of all answers per day (1–10000, default 2000)
// and Schedules the schedules the Agent creates per day (1–50, default 10).
type DayLimits struct {
	MailSends int `json:"mailSends,omitempty"`
	Runs      int `json:"runs,omitempty"`
	ToolCalls int `json:"toolCalls,omitempty"`
	Schedules int `json:"schedules,omitempty"`
}

// Risk classes of capabilities (1.83, AP E.2). Every capability has
// exactly one; a tool of a capability that bundles two actions has the
// stricter one unless the tool itself is named (personalToolClass).
const (
	ClassRead      = "read"       // reads: calendar, mail, NAS state, logs, web
	ClassOwnLow    = "own_low"    // harmless own actions: reminder, notify_me, task, event
	ClassOwnChange = "own_change" // changes of own data: edit an event, move mail, a draft, a scheduled task
	ClassCritical  = "critical"   // delete, send, NAS/containers/VMs/backups/updates/power/shares, Home Assistant, settings
)

// Classes are the risk classes from the lowest to the highest risk.
var Classes = []string{ClassRead, ClassOwnLow, ClassOwnChange, ClassCritical}

// Unattended is the section "Selbstständige Läufe" of the settings.
// All fields optional; the getter (api personalUnattendedOf) fills in the
// defaults: enabled, classes read/own_low auto and own_change/critical
// ask, approvals expire after 3 days, at most 20 open approvals per run
// and 50 per account, the Agent continues by itself after approvals.
type Unattended struct {
	Enabled *bool `json:"enabled,omitempty"`
	// Classes is the level per risk class in a run without the person.
	Classes map[string]Level `json:"classes,omitempty"`
	// Foreign is the level per risk class after foreign content was read;
	// a missing class follows change.free (reads: no extra rule).
	Foreign      map[string]Level `json:"foreign,omitempty"`
	ApprovalDays int              `json:"approvalDays,omitempty"` // 1–14
	MaxPending   int              `json:"maxPending,omitempty"`   // per run, 1–50
	// MaxPendingAccount bounds the open approvals of all runs, 1–200.
	MaxPendingAccount int   `json:"maxPendingAccount,omitempty"`
	ResumeAuto        *bool `json:"resumeAuto,omitempty"`
	// QuietHours hold back the push of results (and of notify_me) from
	// AP J on; reminders, alarms, approvals and failures still go out, the
	// bell keeps everything.
	QuietHours *QuietHours `json:"quietHours,omitempty"`
}

// QuietHours is a daily span "HH:MM"–"HH:MM" in the zone of the NAS.
type QuietHours struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Task is a scheduled task the person made by hand (1.55, PLAN §139):
// an instruction the Agent answers at the times of its repetition, like a
// question typed into the chat at that moment.
type Task struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Prompt  string    `json:"prompt"`
	Repeat  Repeat    `json:"repeat"`
	Paused  bool      `json:"paused,omitempty"`
	Created time.Time `json:"created"`
	// Next is the next run (zero: none any more); Last the last one.
	Next    time.Time `json:"next,omitzero"`
	Last    time.Time `json:"last,omitzero"`
	LastJob string    `json:"lastJob,omitempty"`
	Runs    int       `json:"runs,omitempty"`
	// ChatID collects the runs in one chat of the task.
	ChatID string `json:"chatId,omitempty"`
	// On are the groups of NAS messages that start the task when Repeat.Kind
	// is "event" (1.76): backup, disks, apps, power, updates, security, usb.
	// An older titand never runs such a task (no next time).
	On []string `json:"on,omitempty"`
	// LastEvent is when a message last started it (at most every 15 min).
	LastEvent time.Time `json:"lastEvent,omitzero"`
	// Reminders use the scheduler, not a model job. Missing Action is a
	// legacy Agent task. LastReminder is the most recent occurrence.
	Action       string       `json:"action,omitempty"`
	Text         string       `json:"text,omitempty"`
	LastReminder *ReminderRun `json:"lastReminder,omitempty"`
	SnoozedUntil time.Time    `json:"snoozedUntil,omitzero"`
	ImmediateAt  time.Time    `json:"immediateAt,omitzero"`
	CreatedBy    string       `json:"createdBy,omitempty"`
	// Done (1.83) is when a one-time reminder went off; such a reminder is
	// hidden and removed 30 days later. Older versions ignore it.
	Done time.Time `json:"done,omitzero"`
	// 1.83 (AP D), all optional: State is derived from the runs (idle,
	// running, waiting_approval, failed, paused, done); Limits bound one run;
	// Failures counts final failures in a row; Escalation is an unseen
	// failure or automatic pause the person did not acknowledge yet.
	State      string          `json:"state,omitempty"`
	Limits     *TaskLimits     `json:"limits,omitempty"`
	Failures   int             `json:"failures,omitempty"`
	Escalation *TaskEscalation `json:"escalation,omitempty"`
	// Allow (1.83, AP E.6) are addresses, links, names, paths and IDs the
	// person allows the task's runs to use after foreign content: entries
	// match as a whole, "…/" or "…*" as a prefix, "@example.org" every
	// address of the domain. Set by the person only, never by the model.
	Allow []string `json:"allow,omitempty"`
	// WaitForApprovals (1.83, AP E.12): no new run while a run of the task
	// waits for approvals. Off: a new run starts, and an open approval with
	// the same content is superseded by the new one.
	WaitForApprovals bool `json:"waitForApprovals,omitempty"`
	// MailSeen (1.83, AP F.1) is how far mail_digest read each folder in
	// this task's runs ("since the last run"), written only in the write
	// at the end of a successful answer. At most a few entries; older
	// versions ignore it (and drop it when they save).
	MailSeen []MailSeen `json:"mailSeen,omitempty"`
	// Template (1.83, AP F.6) is the template the task was made from.
	Template string `json:"template,omitempty"`
	// Notes (1.83, AP H.2) are what the task keeps between its runs (at
	// most 4 KiB, never a secret): set by the model with task_note_set in
	// a run of this task, or by the person. The next run gets them as data.
	// NotesSource: "you" (the person), "agent", or "foreign" when the run
	// had read foreign content (mail, web, files, logs) before setting
	// them – passed on with a warning. MailSeen stays the machine state.
	Notes        string    `json:"notes,omitempty"`
	NotesSource  string    `json:"notesSource,omitempty"`
	NotesUpdated time.Time `json:"notesUpdated,omitzero"`
}

// TaskTemplate (1.83, AP H.5) is a template of a scheduled Agent task:
// the prompt with its plan, the repetition, parameters, an autonomy
// profile (advice, never a right), limits of a run and a note on its
// risk. The built-in ones come with titand (api/personal_templates.go);
// those of the person (at most 50) are kept in the account file
// (templates, additive; an older version ignores them).
type TaskTemplate struct {
	ID       string          `json:"id"`
	Title    string          `json:"title"`
	TitleEN  string          `json:"titleEn,omitempty"`
	About    string          `json:"about,omitempty"`
	AboutEN  string          `json:"aboutEn,omitempty"`
	Prompt   string          `json:"prompt"`
	PromptEN string          `json:"promptEn,omitempty"`
	Plan     []string        `json:"plan,omitempty"`
	PlanEN   []string        `json:"planEn,omitempty"`
	Repeat   Repeat          `json:"repeat"`
	On       []string        `json:"on,omitempty"`
	Params   []TemplateParam `json:"params,omitempty"`
	// Autonomy: "read" (reads and reports, changes nothing), "propose"
	// (changes only as approvals) or "custom" (a template of the person).
	Autonomy string     `json:"autonomy,omitempty"`
	Limits   TaskLimits `json:"limits"`
	Risk     string     `json:"risk,omitempty"`
	RiskEN   string     `json:"riskEn,omitempty"`
	// Needs: "mail" (T-Mail for the account), "admin" (owners and
	// administrators: the NAS). Rules are templates of monitoring rules
	// (AP G) an administrator may create along with the task.
	Needs   []string  `json:"needs,omitempty"`
	Rules   []string  `json:"rules,omitempty"`
	Builtin bool      `json:"builtin,omitempty"`
	Created time.Time `json:"created,omitzero"`
}

// TemplateParam is a value the person (or the model) gives when a task is
// made from a template: "time" (HH:MM, the time of the repetition), "day"
// (0 Sunday … 6, the weekday) or "place" (a place, put into the prompt
// for {{place}}; Empty/EmptyEN stand there when none is given).
type TemplateParam struct {
	Key     string `json:"key"`
	Default string `json:"default,omitempty"`
	Empty   string `json:"empty,omitempty"`
	EmptyEN string `json:"emptyEn,omitempty"`
}

// MailSeen is the last mail a task's digest covered in one folder of one
// mailbox: its UID under the folder's UIDVALIDITY and the newest date of
// arrival (the fallback when the folder was numbered anew).
type MailSeen struct {
	Account     string    `json:"account"`
	Folder      string    `json:"folder"`
	UIDValidity uint32    `json:"uidValidity"`
	UID         uint32    `json:"uid"`
	Time        time.Time `json:"time,omitzero"`
}

// TaskLimits (1.83, AP D) bound one run of a task. Zero (or missing) is the
// default: 15 minutes, 24 rounds, 48 tool calls, 3 retries after 1, 5 and
// 15 minutes, pause after 3 failed runs in a row.
type TaskLimits struct {
	Minutes int `json:"minutes,omitempty"` // 1–60
	Rounds  int `json:"rounds,omitempty"`  // 1–48
	Calls   int `json:"calls,omitempty"`   // 1–160
	// Retries of a run after a passing failure (0–3); nil is 3.
	Retries *int `json:"retries,omitempty"`
	// Backoff are the minutes before each retry (1–240); empty is 1, 5, 15.
	Backoff []int `json:"backoff,omitempty"`
	// PauseAfter failed runs in a row pause the task (1–10); 0 is 3.
	PauseAfter int `json:"pauseAfter,omitempty"`
}

// TaskEscalation is what the person was told about a failing task and
// not yet acknowledged ("Gesehen"); a paused task reminds every 6 hours.
type TaskEscalation struct {
	Since  time.Time `json:"since"`
	Run    string    `json:"run,omitempty"`
	Error  string    `json:"error,omitempty"`
	Paused bool      `json:"paused,omitempty"`
	// Next is the next reminder (zero: none).
	Next time.Time `json:"next,omitzero"`
}

// RunRecord is the compact, account-scoped history of a scheduled worker job.
type RunRecord struct {
	ID               string    `json:"id"`
	TaskID           string    `json:"taskId"`
	Trigger          string    `json:"trigger"`
	Attempt          int       `json:"attempt"`
	Queued           time.Time `json:"queued"`
	Started          time.Time `json:"started,omitzero"`
	Ended            time.Time `json:"ended,omitzero"`
	Status           string    `json:"status"`
	JobID            string    `json:"jobId,omitempty"`
	ChatID           string    `json:"chatId,omitempty"`
	Error            string    `json:"error,omitempty"`
	PendingApprovals []string  `json:"pendingApprovals,omitempty"`
	// Corrections (1.83) are the correction rounds the model needed in this
	// run (AP A.8).
	Corrections int `json:"corrections,omitempty"`
	// 1.83 (AP D), all optional. The account file keeps the short form:
	// counts, the summary, the plan and keys only while they are needed.
	// ToolCalls with their summaries live in the run's journal file
	// (runs/<id>.json) and come back only in GET …/runs/{runId}.
	Mark        string        `json:"mark,omitempty"`
	Rounds      int           `json:"rounds,omitempty"`
	Calls       int           `json:"calls,omitempty"`
	CallsFailed int           `json:"callsFailed,omitempty"`
	ToolCalls   []RunToolCall `json:"toolCalls,omitempty"`
	Summary     string        `json:"summary,omitempty"`
	Model       string        `json:"model,omitempty"`
	Plan        []PlanStep    `json:"plan,omitempty"`
	// ProposalKeys are the changes enqueued and messages sent in this run
	// (personalDigest): a continuation never repeats them.
	ProposalKeys []string `json:"proposalKeys,omitempty"`
	// Limit names the bound an answer reached: rounds, calls or time.
	Limit string `json:"limit,omitempty"`
	// Attempts are the earlier tries of this logical run with their error.
	Attempts []RunAttempt `json:"attempts,omitempty"`
	RetryAt  time.Time    `json:"retryAt,omitzero"`
	// ResumeOf is the run a continuation picks up (Trigger "resume").
	ResumeOf    string `json:"resumeOf,omitempty"`
	ResumeCount int    `json:"resumeCount,omitempty"`
	// Recovered counts restarts that found the run without its worker.
	Recovered int `json:"recovered,omitempty"`
	// Settled: retry, continuation and escalation were decided for the end.
	Settled bool `json:"settled,omitempty"`
	// Log: a journal file with the full protocol exists.
	Log bool `json:"log,omitempty"`
	// 1.83 (AP E.3), all optional. Approvals are the approvals this run
	// queued (ids); PendingApprovals then lists the open ones of them.
	// ApprovalResume counts the continuations after decided approvals in
	// this chain (at most 3), apart from ResumeCount (time limits, at most
	// 2). Notified is when the bundled message of the open approvals went
	// out (once); ResumeDue: all decided, the person continues by hand
	// (ResumeAuto off); ResumedBy is the continuation that took them up.
	Approvals      []string  `json:"approvals,omitempty"`
	ApprovalResume int       `json:"approvalResume,omitempty"`
	Notified       time.Time `json:"notified,omitzero"`
	ResumeDue      bool      `json:"resumeDue,omitempty"`
	ResumedBy      string    `json:"resumedBy,omitempty"`
}

// Approval states (1.83, AP E.3.1).
const (
	ApprovalPending    = "pending"
	ApprovalApproved   = "approved"
	ApprovalExecuting  = "executing"
	ApprovalExecuted   = "executed"
	ApprovalFailed     = "failed"
	ApprovalRejected   = "rejected"
	ApprovalExpired    = "expired"
	ApprovalSkipped    = "skipped"
	ApprovalSuperseded = "superseded"
)

// Approval is an action a run without the person queued for approval
// (1.83, AP E.3): a view on the existing child job (JobID, a proposal job
// that waits like every card), never a second way to run it. An older
// titand ignores the record and shows the job as a card.
type Approval struct {
	ID     string `json:"id"`
	Ref    string `json:"ref"` // a1, a2 … within the run's chain (what the model sees)
	RunID  string `json:"runId"`
	TaskID string `json:"taskId"`
	ChatID string `json:"chatId,omitempty"`
	JobID  string `json:"jobId"`
	// Tool is the capability of the job, Class its risk class; Title and
	// Summary the plain preview made when it was queued (never a mail body).
	Tool    string `json:"tool"`
	Class   string `json:"class,omitempty"`
	Title   string `json:"title"`
	Summary string `json:"summary,omitempty"`
	// Kind is "change" (the preview is the approval) or "read" (a read
	// at "ask"); Sensitive: approve one by one, never in a bundle.
	Kind      string `json:"kind,omitempty"`
	Sensitive bool   `json:"sensitive,omitempty"`
	// Step is the plan step (1-based) it belongs to; After the approvals
	// (ids) that must have been executed before this one may run.
	Step    int       `json:"step,omitempty"`
	After   []string  `json:"after,omitempty"`
	State   string    `json:"state"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
	Decided time.Time `json:"decided,omitzero"`
	// Reason is the person's reason of a rejection or why it failed,
	// was skipped or superseded; Result a short summary of the outcome.
	Reason string `json:"reason,omitempty"`
	Result string `json:"result,omitempty"`
	// Key is the digest of tool and arguments (internal); Reminded when
	// the reminder 24 hours before the expiry went out.
	Key      string    `json:"key,omitempty"`
	Reminded time.Time `json:"reminded,omitzero"`
}

// RunToolCall is one tool call of a run (journal and detail only).
type RunToolCall struct {
	Name          string `json:"name"`
	OK            bool   `json:"ok"`
	MS            int    `json:"ms"`
	ArgsSummary   string `json:"argsSummary,omitempty"`   // ≤300
	ResultSummary string `json:"resultSummary,omitempty"` // ≤500
	Foreign       bool   `json:"foreign,omitempty"`
	Attempt       int    `json:"attempt,omitempty"`
}

// PlanStep is a step of the model's plan: todo, doing, done,
// blocked_approval or skipped (the last two for the approval queue).
type PlanStep struct {
	Text   string `json:"text"`
	Status string `json:"status"`
	// 1.83 (AP E.3): the steps (1-based) this one depends on, and the
	// approval (a1 …) a step blocked_approval waits for.
	DependsOn []int  `json:"dependsOn,omitempty"`
	Approval  string `json:"approval,omitempty"`
}

// RunAttempt is an earlier try of a run that failed in passing.
type RunAttempt struct {
	At    time.Time `json:"at"`
	Error string    `json:"error"`
}

// ReminderRun records submission to the configured notification channels,
// not receipt on a device. An interrupted attempt is never silently repeated.
type ReminderRun struct {
	Due       time.Time `json:"due"`
	Claimed   time.Time `json:"claimed"`
	Status    string    `json:"status"`
	Submitted time.Time `json:"submitted,omitzero"`
	Decision  string    `json:"decision,omitempty"`
}

// Repeat is the repetition of a task, as in the calendar: once, every N
// days, on chosen weekdays, monthly, yearly or every N hours, at free
// times, from a start day, ending never, on a day or after N runs.
type Repeat struct {
	Kind     string   `json:"kind"` // once, days, weekdays, monthly, yearly, hours, event (1.76), monitor (1.83, AP G)
	Every    int      `json:"every,omitempty"`
	Days     []int    `json:"days,omitempty"` // weekdays 0 (Sunday) … 6
	Times    []string `json:"times"`          // "07:30"
	Start    string   `json:"start"`          // 2026-12-01
	End      string   `json:"end,omitempty"`  // never, date, count
	EndDate  string   `json:"endDate,omitempty"`
	EndCount int      `json:"endCount,omitempty"`
}

// MemoryEntry is one thing the Agent remembers of the person (1.59, PLAN
// §145): written by the person ("you") or by the Agent itself ("agent").
type MemoryEntry struct {
	ID      string    `json:"id"`
	Text    string    `json:"text"`
	From    string    `json:"from"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	// 1.83 (AP H.1, H.4), both additive: Pinned entries go into every
	// answer; the others only when they match the question. Source is
	// where the text came from: "you", "agent" or "foreign" (kept by the
	// Agent after foreign content, only with the person's approval). An
	// entry without Source counts as From ("you" or "agent").
	Pinned bool   `json:"pinned,omitempty"`
	Source string `json:"source,omitempty"`
}

// Profile are fixed facts of the person the Agent uses when a question
// names nothing else (1.54, "Was der Agent über dich weiß").
type Profile struct {
	Place    string `json:"place,omitempty"`    // home place or postcode
	Team     string `json:"team,omitempty"`     // football club
	Language string `json:"language,omitempty"` // "", "de" or "en"
}

type State struct {
	Chats        []Chat       `json:"chats"`
	Jobs         []Job        `json:"jobs"`
	Settings     Settings     `json:"settings"`
	Capabilities []Capability `json:"capabilities"`
}

type Skill struct {
	WatchState string                     `json:"watchState,omitempty"` // active, retry, revoked, paused
	PDFName    string                     `json:"pdfName,omitempty"`
	Prompt     string                     `json:"prompt,omitempty"`
	Args       json.RawMessage            `json:"args,omitempty"`
	StepArgs   map[string]json.RawMessage `json:"stepArgs,omitempty"`
	Sender     string                     `json:"sender,omitempty"`
	// Senders (1.83, AP F.4) are the addresses a mail watch reacts to;
	// Sender keeps the first for older versions (an old file with Sender
	// alone reads as a list of one). Subject: only mails whose subject
	// contains it (older versions ignore it and watch the first sender).
	Senders  []string  `json:"senders,omitempty"`
	Subject  string    `json:"subject,omitempty"`
	Expected string    `json:"expected,omitempty"`
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Steps    []string  `json:"steps"`
	Trigger  string    `json:"trigger"`
	RunAt    time.Time `json:"runAt,omitzero"`
	Sources  []Source  `json:"sources,omitempty"`
	Approval string    `json:"approval"`
	BuiltIn  bool      `json:"builtIn"`
}

// MonitorRule (1.83, AP G) is a rule of the monitoring of the NAS: when a
// metric of a target crosses a threshold (or reaches a state) for
// ForMinutes, the Agent alarms by push and, with Action agent_run, starts
// an analysis run. Kept in the account file (monitorRules, written only
// when a rule is saved); the state of each rule lives in RAM only. All
// fields beyond the specification are additive and optional; an older
// titand ignores the list and drops it when it saves the file.
type MonitorRule struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Metric: cpu, ram, swap, load, disk_used, disk_temp, smart_attr,
	// raid_state, container_state, log_pattern, ups.
	Metric string `json:"metric"`
	// Target is a volume, a disk (name or serial), a container or the
	// pattern of log_pattern; empty is every volume, disk or container.
	Target string `json:"target,omitempty"`
	// Attr picks the value of a metric with several: smart_attr
	// (reallocated, pending, defects, uncorrectable, crc, media_errors,
	// wear), container_state (state, restarts), ups (battery, charge).
	Attr string `json:"attr,omitempty"`
	// Op: >, >=, <, <=; in and not_in compare a state with States; rise
	// (smart_attr) is the increase within Days.
	Op        string   `json:"op"`
	Threshold float64  `json:"threshold"`
	States    []string `json:"states,omitempty"`
	Days      int      `json:"days,omitempty"`
	// ForMinutes is how long the condition must hold (0: at once).
	ForMinutes int `json:"forMinutes,omitempty"`
	// Severity: info, warn, crit.
	Severity string `json:"severity"`
	// Cooldown in minutes between two alarms of the rule and target; 0
	// is 60, for crit 15.
	Cooldown int `json:"cooldown,omitempty"`
	// Hysteresis: a firing rule resolves only below Threshold −
	// Hysteresis (above Threshold + Hysteresis for < and <=).
	Hysteresis float64 `json:"hysteresis,omitempty"`
	// QuietAllowed lets the quiet hours hold back the push of this rule
	// unless it is crit.
	QuietAllowed bool `json:"quietAllowed,omitempty"`
	// Action: notify (empty) or agent_run.
	Action string `json:"action,omitempty"`
	Paused bool   `json:"paused,omitempty"`
	// PausedUntil pauses the rule until then; Maintenance is a daily
	// window (zone of the NAS) without alarms.
	PausedUntil time.Time   `json:"pausedUntil,omitzero"`
	Maintenance *QuietHours `json:"maintenance,omitempty"`
	// Template is the template the rule was made from.
	Template string    `json:"template,omitempty"`
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated,omitzero"`
}
