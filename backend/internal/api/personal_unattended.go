package api

import (
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.83 (AP E-a, E.2/E.4/E.6): rights of runs without the person. A run of
// a task, a NAS message, a monitor rule or a continuation follows the
// person's level of each capability AND the level of its risk class in
// "Selbstständige Läufe" (Settings.Unattended), after foreign content also
// the level "Nach fremden Inhalten". Interactive chats are unchanged. The
// hard rules (Sensitive, MustApprove, personalExcluded, destroy, the
// secret filter) stay where they are and are not routed through here.

// personalClassRule marks web.free and change.free: rules for other
// capabilities, no capability of their own, hence no risk class.
const personalClassRule = "rule"

// personalCapClasses are the risk classes of the capabilities that do not
// carry their own (personalAgentCaps and the schedule tools set Class
// where they are declared). TestPersonalAgentClassesDecided checks that
// every registered capability ends up with exactly one valid class.
var personalCapClasses = map[string]string{
	// Reads: a selected item, a folder, a summary, a prepared reply (no
	// Apply), the model itself and speech on the NAS.
	"attachment.read": pa.ClassRead, "backup.status": pa.ClassRead, "calendar.free": pa.ClassRead,
	"calendar.read": pa.ClassRead, "contacts.read": pa.ClassRead, "reminders.read": pa.ClassRead,
	"chat.ask": pa.ClassRead, "files.read": pa.ClassRead, "files.search": pa.ClassRead,
	"mail.contact": pa.ClassRead, "mail.event": pa.ClassRead, "mail.followup": pa.ClassRead,
	"mail.inbox": pa.ClassRead, "mail.reply": pa.ClassRead, "mail.summarize": pa.ClassRead,
	"office.inspect": pa.ClassRead, personalReplyVoiceID: pa.ClassRead, personalVoiceID: pa.ClassRead,
	// Harmless own actions (E.2): an event, a task in the reminder list.
	"calendar.create": pa.ClassOwnLow, "reminders.create": pa.ClassOwnLow,
	// Own data: a contact (not in the table, the stricter class: an address
	// taken from a mail would stay), a standing watch of the inbox, new
	// office documents next to the originals.
	"contacts.create": pa.ClassOwnChange, "mail.watch": pa.ClassOwnChange,
	"office.copy": pa.ClassOwnChange, "office.deck": pa.ClassOwnChange,
	"office.document": pa.ClassOwnChange, "office.table": pa.ClassOwnChange,
	// Sending, inviting, data to an external provider; sensitive office jobs.
	"calendar.invite": pa.ClassCritical, "calendar.cancelInvite": pa.ClassCritical,
	"mail.send": pa.ClassCritical, "chat.cloud": pa.ClassCritical,
	"office.compare": pa.ClassCritical, "office.pdf-merge": pa.ClassCritical,
}

// personalToolClasses are model tools whose class differs from their
// capability's, because the table of E.2 names the action itself: ticking
// off a task and creating a note are harmless, moving mail is an own
// change (its capability also deletes and stays critical). The loop's own
// tools notify_me and memory_save are harmless own actions; plan and
// tools_load change nothing and have no class.
var personalToolClasses = map[string]string{
	"tasks_complete": pa.ClassOwnLow, "notes_create": pa.ClassOwnLow, "mail_move": pa.ClassOwnChange,
	"notify_me": pa.ClassOwnLow, "memory_save": pa.ClassOwnLow,
	// 1.83 (AP H.2): the notes of the run's own task.
	"task_note_set": pa.ClassOwnLow,
}

func personalClassValid(c string) bool { return slices.Contains(pa.Classes, c) }

// personalClassOf is the class of a capability for the API: none for the
// two rules, critical for anything without a valid class (never looser).
func personalClassOf(t personalTool) string {
	switch {
	case t.Class == personalClassRule:
		return ""
	case personalClassValid(t.Class):
		return t.Class
	}
	return pa.ClassCritical
}

// personalCallClass is the class of one call of the model: the tool's own
// where E.2 names it, else its capability's; unknown is critical.
func (s *Server) personalCallClass(tool, capID string) string {
	if c, ok := personalToolClasses[tool]; ok {
		return c
	}
	t, ok := s.personal.tools[capID]
	if !ok || !personalClassValid(t.Class) {
		return pa.ClassCritical
	}
	return t.Class
}

// Defaults and bounds of the section (E.2).
const (
	personalApprovalDays         = 3
	personalApprovalDaysMax      = 14
	personalMaxPendingRun        = 20
	personalMaxPendingRunMax     = 50
	personalMaxPendingAccount    = 50
	personalMaxPendingAccountMax = 200
)

// personalUnattendedClasses is the column "unbeaufsichtigt" of E.2.
func personalUnattendedClasses() map[string]pa.Level {
	return map[string]pa.Level{pa.ClassRead: pa.Auto, pa.ClassOwnLow: pa.Auto, pa.ClassOwnChange: pa.Ask, pa.ClassCritical: pa.Ask}
}

// personalUnattendedForeign is the column "nach Fremdinhalt" of E.2:
// own_low at auto only while the origin check of E.6 passes.
func personalUnattendedForeign() map[string]pa.Level {
	return map[string]pa.Level{pa.ClassRead: pa.Auto, pa.ClassOwnLow: pa.Auto, pa.ClassOwnChange: pa.Ask, pa.ClassCritical: pa.Ask}
}

// personalUnattendedNew is the section of an account made from 1.83 on.
// An account file without it keeps the rule of before (change.free).
func personalUnattendedNew() *pa.Unattended {
	return &pa.Unattended{Classes: personalUnattendedClasses(), Foreign: personalUnattendedForeign()}
}

// personalUnattendedView is the section with every default filled in.
// Foreign holds only the classes the person set; the others follow
// change.free (reads: no extra rule). Saved: the account has the section.
type personalUnattendedView struct {
	Enabled           bool                `json:"enabled"`
	Classes           map[string]pa.Level `json:"classes"`
	Foreign           map[string]pa.Level `json:"foreign"`
	ApprovalDays      int                 `json:"approvalDays"`
	MaxPending        int                 `json:"maxPending"`
	MaxPendingAccount int                 `json:"maxPendingAccount"`
	ResumeAuto        bool                `json:"resumeAuto"`
	QuietHours        *pa.QuietHours      `json:"quietHours,omitempty"`
	Saved             bool                `json:"saved"`
}

// personalUnattendedOf reads the section with its defaults; a level that
// is not valid counts as ask (never looser than the table).
func personalUnattendedOf(s pa.Settings) personalUnattendedView {
	v := personalUnattendedView{Enabled: true, Classes: personalUnattendedClasses(), Foreign: map[string]pa.Level{},
		ApprovalDays: personalApprovalDays, MaxPending: personalMaxPendingRun, MaxPendingAccount: personalMaxPendingAccount, ResumeAuto: true}
	u := s.Unattended
	if u == nil {
		return v
	}
	// 1.83 (AP J): quiet hours alone are no saved section (rules of before).
	v.Saved = !personalUnattendedOnlyQuiet(u)
	if u.Enabled != nil {
		v.Enabled = *u.Enabled
	}
	if u.ResumeAuto != nil {
		v.ResumeAuto = *u.ResumeAuto
	}
	for _, c := range pa.Classes {
		if l, ok := u.Classes[c]; ok {
			v.Classes[c] = pa.Ask
			if levelValid(l) {
				v.Classes[c] = l
			}
		}
		if l, ok := u.Foreign[c]; ok {
			v.Foreign[c] = pa.Ask
			if levelValid(l) {
				v.Foreign[c] = l
			}
		}
	}
	if u.ApprovalDays >= 1 && u.ApprovalDays <= personalApprovalDaysMax {
		v.ApprovalDays = u.ApprovalDays
	}
	if u.MaxPending >= 1 && u.MaxPending <= personalMaxPendingRunMax {
		v.MaxPending = u.MaxPending
	}
	if u.MaxPendingAccount >= 1 && u.MaxPendingAccount <= personalMaxPendingAccountMax {
		v.MaxPendingAccount = u.MaxPendingAccount
	}
	if u.QuietHours != nil && personalClockOK(u.QuietHours.From) && personalClockOK(u.QuietHours.To) {
		q := *u.QuietHours
		v.QuietHours = &q
	}
	return v
}

var personalClockPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func personalClockOK(s string) bool { return personalClockPattern.MatchString(s) }

// personalUnattendedForeignOf is the level "after foreign content" of a
// class: the person's choice, else change.free for changes (as before
// 1.83) and no extra rule for reads (change.free never applied to them).
func personalUnattendedForeignOf(v personalUnattendedView, class string, changeFree pa.Level) pa.Level {
	if l, ok := v.Foreign[class]; ok {
		return l
	}
	if class == pa.ClassRead {
		return pa.Auto
	}
	if !levelValid(changeFree) {
		return pa.Ask // the default of change.free
	}
	return changeFree
}

// personalUnattendedLevel is THE level of one call in a run without the
// person (also for the approval queue, AP E.3): the lowest of the person's
// level of the capability, the level of its class in the run and, after
// foreign content, the level of the class after foreign content. It never
// raises a level; Sensitive and MustApprove still force the approval.
func personalUnattendedLevel(v personalUnattendedView, class string, person pa.Level, foreign bool, changeFree pa.Level) pa.Level {
	if !personalClassValid(class) {
		class = pa.ClassCritical
	}
	classLevel, ok := v.Classes[class]
	if !ok {
		classLevel = personalUnattendedClasses()[class]
	}
	l := lowerLevel(person, classLevel)
	if foreign {
		l = lowerLevel(l, personalUnattendedForeignOf(v, class, changeFree))
	}
	return l
}

// personalUnattendedOffered says whether tools of a class are offered at
// all in a run without the person: "Never" hides them (E.2).
func personalUnattendedOffered(v personalUnattendedView, class string) bool {
	if !personalClassValid(class) {
		class = pa.ClassCritical
	}
	l, ok := v.Classes[class]
	return !ok || l != pa.Never
}

// personalUnattendedOrigin is the origin of a run without the person:
// task, event, monitor or resume; "" for an interactive chat. Only the
// worker sets the two context values (personalStep: a task job of the
// account and its run record); no field of a request, no client and no
// model can. A task job without its run record (older versions) is a task.
func personalUnattendedOrigin(ctx context.Context) string {
	if scheduled, _ := ctx.Value(personalTaskModelKey{}).(bool); !scheduled {
		return ""
	}
	if rc := personalRunOf(ctx); rc != nil {
		return personalOriginOfTrigger(rc.Trigger)
	}
	return "task"
}

// personalOriginOfTrigger maps the trigger of a run record (AP D) to the
// origin of E.2: a run at its time or started by hand is a task.
func personalOriginOfTrigger(trigger string) string {
	switch trigger {
	case "event", "monitor", "resume":
		return trigger
	}
	return "task"
}

// personalReservedRequestID: request IDs only the server gives (runs of
// tasks; isTaskJob trusts the prefix). A client may not choose them.
func personalReservedRequestID(id string) bool {
	return strings.HasPrefix(id, "task:") || strings.HasPrefix(id, "run:")
}

// ---------- foreign content by kind (E.4) ----------

// Kinds of foreign content: mail, web, file, ha (Home Assistant), log
// (logs, container output and everything else the NAS answered) and
// shared (calendars, contacts, lists or notes another account shares).
const (
	personalForeignMail   = "mail"
	personalForeignWeb    = "web"
	personalForeignFile   = "file"
	personalForeignHA     = "ha"
	personalForeignLog    = "log"
	personalForeignShared = "shared"
)

// personalForeignKindOfCap is the kind of foreign content a capability
// reads.
func personalForeignKindOfCap(id string) string {
	area, _, _ := strings.Cut(id, ".")
	switch {
	case area == "web":
		return personalForeignWeb
	case area == "mail":
		return personalForeignMail
	case strings.HasPrefix(id, "nas.files."), area == "files", area == "office", id == "attachment.read":
		return personalForeignFile
	case strings.HasPrefix(id, "nas.home."):
		return personalForeignHA
	case area == "calendar", area == "contacts", area == "reminders", area == "notes", area == "schedule":
		return personalForeignShared
	}
	return personalForeignLog
}

// markForeign notes foreign content of a kind (st.foreign is set by note).
func (st *personalTurnState) markForeign(kind string) {
	if st.foreignKinds == nil {
		st.foreignKinds = map[string]bool{}
	}
	st.foreignKinds[kind] = true
}

// foreignList are the kinds read so far, sorted.
func (st *personalTurnState) foreignList() []string {
	return slices.Sorted(maps.Keys(st.foreignKinds))
}

// ---------- the level of one call ----------

// unattendedLevel is the level of a call of class in this answer: the
// person's level in an interactive chat (whose own rules stay as they
// were), personalUnattendedLevel in a run without the person.
func (st *personalTurnState) unattendedLevel(class string, person pa.Level) pa.Level {
	if st.unattended == "" {
		return person
	}
	return personalUnattendedLevel(st.auto, class, person, st.foreign != "", st.changeFree)
}

// builtinFree says whether the loop's own notify_me or memory_save may run
// in a run without the person. They had no rule after foreign content
// before 1.83 and get none from change.free (a message to the person is
// the report of the run); only what the person set for own_low applies.
func (st *personalTurnState) builtinFree(name string) bool {
	class := personalToolClasses[name]
	l, ok := st.auto.Classes[class]
	if !ok {
		l = personalUnattendedClasses()[class]
	}
	if f, set := st.auto.Foreign[class]; set && st.foreign != "" {
		l = lowerLevel(l, f)
	}
	return l == pa.Auto
}

// ---------- origin of arguments (E.6, a heuristic) ----------

// personalTargetKeys are arguments that name a destination or an object:
// recipients, links, hosts, names of containers, VMs and LXC, paths, IDs.
// Free text (title, text, subject, prompt …) is not checked: it can come
// from foreign text all the same – the limit of the heuristic.
var personalTargetKeys = map[string]bool{
	"to": true, "cc": true, "bcc": true, "recipient": true, "recipients": true, "email": true, "emails": true,
	"attendees": true, "reply": true, "url": true, "urls": true, "link": true, "host": true, "address": true,
	"id": true, "ids": true, "uid": true, "uids": true, "path": true, "paths": true, "from_path": true, "to_path": true,
	"root": true, "folder": true, "dest": true, "destination": true, "target": true, "source": true,
	"container": true, "containers": true, "vm": true, "lxc": true, "app": true, "name": true, "entities": true,
	"entity_id": true, "share": true, "file": true, "files": true, "account": true, "list": true, "calendar": true,
	"phone": true,
}

// personalFreeKeys are free text even where a value looks like an address.
var personalFreeKeys = map[string]bool{
	"text": true, "subject": true, "title": true, "prompt": true, "body": true, "description": true, "append": true,
	"reason": true, "query": true, "notes": true, "content": true, "note": true, "message": true, "location": true,
}

var personalAddressLike = regexp.MustCompile(`(?i)^(https?://\S+|[^\s@]+@[^\s@]+\.[^\s@]+)$`)

// personalArgTargets are the destination and object values of a call.
func personalArgTargets(args json.RawMessage) []string {
	var v any
	if json.Unmarshal(args, &v) != nil {
		return nil
	}
	var out []string
	var walk func(key string, v any, depth int)
	walk = func(key string, v any, depth int) {
		if depth > 6 || len(out) > 64 {
			return
		}
		switch x := v.(type) {
		case map[string]any:
			for k, inner := range x {
				walk(strings.ToLower(k), inner, depth+1)
			}
		case []any:
			for _, inner := range x {
				walk(key, inner, depth+1)
			}
		case string:
			value := strings.TrimSpace(x)
			if value == "" || personalFreeKeys[key] {
				return
			}
			if personalTargetKeys[key] || personalAddressLike.MatchString(value) {
				out = append(out, value)
			}
		case json.Number, float64:
			if personalTargetKeys[key] {
				b, _ := json.Marshal(x)
				out = append(out, string(b))
			}
		}
	}
	walk("", v, 0)
	return out
}

// personalAllowMatch: an entry of Task.Allow matches value as a whole
// (case-insensitive); "…/" and "…*" as a prefix; "@domain" every address of
// that domain.
func personalAllowMatch(allow []string, value string) bool {
	v := strings.ToLower(strings.TrimSpace(value))
	for _, e := range allow {
		e = strings.ToLower(strings.TrimSpace(e))
		switch {
		case e == "":
		case e == v:
			return true
		case strings.HasPrefix(e, "@") && len(e) > 2 && strings.HasSuffix(v, e) && strings.Count(v, "@") == 1:
			return true
		case strings.HasSuffix(e, "*") && len(e) > 2 && strings.HasPrefix(v, strings.TrimSuffix(e, "*")):
			return true
		case strings.HasSuffix(e, "/") && len(e) > 2 && strings.HasPrefix(v, e):
			return true
		}
	}
	return false
}

// personalTargetBacked: value stands as a whole in the evidence.
func personalTargetBacked(evidence, value string) bool {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) < 2 {
		return false
	}
	if strings.HasPrefix(strings.ToLower(value), "http") {
		return linkIn(evidence, value)
	}
	return personalHostSaid(evidence, value)
}

// argsBacked is the origin check of E.6 for one call after foreign
// content: every destination or object must stand in the request of the
// person (and the person's earlier messages in the chat), in what the
// person's own calendars, contacts, lists and schedules answered in this
// answer, in an earlier answer of the chat, or in the task's Allow list.
// Content of mails, pages, files, logs or shared data is no evidence.
// It returns the values without evidence.
func (st *personalTurnState) argsBacked(args json.RawMessage) []string {
	var missing []string
	evidence := st.words + "\n" + st.ownSeen.String() + "\n" + st.answers
	for _, value := range personalArgTargets(args) {
		if personalAllowMatch(st.allow, value) || personalTargetBacked(evidence, value) {
			continue
		}
		missing = append(missing, value)
	}
	return missing
}

// ---------- settings ----------

// personalUnattendedOnlyQuiet: a save of the quiet hours alone.
func personalUnattendedOnlyQuiet(in *pa.Unattended) bool {
	return in.Enabled == nil && in.ResumeAuto == nil && in.ApprovalDays == 0 && in.MaxPending == 0 &&
		in.MaxPendingAccount == 0 && len(in.Classes) == 0 && len(in.Foreign) == 0
}

// personalUnattendedPatch checks a saved section and keeps it in bounds.
// The first save of an account fills in the defaults of the table, also
// for "after foreign content" (E.2: from then on the new rules apply).
// What a save leaves out keeps its value (never looser by omission); an
// empty quietHours ("" to "") removes them.
func personalUnattendedPatch(in *pa.Unattended, before *pa.Unattended) (*pa.Unattended, error) {
	if in.QuietHours != nil && personalUnattendedOnlyQuiet(in) && (before == nil || personalUnattendedOnlyQuiet(before)) {
		// 1.83 (AP J): the quiet hours of Einstellungen › Mitteilungen on
		// an account without the section keep its rules of before (no
		// table filled in, "after foreign content" still follows
		// change.free).
		q := *in.QuietHours
		switch {
		case q.From == "" && q.To == "":
			return nil, nil
		case !personalClockOK(q.From) || !personalClockOK(q.To) || q.From == q.To:
			return nil, errPersonalInvalid
		}
		return &pa.Unattended{QuietHours: &q}, nil
	}
	out := pa.Unattended{Enabled: in.Enabled, ResumeAuto: in.ResumeAuto, ApprovalDays: in.ApprovalDays,
		MaxPending: in.MaxPending, MaxPendingAccount: in.MaxPendingAccount}
	if before != nil {
		if out.Enabled == nil {
			out.Enabled = before.Enabled
		}
		if out.ResumeAuto == nil {
			out.ResumeAuto = before.ResumeAuto
		}
		if out.ApprovalDays == 0 {
			out.ApprovalDays = before.ApprovalDays
		}
		if out.MaxPending == 0 {
			out.MaxPending = before.MaxPending
		}
		if out.MaxPendingAccount == 0 {
			out.MaxPendingAccount = before.MaxPendingAccount
		}
	}
	if len(in.Classes) > len(pa.Classes) || len(in.Foreign) > len(pa.Classes) {
		return nil, errPersonalInvalid
	}
	base := personalUnattendedNew()
	if before != nil {
		base = before
	}
	fill := func(set, old, def map[string]pa.Level) (map[string]pa.Level, error) {
		m := map[string]pa.Level{}
		for k, l := range set {
			if !personalClassValid(k) || !levelValid(l) {
				return nil, errPersonalInvalid
			}
			m[k] = l
		}
		for _, c := range pa.Classes {
			if _, ok := m[c]; ok {
				continue
			}
			if l, ok := old[c]; ok && levelValid(l) {
				m[c] = l
			} else if def != nil {
				m[c] = def[c]
			}
		}
		return m, nil
	}
	var err error
	if out.Classes, err = fill(in.Classes, base.Classes, personalUnattendedClasses()); err != nil {
		return nil, err
	}
	if out.Foreign, err = fill(in.Foreign, base.Foreign, personalUnattendedForeign()); err != nil {
		return nil, err
	}
	if out.ApprovalDays != 0 && (out.ApprovalDays < 1 || out.ApprovalDays > personalApprovalDaysMax) ||
		out.MaxPending != 0 && (out.MaxPending < 1 || out.MaxPending > personalMaxPendingRunMax) ||
		out.MaxPendingAccount != 0 && (out.MaxPendingAccount < 1 || out.MaxPendingAccount > personalMaxPendingAccountMax) {
		return nil, errPersonalInvalid
	}
	if out.MaxPending != 0 && out.MaxPendingAccount != 0 && out.MaxPending > out.MaxPendingAccount {
		return nil, errPersonalInvalid
	}
	switch q := in.QuietHours; {
	case q == nil:
		if before != nil && before.QuietHours != nil {
			c := *before.QuietHours
			out.QuietHours = &c
		}
	case q.From == "" && q.To == "":
		// removed
	case !personalClockOK(q.From) || !personalClockOK(q.To) || q.From == q.To:
		return nil, errPersonalInvalid
	default:
		c := *q
		out.QuietHours = &c
	}
	if out.Enabled != nil && *out.Enabled {
		out.Enabled = nil // the default
	}
	if out.ResumeAuto != nil && *out.ResumeAuto {
		out.ResumeAuto = nil
	}
	if out.ApprovalDays == personalApprovalDays {
		out.ApprovalDays = 0
	}
	if out.MaxPending == personalMaxPendingRun {
		out.MaxPending = 0
	}
	if out.MaxPendingAccount == personalMaxPendingAccount {
		out.MaxPendingAccount = 0
	}
	return &out, nil
}

// Bounds of Task.Allow.
const (
	personalAllowMax     = 32
	personalAllowItemMax = 200
)

// personalTaskAllowCheck trims, sorts out doubles and bounds Task.Allow.
func personalTaskAllowCheck(in []string) ([]string, error) {
	var out []string
	for _, e := range in {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if utf8.RuneCountInString(e) > personalAllowItemMax || !utf8.ValidString(e) || strings.ContainsAny(e, "\r\n\t\x00") || strings.ContainsRune(e, ' ') {
			return nil, errPersonalInvalid
		}
		if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, e) }) {
			out = append(out, e)
		}
	}
	if len(out) > personalAllowMax {
		return nil, errPersonalInvalid
	}
	return out, nil
}

// personalAutonomy is the autonomy profile of a task for its detail (E.2
// UI): the levels of the classes in its runs and after foreign content as
// they apply now, and its Allow list.
type personalAutonomy struct {
	Enabled bool                `json:"enabled"`
	Classes map[string]pa.Level `json:"classes"`
	Foreign map[string]pa.Level `json:"foreign"`
	// Fallback: classes after foreign content that follow change.free.
	Fallback []string `json:"fallback,omitempty"`
	Allow    []string `json:"allow,omitempty"`
}

func (s *Server) personalAutonomyOf(a *personalAccount, changeFree pa.Level, t pa.Task) *personalAutonomy {
	if t.Action == personalRemindAction {
		return nil // a reminder runs no model
	}
	v := personalUnattendedOf(a.Settings)
	out := &personalAutonomy{Enabled: v.Enabled, Classes: v.Classes, Foreign: map[string]pa.Level{}, Allow: t.Allow}
	for _, c := range pa.Classes {
		out.Foreign[c] = personalUnattendedForeignOf(v, c, changeFree)
		if _, ok := v.Foreign[c]; !ok && c != pa.ClassRead {
			out.Fallback = append(out.Fallback, c)
		}
	}
	return out
}

// errUnattendedOff: the person switched runs on their own off; the run
// does not start, is not retried and its reason is reported.
const errUnattendedOff personalFailure = "unattended_off"

// personalUnattendedRefusal words why a call is refused in a run without
// the person, for the model (and the journal).
func personalUnattendedRefusal(st *personalTurnState, class string) string {
	if st.foreign != "" && personalUnattendedLevel(st.auto, class, pa.Auto, false, st.changeFree) != pa.Never {
		return "not allowed in runs on its own after reading foreign content (" + strings.Join(st.foreignList(), ", ") +
			"): class " + class + " (Agent › Einstellungen › Persönliche Rechte › Selbstständige Läufe › Nach fremden Inhalten)"
	}
	return "not allowed in runs on its own: class " + class + " (Agent › Einstellungen › Persönliche Rechte › Selbstständige Läufe)"
}

// personalUnattendedFilter takes the tools of classes at "Never" out of
// what a run without the person is offered (E.2), schedule_create per kind.
func (s *Server) personalUnattendedFilter(u auth.User, offered map[string]*personalModelTool, caps map[string]pa.Capability, v personalUnattendedView) {
	for name, mt := range offered {
		if name == "schedule_create" {
			var kinds []string
			for _, kind := range []string{personalRemindAction, "agent"} {
				capID := personalScheduleCap(kind)
				if c, ok := caps[capID]; ok && c.Effective != pa.Never && personalUnattendedOffered(v, s.personalCallClass(name, capID)) {
					kinds = append(kinds, kind)
				}
			}
			if len(kinds) == 0 {
				delete(offered, name)
			} else {
				offered[name] = personalScheduleCreateModel(u, kinds)
			}
			continue
		}
		if !personalUnattendedOffered(v, s.personalCallClass(name, mt.Cap)) {
			delete(offered, name)
		}
	}
}
