package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

func personalDigest(v any) string {
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func (s *Server) personalStepRequest(j *pa.Job, p *personalPlan, tool string) pa.Request {
	req := j.Request
	req.Tool = tool
	if p != nil {
		req.Origin = p.Origin
		req.MailTriggered = p.MailTriggered
	}
	if p != nil && p.StepArgs[tool] != nil {
		req.Args = p.StepArgs[tool]
	}
	if p != nil && len(p.Steps) > 1 {
		req.Sources = nil
		for _, src := range j.Request.Sources {
			if slices.Contains(s.personal.tools[tool].SourceKinds, src.Kind) {
				req.Sources = append(req.Sources, src)
			}
		}
	}
	// The workflow never turns source text into a prompt, tool, destination or arbitrary argument.
	if p != nil && p.Index > 0 && p.Prior != "" {
		req.PreviousText = p.Prior
		req.PreviousTool = p.Steps[p.Index-1]
		req.PreviousOwn = p.Read == "" || p.ReadOwn
	} else if p != nil && p.Index == 0 && p.Resume != "" {
		// 1.83 (AP D.5): what an interrupted run of the task did. It counts
		// as foreign content (stricter): its changes ask as after a mail.
		req.PreviousText = p.Resume
		req.PreviousTool = personalResumeTool
		req.PreviousOwn = false
	}
	return req
}
func (s *Server) personalNewJob(u auth.User, r pa.Request, steps []string, ask bool) (pa.Job, error) {
	var j pa.Job
	if err := validatePersonalRequest(r); err != nil {
		return j, err
	}
	err := s.personalTxn(u, true, func(a *personalAccount) error {
		var err error
		j, err = s.personalEnqueue(u, a, r, steps, ask)
		return err
	})
	return j, err
}
func (s *Server) personalEnqueue(u auth.User, a *personalAccount, r pa.Request, steps []string, ask bool) (pa.Job, error) {
	for _, old := range a.Jobs {
		if old.Request.RequestID != r.RequestID {
			continue
		}
		copy := r
		if copy.ChatID == "" {
			copy.ChatID = old.Request.ChatID
		}
		if personalDigest(copy) != personalDigest(old.Request) || !slices.Equal(a.Plans[old.ID].Steps, steps) {
			return pa.Job{}, errPersonalConflict
		}
		return old, nil
	}
	if len(steps) == 0 || r.Tool != steps[0] {
		return pa.Job{}, errPersonalInvalid
	}
	for _, id := range steps {
		t, ok := s.personal.tools[id]
		if !ok || t.Prepare == nil {
			return pa.Job{}, errPersonalMissing
		}
		if personalCap(t, a, s.personalFresh(u)).Effective == pa.Never {
			return pa.Job{}, errPersonalDenied
		}
	}
	stamp, err := s.personalGrantStamp(u)
	if err != nil {
		return pa.Job{}, err
	}
	now := time.Now().UTC()
	if r.ChatID == "" {
		r.ChatID = personalID()
		title := personalTitleFrom(r.Prompt)
		if title == "" {
			title = s.personal.tools[r.Tool].Title
		}
		a.Chats = append(a.Chats, pa.Chat{ID: r.ChatID, Title: title, Created: now})
	} else if !slices.ContainsFunc(a.Chats, func(c pa.Chat) bool { return c.ID == r.ChatID }) {
		return pa.Job{}, errPersonalMissing
	}
	j := pa.Job{TotalSteps: len(steps), Audit: []pa.Audit{{Time: now, State: "planned", Tool: steps[0]}}, ID: personalID(), Request: r, Status: "planned", Phase: "queued", Created: now, Updated: now}
	a.Jobs = append(a.Jobs, j)
	a.Plans[j.ID] = &personalPlan{Origin: r.Origin, Steps: slices.Clone(steps), Ask: ask, GrantStamp: stamp}
	return j, nil
}

// Use the authority of the local browser request, never a URL from source content,
// arguments or forwarded proxy headers. Only fixed, authenticated file routes use it.
func personalOrigin(r *http.Request) string {
	scheme := "https"
	if r.TLS == nil {
		scheme = "http"
	}
	if strings.ContainsAny(r.Host, "/?#@\\") {
		return ""
	}
	origin := url.URL{Scheme: scheme, Host: r.Host}
	parsed, err := url.ParseRequestURI(origin.String())
	if err != nil || parsed.Hostname() == "" {
		return ""
	}
	return parsed.String()
}
func (s *Server) personalCreate(w http.ResponseWriter, r *http.Request) {
	var req pa.Request
	if !readPersonalJSON(w, r, &req) {
		return
	}
	u := currentUser(r)
	req.Origin = personalOrigin(r)
	if err := validatePersonalRequest(req); err != nil {
		personalRespond(w, nil, err)
		return
	}
	if personalReservedRequestID(req.RequestID) {
		// 1.83 (AP E-a): runs of tasks are the server's (isTaskJob).
		personalRespond(w, nil, errPersonalInvalid)
		return
	}
	if _, err := s.personalCheck(r.Context(), u, req); err != nil {
		personalRespond(w, nil, err)
		return
	}
	j, err := s.personalNewJob(u, req, []string{req.Tool}, false)
	if errors.Is(err, errPersonalMissing) && req.Tool == "chat.ask" && s.kyceAdopt(u, req.ChatID) {
		err = s.personalTxn(u, true, func(a *personalAccount) error {
			if !slices.ContainsFunc(a.Chats, func(c pa.Chat) bool { return c.ID == req.ChatID }) {
				a.Chats = append(a.Chats, pa.Chat{ID: req.ChatID, Title: personalTitleFrom(req.Prompt), Created: time.Now().UTC()})
			}
			var e error
			j, e = s.personalEnqueue(u, a, req, []string{req.Tool}, false)
			return e
		})
	}
	s.personalRespondJob(w, r, j.ID, err)
}
func (s *Server) personalGetJob(w http.ResponseWriter, r *http.Request) {
	s.personalRespondJob(w, r, r.PathValue("id"), nil)
}
func (s *Server) personalRespondJob(w http.ResponseWriter, r *http.Request, id string, inputErr error) {
	if inputErr != nil {
		personalRespond(w, nil, inputErr)
		return
	}
	var j *pa.Job
	var state *personalAccount
	u := currentUser(r)
	err := s.personalTxn(u, false, func(a *personalAccount) error {
		var err error
		j, err = a.find(id)
		state = a
		return err
	})
	if err == nil {
		s.personalRedact(r.Context(), u, state, j)
	}
	personalRespond(w, j, err)
}

// personalJobChildren (1.91) are the jobs a chat.ask job proposed: Kyce on
// the phone shows their approvals and the files they wrote as cards.
func (s *Server) personalJobChildren(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	id := r.PathValue("id")
	out := []pa.Job{}
	err := s.personalTxn(u, false, func(a *personalAccount) error {
		if _, err := a.find(id); err != nil {
			return err
		}
		for i := range a.Jobs {
			if a.Jobs[i].Parent == id {
				j := a.Jobs[i]
				s.personalRedact(r.Context(), u, a, &j)
				out = append(out, j)
			}
		}
		return nil
	})
	personalRespond(w, out, err)
}
func (s *Server) personalAct(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Args  json.RawMessage `json:"args,omitempty"`
		Token string          `json:"token"`
	}
	action := r.PathValue("action")
	if (action == "approve" || action == "revise") && !readPersonalJSON(w, r, &req) {
		return
	}
	u := currentUser(r)
	id := r.PathValue("id")
	err := s.personalActJob(r.Context(), u, id, action, req.Args, req.Token)
	if errors.Is(err, errPersonalApprovalExpired) || errors.Is(err, errPersonalApprovalWaits) || errors.Is(err, errPersonalApprovalPaused) {
		personalApprovalRespond(w, nil, err)
		return
	}
	s.personalRespondJob(w, r, id, err)
}

// personalActJob is the action of a card on one job: seen, cancel, pause,
// resume, revise, approve. The approval routes (1.83, AP E.3) use it as
// well: the job's token, personalGrantStamp and the workflow check, and for
// a job that is an approval its own check in the same write (expired,
// halted, waiting for a predecessor) – in the execution path, not only in
// the page.
func (s *Server) personalActJob(ctx context.Context, u auth.User, id, action string, args json.RawMessage, token string) error {
	req := struct {
		Args  json.RawMessage
		Token string
	}{args, token}
	if action == "approve" || action == "revise" {
		stamp, stampErr := s.personalGrantStamp(u)
		if stampErr != nil {
			return stampErr
		}
		var actionReq pa.Request
		err := s.personalTxn(u, false, func(a *personalAccount) error {
			j, err := a.find(id)
			if err != nil {
				return err
			}
			p := a.Plans[id]
			if ap := a.approvalForJob(id); ap != nil {
				// 1.83 (AP E.3): an expired approval says so, also once its
				// job was cancelled by the tick.
				if err := s.personalApprovalExecutable(a, ap, s.personalNow()); errors.Is(err, errPersonalApprovalExpired) || errors.Is(err, errPersonalApprovalPaused) && action == "approve" {
					return err
				}
			}
			if j.Status != "waiting" {
				return errPersonalConflict
			}
			if personalKilled(a) && action == "approve" {
				// 1.83 (AP K.5): nothing is approved while the emergency stop
				// is on, also a card of a chat.
				return errPersonalApprovalPaused
			}
			if p.GrantStamp != stamp {
				return errPersonalDenied
			}
			actionReq = s.personalStepRequest(j, p, p.Steps[p.Index])
			return nil
		})
		if err == nil {
			_, err = s.personalWorkflowCheck(ctx, u, id, actionReq)
		}
		if err != nil {
			if errors.Is(err, errPersonalDenied) {
				s.personalRejectApproval(u, id)
			}
			return err
		}
	}
	return s.personalTxn(u, true, func(a *personalAccount) error {
		j, err := a.find(id)
		if err != nil {
			return err
		}
		p := a.Plans[id]
		wasWaiting := j.Status == "waiting"
		switch action {
		case "seen":
			j.Seen = true
			return nil
		case "cancel":
			if j.Status == "canceled" {
				return nil
			}
			if j.Status == "done" || j.Status == "failed" {
				return errPersonalConflict
			}
			if j.Phase == "executing" {
				p.CancelAfter = true
				return nil
			}
			j.Status = "canceled"
			j.Phase = "complete"
			j.Preview = nil
			j.Token = ""
			p.Claim = ""
			p.Approval = ""
			p.ReadOK = false
		case "pause":
			if j.Status == "paused" {
				return nil
			}
			if j.Status == "done" || j.Status == "failed" || j.Status == "canceled" {
				return errPersonalConflict
			}
			if j.Phase == "executing" {
				p.PauseAfter = true
				return nil
			}
			j.Status = "paused"
			j.Phase = "queued"
			j.Token = ""
			j.Preview = nil
			p.ReadOK = false
			p.Approval = ""
			p.Claim = ""
		case "resume":
			if j.Status != "paused" {
				return errPersonalConflict
			}
			j.Status = "planned"
			j.Phase = "queued"
			p.PauseAfter = false
		case "revise":
			if j.Status != "waiting" || j.Phase != "approval" || req.Token == "" || req.Token != j.Token || len(req.Args) == 0 || len(req.Args) > 32768 {
				return errPersonalConflict
			}
			if ap := a.approvalForJob(id); ap != nil {
				if err := s.personalApprovalExecutable(a, ap, s.personalNow()); err != nil && !errors.Is(err, errPersonalApprovalWaits) && !errors.Is(err, errPersonalApprovalPaused) {
					return err
				}
			}
			if p.StepArgs == nil {
				p.StepArgs = map[string]json.RawMessage{}
			}
			p.StepArgs[p.Steps[p.Index]] = req.Args
			p.Approval = ""
			j.Token = ""
			j.Preview = nil
			j.Phase = "queued"
			j.Status = "planned"
		case "approve":
			if j.Status != "waiting" || req.Token == "" || !bytes.Equal([]byte(req.Token), []byte(j.Token)) {
				return errPersonalConflict
			}
			if ap := a.approvalForJob(id); ap != nil {
				// 1.83 (AP E.3.2 (8)): an expired approval never runs, also
				// when an old card of it is approved late.
				if err := s.personalApprovalExecutable(a, ap, s.personalNow()); err != nil {
					return err
				}
				ap.State, ap.Decided = pa.ApprovalApproved, s.personalNow().UTC()
			}
			if j.Phase == "permission" {
				p.ReadOK = true
			} else if j.Phase == "approval" && j.Preview != nil {
				p.Approval = personalDigest(j.Preview)
			} else {
				return errPersonalConflict
			}
			j.Status = "planned"
			j.Phase = "queued"
			j.Token = ""
		default:
			return errPersonalMissing
		}
		j.Updated = time.Now().UTC()
		personalAudit(j, p, action)
		// 1.83 (AP K.1): the person's decision about a card or an approval.
		switch {
		case action == "approve":
			s.personalAuditJob(u, a, j, p, personalAuditApproved)
		case action == "cancel" && wasWaiting:
			s.personalAuditJob(u, a, j, p, personalAuditRejected)
		}
		return nil
	})
}

// personalAuditJob notes a decision about a job (a card in a chat or the
// job of an approval) in the audit log.
func (s *Server) personalAuditJob(u auth.User, a *personalAccount, j *pa.Job, p *personalPlan, decision string) {
	if ap := a.approvalForJob(j.ID); ap != nil {
		s.personalAuditApproval(a, ap, decision, "")
		return
	}
	tool := j.Request.Tool
	if p != nil && p.Index < len(p.Steps) {
		tool = p.Steps[p.Index]
	}
	l := personalAuditLine{Trigger: "person", Tool: tool, Class: s.personalCallClass("", tool), Decision: decision,
		ArgsHash: personalAuditArgsHash(j.Request.Args), Summary: tool}
	if j.Preview != nil && j.Preview.Title != "" {
		l.Summary = j.Preview.Title
	}
	a.auditOut = append(a.auditOut, l) // logged once the write is saved
}

func personalAudit(j *pa.Job, p *personalPlan, state string) {
	if len(j.Audit) >= 200 {
		j.Audit = slices.Clone(j.Audit[len(j.Audit)-199:])
	}
	j.Audit = append(j.Audit, pa.Audit{Time: time.Now().UTC(), State: state, Tool: p.Steps[p.Index]})
}
