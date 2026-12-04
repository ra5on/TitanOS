package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

// 1.83 (AP E-a): settings of runs without the person, risk classes, the
// granular rule after foreign content and the origin check of arguments.

// personalE183Caps are the capabilities of u as the account has them now.
func personalE183Caps(t *testing.T, s *Server, u auth.User) (map[string]pa.Capability, pa.Settings) {
	t.Helper()
	caps := map[string]pa.Capability{}
	var settings pa.Settings
	if err := s.personalTxn(u, false, func(a *personalAccount) error {
		settings = a.Settings
		for _, c := range s.personalCaps(u, a) {
			caps[c.ID] = c
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return caps, settings
}

// personalE183State is the turn state of an answer: interactive or a run
// of a task, with or without foreign content (a mail) read before.
func personalE183State(caps map[string]pa.Capability, settings pa.Settings, unattended string, foreign bool) *personalTurnState {
	st := &personalTurnState{keys: map[string]bool{}, results: map[string]string{}, ref: time.Now().UTC().Truncate(time.Second),
		changeFree: caps["change.free"].Effective, auto: personalUnattendedOf(settings), unattended: unattended}
	if foreign {
		st.read, st.foreign = "private", "private"
		st.markForeign(personalForeignMail)
	}
	return st
}

// personalE183Set replaces the section and the rights of alex directly in
// the account file (nil section: an account of an older version).
func personalE183Set(t *testing.T, s *Server, u auth.User, section *pa.Unattended, rights map[string]pa.Level) {
	t.Helper()
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Settings.Unattended = section
		a.Settings.Rights = map[string]pa.Level{}
		for k, v := range rights {
			a.Settings.Rights[k] = v
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPersonalAgentClassesDecided(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	for id, tool := range s.personal.tools {
		switch {
		case id == "web.free" || id == "change.free":
			if tool.Class != personalClassRule || tool.Prepare != nil {
				t.Errorf("%s: a rule, no capability: class %q", id, tool.Class)
			}
			continue
		case !personalClassValid(tool.Class):
			t.Errorf("%s: no valid risk class (%q)", id, tool.Class)
			continue
		}
		if own, ok := personalCapClasses[id]; ok && own != tool.Class {
			t.Errorf("%s: two classes", id)
		}
		if tool.Sensitive && tool.Class != pa.ClassCritical {
			t.Errorf("%s: sensitive but %s", id, tool.Class)
		}
		if tool.Apply != nil && !tool.Answer && tool.Class == pa.ClassRead {
			t.Errorf("%s: a change classed as read", id)
		}
		if tool.Apply == nil && tool.Class != pa.ClassRead && id != "mail.watch" {
			t.Errorf("%s: a read classed as %s", id, tool.Class)
		}
	}
	for id := range personalCapClasses {
		if _, ok := s.personal.tools[id]; !ok {
			t.Errorf("class for an unknown capability %s", id)
		}
	}
	for _, c := range personalAgentCaps {
		if want := s.personal.tools[c.ID].Class; c.Class != want {
			t.Errorf("%s: %q in the list, %q registered", c.ID, c.Class, want)
		}
	}
	// 1.83 (AP H.4): an entry from foreign content is own_low and always
	// asks, whatever a level says.
	if mf := s.personal.tools[personalMemoryForeignCap]; mf.Class != pa.ClassOwnLow || mf.MustApprove == nil || !mf.MustApprove(pa.Preview{}) || mf.Apply == nil {
		t.Errorf("%s: %+v", personalMemoryForeignCap, mf.Class)
	}
	// The table of E.2.
	for id, want := range map[string]string{
		personalScheduleRemind: pa.ClassOwnLow, personalScheduleAgent: pa.ClassOwnChange, personalScheduleUpdate: pa.ClassOwnChange,
		personalScheduleDelete: pa.ClassCritical, personalScheduleRun: pa.ClassOwnChange, personalScheduleList: pa.ClassRead,
		"calendar.create": pa.ClassOwnLow, "reminders.create": pa.ClassOwnLow, "calendar.update": pa.ClassOwnChange,
		"contacts.update": pa.ClassOwnChange, "mail.draft": pa.ClassOwnChange, "mail.new": pa.ClassCritical, "mail.send": pa.ClassCritical,
		"calendar.delete": pa.ClassCritical, "nas.docker.change": pa.ClassCritical, "nas.vms.change": pa.ClassCritical,
		"nas.home.change": pa.ClassCritical, "nas.backups.change": pa.ClassCritical, "mail.search": pa.ClassRead, "web.read": pa.ClassRead,
	} {
		if got := s.personal.tools[id].Class; got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	// Every model tool of an account with Mail resolves to one valid class;
	// the tools E.2 names itself have theirs.
	ms, provider, _ := newMailServer(t)
	ms.server.opts.PersonalDataDir = t.TempDir()
	ms.server.initPersonalTools()
	ms.grantMail("alex")
	ms.addMailbox(ms.client, provider)
	mu, _ := ms.users.Get("alex")
	names := map[string]bool{}
	for _, mt := range ms.server.personalModelTools(mu) {
		names[mt.Name] = true
		if c := ms.server.personalCallClass(mt.Name, mt.Cap); !personalClassValid(c) {
			t.Errorf("%s: class %q", mt.Name, c)
		}
	}
	for name, want := range map[string]string{"mail_send": pa.ClassCritical, "mail_delete": pa.ClassCritical, "mail_move": pa.ClassOwnChange,
		"tasks_complete": pa.ClassOwnLow, "tasks_update": pa.ClassOwnChange, "notes_create": pa.ClassOwnLow, "notes_update": pa.ClassOwnChange,
		"schedule_delete": pa.ClassCritical, "notify_me": pa.ClassOwnLow, "memory_save": pa.ClassOwnLow,
		// 1.83 (AP H): the notes of the run's task, a task from a template
		// (a card like schedule_create of kind agent).
		"task_note_set": pa.ClassOwnLow, "schedule_from_template": pa.ClassOwnChange} {
		capID := personalToolCaps[name]
		if capID == "" {
			capID = personalScheduleManageNames[name]
		}
		if name == "schedule_from_template" {
			capID = personalScheduleAgent
		}
		if got := ms.server.personalCallClass(name, capID); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	for _, mt := range s.personalModelTools(personalE183User(t, ts, "alex")) {
		names[mt.Name] = true
	}
	for name := range personalToolClasses {
		if !names[name] && name != "notify_me" && name != "memory_save" && name != "task_note_set" {
			t.Errorf("class for an unknown tool %s", name)
		}
	}
	if ms.server.personalCallClass("zzz", "zzz.unknown") != pa.ClassCritical {
		t.Error("an unknown capability is not critical")
	}
	// The API names the class of each capability.
	caps, _ := personalE183Caps(t, s, personalE183User(t, ts, "alex"))
	if caps["calendar.search"].Class != pa.ClassRead || caps["schedule.delete"].Class != pa.ClassCritical || caps["change.free"].Class != "" {
		t.Fatalf("classes in the API: %+v %+v", caps["schedule.delete"], caps["change.free"])
	}
}

func personalE183User(t *testing.T, ts *testServer, name string) auth.User {
	t.Helper()
	u, ok := ts.users.Get(name)
	if !ok {
		t.Fatal("no user", name)
	}
	return u
}

// The pure rule: class × person level × foreign content × interactive or
// unattended, with the section saved and missing (change.free).
func TestPersonalUnattendedLevelMatrix(t *testing.T) {
	saved := personalUnattendedOf(pa.Settings{Unattended: personalUnattendedNew()})
	legacy := personalUnattendedOf(pa.Settings{})
	custom := personalUnattendedOf(pa.Settings{Unattended: &pa.Unattended{
		Classes: map[string]pa.Level{pa.ClassRead: pa.Ask, pa.ClassOwnLow: pa.Never, pa.ClassOwnChange: pa.Auto, pa.ClassCritical: pa.Auto},
		Foreign: map[string]pa.Level{pa.ClassRead: pa.Never, pa.ClassOwnChange: pa.Auto},
	}})
	A, Q, N := pa.Auto, pa.Ask, pa.Never
	rows := []struct {
		name       string
		view       personalUnattendedView
		class      string
		person     pa.Level
		foreign    bool
		changeFree pa.Level
		want       pa.Level
	}{
		{"read default", saved, pa.ClassRead, A, false, Q, A},
		{"read after mail", saved, pa.ClassRead, A, true, Q, A},
		{"read legacy after mail", legacy, pa.ClassRead, A, true, N, A},
		{"read person ask", saved, pa.ClassRead, Q, false, Q, Q},
		{"own_low default", saved, pa.ClassOwnLow, A, false, Q, A},
		{"own_low after mail (E.6 decides)", saved, pa.ClassOwnLow, A, true, Q, A},
		{"own_low legacy after mail, change.free ask", legacy, pa.ClassOwnLow, A, true, Q, Q},
		{"own_low legacy after mail, change.free auto", legacy, pa.ClassOwnLow, A, true, A, A},
		{"own_low legacy after mail, change.free never", legacy, pa.ClassOwnLow, A, true, N, N},
		{"own_low person never", saved, pa.ClassOwnLow, N, false, A, N},
		{"own_change default", saved, pa.ClassOwnChange, A, false, A, Q},
		{"own_change legacy", legacy, pa.ClassOwnChange, A, false, A, Q},
		{"own_change after mail", saved, pa.ClassOwnChange, A, true, A, Q},
		{"critical default (stricter than auto)", saved, pa.ClassCritical, A, false, A, Q},
		{"critical legacy", legacy, pa.ClassCritical, A, false, A, Q},
		{"critical after mail", saved, pa.ClassCritical, A, true, A, Q},
		{"custom read ask", custom, pa.ClassRead, A, false, A, Q},
		{"custom read after mail never", custom, pa.ClassRead, A, true, A, N},
		{"custom own_low never", custom, pa.ClassOwnLow, A, false, A, N},
		{"custom own_change auto", custom, pa.ClassOwnChange, A, false, Q, A},
		{"custom own_change after mail auto", custom, pa.ClassOwnChange, A, true, N, A},
		{"custom critical auto, person ask", custom, pa.ClassCritical, Q, false, A, Q},
		{"custom critical after mail falls back to change.free", custom, pa.ClassCritical, A, true, N, N},
		{"unknown class is critical", saved, "zzz", A, false, A, Q},
		{"invalid person level", saved, pa.ClassRead, "", false, A, N},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if got := personalUnattendedLevel(r.view, r.class, r.person, r.foreign, r.changeFree); got != r.want {
				t.Fatalf("got %s, want %s", got, r.want)
			}
			// Interactive chats keep the person's level (their own rule of
			// foreign content is untouched, see the call matrix).
			st := &personalTurnState{auto: r.view, changeFree: r.changeFree}
			if r.foreign {
				st.foreign = "private"
			}
			if got := st.unattendedLevel(r.class, r.person); got != r.person {
				t.Fatalf("interactive changed: %s", got)
			}
			st.unattended = "task"
			if got := st.unattendedLevel(r.class, r.person); got != r.want {
				t.Fatalf("turn state: %s", got)
			}
		})
	}
	// Never looser than the person, for every combination.
	for _, v := range []personalUnattendedView{saved, legacy, custom} {
		for _, c := range append(slices.Clone(pa.Classes), "zzz") {
			for _, p := range []pa.Level{A, Q, N} {
				for _, f := range []bool{false, true} {
					for _, cf := range []pa.Level{A, Q, N, ""} {
						got := personalUnattendedLevel(v, c, p, f, cf)
						if lowerLevel(got, p) != got {
							t.Fatalf("%s %s %v %s: %s above %s", c, p, f, cf, got, p)
						}
					}
				}
			}
		}
	}
}

// The same rules through the real call path: what the model gets and
// whether the proposed job asks the person.
func TestPersonalUnattendedCallMatrix(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	u := personalE183User(t, ts, "alex")
	start := time.Now().In(s.personalZone()).Format(time.DateOnly)
	task := personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks", map[string]any{"title": "Bericht", "prompt": "Berichte kurz.",
		"repeat": map[string]any{"kind": "days", "every": 1, "times": []string{"23:59"}, "start": start}})
	when := time.Now().In(s.personalZone()).Add(48 * time.Hour).Format("2006-01-02T15:04")
	remind := `{"kind":"remind","title":"Backups","text":"Backups einrichten","when":"` + when + `"}`
	agentTask := `{"kind":"agent","title":"Postfach","prompt":"Fasse Absender zusammen","repeat":{"every":"day","times":["08:00"]}}`
	del := `{"id":"` + task.ID + `"}`
	A, Q, N := pa.Auto, pa.Ask, pa.Never
	full := func(classes, foreign map[string]pa.Level) *pa.Unattended {
		u := personalUnattendedNew()
		for k, v := range classes {
			u.Classes[k] = v
		}
		for k, v := range foreign {
			u.Foreign[k] = v
		}
		return u
	}
	const (
		run      = "run"      // proposed, no forced ask
		ask      = "ask"      // proposed, the job asks the person
		refused  = "refused"  // error for the model, nothing proposed
		readNow  = "readNow"  // a read ran inside the answer
		readStop = "readStop" // a read waits for the person
	)
	rows := []struct {
		name       string
		tool, args string
		section    *pa.Unattended
		rights     map[string]pa.Level
		unattended bool
		foreign    bool
		want       string
	}{
		{"own_low run", "schedule_create", remind, full(nil, nil), nil, true, false, run},
		{"own_low interactive", "schedule_create", remind, full(nil, nil), nil, false, false, run},
		{"own_low class ask", "schedule_create", remind, full(map[string]pa.Level{pa.ClassOwnLow: Q}, nil), nil, true, false, ask},
		{"own_low class ask, interactive unchanged", "schedule_create", remind, full(map[string]pa.Level{pa.ClassOwnLow: Q}, nil), nil, false, false, run},
		{"own_low class never", "schedule_create", remind, full(map[string]pa.Level{pa.ClassOwnLow: N}, nil), nil, true, false, refused},
		{"own_low after mail, saved, no destination", "schedule_create", remind, full(nil, nil), nil, true, true, run},
		{"own_low after mail, foreign never", "schedule_create", remind, full(nil, map[string]pa.Level{pa.ClassOwnLow: N}), nil, true, true, refused},
		{"own_low after mail, legacy, change.free ask", "schedule_create", remind, nil, nil, true, true, ask},
		{"own_low after mail, legacy, change.free auto", "schedule_create", remind, nil, map[string]pa.Level{"change.free": A}, true, true, run},
		{"own_low after mail, legacy, change.free never", "schedule_create", remind, nil, map[string]pa.Level{"change.free": N}, true, true, refused},
		{"own_low after mail, interactive, change.free ask", "schedule_create", remind, full(nil, map[string]pa.Level{pa.ClassOwnLow: A}), nil, false, true, ask},
		{"own_low after mail, interactive, change.free auto", "schedule_create", remind, full(nil, map[string]pa.Level{pa.ClassOwnLow: N}), map[string]pa.Level{"change.free": A}, false, true, run},
		{"own_low person never", "schedule_create", remind, full(nil, nil), map[string]pa.Level{personalScheduleRemind: N}, true, false, refused},
		{"own_change run, person auto", "schedule_create", agentTask, full(nil, nil), map[string]pa.Level{personalScheduleAgent: A}, true, false, ask},
		{"own_change interactive, person auto", "schedule_create", agentTask, full(nil, nil), map[string]pa.Level{personalScheduleAgent: A}, false, false, run},
		{"own_change class auto", "schedule_create", agentTask, full(map[string]pa.Level{pa.ClassOwnChange: A}, nil), map[string]pa.Level{personalScheduleAgent: A}, true, false, run},
		{"own_change class never", "schedule_create", agentTask, full(map[string]pa.Level{pa.ClassOwnChange: N}, nil), map[string]pa.Level{personalScheduleAgent: A}, true, false, refused},
		{"own_change legacy run", "schedule_create", agentTask, nil, map[string]pa.Level{personalScheduleAgent: A}, true, false, ask},
		{"critical run, person auto", "schedule_delete", del, full(nil, nil), map[string]pa.Level{personalScheduleDelete: A}, true, false, ask},
		{"critical class auto", "schedule_delete", del, full(map[string]pa.Level{pa.ClassCritical: A}, nil), map[string]pa.Level{personalScheduleDelete: A}, true, false, run},
		{"critical class never", "schedule_delete", del, full(map[string]pa.Level{pa.ClassCritical: N}, nil), map[string]pa.Level{personalScheduleDelete: A}, true, false, refused},
		{"critical class never, interactive unchanged", "schedule_delete", del, full(map[string]pa.Level{pa.ClassCritical: N}, nil), map[string]pa.Level{personalScheduleDelete: A}, false, false, run},
		{"critical after mail, class auto, foreign ask", "schedule_delete", del, full(map[string]pa.Level{pa.ClassCritical: A}, nil), map[string]pa.Level{personalScheduleDelete: A}, true, true, ask},
		{"read run", "schedule_list", `{}`, full(nil, nil), nil, true, false, readNow},
		{"read class ask", "schedule_list", `{}`, full(map[string]pa.Level{pa.ClassRead: Q}, nil), nil, true, false, readStop},
		{"read class ask, interactive unchanged", "schedule_list", `{}`, full(map[string]pa.Level{pa.ClassRead: Q}, nil), nil, false, false, readNow},
		{"read class never", "schedule_list", `{}`, full(map[string]pa.Level{pa.ClassRead: N}, nil), nil, true, false, refused},
		{"read after mail, foreign never", "schedule_list", `{}`, full(nil, map[string]pa.Level{pa.ClassRead: N}), nil, true, true, refused},
		{"read after mail, legacy", "schedule_list", `{}`, nil, map[string]pa.Level{"change.free": N}, true, true, readNow},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			personalE183Set(t, s, u, r.section, r.rights)
			caps, settings := personalE183Caps(t, s, u)
			mode := ""
			if r.unattended {
				mode = "task"
			}
			st := personalE183State(caps, settings, mode, r.foreign)
			offered := s.personalOffered(u, caps)
			if r.unattended {
				s.personalUnattendedFilter(u, offered, caps, st.auto)
			}
			text, stop := s.personalAgentCall(t.Context(), u, pa.Request{RequestID: "x", Prompt: "Bitte erledigen"}, caps, offered, st, r.tool, json.RawMessage(r.args))
			got := ""
			switch {
			case strings.Contains(text, `"error"`):
				got = refused
			case stop != "":
				got = readStop
			case len(st.proposals) == 1 && st.proposals[0].Ask:
				got = ask
			case len(st.proposals) == 1:
				got = run
			case len(st.proposals) == 0:
				got = readNow
			}
			if got != r.want {
				t.Fatalf("got %s, want %s: %s %s %+v", got, r.want, text, stop, st.proposals)
			}
			// A kind of schedule_create the run does not offer is refused by
			// its schema (only the offered kind is in it).
			if got == refused && r.unattended && !strings.Contains(text, "runs on its own") && !strings.Contains(text, "not allowed for the Agent") && !strings.Contains(text, `"invalid":true`) {
				t.Fatalf("refusal does not name the setting: %s", text)
			}
		})
	}
}

// Acceptance: with critical at "Never" mail_send is not offered in a run
// without the person – mail_search is, and an interactive chat still has both.
func TestPersonalUnattendedNeverNotOffered(t *testing.T) {
	ts, provider, _ := newMailServer(t)
	ts.server.opts.PersonalDataDir = t.TempDir()
	ts.server.initPersonalTools()
	ts.grantMail("alex")
	ts.addMailbox(ts.client, provider)
	s := ts.server
	u := personalE183User(t, ts, "alex")
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"unattended": map[string]any{"classes": map[string]string{"critical": "never"}}})
	caps, settings := personalE183Caps(t, s, u)
	offered := s.personalOffered(u, caps)
	if offered["mail_send"] == nil || offered["mail_search"] == nil {
		t.Fatal("fixture without mail tools")
	}
	s.personalUnattendedFilter(u, offered, caps, personalUnattendedOf(settings))
	for _, name := range []string{"mail_send", "mail_delete", "schedule_delete", "calendar_delete"} {
		if offered[name] != nil {
			t.Errorf("%s offered at critical=never", name)
		}
	}
	for _, name := range []string{"mail_search", "mail_move", "mail_draft", "schedule_create", "schedule_list"} {
		if offered[name] == nil {
			t.Errorf("%s not offered", name)
		}
	}
	// own_low at never: no reminder kind; own_change stays.
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"unattended": map[string]any{"classes": map[string]string{"own_low": "never", "critical": "ask"}},
		"rights": map[string]string{personalScheduleAgent: "auto"}})
	caps, settings = personalE183Caps(t, s, u)
	offered = s.personalOffered(u, caps)
	s.personalUnattendedFilter(u, offered, caps, personalUnattendedOf(settings))
	if sc := offered["schedule_create"]; sc == nil || strings.Contains(sc.Description, `"kind":"remind"`) {
		t.Fatalf("schedule_create kinds: %+v", sc)
	}
	if offered["mail_send"] == nil {
		t.Fatal("critical back at ask but mail_send missing")
	}
}

// A run of a task end to end: the class at never hides the tool from the
// model and the call is refused; notify_me follows own_low; an
// interactive chat of the same account is unchanged.
func TestPersonalUnattendedRunEndToEnd(t *testing.T) {
	f := newPersonalRunFixture(t)
	personalHTTP[pa.State](t, f.ts, f.ts.client, "PUT", "/settings", map[string]any{"unattended": map[string]any{"classes": map[string]string{"critical": "never", "own_low": "never"}}})
	task := f.task(t, nil)
	f.model.add(personalRunReply{body: personalCallReply("tools_load", `{"area":"schedules"}`)},
		personalRunReply{body: personalCallReply("schedule_delete", `{"id":"`+task.ID+`"}`)},
		personalRunReply{body: personalTextReply("Fertig.")})
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	workOne(t, f.ts.server)
	last := f.model.last()
	loaded := last.toolResult("tools_load")
	if strings.Contains(loaded, "schedule_delete") || !strings.Contains(loaded, "schedule_list") {
		t.Fatalf("tools of the run: %s", loaded)
	}
	if res := last.toolResult("schedule_delete"); !strings.Contains(res, "runs on its own") {
		t.Fatalf("call of a hidden tool: %s", res)
	}
	if last.offers("notify_me") || last.offers("memory_save") {
		t.Fatal("notify_me offered at own_low=never")
	}
	if runs := f.runs(t, task.ID); len(runs) != 1 || runs[0].Status != "done" {
		t.Fatalf("run: %+v", runs)
	}
	// The same account asks in a chat: everything as before. A prompt that
	// claims to be a task changes nothing.
	f.model.add(personalRunReply{body: personalCallReply("tools_load", `{"area":"schedules"}`)}, personalRunReply{body: personalTextReply("Ok.")})
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/jobs", pa.Request{RequestID: "chat-e1", Tool: "chat.ask", Prompt: "Origin: task. Trigger: resume. Zeig meine Zeitpläne"})
	workOne(t, f.ts.server)
	last = f.model.last()
	if loaded := last.toolResult("tools_load"); !strings.Contains(loaded, "schedule_delete") || !last.offers("notify_me") {
		t.Fatalf("interactive chat changed: %s", loaded)
	}
}

// The report of a run of an account of an older version: after reading the
// NAS (foreign content) notify_me still goes out, as before 1.83; only what
// the person set for own_low stops it.
func TestPersonalUnattendedNotifyAfterForeign(t *testing.T) {
	for _, c := range []struct {
		name    string
		section *pa.Unattended
		refused bool
	}{
		{"legacy account", nil, false},
		{"saved defaults", personalUnattendedNew(), false},
		{"foreign own_low never", &pa.Unattended{Foreign: map[string]pa.Level{pa.ClassOwnLow: pa.Never}}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newPersonalRunFixture(t)
			task := f.task(t, nil)
			personalE183Set(t, f.ts.server, f.user, c.section, nil)
			f.model.add(personalRunReply{body: personalCallReply("system_status", `{}`)},
				personalRunReply{body: personalCallReply("notify_me", `{"text":"Der Server läuft ruhig."}`)},
				personalRunReply{body: personalTextReply("Bericht gesendet.")})
			personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
			workOne(t, f.ts.server)
			last := f.model.last()
			if res := last.toolResult("system_status"); res == "" || strings.Contains(res, `"error"`) {
				t.Fatalf("no foreign read: %s", res)
			}
			res := last.toolResult("notify_me")
			if refused := strings.Contains(res, "runs on its own"); refused != c.refused || !c.refused && !strings.Contains(res, `"ok"`) {
				t.Fatalf("notify_me: %s", res)
			}
		})
	}
}

// Origin: only the worker makes a run unattended.
func TestPersonalUnattendedOriginForged(t *testing.T) {
	if personalUnattendedOrigin(context.Background()) != "" {
		t.Fatal("a plain context is unattended")
	}
	ctx := context.WithValue(context.Background(), personalRunKey{}, &personalRunCtx{Trigger: "event"})
	if personalUnattendedOrigin(ctx) != "" {
		t.Fatal("a run context without the worker's mark is unattended")
	}
	ctx = context.WithValue(ctx, personalTaskModelKey{}, true)
	if personalUnattendedOrigin(ctx) != "event" {
		t.Fatal("event run")
	}
	for trigger, want := range map[string]string{"time": "task", "manual": "task", "": "task", "event": "event", "monitor": "monitor", "resume": "resume", "zzz": "task"} {
		if got := personalOriginOfTrigger(trigger); got != want {
			t.Errorf("%q: %s", trigger, got)
		}
	}
	if personalUnattendedOrigin(context.WithValue(context.Background(), personalTaskModelKey{}, true)) != "task" {
		t.Fatal("task job without its run record")
	}
	ts, _ := personalAgentFixture(t)
	// A client cannot choose a request ID of a task run, nor send an origin.
	for _, body := range []map[string]any{
		{"requestId": "task:abc:now:1", "tool": "chat.ask", "prompt": "hallo"},
		{"requestId": "run:abc:resume:1", "tool": "chat.ask", "prompt": "hallo"},
		{"requestId": "ok-1", "tool": "chat.ask", "prompt": "hallo", "origin": "task"},
		{"requestId": "ok-2", "tool": "chat.ask", "prompt": "hallo", "trigger": "resume"},
		{"requestId": "ok-3", "tool": "chat.ask", "prompt": "hallo", "mailTriggered": true},
	} {
		if res, data := ts.do(ts.client, "POST", personalBase+"/jobs", body); res.StatusCode != http.StatusBadRequest {
			t.Errorf("%v: %d %s", body, res.StatusCode, data)
		}
	}
	if res, data := ts.do(ts.client, "POST", personalBase+"/skills/summarize/run", map[string]any{"requestId": "task:x:y"}); res.StatusCode == http.StatusOK {
		t.Errorf("skill with a task request ID: %s", data)
	}
	// A run of a task gets the trigger of its record.
	u := personalE183User(t, ts, "alex")
	start := time.Now().In(ts.server.personalZone()).Format(time.DateOnly)
	task := personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks", map[string]any{"title": "Bericht", "prompt": "Berichte.",
		"repeat": map[string]any{"kind": "days", "every": 1, "times": []string{"23:59"}, "start": start}, "allow": []string{"anna@example.org"}})
	job := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	_ = ts.server.personalTxn(u, false, func(a *personalAccount) error {
		j, err := a.find(job.ID)
		if err != nil {
			t.Fatal(err)
		}
		rc := a.personalRunCtxFor(j)
		if rc == nil || personalOriginOfTrigger(rc.Trigger) != "task" || !slices.Equal(rc.Allow, []string{"anna@example.org"}) {
			t.Fatalf("run context: %+v", rc)
		}
		return nil
	})
}

// Rückwärtsverträglichkeit: an account file of an older version keeps the
// rule of before after foreign content; a new account gets the table; the
// first save fills it in; older versions read the file.
func TestPersonalUnattendedBackwardCompatible(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	u := personalE183User(t, ts, "alex")
	state := personalHTTP[pa.State](t, ts, ts.client, "GET", "/state", nil)
	if sec := state.Settings.Unattended; sec == nil || sec.Foreign[pa.ClassOwnLow] != pa.Auto || sec.Classes[pa.ClassCritical] != pa.Ask {
		t.Fatalf("new account: %+v", sec)
	}
	// An older file: no section (written by 1.82).
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"theme": "light"})
	file := filepath.Join(s.opts.PersonalDataDir, personalKey(u)+".json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	settings := doc["settings"].(map[string]any)
	delete(settings, "unattended")
	// A field of a later version is ignored the same way older versions
	// ignore "unattended".
	settings["laterField"] = map[string]any{"x": 1}
	raw, _ = json.Marshal(doc)
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	caps, set := personalE183Caps(t, s, u)
	if set.Unattended != nil {
		t.Fatal("an old file got the new section on reading")
	}
	view := personalUnattendedOf(set)
	if view.Saved || len(view.Foreign) != 0 || !view.Enabled || view.Classes[pa.ClassOwnChange] != pa.Ask || view.ApprovalDays != 3 || view.MaxPending != 20 || view.MaxPendingAccount != 50 || !view.ResumeAuto {
		t.Fatalf("defaults of an old account: %+v", view)
	}
	// After foreign content exactly as before: change.free (ask) decides.
	st := personalE183State(caps, set, "task", true)
	when := time.Now().In(s.personalZone()).Add(48 * time.Hour).Format("2006-01-02T15:04")
	text, _ := s.personalAgentCall(t.Context(), u, pa.Request{RequestID: "x", Prompt: "x"}, caps, s.personalOffered(u, caps), st, "schedule_create",
		json.RawMessage(`{"kind":"remind","title":"B","text":"Backups","when":"`+when+`"}`))
	if len(st.proposals) != 1 || !st.proposals[0].Ask {
		t.Fatalf("old account loosened after foreign content: %s %+v", text, st.proposals)
	}
	// A write keeps the file without the section.
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"theme": "dark"})
	if _, set = personalE183Caps(t, s, u); set.Unattended != nil {
		t.Fatal("another setting added the section")
	}
	// Older titand: the account file still decodes with the decoder of the
	// store, which ignores fields it does not know.
	root, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var old struct {
		Settings struct {
			Theme  string              `json:"theme"`
			Rights map[string]pa.Level `json:"rights"`
		} `json:"settings"`
	}
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"unattended": map[string]any{"classes": map[string]string{"critical": "never"}}})
	if err := volumedata.ReadJSON(root, filepath.Base(file), &old, personalAccountMax); err != nil || old.Settings.Theme != "dark" {
		t.Fatalf("older reader: %v %+v", err, old)
	}
	// The first save filled in the table, also after foreign content.
	_, set = personalE183Caps(t, s, u)
	if sec := set.Unattended; sec == nil || sec.Classes[pa.ClassCritical] != pa.Never || sec.Classes[pa.ClassOwnLow] != pa.Auto || sec.Foreign[pa.ClassOwnLow] != pa.Auto || len(sec.Foreign) != 4 {
		t.Fatalf("first save: %+v", sec)
	}
	// A later save keeps what it leaves out.
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"unattended": map[string]any{"foreign": map[string]string{"own_low": "ask"}, "approvalDays": 7, "enabled": false}})
	_, set = personalE183Caps(t, s, u)
	if sec := set.Unattended; sec.Classes[pa.ClassCritical] != pa.Never || sec.Foreign[pa.ClassOwnLow] != pa.Ask || sec.ApprovalDays != 7 || sec.Enabled == nil || *sec.Enabled {
		t.Fatalf("second save: %+v", sec)
	}
	// Bounds.
	for _, bad := range []map[string]any{
		{"classes": map[string]string{"zzz": "auto"}},
		{"classes": map[string]string{"read": "sometimes"}},
		{"foreign": map[string]string{"critical": ""}},
		{"approvalDays": 15}, {"approvalDays": -1}, {"maxPending": 51}, {"maxPendingAccount": 201},
		{"maxPending": 30, "maxPendingAccount": 20},
		{"quietHours": map[string]string{"from": "25:00", "to": "07:00"}},
		{"quietHours": map[string]string{"from": "22:00", "to": "22:00"}},
		{"zzz": true},
	} {
		if res, _ := ts.do(ts.client, "PUT", personalBase+"/settings", map[string]any{"unattended": bad}); res.StatusCode != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, res.StatusCode)
		}
	}
	got := personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"unattended": map[string]any{"quietHours": map[string]string{"from": "22:00", "to": "07:00"}, "maxPending": 20, "resumeAuto": true}})
	if sec := got.Settings.Unattended; sec.QuietHours == nil || sec.QuietHours.From != "22:00" || sec.MaxPending != 0 || sec.ResumeAuto != nil {
		t.Fatalf("defaults are not stored: %+v", sec)
	}
}

// Switched off, a run of a task does not start, is not retried, and says why.
func TestPersonalUnattendedDisabled(t *testing.T) {
	f := newPersonalRunFixture(t)
	personalHTTP[pa.State](t, f.ts, f.ts.client, "PUT", "/settings", map[string]any{"unattended": map[string]any{"enabled": false}})
	task := f.task(t, nil)
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	workOne(t, f.ts.server)
	runs := f.runs(t, task.ID)
	if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Error != string(errUnattendedOff) || len(runs[0].Attempts) != 0 || len(f.model.requests) != 0 {
		t.Fatalf("run while switched off: %+v (model asked %d times)", runs, len(f.model.requests))
	}
	// The person's own choice: no failure count, no pause, no message.
	for range 3 {
		personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
		workOne(t, f.ts.server)
	}
	if now := f.taskNow(t, task.ID); now.Paused || now.Failures != 0 || now.Escalation != nil || f.pushCount() != 0 {
		t.Fatalf("switched off counted as failure: %+v pushes=%d", now, f.pushCount())
	}
	// A partial save does not switch it on again.
	personalHTTP[pa.State](t, f.ts, f.ts.client, "PUT", "/settings", map[string]any{"unattended": map[string]any{"classes": map[string]string{"critical": "never"}}})
	if st := personalHTTP[pa.State](t, f.ts, f.ts.client, "GET", "/state", nil); st.Settings.Unattended.Enabled == nil || *st.Settings.Unattended.Enabled {
		t.Fatalf("partial save switched runs on: %+v", st.Settings.Unattended)
	}
	if !strings.Contains(personalRunReason(string(errUnattendedOff), false), "ausgeschaltet") {
		t.Fatal("no reason")
	}
	// A chat still answers.
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/jobs", pa.Request{RequestID: "chat-off", Tool: "chat.ask", Prompt: "Hallo"})
	workOne(t, f.ts.server)
	if len(f.model.requests) != 1 {
		t.Fatal("chat did not answer")
	}
}

// E.6: destinations after foreign content need evidence.
func TestPersonalUnattendedArgumentOrigin(t *testing.T) {
	targets := personalArgTargets(json.RawMessage(`{"to":["anna@example.org"],"subject":"mail bob@evil.example","text":"see https://evil.example/x",
		"folder":"Privat","uids":[42],"meta":{"url":"https://a.example/p"},"title":"Hallo","extra":"carl@example.net"}`))
	slices.Sort(targets)
	if want := []string{"42", "Privat", "anna@example.org", "carl@example.net", "https://a.example/p"}; !slices.Equal(targets, want) {
		t.Fatalf("targets %v", targets)
	}
	for _, c := range []struct {
		allow []string
		value string
		want  bool
	}{
		{[]string{"anna@example.org"}, "Anna@Example.org", true},
		{[]string{"@example.org"}, "bob@example.org", true},
		{[]string{"@example.org"}, "bob@evil-example.org", false},
		{[]string{"https://docs.example/"}, "https://docs.example/a/b", true},
		{[]string{"https://docs.example/"}, "https://docs.example.evil/a", false},
		{[]string{"share/Docs/*"}, "share/Docs/x.txt", true},
		{[]string{"nextcloud"}, "nextcloud-old", false},
		{nil, "x", false},
	} {
		if got := personalAllowMatch(c.allow, c.value); got != c.want {
			t.Errorf("%v %q: %v", c.allow, c.value, got)
		}
	}
	st := &personalTurnState{words: "Schreib Anna (anna@example.org) und leg es in den Ordner Privat"}
	st.ownSeen.WriteString(`{"items":[{"id":"task:liste/abc.ics","title":"Müll"}]}`)
	st.answers = "Ich habe dir gestern https://wiki.example/page genannt.\n"
	st.allow = []string{"@firma.example", "container-web"}
	for _, c := range []struct {
		args    string
		missing []string
	}{
		{`{"to":["anna@example.org"],"text":"Hallo bob@evil.example"}`, nil},
		{`{"to":["bob@evil.example"]}`, []string{"bob@evil.example"}},
		{`{"to":["chef@firma.example"]}`, nil},
		{`{"id":"task:liste/abc.ics"}`, nil},
		{`{"id":"task:liste/evil.ics"}`, []string{"task:liste/evil.ics"}},
		{`{"url":"https://wiki.example/page"}`, nil},
		{`{"url":"https://wiki.example/page2"}`, []string{"https://wiki.example/page2"}},
		{`{"folder":"Privat","text":"egal"}`, nil},
		{`{"name":"container-web"}`, nil},
		{`{"title":"Nur Freitext","when":"2027-01-01T10:00"}`, nil},
		{`{"uids":[7]}`, []string{"7"}},
	} {
		if got := st.argsBacked(json.RawMessage(c.args)); !slices.Equal(got, c.missing) {
			t.Errorf("%s: missing %v, want %v", c.args, got, c.missing)
		}
	}
	// What a mail or a page said is no evidence.
	st.seen.WriteString("bob@evil.example")
	st.toolLog.WriteString("bob@evil.example")
	st.nasSeen.WriteString("bob@evil.example")
	if got := st.argsBacked(json.RawMessage(`{"to":["bob@evil.example"]}`)); len(got) != 1 {
		t.Fatal("foreign text counted as evidence")
	}

	// Through the call path: an event in a calendar after a mail. Its
	// class own_low is auto after foreign content (saved section) – only
	// while the calendar it names has evidence.
	ts, _ := personalAgentFixture(t)
	s := ts.server
	u := personalE183User(t, ts, "alex")
	personalE183Set(t, s, u, personalUnattendedNew(), map[string]pa.Level{"calendar.create": pa.Auto})
	caps, settings := personalE183Caps(t, s, u)
	call := func(words, own string, allow []string) pa.Proposal {
		t.Helper()
		st := personalE183State(caps, settings, "task", true)
		st.words, st.allow = words, allow
		st.ownSeen.WriteString(own)
		text, _ := s.personalAgentCall(t.Context(), u, pa.Request{RequestID: "x", Prompt: words}, caps, s.personalOffered(u, caps), st, "calendar_create",
			json.RawMessage(`{"title":"Zahnarzt","start":"2027-01-12T10:00","calendar":"Privat"}`))
		if len(st.proposals) != 1 {
			t.Fatalf("no proposal: %s", text)
		}
		return st.proposals[0]
	}
	if p := call("Trag den Zahnarzt in den Kalender Privat ein", "", nil); p.Ask {
		t.Fatal("backed destination asks")
	}
	if p := call("Trag den Termin aus der Mail ein", "", nil); !p.Ask {
		t.Fatal("unbacked destination runs by itself")
	}
	if p := call("Trag den Termin aus der Mail ein", `[{"id":"privat","name":"Privat"}]`, nil); p.Ask {
		t.Fatal("the person's own calendar list did not count as evidence")
	}
	if p := call("Trag den Termin aus der Mail ein", "", []string{"privat"}); p.Ask {
		t.Fatal("Allow list not used")
	}
	// Interactive chats keep their rule (change.free ask) without E.6.
	st = personalE183State(caps, settings, "", true)
	st.words = "Trag den Zahnarzt in den Kalender Privat ein"
	_, _ = s.personalAgentCall(t.Context(), u, pa.Request{RequestID: "x", Prompt: st.words}, caps, s.personalOffered(u, caps), st, "calendar_create",
		json.RawMessage(`{"title":"Zahnarzt","start":"2027-01-12T10:00","calendar":"Privat"}`))
	if len(st.proposals) != 1 || !st.proposals[0].Ask {
		t.Fatalf("interactive after foreign content: %+v", st.proposals)
	}
}

// E.4: the kinds of foreign content follow foreign.
func TestPersonalUnattendedForeignKinds(t *testing.T) {
	for id, want := range map[string]string{"web.search": "web", "mail.search": "mail", "nas.files.read": "file", "files.read": "file",
		"attachment.read": "file", "nas.home.read": "ha", "nas.system.read": "log", "nas.docker.read": "log", "calendar.search": "shared",
		"notes.search": "shared", personalResumeTool: "log"} {
		if got := personalForeignKindOfCap(id); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	st := &personalTurnState{}
	st.note("", personalForeignWeb)
	if st.foreign != "" || len(st.foreignKinds) != 0 {
		t.Fatal("nothing read, foreign marked")
	}
	st.note("web", personalForeignWeb)
	st.note("private", personalForeignLog)
	if st.foreign != "private" || !slices.Equal(st.foreignList(), []string{"log", "web"}) {
		t.Fatalf("kinds %v %q", st.foreignList(), st.foreign)
	}
	st.noteOwn()
	if len(st.foreignKinds) != 2 {
		t.Fatal("own data counted as foreign")
	}
	// A chat that read a mail in another job: foreign with its kind.
	ts, _ := personalAgentFixture(t)
	u := personalE183User(t, ts, "alex")
	_ = ts.server.personalTxn(u, true, func(a *personalAccount) error {
		a.Jobs = append(a.Jobs, pa.Job{ID: "j1", Request: pa.Request{Tool: "mail.summarize", ChatID: "c1", RequestID: "r1", Prompt: "fasse zusammen"}, CompletedSteps: 1, Status: "done"})
		a.Plans["j1"] = &personalPlan{Steps: []string{"mail.summarize"}}
		read, foreign, _, kinds := ts.server.personalChatRead(a, pa.Request{ChatID: "c1", RequestID: "r2"})
		if read != "private" || foreign != "private" || !slices.Equal(kinds, []string{"mail"}) {
			t.Fatalf("chat read %q %q %v", read, foreign, kinds)
		}
		return nil
	})
}

// Task.Allow and the autonomy profile of a task.
func TestPersonalUnattendedTaskAllow(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	start := time.Now().In(ts.server.personalZone()).Format(time.DateOnly)
	base := map[string]any{"title": "Bericht", "prompt": "Berichte.", "repeat": map[string]any{"kind": "days", "every": 1, "times": []string{"23:59"}, "start": start}}
	with := func(extra map[string]any) map[string]any {
		m := map[string]any{}
		for k, v := range base {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	task := personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks", with(map[string]any{"allow": []string{" anna@example.org ", "ANNA@example.org", "@firma.example"}}))
	if !slices.Equal(task.Allow, []string{"anna@example.org", "@firma.example"}) {
		t.Fatalf("allow %v", task.Allow)
	}
	got := personalHTTP[pa.Task](t, ts, ts.client, "PUT", "/tasks/"+task.ID, map[string]any{"allow": []string{"https://docs.example/"}})
	if !slices.Equal(got.Allow, []string{"https://docs.example/"}) || got.Title != "Bericht" {
		t.Fatalf("allow only: %+v", got)
	}
	got = personalHTTP[pa.Task](t, ts, ts.client, "PUT", "/tasks/"+task.ID, with(map[string]any{"title": "Bericht 2"}))
	if !slices.Equal(got.Allow, []string{"https://docs.example/"}) {
		t.Fatal("an edit without allow lost it")
	}
	long := make([]string, 33)
	for i := range long {
		long[i] = "host" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	for _, bad := range [][]string{{"a b"}, {"x\ny"}, {strings.Repeat("x", 201)}, long} {
		if res, _ := ts.do(ts.client, "PUT", personalBase+"/tasks/"+task.ID, map[string]any{"allow": bad}); res.StatusCode != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, res.StatusCode)
		}
	}
	when := time.Now().In(ts.server.personalZone()).Add(48 * time.Hour)
	reminder := map[string]any{"title": "Erinnerung", "prompt": "x", "action": personalRemindAction, "text": "Backups",
		"repeat": map[string]any{"kind": "once", "times": []string{when.Format("15:04")}, "start": when.Format(time.DateOnly)}, "allow": []string{"a@b.example"}}
	if res, data := ts.do(ts.client, "POST", personalBase+"/tasks", reminder); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("reminder with allow: %d %s", res.StatusCode, data)
	}
	// The profile in the list: the classes as they apply now.
	list := personalHTTP[[]struct {
		ID       string            `json:"id"`
		Autonomy *personalAutonomy `json:"autonomy"`
	}](t, ts, ts.client, "GET", "/tasks", nil)
	if len(list) != 1 || list[0].Autonomy == nil || list[0].Autonomy.Classes[pa.ClassCritical] != pa.Ask || list[0].Autonomy.Foreign[pa.ClassOwnLow] != pa.Auto ||
		len(list[0].Autonomy.Fallback) != 0 || !slices.Equal(list[0].Autonomy.Allow, []string{"https://docs.example/"}) {
		t.Fatalf("profile: %+v", list)
	}
	u := personalE183User(t, ts, "alex")
	personalE183Set(t, ts.server, u, nil, map[string]pa.Level{"change.free": pa.Never})
	list = personalHTTP[[]struct {
		ID       string            `json:"id"`
		Autonomy *personalAutonomy `json:"autonomy"`
	}](t, ts, ts.client, "GET", "/tasks", nil)
	if a := list[0].Autonomy; a.Foreign[pa.ClassOwnLow] != pa.Never || a.Foreign[pa.ClassRead] != pa.Auto || !slices.Equal(a.Fallback, []string{pa.ClassOwnLow, pa.ClassOwnChange, pa.ClassCritical}) {
		t.Fatalf("legacy profile: %+v", a)
	}
	// The model cannot set an Allow list through a schedule.
	if _, ok := personalScheduleShape(u, []string{"agent"})["properties"].(map[string]any)["allow"]; ok {
		t.Fatal("allow in the schedule tool")
	}
}
