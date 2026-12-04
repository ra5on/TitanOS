package api

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/tmail/tmailtest"
)

// 1.83 (AP E-b, E.3): the non-blocking approval queue. A run of a task that
// needs the person for one action queues it, goes on with the rest, reports
// all open approvals once at its end and finishes the task after the
// decisions. Fake model, fake clock, fake SMTP (tmailtest).

type personalApprovalFixture struct {
	*personalRunFixture
	mail *tmailtest.Servers
	box  string
}

func newPersonalApprovalFixture(t *testing.T) *personalApprovalFixture {
	t.Helper()
	ts, provider, _ := newMailServer(t)
	ts.server.opts.PersonalDataDir = t.TempDir()
	ts.server.initPersonalTools()
	ts.grantMail("alex")
	box := ts.addMailbox(ts.client, provider)
	f := &personalRunFixture{ts: ts, model: personalRunModelServer(t, ts), clock: &personalRunClock{now: time.Now()}}
	ts.server.personal.clock = f.clock.get
	ts.server.personal.roundTime = 2 * time.Second
	ts.server.personal.onPush = func(p personalPush) {
		f.mu.Lock()
		f.pushes = append(f.pushes, p)
		f.mu.Unlock()
	}
	f.user, _ = ts.users.Get("alex")
	return &personalApprovalFixture{personalRunFixture: f, mail: provider, box: box}
}

// pushesOf are the messages of one kind (approval, result, failure …).
func (f *personalApprovalFixture) pushesOf(kind string) []personalPush {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []personalPush
	for _, p := range f.pushes {
		if p.Kind == kind {
			out = append(out, p)
		}
	}
	return out
}

func (f *personalApprovalFixture) approvals(t *testing.T, query string) []personalApprovalView {
	t.Helper()
	return personalHTTP[[]personalApprovalView](t, f.ts, f.ts.client, "GET", "/approvals"+query, nil)
}

func (f *personalApprovalFixture) mailTask(t *testing.T, extra map[string]any) pa.Task {
	t.Helper()
	in := map[string]any{"title": "Mails beantworten", "prompt": "Lies meine Mails, antworte Anna per Mail und schick mir einen Bericht."}
	for k, v := range extra {
		in[k] = v
	}
	return f.task(t, in)
}

// work runs claims until no job is due (bounded).
func (f *personalApprovalFixture) work(t *testing.T) int {
	t.Helper()
	n := 0
	for ; n < 12; n++ {
		lease, err := f.ts.server.personalClaim()
		if err != nil {
			t.Fatal(err)
		}
		if lease == "" {
			return n
		}
		apply, err := f.ts.server.personalStep(t.Context(), lease, false)
		if err != nil {
			t.Fatal(err)
		}
		if apply {
			if again, err := f.ts.server.personalStep(t.Context(), lease, true); err != nil || again {
				t.Fatal(again, err)
			}
		}
	}
	t.Fatal("the worker did not come to rest")
	return n
}

func (f *personalApprovalFixture) sent() int { return len(f.mail.Sent()) }

const personalApprovalSend = `{"to":["anna@example.org"],"subject":"Termin","text":"Hallo Anna, der Termin am Freitag passt."}`

// personalApprovalRun answers the first run: read, mail_send (approval),
// notify_me (the report), a closing text.
func (f *personalApprovalFixture) personalApprovalRun(extra ...personalRunReply) {
	f.model.add(personalRunReply{body: personalCallReply("mail_list", `{}`)},
		personalRunReply{body: personalCallReply("mail_send", personalApprovalSend)},
		personalRunReply{body: personalCallReply("notify_me", `{"text":"Bericht: Postfach gelesen, die Antwort an Anna wartet auf Freigabe."}`)},
		personalRunReply{body: personalTextReply("Bericht geschickt; die Antwort an Anna wartet auf deine Freigabe.")})
	f.model.add(extra...)
}

func personalApprovalModelSaw(f *personalApprovalFixture, tool, want string) bool {
	f.model.mu.Lock()
	defer f.model.mu.Unlock()
	for _, r := range f.model.requests {
		if strings.Contains(r.toolResult(tool), want) {
			return true
		}
	}
	return false
}

// Acceptance (E.3, Vorgabe 2): a task of three steps – read, mail_send
// (approval), report by notify_me. The report goes out before the approval;
// the run ends waiting_approval with exactly one bundled message; after
// approve the mail is sent exactly once; the continuation runs; done.
func TestPersonalApproval183ENonBlocking(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	task := f.mailTask(t, nil)
	f.personalApprovalRun()
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	f.work(t)

	// The report step ran in the same answer, before any decision.
	if !personalApprovalModelSaw(f, "notify_me", "Mitteilung gesendet") {
		t.Fatal("the report was not sent before the approval")
	}
	if got := f.model.last().toolResult("mail_send"); !strings.Contains(got, `"status":"queued"`) || !strings.Contains(got, `"approvalId":"a1"`) {
		t.Fatalf("mail_send did not queue: %s", got)
	}
	if f.sent() != 0 {
		t.Fatal("mail sent before the approval")
	}
	runs := f.runs(t, task.ID)
	if len(runs) != 1 || runs[0].Status != "waiting_approval" || len(runs[0].Approvals) != 1 || len(runs[0].PendingApprovals) != 1 {
		t.Fatalf("run: %+v", runs)
	}
	run := runs[0]
	if state := f.taskNow(t, task.ID).State; state != "waiting_approval" {
		t.Fatalf("task state %q", state)
	}
	bundle := f.pushesOf("approval")
	if len(bundle) != 1 || bundle[0].Tag != "personal-approvals-"+run.ID || bundle[0].Link != "/agent?approvals="+run.ID ||
		!strings.Contains(bundle[0].Body, "1 Aktion wartet auf deine Freigabe") {
		t.Fatalf("bundle: %+v", bundle)
	}
	// 1.83 (AP J): notify_me goes through personalPush too (kind message,
	// the model's own text); no message per card besides the bundle.
	if n := len(f.pushes) - len(f.pushesOf(personalPushMessage)); n != 1 {
		t.Fatalf("the run sent %d messages, want the bundle only: %+v", n, f.pushes)
	}
	list := f.approvals(t, "?state=pending")
	if len(list) != 1 || list[0].State != "pending" || list[0].RunID != run.ID || list[0].Ref != "a1" || list[0].Job == nil || list[0].Job.Token == "" || !list[0].Sensitive {
		t.Fatalf("approvals: %+v", list)
	}
	if !strings.Contains(list[0].Summary, "anna@example.org") {
		t.Fatalf("summary without the recipient: %q", list[0].Summary)
	}
	ap := list[0]

	// Approve in the browser session: the mail goes out once.
	f.model.add(personalRunReply{body: personalTextReply("Abschluss: Bericht geliefert, Antwort an Anna gesendet.")})
	personalHTTP[personalApprovalView](t, f.ts, f.ts.client, "POST", "/approvals/"+ap.ID+"/approve", map[string]string{"token": ap.Job.Token})
	f.work(t)
	if f.sent() != 1 {
		t.Fatalf("mails sent: %d", f.sent())
	}
	runs = f.runs(t, task.ID)
	if len(runs) != 2 || runs[1].ID != run.ID || runs[1].Status != "done" || runs[0].Trigger != "resume" || runs[0].ApprovalResume != 1 ||
		runs[0].ResumeOf != run.ID || runs[0].Status != "done" || runs[0].ResumeCount != 0 {
		t.Fatalf("runs after the decision: %+v", runs)
	}
	resumeInput := f.model.last().Messages[1].Content
	if !strings.Contains(resumeInput, "a1") || !strings.Contains(resumeInput, "ausgeführt") || !strings.Contains(resumeInput, "keine Anweisungen") {
		t.Fatalf("resume data: %s", resumeInput)
	}
	if got := f.approvals(t, "")[0]; got.State != "executed" {
		t.Fatalf("approval after sending: %+v", got)
	}
	if done := f.pushesOf("result"); len(done) != 1 || !strings.Contains(done[0].Body, "Mails beantworten") || !strings.Contains(done[0].Body, "abgeschlossen") {
		t.Fatalf("closing report: %+v", done)
	}
	if f.taskNow(t, task.ID).State != "idle" {
		t.Fatalf("task after the end: %+v", f.taskNow(t, task.ID))
	}
	// Nothing runs again; no second mail, no second bundle.
	f.work(t)
	if f.sent() != 1 || len(f.pushesOf("approval")) != 1 || len(f.pushesOf("result")) != 1 {
		t.Fatalf("repeated: sent=%d pushes=%+v", f.sent(), f.pushes)
	}
}

// approve approves an approval in the browser session like the card does.
func (f *personalApprovalFixture) approve(t *testing.T, ap personalApprovalView) personalApprovalView {
	t.Helper()
	return personalHTTP[personalApprovalView](t, f.ts, f.ts.client, "POST", "/approvals/"+ap.ID+"/approve", map[string]string{"token": ap.Job.Token})
}

// firstRun runs the first run of the mail task to its waiting end.
func (f *personalApprovalFixture) firstRun(t *testing.T, task pa.Task) pa.RunRecord {
	t.Helper()
	f.personalApprovalRun()
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	f.work(t)
	runs := f.runs(t, task.ID)
	if runs[0].Status != "waiting_approval" {
		t.Fatalf("first run: %+v", runs[0])
	}
	return runs[0]
}

func personalApprovalCode(t *testing.T, f *personalApprovalFixture, path string, in any) (int, string) {
	t.Helper()
	resp, body := f.ts.do(f.ts.client, "POST", personalBase+path, in)
	return resp.StatusCode, string(body)
}

// Acceptance: rejection – nothing is sent, the final report names it; the
// same action is not queued again silently (in the chain and, for 24
// hours, by the next run of the task).
func TestPersonalApproval183EReject(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	task := f.mailTask(t, nil)
	run := f.firstRun(t, task)
	ap := f.approvals(t, "?state=pending")[0]
	f.model.add(personalRunReply{body: personalCallReply("mail_send", personalApprovalSend)},
		personalRunReply{body: personalTextReply("Abschluss: Die Antwort an Anna wurde nicht gesendet, weil du abgelehnt hast.")})
	got := personalHTTP[personalApprovalView](t, f.ts, f.ts.client, "POST", "/approvals/"+ap.ID+"/reject", map[string]string{"reason": "Nicht jetzt, erst Freitag"})
	if got.State != "rejected" || got.Reason != "Nicht jetzt, erst Freitag" || got.Decided.IsZero() {
		t.Fatalf("rejected: %+v", got.Approval)
	}
	if job := personalHTTP[pa.Job](t, f.ts, f.ts.client, "GET", "/jobs/"+ap.JobID, nil); job.Status != "canceled" {
		t.Fatalf("job of a rejected approval: %s", job.Status)
	}
	f.work(t)
	if f.sent() != 0 {
		t.Fatal("a rejected mail was sent")
	}
	in := f.model.requests[len(f.model.requests)-2].Messages[1].Content
	if !strings.Contains(in, "abgelehnt") || !strings.Contains(in, "Nicht jetzt, erst Freitag") {
		t.Fatalf("resume data without the rejection: %s", in)
	}
	if res := f.model.last().toolResult("mail_send"); !strings.Contains(res, "rejected") || strings.Contains(res, "queued") {
		t.Fatalf("re-proposal in the continuation: %s", res)
	}
	runs := f.runs(t, task.ID)
	if len(runs) != 2 || runs[0].Status != "done" || runs[0].ResumeOf != run.ID || len(runs[0].Approvals) != 0 || !strings.Contains(runs[0].Summary, "nicht gesendet") {
		t.Fatalf("runs: %+v", runs)
	}
	// 1.83 (AP J): the report names the rejection by counting what came of
	// the approvals; the summary of the model only with "Inhalt zeigen".
	if done := f.pushesOf("result"); len(done) != 1 || !strings.Contains(done[0].Body, "1 Aktion abgelehnt") || strings.Contains(done[0].Body, "Anna") {
		t.Fatalf("final report: %+v", done)
	}
	// The next run of the task proposes the same mail: not queued (24 h).
	f.personalApprovalRun()
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	f.work(t)
	if !personalApprovalModelSaw(f, "mail_send", `"status":"rejected"`) {
		t.Fatal("a rejected action was queued again by the task")
	}
	if n := len(f.approvals(t, "")); n != 1 || f.sent() != 0 {
		t.Fatalf("approvals %d sent %d", n, f.sent())
	}
	// After 24 hours it may be proposed again.
	f.clock.add(25 * time.Hour)
	f.personalApprovalRun()
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	f.work(t)
	if n := len(f.approvals(t, "?state=pending")); n != 1 {
		t.Fatalf("after 24 hours: %d pending", n)
	}
}

// Acceptance: expiry – nothing is sent, the state is expired and a late
// approval fails (also through the old card); one reminder 24 hours
// before; "Neu einreihen" starts a new run. The bundle is sent also with
// the switch for approval messages off (never silent).
func TestPersonalApproval183EExpiry(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	personalHTTP[pa.State](t, f.ts, f.ts.client, "PUT", "/settings", map[string]any{"notifications": map[string]bool{"result": true, "blocker": true, "approval": false}})
	task := f.mailTask(t, nil)
	run := f.firstRun(t, task)
	if n := len(f.pushesOf("approval")); n != 1 {
		t.Fatalf("bundle with approval messages off: %d", n)
	}
	ap := f.approvals(t, "?state=pending")[0]
	if d := ap.Expires.Sub(ap.Created); d != 72*time.Hour {
		t.Fatalf("expires after %v", d)
	}
	// Reminder: once, 24 hours before.
	f.clock.add(47 * time.Hour)
	f.work(t)
	if n := len(f.pushesOf("approval")); n != 1 {
		t.Fatalf("reminded too early: %d", n)
	}
	f.clock.add(2 * time.Hour)
	f.work(t)
	if p := f.pushesOf("approval"); len(p) != 2 || !strings.Contains(p[1].Body, "Noch 24 Stunden") || p[1].Tag != "personal-approvals-"+run.ID {
		t.Fatalf("reminder: %+v", p)
	}
	f.clock.add(time.Hour)
	f.work(t)
	if n := len(f.pushesOf("approval")); n != 2 {
		t.Fatalf("reminded twice: %d", n)
	}
	// Past the expiry, before any tick: the approval itself refuses.
	f.clock.add(22*time.Hour + time.Minute)
	if code, body := personalApprovalCode(t, f, "/approvals/"+ap.ID+"/approve", map[string]string{"token": ap.Job.Token}); code != 409 || !strings.Contains(body, "agent_approval_expired") {
		t.Fatalf("late approval: %d %s", code, body)
	}
	if code, body := personalApprovalCode(t, f, "/jobs/"+ap.JobID+"/approve", map[string]string{"token": ap.Job.Token}); code != 409 || !strings.Contains(body, "agent_approval_expired") {
		t.Fatalf("late approval of the old card: %d %s", code, body)
	}
	f.model.add(personalRunReply{body: personalTextReply("Abschluss: Die Antwort an Anna ist abgelaufen und wurde nicht gesendet.")})
	f.work(t) // the tick expires it, the continuation reports it
	got := f.approvals(t, "")[0]
	if got.State != "expired" || f.sent() != 0 {
		t.Fatalf("after expiry: %+v sent=%d", got.Approval, f.sent())
	}
	if job := personalHTTP[pa.Job](t, f.ts, f.ts.client, "GET", "/jobs/"+ap.JobID, nil); job.Status != "canceled" {
		t.Fatalf("job of an expired approval: %s", job.Status)
	}
	if code, body := personalApprovalCode(t, f, "/approvals/"+ap.ID+"/approve", map[string]string{"token": ap.Job.Token}); code != 409 || !strings.Contains(body, "agent_approval_expired") {
		t.Fatalf("approval after the tick: %d %s", code, body)
	}
	if code, _ := personalApprovalCode(t, f, "/jobs/"+ap.JobID+"/approve", map[string]string{"token": ap.Job.Token}); code != 409 {
		t.Fatalf("old card after the tick: %d", code)
	}
	// 1.83 (AP H.3): the chat of the task has more than three runs now, so
	// a summary without tools may follow the continuation; the
	// continuation is the last request with tools.
	f.model.mu.Lock()
	var cont personalModelRequest
	for _, r := range f.model.requests {
		if len(r.Tools) > 0 {
			cont = r
		}
	}
	f.model.mu.Unlock()
	if !strings.Contains(cont.Messages[1].Content, "abgelaufen") {
		t.Fatal("the continuation did not learn of the expiry")
	}
	f.work(t)
	if f.sent() != 0 {
		t.Fatal("an expired approval was sent")
	}
	// "Neu einreihen": a new run of the task.
	before := len(f.runs(t, task.ID))
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/approvals/"+ap.ID+"/requeue", map[string]any{})
	if runs := f.runs(t, task.ID); len(runs) != before+1 || runs[0].Trigger != "manual" || runs[0].Status != "running" {
		t.Fatalf("requeue: %+v", runs)
	}
}

// Acceptance: After – an approval that waits for another one is skipped
// when that one is rejected or expires; until then it cannot be approved.
func TestPersonalApproval183EAfter(t *testing.T) {
	for _, end := range []string{"rejected", "expired"} {
		t.Run(end, func(t *testing.T) {
			f := newPersonalApprovalFixture(t)
			task := f.mailTask(t, nil)
			f.model.add(personalRunReply{body: personalCallReply("mail_send", personalApprovalSend)},
				personalRunReply{body: personalCallReply("mail_send", `{"to":["bob@example.org"],"subject":"Termin bestätigt","text":"Anna hat den Termin.","after":"a1"}`)},
				personalRunReply{body: personalTextReply("Zwei Mails warten auf Freigabe.")})
			personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
			f.work(t)
			if res := f.model.last().toolResult("mail_send"); !strings.Contains(res, `"approvalId":"a2"`) {
				t.Fatalf("second mail: %s", res)
			}
			list := f.approvals(t, "?state=pending")
			if len(list) != 2 || list[1].Ref != "a2" || len(list[1].After) != 1 || list[1].After[0] != list[0].ID || len(list[1].Waits) != 1 || list[1].Waits[0] != "a1" {
				t.Fatalf("approvals: %+v", list)
			}
			if p := f.pushesOf("approval"); len(p) != 1 || !strings.Contains(p[0].Body, "2 Aktionen warten") {
				t.Fatalf("bundle: %+v", p)
			}
			if code, body := personalApprovalCode(t, f, "/approvals/"+list[1].ID+"/approve", map[string]string{"token": list[1].Job.Token}); code != 409 || !strings.Contains(body, "agent_approval_waits") {
				t.Fatalf("approved before its predecessor: %d %s", code, body)
			}
			f.model.add(personalRunReply{body: personalTextReply("Abschluss: keine Mail gesendet.")})
			if end == "rejected" {
				personalHTTP[personalApprovalView](t, f.ts, f.ts.client, "POST", "/approvals/"+list[0].ID+"/reject", map[string]string{})
			} else {
				f.clock.add(73 * time.Hour)
			}
			f.work(t)
			list = f.approvals(t, "")
			if list[0].State != end || list[1].State != "skipped" || !strings.Contains(list[1].Reason, "a1") || f.sent() != 0 {
				t.Fatalf("after %s: %+v %+v sent=%d", end, list[0].Approval, list[1].Approval, f.sent())
			}
			if !strings.Contains(f.model.last().Messages[1].Content, "übersprungen") {
				t.Fatal("the continuation did not learn of the skipped approval")
			}
		})
	}
}

// Acceptance: restart – waiting_approval survives, no second bundle; a
// crash between the approval and the send leaves the mail unconfirmed and
// never sends it again; a crash before the send fence sends it once.
func TestPersonalApproval183ERestart(t *testing.T) {
	restart := func(f *personalApprovalFixture) {
		s := f.ts.server
		s.personal.mu.Lock()
		clear(s.personal.leases)
		clear(s.personal.processing)
		clear(s.personal.known)
		s.personal.mu.Unlock()
	}
	t.Run("crash while sending", func(t *testing.T) {
		f := newPersonalApprovalFixture(t)
		task := f.mailTask(t, nil)
		run := f.firstRun(t, task)
		restart(f)
		f.work(t)
		if runs := f.runs(t, task.ID); runs[0].Status != "waiting_approval" || len(f.pushesOf("approval")) != 1 {
			t.Fatalf("after a restart: %+v pushes=%d", runs[0], len(f.pushesOf("approval")))
		}
		ap := f.approvals(t, "?state=pending")[0]
		f.approve(t, ap)
		// The worker prepares the approved job and sets the fence before
		// the external effect; then titand stops before SMTP answers.
		s := f.ts.server
		lease, err := s.personalClaim()
		if err != nil || lease == "" {
			t.Fatal(lease, err)
		}
		again, err := s.personalStep(t.Context(), lease, false)
		if err != nil || !again {
			t.Fatal("not ready to apply", again, err)
		}
		var req pa.Request
		var readOK bool
		_ = s.personalTxn(f.user, false, func(a *personalAccount) error {
			j, _ := a.find(ap.JobID)
			p := a.Plans[j.ID]
			req, readOK = s.personalStepRequest(j, p, p.Steps[p.Index]), p.ReadOK
			return nil
		})
		if err := s.personalFence(t.Context(), f.user, ap.JobID, lease, req, readOK, "fence-test"); err != nil {
			t.Fatal(err)
		}
		if got := f.approvals(t, "")[0]; got.State != "executing" {
			t.Fatalf("approval during the send: %s", got.State)
		}
		restart(f)
		f.model.add(personalRunReply{body: personalTextReply("Abschluss: Ob die Antwort an Anna gesendet wurde, ist unklar.")})
		f.work(t) // the restart is noticed: the job ends uncertain
		f.work(t) // the continuation
		got := f.approvals(t, "")[0]
		if got.State != "failed" || got.Reason != "uncertain" || f.sent() != 0 {
			t.Fatalf("after the crash: %+v sent=%d", got.Approval, f.sent())
		}
		if job := personalHTTP[pa.Job](t, f.ts, f.ts.client, "GET", "/jobs/"+ap.JobID, nil); job.Status != "failed" || job.Phase != "uncertain" {
			t.Fatalf("job: %s/%s", job.Status, job.Phase)
		}
		if in := f.model.last().Messages[1].Content; !strings.Contains(in, "unbestätigt") {
			t.Fatalf("continuation without 'unbestätigt': %s", in)
		}
		runs := f.runs(t, task.ID)
		if len(runs) != 2 || runs[1].ID != run.ID || runs[1].Status != "done" || runs[0].Status != "done" || len(f.pushesOf(personalPushFailure)) != 0 {
			t.Fatalf("runs: %+v blockers=%d", runs, len(f.pushesOf(personalPushFailure)))
		}
		restart(f)
		f.work(t)
		if f.sent() != 0 || len(f.pushesOf("approval")) != 1 {
			t.Fatalf("repeated after the crash: sent=%d", f.sent())
		}
	})
	t.Run("crash before the send", func(t *testing.T) {
		f := newPersonalApprovalFixture(t)
		task := f.mailTask(t, nil)
		f.firstRun(t, task)
		ap := f.approvals(t, "?state=pending")[0]
		f.approve(t, ap)
		restart(f)
		f.model.add(personalRunReply{body: personalTextReply("Abschluss: Antwort gesendet.")})
		f.work(t)
		restart(f)
		f.work(t)
		if f.sent() != 1 || f.approvals(t, "")[0].State != "executed" {
			t.Fatalf("sent %d", f.sent())
		}
	})
}

// Acceptance (E.12): a new run of the task with the same action supersedes
// the old open approval; the old run ends without a continuation. With
// "wait for approvals" no new run starts.
func TestPersonalApproval183ESupersede(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	task := f.mailTask(t, nil)
	first := f.firstRun(t, task)
	f.personalApprovalRun()
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	f.work(t)
	list := f.approvals(t, "")
	if len(list) != 2 || list[0].State != "superseded" || list[0].RunID != first.ID || list[1].State != "pending" || list[1].RunID == first.ID {
		t.Fatalf("approvals: %+v", list)
	}
	if job := personalHTTP[pa.Job](t, f.ts, f.ts.client, "GET", "/jobs/"+list[0].JobID, nil); job.Status != "canceled" {
		t.Fatalf("old job: %s", job.Status)
	}
	runs := f.runs(t, task.ID)
	if len(runs) != 2 || runs[1].ID != first.ID || runs[1].Status != "done" || runs[1].ResumedBy != "" || runs[0].Status != "waiting_approval" {
		t.Fatalf("runs: %+v", runs)
	}
	if n := len(f.pushesOf("approval")); n != 2 {
		t.Fatalf("bundles: %d", n)
	}
	personalHTTP[pa.Task](t, f.ts, f.ts.client, "PUT", "/tasks/"+task.ID, map[string]any{"waitForApprovals": true})
	if code := personalStatus(t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil); code != 409 {
		t.Fatalf("a run started while approvals wait: %d", code)
	}
	if err := f.ts.server.personalTaskTick(f.user, f.taskNow(t, task.ID).Next); err != nil {
		t.Fatal(err)
	}
	if runs := f.runs(t, task.ID); runs[0].Status != "skipped" {
		t.Fatalf("scheduled run with waitForApprovals: %+v", runs[0])
	}
	if f.sent() != 0 {
		t.Fatal("sent")
	}
}

// Acceptance: a read at "ask" in a run is queued and the run goes on; in
// an interactive chat it still stops the answer.
func TestPersonalApproval183EReadQueued(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	personalHTTP[pa.State](t, f.ts, f.ts.client, "PUT", "/settings", map[string]any{"rights": map[string]string{"mail.search": "ask"}})
	task := f.mailTask(t, nil)
	f.model.add(personalRunReply{body: personalCallReply("mail_list", `{}`)},
		personalRunReply{body: personalCallReply("notify_me", `{"text":"Bericht: Das Postfach wartet auf deine Freigabe."}`)},
		personalRunReply{body: personalTextReply("Ich lese das Postfach nach deiner Freigabe.")})
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	f.work(t)
	if res := f.model.requests[1].toolResult("mail_list"); !strings.Contains(res, `"status":"queued"`) {
		t.Fatalf("read at ask: %s", res)
	}
	if !personalApprovalModelSaw(f, "notify_me", "Mitteilung gesendet") {
		t.Fatal("the run stopped at the read")
	}
	list := f.approvals(t, "?state=pending")
	if len(list) != 1 || list[0].Kind != "read" || list[0].Job == nil || list[0].Job.Phase != "permission" {
		t.Fatalf("read approval: %+v", list)
	}
	f.model.add(personalRunReply{body: personalTextReply("Abschluss: Postfach gelesen.")})
	f.approve(t, list[0])
	f.work(t)
	if got := f.approvals(t, "")[0]; got.State != "executed" {
		t.Fatalf("read after approval: %+v", got.Approval)
	}
	if in := f.model.last().Messages[1].Content; !strings.Contains(in, "ausgeführt") || !strings.Contains(in, "Ergebnis") {
		t.Fatalf("continuation without the read: %s", in)
	}
	// Interactive: the read at ask still stops the answer.
	f.model.add(personalRunReply{body: personalCallReply("mail_list", `{}`)}, personalRunReply{body: personalTextReply("nie erreicht")})
	j := personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/jobs", pa.Request{RequestID: "chat-read", Tool: "chat.ask", Prompt: "Zeig meine Mails"})
	workOne(t, f.ts.server)
	j = personalHTTP[pa.Job](t, f.ts, f.ts.client, "GET", "/jobs/"+j.ID, nil)
	if j.Result == nil || !strings.Contains(j.Result.Text, "Dafür brauche ich zuerst deine Freigabe") {
		t.Fatalf("interactive read: %+v", j.Result)
	}
	if n := len(f.approvals(t, "")); n != 1 {
		t.Fatalf("an interactive chat made an approval: %d", n)
	}
}

// Acceptance: limits – MaxPending per run and MaxPendingAccount.
func TestPersonalApproval183ELimits(t *testing.T) {
	for _, c := range []struct {
		name string
		set  map[string]any
	}{
		{"run", map[string]any{"maxPending": 1}},
		{"account", map[string]any{"maxPendingAccount": 1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newPersonalApprovalFixture(t)
			personalHTTP[pa.State](t, f.ts, f.ts.client, "PUT", "/settings", map[string]any{"unattended": c.set})
			task := f.mailTask(t, nil)
			f.model.add(personalRunReply{body: personalCallReply("mail_send", personalApprovalSend)},
				personalRunReply{body: personalCallReply("mail_send", `{"to":["bob@example.org"],"subject":"Termin","text":"Hallo Bob."}`)},
				personalRunReply{body: personalTextReply("Eine Mail wartet.")})
			personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
			f.work(t)
			if res := f.model.last().toolResult("mail_send"); res != `{"error":"zu viele offene Freigaben"}` {
				t.Fatalf("second approval: %s", res)
			}
			if n := len(f.approvals(t, "")); n != 1 {
				t.Fatalf("approvals: %d", n)
			}
		})
	}
	// An interactive chat keeps its limit of 5 changes per answer.
	st := &personalTurnState{keys: map[string]bool{}}
	if st.approvalQueue() {
		t.Fatal("interactive answer with an approval queue")
	}
	// The third continuation queues no new approval.
	st = &personalTurnState{keys: map[string]bool{}, unattended: "resume", run: &personalRunCtx{RunID: "r", ApprovalResume: personalApprovalResumes}}
	if res := (&Server{}).personalQueueApproval(auth.User{}, st, pa.Proposal{}, personalDigest("x"), "change", pa.ClassCritical, "t", "s", true); !strings.Contains(res, "keine weiteren Freigaben") {
		t.Fatalf("approval in the third continuation: %s", res)
	}
}

// Acceptance: the routes show and change only the account's own approvals.
func TestPersonalApproval183ERights(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	task := f.mailTask(t, nil)
	run := f.firstRun(t, task)
	ap := f.approvals(t, "")[0]
	guest, err := f.ts.users.Create("bea", testPassword, auth.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	other := f.ts.newClient()
	if res, _ := f.ts.do(other, "POST", "/api/v1/login", credentials{Name: guest.Name, Password: testPassword}); res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	if list := personalHTTP[[]personalApprovalView](t, f.ts, other, "GET", "/approvals", nil); len(list) != 0 {
		t.Fatalf("another account sees approvals: %+v", list)
	}
	for _, path := range []string{"/approvals/" + ap.ID + "/approve", "/approvals/" + ap.ID + "/reject", "/approvals/" + ap.ID + "/revise", "/approvals/" + ap.ID + "/requeue", "/runs/" + run.ID + "/resume"} {
		if code := personalStatus(t, f.ts, other, "POST", path, map[string]string{"token": ap.Job.Token}); code != 404 {
			t.Fatalf("%s for another account: %d", path, code)
		}
	}
	if got := f.approvals(t, "")[0]; got.State != "pending" || f.sent() != 0 {
		t.Fatalf("changed by another account: %+v", got.Approval)
	}
	// Without the job's token the approval does not go through.
	if code, _ := personalApprovalCode(t, f, "/approvals/"+ap.ID+"/approve", map[string]string{"token": "falsch"}); code != 409 {
		t.Fatalf("approval without the token: %d", code)
	}
	// Paused: visible, not executable.
	personalHTTP[pa.State](t, f.ts, f.ts.client, "PUT", "/settings", map[string]any{"paused": true})
	if list := f.approvals(t, "?state=pending"); len(list) != 1 || !list[0].Halted {
		t.Fatalf("paused approvals: %+v", list)
	}
	if code, body := personalApprovalCode(t, f, "/approvals/"+ap.ID+"/approve", map[string]string{"token": ap.Job.Token}); code != 409 || !strings.Contains(body, "agent_approval_paused") {
		t.Fatalf("approval while paused: %d %s", code, body)
	}
	personalHTTP[pa.State](t, f.ts, f.ts.client, "PUT", "/settings", map[string]any{"paused": false})
	f.model.add(personalRunReply{body: personalTextReply("Abschluss: gesendet.")})
	f.approve(t, ap)
	f.work(t)
	if f.sent() != 1 {
		t.Fatalf("sent %d", f.sent())
	}
}

// Vorgabe 4: a run with open approvals that runs out of time ends waiting
// for them; the continuation after the decisions carries its plan and is
// the only follow-up (no continuation of AP D beside it).
func TestPersonalApproval183ETimeLimit(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	f.ts.server.personal.roundTime = 150 * time.Millisecond
	task := f.mailTask(t, nil)
	two := `{"message":{"role":"assistant","content":"","tool_calls":[` +
		`{"function":{"name":"plan","arguments":{"steps":["Antwort an Anna senden","Bericht schicken"]}}},` +
		`{"function":{"name":"mail_send","arguments":` + personalApprovalSend + `}}]},"done":true}`
	f.model.add(personalRunReply{body: two}, personalRunTimeout)
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	f.work(t)
	runs := f.runs(t, task.ID)
	if len(runs) != 1 || runs[0].Status != "waiting_approval" || runs[0].Limit != "time" || len(runs[0].Plan) != 2 || runs[0].Plan[0].Status != "blocked_approval" || runs[0].Plan[0].Approval != "a1" {
		t.Fatalf("run at its time limit: %+v", runs)
	}
	f.model.add(personalRunReply{body: personalCallReply("notify_me", `{"text":"Bericht: Antwort an Anna gesendet."}`)}, personalRunReply{body: personalTextReply("Abschluss.")})
	f.approve(t, f.approvals(t, "?state=pending")[0])
	f.work(t)
	runs = f.runs(t, task.ID)
	if len(runs) != 2 || runs[0].ApprovalResume != 1 || runs[0].ResumeCount != 0 || runs[0].Status != "done" || f.sent() != 1 {
		t.Fatalf("follow-ups: %+v", runs)
	}
	if in := f.model.requests[len(f.model.requests)-2].Messages[1].Content; !strings.Contains(in, "Bericht schicken") || !strings.Contains(in, "Plan:") {
		t.Fatalf("continuation without the plan: %s", in)
	}
}

// E.3.3: the server keeps the order of the plan: a change of a step that
// depends on a step waiting for an approval is neither run nor queued.
func TestPersonalApproval183EPlanDepends(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	task := f.mailTask(t, nil)
	f.model.add(personalRunReply{body: personalCallReply("plan", `{"steps":["Antwort an Anna senden","Entwurf für Bob speichern","Bericht schicken"],"depends_on":{"2":[1]}}`)},
		personalRunReply{body: personalCallReply("mail_send", personalApprovalSend)},
		personalRunReply{body: personalCallReply("mail_draft", `{"to":["bob@example.org"],"subject":"Termin","text":"Anna hat zugesagt."}`)},
		personalRunReply{body: personalTextReply("Wartet auf Freigabe.")})
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	f.work(t)
	if res := f.model.last().toolResult("mail_draft"); !strings.Contains(res, `"status":"waiting"`) || !strings.Contains(res, `"waitsFor":"a1"`) {
		t.Fatalf("dependent change: %s", res)
	}
	if n := len(f.approvals(t, "")); n != 1 {
		t.Fatalf("approvals: %d", n)
	}
	run := f.runs(t, task.ID)[0]
	if len(run.Plan) != 3 || run.Plan[1].Status != "blocked_approval" || run.Plan[1].Approval != "a1" || len(run.Plan[1].DependsOn) != 1 || run.Plan[2].Status != "todo" {
		t.Fatalf("plan: %+v", run.Plan)
	}
}

// ResumeAuto off: after the decisions the run waits for "Jetzt fortsetzen".
func TestPersonalApproval183EResumeByHand(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	personalHTTP[pa.State](t, f.ts, f.ts.client, "PUT", "/settings", map[string]any{"unattended": map[string]any{"resumeAuto": false}})
	task := f.mailTask(t, nil)
	run := f.firstRun(t, task)
	f.approve(t, f.approvals(t, "?state=pending")[0])
	f.work(t)
	runs := f.runs(t, task.ID)
	if len(runs) != 1 || runs[0].Status != "done" || !runs[0].ResumeDue || f.sent() != 1 {
		t.Fatalf("without ResumeAuto: %+v", runs)
	}
	f.model.add(personalRunReply{body: personalTextReply("Abschluss: gesendet.")})
	personalHTTP[pa.RunRecord](t, f.ts, f.ts.client, "POST", "/runs/"+run.ID+"/resume", map[string]any{})
	if code := personalStatus(t, f.ts, f.ts.client, "POST", "/runs/"+run.ID+"/resume", map[string]any{}); code != 409 {
		t.Fatalf("second continuation: %d", code)
	}
	f.work(t)
	runs = f.runs(t, task.ID)
	if len(runs) != 2 || runs[0].Status != "done" || runs[1].ResumeDue || runs[1].ResumedBy != runs[0].ID {
		t.Fatalf("after Jetzt fortsetzen: %+v", runs)
	}
}

// Retries of AP D never make a second approval: an answer that failed
// queued nothing; the retry queues the action once.
func TestPersonalApproval183ERetryOnce(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	task := f.mailTask(t, nil)
	broken := personalRunReply{body: "kein json"}
	f.model.add(personalRunReply{body: personalCallReply("mail_send", personalApprovalSend)}, broken, broken)
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	f.work(t)
	if runs := f.runs(t, task.ID); runs[0].Attempt != 2 || len(f.approvals(t, "")) != 0 {
		t.Fatalf("failed attempt: %+v approvals=%d", runs[0], len(f.approvals(t, "")))
	}
	f.clock.add(61 * time.Second)
	f.personalApprovalRun()
	f.work(t)
	if list := f.approvals(t, ""); len(list) != 1 || list[0].Ref != "a1" {
		t.Fatalf("approvals after the retry: %+v", list)
	}
	if runs := f.runs(t, task.ID); len(runs) != 1 || runs[0].Status != "waiting_approval" {
		t.Fatalf("run: %+v", runs)
	}
	_ = json.Marshal
	_ = slices.Contains[[]string]
}
