package api

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

var personalIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}$`)
var personalColorPattern = regexp.MustCompile(`^#[a-fA-F0-9]{6}$`)

func levelValid(l pa.Level) bool { return l == pa.Never || l == pa.Ask || l == pa.Auto }
func lowerLevel(a, b pa.Level) pa.Level {
	if a == pa.Never || b == pa.Never || !levelValid(a) || !levelValid(b) {
		return pa.Never
	}
	if a == pa.Ask || b == pa.Ask {
		return pa.Ask
	}
	return pa.Auto
}
func personalCap(t personalTool, a *personalAccount, u auth.User) pa.Capability {
	ceiling := personalCeiling(t, a, u)
	preferred := personalPreferred(t)
	pref, ok := a.Settings.Rights[t.ID]
	if !ok {
		pref = preferred
	}
	c := pa.Capability{ID: t.ID, Title: t.Title, App: t.App, Class: personalClassOf(t), Sensitive: t.Sensitive, Ceiling: ceiling, Preferred: preferred, Effective: lowerLevel(ceiling, pref), Change: t.Apply != nil && !t.Answer}
	switch {
	case ceiling == pa.Never:
		c.Reason = "admin"
	case pref == pa.Never:
		c.Reason = "personal"
	case c.Effective == pa.Ask && ceiling == pa.Ask:
		c.Reason = "admin_ask"
	case c.Effective == pa.Ask:
		c.Reason = "personal_ask"
	case t.Sensitive:
		c.Reason = "approval_required"
	}
	return c
}

// 1.78 (owner 03.12.2026: "Die ganzen Rechte kommen in den Agent … Admin
// darf das NAS komplett steuern … die Benutzer nur ihre Daten … TitanOS
// selber will ich in den Benutzereinstellungen haben"): the person sets
// every right in the Agent; no ceiling per tool any more. What only an
// administrator decides per account is whether the Agent may work on
// TitanOS itself (personalNASCap) and whether it may use an external
// provider (chat.cloud). Limits of before stay in the file for older
// versions and are not read any more.

// personalNASCap is a capability on TitanOS itself, not on the person's own
// data: system, updates, storage, shares, apps, VMs, backups, network,
// accounts, plugins. Files (nas.files.*) are the person's own; Home
// Assistant has its own release per device (docs/rules/HOME-ASSISTANT.md).
func personalNASCap(id string) bool {
	if id == "backup.status" {
		return true
	}
	if !strings.HasPrefix(id, "nas.") || strings.HasPrefix(id, "nas.files.") || strings.HasPrefix(id, "nas.home.") {
		return false
	}
	return true
}

// personalNASAllowed says whether the Agent of u may work on TitanOS: an
// administrator decides per account (ab Werk owners and administrators
// yes, users no). It never gives more than the account may itself – the
// routes and the catalog check the role as always.
func personalNASAllowed(a *personalAccount, u auth.User) bool {
	if a.NAS != nil {
		return *a.NAS
	}
	return u.Role.CanAdminister()
}

// personalCloudAllowed says whether an administrator lets the account use
// an external provider; before 1.78 that was the limit of chat.cloud.
func personalCloudAllowed(a *personalAccount) bool {
	if a.Cloud != nil {
		return *a.Cloud
	}
	l, ok := a.Limits["chat.cloud"]
	return ok && (l == pa.Ask || l == pa.Auto)
}

// personalFresh is u as the account is now: the role is part of the
// ceiling. An account that is gone counts as a user (never more).
func (s *Server) personalFresh(u auth.User) auth.User {
	if s.opts.Users != nil {
		if current, ok := s.opts.Users.Get(u.Name); ok && personalKey(current) == personalKey(u) {
			return current
		}
	}
	u.Role = auth.RoleUser
	return u
}

// personalCeiling is the most the person may choose for t.
func personalCeiling(t personalTool, a *personalAccount, u auth.User) pa.Level {
	switch {
	case t.ID == "chat.cloud":
		if personalCloudAllowed(a) {
			return pa.Auto
		}
		return pa.Never
	case personalNASCap(t.ID):
		if personalNASAllowed(a, u) {
			return pa.Auto
		}
		return pa.Never
	}
	return pa.Auto
}

// personalReadFree are the reads that start without a card (1.78, owner:
// "wenn er sich was ansieht, kann er das grundsätzlich machen … wenn er
// was ändert, soll der User selber entscheiden"). A list, not "no Apply":
// mail.watch starts watching at auto, speech records, chat.cloud sends
// data away.
var personalReadFree = map[string]bool{
	"calendar.read": true, "calendar.free": true, "contacts.read": true, "reminders.read": true,
	"mail.inbox": true, "mail.summarize": true, "mail.reply": true, "mail.event": true, "mail.followup": true, "mail.contact": true,
	"files.read": true, "files.search": true, "attachment.read": true, "office.inspect": true, "backup.status": true,
}

// personalPreferred is the personal level of a capability while the account
// chose none.
func personalPreferred(t personalTool) pa.Level {
	// 1.38 (owner 28.11.2026): a question to the local model changes nothing
	// on the NAS and needs no approval; changes keep theirs.
	if t.ID == "agent.example" || t.ID == "chat.ask" || personalReadFree[t.ID] {
		return pa.Auto
	}
	if levelValid(t.Preferred) {
		return t.Preferred
	}
	return pa.Ask
}
func (s *Server) personalEffective(u auth.User, id string) (pa.Capability, error) {
	t, ok := s.personal.tools[id]
	if !ok {
		return pa.Capability{}, errPersonalMissing
	}
	// The current account: its role is part of the ceiling.
	current, ok := s.opts.Users.Get(u.Name)
	if !ok || current.Disabled {
		return pa.Capability{}, errPersonalDenied
	}
	u = current
	var c pa.Capability
	err := s.personalTxn(u, false, func(a *personalAccount) error { c = personalCap(t, a, u); return nil })
	if err != nil {
		return c, err
	}
	if t.Available != nil {
		if err := t.Available(u); err != nil {
			c.Effective = pa.Never
			c.Reason = "app"
		}
	}
	return c, nil
}
func (s *Server) personalCaps(u auth.User, a *personalAccount) []pa.Capability {
	cs := make([]pa.Capability, 0, len(s.personal.tools))
	for _, t := range s.personal.tools {
		c := personalCap(t, a, u)
		if t.Available != nil && t.Available(u) != nil {
			c.Effective = pa.Never
			c.Reason = "app"
		}
		cs = append(cs, c)
	}
	slices.SortFunc(cs, func(a, b pa.Capability) int { return cmp.Compare(a.ID, b.ID) })
	return cs
}
func (s *Server) personalCheck(ctx context.Context, u auth.User, req pa.Request) (pa.Level, error) {
	current, ok := s.opts.Users.Get(u.Name)
	if !ok || current.Disabled || personalKey(current) != personalKey(u) {
		return pa.Never, errPersonalDenied
	}
	c, err := s.personalEffective(current, req.Tool)
	if err != nil {
		return pa.Never, err
	}
	if c.Effective == pa.Never {
		return pa.Never, errPersonalDenied
	}
	t := s.personal.tools[req.Tool]
	if t.Check != nil {
		if err := t.Check(ctx, current, req); err != nil {
			return pa.Never, fmt.Errorf("%w: %w", errPersonalDenied, err)
		}
	}
	// 1.91: the levels of the file roots (KI-Agent › Einstellungen › Speicher).
	if call, err := personalDecodeCall(req); err == nil && personalFileTool(call.Tool) {
		free, card, err := s.personalShareGate(current, s.personalSettingsOf(current), call.Tool, call.Args)
		switch {
		case err != nil:
			return pa.Never, err
		case card && c.Effective == pa.Auto:
			return pa.Ask, nil
		case free:
			return pa.Auto, nil
		}
	}
	return c.Effective, nil
}

// A later operation may use data produced by every previous step. Revalidate those
// resources before disclosing, transforming or writing the carried text.
func (s *Server) personalWorkflowCheck(ctx context.Context, u auth.User, id string, current pa.Request) (pa.Level, error) {
	var previous []pa.Request
	err := s.personalTxn(u, false, func(a *personalAccount) error {
		j, err := a.find(id)
		if err != nil {
			return err
		}
		p := a.Plans[id]
		if p == nil || p.Index < 0 || p.Index >= len(p.Steps) || p.Steps[p.Index] != current.Tool {
			return errPersonalConflict
		}
		for _, tool := range p.Steps[:p.Index] {
			r := s.personalStepRequest(j, p, tool)
			r.PreviousText = ""
			previous = append(previous, r)
		}
		return nil
	})
	if err != nil {
		return pa.Never, err
	}
	for _, r := range previous {
		if _, err := s.personalCheck(ctx, u, r); err != nil {
			return pa.Never, err
		}
	}
	return s.personalCheck(ctx, u, current)
}
func validatePersonalSources(sources []pa.Source) error {
	if len(sources) > 32 {
		return errPersonalInvalid
	}
	for _, src := range sources {
		if !personalIDPattern.MatchString(src.Kind) || src.ID == "" || len(src.ID) > 4096 || len(src.Label) > 512 || len(src.Ref) > 20 {
			return errPersonalInvalid
		}
		for k, v := range src.Ref {
			if !personalIDPattern.MatchString(k) || len(v) > 4096 {
				return errPersonalInvalid
			}
		}
	}
	return nil
}
func validatePersonalRequest(r pa.Request) error {
	if !personalIDPattern.MatchString(r.Tool) || !personalIDPattern.MatchString(r.RequestID) || len(r.Prompt) > 16384 || len(r.Args) > 32768 {
		return errPersonalInvalid
	}
	if r.ChatID != "" && !personalIDPattern.MatchString(r.ChatID) {
		return errPersonalInvalid
	}
	return validatePersonalSources(r.Sources)
}
func personalLimitText(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
func (s *Server) personalValidRights(rs map[string]pa.Level) bool {
	for id, l := range rs {
		if _, ok := s.personal.tools[id]; !ok || !levelValid(l) {
			return false
		}
	}
	return true
}

type personalPatch struct {
	Notifications *pa.NoticePrefs     `json:"notifications"`
	Rights        map[string]pa.Level `json:"rights"`
	Paused        *bool               `json:"paused"`
	Theme         *string             `json:"theme"`
	Motion        *string             `json:"motion"`
	DotSize       *int                `json:"dotSize"`
	Colors        map[string]string   `json:"colors"`
	Sources       *int                `json:"sources"`
	Profile       *pa.Profile         `json:"profile"`
	RoutinesOff   map[string]bool     `json:"routinesOff"`
	// Unattended (1.83, AP E-a) replaces the section "Selbstständige
	// Läufe"; classes it leaves out keep their level.
	Unattended *pa.Unattended `json:"unattended"`
	// Limits (1.83, AP F.5; AP K adds more): limits per day; a value left
	// out (0) keeps its setting.
	Limits *pa.DayLimits `json:"limits"`
}

func (p personalPatch) apply(v *pa.Settings) error {
	if p.Notifications != nil {
		// 1.83 (AP J): the switches of before are always sent; a new one
		// left out (an older page) keeps its value.
		n, old := *p.Notifications, v.Notifications
		if n.Daily < 0 || n.Daily > personalNotifyDailyMax {
			return errPersonalInvalid
		}
		if n.Reminder == nil {
			n.Reminder = old.Reminder
		}
		if n.Alarm == nil {
			n.Alarm = old.Alarm
		}
		if n.ShowContent == nil {
			n.ShowContent = old.ShowContent
		}
		if n.Daily == 0 {
			n.Daily = old.Daily
		}
		// Defaults are not stored (an older version reads the same).
		if n.Reminder != nil && *n.Reminder {
			n.Reminder = nil
		}
		if n.Alarm != nil && *n.Alarm {
			n.Alarm = nil
		}
		if n.ShowContent != nil && !*n.ShowContent {
			n.ShowContent = nil
		}
		if n.Daily == personalNotifyDaily {
			n.Daily = 0
		}
		v.Notifications = n
	}
	if p.Theme != nil {
		if !slices.Contains([]string{"system", "light", "dark"}, *p.Theme) {
			return errPersonalInvalid
		}
		v.Theme = *p.Theme
	}
	if p.Motion != nil {
		if !slices.Contains([]string{"full", "subtle", "off"}, *p.Motion) {
			return errPersonalInvalid
		}
		v.Motion = *p.Motion
	}
	if p.Sources != nil {
		if *p.Sources < 1 || *p.Sources > 5 {
			return errPersonalInvalid
		}
		v.Sources = *p.Sources
	}
	if p.Profile != nil {
		pr := *p.Profile
		pr.Place, pr.Team = strings.TrimSpace(pr.Place), strings.TrimSpace(pr.Team)
		if len(pr.Place) > 120 || len(pr.Team) > 60 || strings.ContainsAny(pr.Place+pr.Team, "\r\n\x00") || !slices.Contains([]string{"", "de", "en"}, pr.Language) {
			return errPersonalInvalid
		}
		v.Profile = &pr
		if pr == (pa.Profile{}) {
			v.Profile = nil
		}
	}
	if p.Unattended != nil {
		u, err := personalUnattendedPatch(p.Unattended, v.Unattended)
		if err != nil {
			return err
		}
		v.Unattended = u
	}
	if p.Limits != nil {
		l := pa.DayLimits{}
		if v.Limits != nil {
			l = *v.Limits
		}
		// 1.83 (AP K.3): every limit per day the same way; the default is
		// not stored, a value left out (0) keeps its setting.
		for _, f := range []struct {
			in, def, max int
			out          *int
		}{
			{p.Limits.MailSends, personalMailSendsDay, personalMailSendsDayMax, &l.MailSends},
			{p.Limits.Runs, personalDayRuns, personalDayRunsMax, &l.Runs},
			{p.Limits.ToolCalls, personalDayCalls, personalDayCallsMax, &l.ToolCalls},
			{p.Limits.Schedules, personalScheduleDailyMax, personalScheduleDayMax, &l.Schedules},
		} {
			switch n := f.in; {
			case n < 0 || n > f.max:
				return errPersonalInvalid
			case n == f.def:
				*f.out = 0
			case n > 0:
				*f.out = n
			}
		}
		v.Limits = &l
		if l == (pa.DayLimits{}) {
			v.Limits = nil
		}
	}
	if p.RoutinesOff != nil {
		off := map[string]bool{}
		for k, on := range p.RoutinesOff {
			if _, ok := personalRoutineByID[k]; !ok {
				return errPersonalInvalid
			}
			if on {
				off[k] = true
			}
		}
		v.RoutinesOff = off
		if len(off) == 0 {
			v.RoutinesOff = nil
		}
	}
	if p.DotSize != nil {
		if *p.DotSize < 4 || *p.DotSize > 48 {
			return errPersonalInvalid
		}
		v.DotSize = *p.DotSize
	}
	if p.Colors != nil {
		if len(p.Colors) > 32 {
			return errPersonalInvalid
		}
		for k, c := range p.Colors {
			if !personalIDPattern.MatchString(k) || !personalColorPattern.MatchString(c) {
				return errPersonalInvalid
			}
		}
		v.Colors = p.Colors
	}
	if p.Rights != nil {
		v.Rights = maps.Clone(p.Rights)
	}
	if p.Paused != nil {
		if !*p.Paused && v.Kill != nil {
			// 1.83 (AP K.5): only the button of the emergency stop lifts it.
			return errPersonalKilled
		}
		v.Paused = *p.Paused
	}
	return nil
}
func personalExample(context.Context, auth.User, pa.Request) (pa.Preview, error) {
	return pa.Preview{Title: "Agent", Text: "2 + 3 = 5"}, nil
}
func (s *Server) initPersonalTools() {
	p := &s.personal
	p.active = map[string]context.CancelFunc{}
	p.processing = map[string]bool{}
	p.watchDue = map[string]time.Time{}
	p.known = map[string]time.Time{}
	p.leases = map[string]personalLease{}
	p.tools = map[string]personalTool{"agent.example": {ID: "agent.example", Title: "2 + 3", App: "agent", Class: pa.ClassRead, Default: pa.Auto, Prepare: personalExample}}
	for _, factory := range personalToolFactories {
		for _, t := range factory(s) {
			if !personalIDPattern.MatchString(t.ID) || strings.TrimSpace(t.Title) == "" {
				panic("invalid personal Agent tool: " + t.ID)
			}
			if _, exists := p.tools[t.ID]; exists {
				panic("duplicate personal Agent tool: " + t.ID)
			}
			if t.Class == "" {
				t.Class = personalCapClasses[t.ID]
			}
			p.tools[t.ID] = t
		}
	}
}
