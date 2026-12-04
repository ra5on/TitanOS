package api

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

var errPersonalDuplicate = errors.New("another job already attempted this native action")

func (s *Server) personalClaim() (string, error) {
	// 1.83 (I.6): the model counts of a finished day go to the volume once.
	_ = s.personalModelMetricsFlush(time.Now(), false)
	// 1.83 (AP K.1): buffered audit lines go out once two seconds old.
	_ = s.personalAuditFlush(false)
	rt := &s.personal
	rt.tick.Lock()
	defer rt.tick.Unlock()
	rt.mu.Lock()
	for id, l := range rt.leases {
		if l.Until.Before(time.Now()) && !rt.processing[id] {
			delete(rt.leases, id)
		}
	}
	rt.mu.Unlock()
	us := s.opts.Users.List()
	if len(us) == 0 {
		return "", nil
	}
	for i := range us {
		idx := (i + rt.cursor) % len(us)
		u := us[idx]
		if u.Disabled {
			continue
		}
		leaseID := ""
		var recovered, restarted string
		var notifyRecovery bool
		var recoveryPush personalPush
		// 1.83 (AP D): due times follow the Agent's clock (retries after a
		// pause, reminders of paused tasks); real time outside tests.
		now := s.personalNow()
		rt.mu.Lock()
		next, known := rt.known[personalKey(u)]
		rt.mu.Unlock()
		if known && (next.IsZero() || next.After(now)) {
			continue
		}
		// 1.55: scheduled tasks that are due become jobs first.
		if err := s.personalTaskTick(u, now); err != nil {
			rt.mu.Lock()
			rt.known[personalKey(u)] = time.Now().Add(15 * time.Second)
			rt.mu.Unlock()
			continue
		}
		err := s.personalTxn(u, false, func(a *personalAccount) error {
			if a.Settings.Paused {
				return nil
			}
			for i := range a.Jobs {
				j := &a.Jobs[i]
				p := a.Plans[j.ID]
				if j.Status != "planned" && j.Status != "running" || j.Request.RunAt.After(now) || p == nil {
					continue
				}
				if p.Claim != "" {
					if l, ok := rt.leases[p.Claim]; ok {
						if rt.processing[p.Claim] || l.Until.After(time.Now()) {
							continue
						}
						delete(rt.leases, p.Claim)
					} else if j.Status == "running" && j.Phase != "executing" && j.Request.Tool == "chat.ask" && a.personalRunForJob(j.ID) != nil {
						// 1.83 (AP D.8): an answer of a task's run whose worker
						// is gone (titand restarted): continued once.
						restarted = j.ID
						return nil
					}
				}
				if j.Phase == "executing" {
					recovered = j.ID
					return nil
				}
				// Reserve in memory under the same account lock. After a daemon restart a read
				// can be prepared again. A persisted executing marker is handled separately.
				for key, l := range rt.leases {
					if l.Owner != u.Name || l.Job != j.ID {
						continue
					}
					if rt.processing[key] || l.Until.After(time.Now()) {
						return nil
					}
					delete(rt.leases, key)
				}
				leaseID = personalID()
				rt.leases[leaseID] = personalLease{Owner: u.Name, Created: u.Created, Job: j.ID, Until: time.Now().Add(20 * time.Second)}
				return nil
			}
			return nil
		})
		if err != nil {
			rt.mu.Lock()
			rt.known[personalKey(u)] = time.Now().Add(15 * time.Second)
			rt.mu.Unlock()
			continue
		}
		if restarted != "" {
			_ = s.personalTxn(u, true, func(a *personalAccount) error {
				j, err := a.find(restarted)
				if err != nil {
					return err
				}
				p, run := a.Plans[j.ID], a.personalRunForJob(j.ID)
				if p == nil || run == nil || j.Status != "running" || j.Phase == "executing" {
					return errPersonalConflict
				}
				p.Claim = ""
				j.Updated = time.Now().UTC()
				if run.Recovered >= 1 {
					// A second restart in the same run: it ends, reported.
					j.Status, j.Phase, j.Error, j.Result, j.Preview = "failed", "complete", "interrupted", nil, nil
					personalAudit(j, p, "interrupted")
					return nil
				}
				run.Recovered++
				j.Status, j.Phase = "planned", "queued"
				personalAudit(j, p, "resumed")
				return nil
			})
			continue
		}
		if recovered != "" {
			err = s.personalTxn(u, true, func(a *personalAccount) error {
				j, err := a.find(recovered)
				if err != nil {
					return err
				}
				if j.Phase != "executing" {
					return errPersonalConflict
				}
				j.Status = "failed"
				j.Phase = "uncertain"
				j.Result = nil
				j.Error = "effect_unconfirmed"
				// 1.83 (AP D.4): a job of a task's run is reported once, by the
				// escalation of the run it ends.
				recoveryPush, notifyRecovery = s.personalJobPush(a, j, "failed")
				notifyRecovery = notifyRecovery && !a.isTaskJob(j)
				personalAudit(j, a.Plans[j.ID], "uncertain")
				j.Updated = time.Now().UTC()
				a.Plans[j.ID].Claim = ""
				return nil
			})
			if err == nil && notifyRecovery {
				s.personalPush(u, recoveryPush)
			}
			continue
		}
		if leaseID != "" {
			rt.cursor = (idx + 1) % len(us)
			return leaseID, nil
		}
	}
	return "", nil
}

func (s *Server) personalLeaseOwner(token string) (personalLease, auth.User, error) {
	rt := &s.personal
	rt.mu.Lock()
	l, ok := rt.leases[token]
	rt.mu.Unlock()
	if !ok || time.Now().After(l.Until) {
		return l, auth.User{}, errPersonalConflict
	}
	u, ok := s.opts.Users.Get(l.Owner)
	if !ok || u.Disabled || !u.Created.Equal(l.Created) {
		return l, u, errPersonalDenied
	}
	return l, u, nil
}

// Each native operation can be canceled even while waiting for a model or a remote mailbox.
func (s *Server) personalWatch(parent context.Context, token string, u auth.User, jid string, req pa.Request) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	s.personal.mu.Lock()
	s.personal.active[token] = cancel
	s.personal.mu.Unlock()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stop:
				return
			case <-ticker.C:
				err := s.personalTxn(u, false, func(a *personalAccount) error {
					j, err := a.find(jid)
					if err != nil {
						return err
					}
					if a.Settings.Paused || j.Status != "running" || a.Plans[jid].Claim != token {
						return errPersonalDenied
					}
					return nil
				})
				if err == nil {
					_, err = s.personalWorkflowCheck(ctx, u, jid, req)
				}
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, func() {
		close(stop)
		cancel()
		<-done
		s.personal.mu.Lock()
		delete(s.personal.active, token)
		s.personal.mu.Unlock()
	}
}
func (s *Server) personalDropLease(token string) {
	s.personal.mu.Lock()
	delete(s.personal.leases, token)
	s.personal.mu.Unlock()
}
func (s *Server) personalStep(parent context.Context, token string, apply bool) (bool, error) {
	l, u, err := s.personalLeaseOwner(token)
	if err != nil {
		return false, err
	}
	s.personal.mu.Lock()
	if s.personal.processing[token] {
		s.personal.mu.Unlock()
		return false, errPersonalConflict
	}
	s.personal.processing[token] = true
	s.personal.mu.Unlock()
	defer func() { s.personal.mu.Lock(); delete(s.personal.processing, token); s.personal.mu.Unlock() }()
	stamp, err := s.personalGrantStamp(u)
	if err != nil {
		s.personalDropLease(token)
		return false, err
	}
	var req pa.Request
	var approved string
	var readOK, ask, staleSource, scheduled, localOnly bool
	var saved pa.Preview
	var runCtx *personalRunCtx
	err = s.personalTxn(u, true, func(a *personalAccount) error {
		j, err := a.find(l.Job)
		if err != nil {
			return err
		}
		p := a.Plans[j.ID]
		if p == nil || p.Index >= len(p.Steps) || a.Settings.Paused || j.Status != "planned" && j.Status != "running" {
			return errPersonalConflict
		}
		if ap := a.approvalForJob(j.ID); ap != nil && ap.State != pa.ApprovalPending && ap.State != pa.ApprovalApproved {
			// 1.83 (AP E.3): a rejected, expired, skipped or superseded
			// approval never runs (the next write cancels its job).
			return errPersonalConflict
		}
		if p.GrantStamp != stamp {
			// A queued or scheduled job must not silently use an authority that
			// was taken away and granted again while the worker was offline.
			p.Ask = true
			staleSource = p.Index > 0
			p.ReadOK = false
			p.Approval = ""
			p.GrantStamp = stamp
			if apply {
				return errPersonalDenied
			}
		}
		if apply {
			if j.Phase != "ready" || p.Claim != token || j.Preview == nil {
				return errPersonalConflict
			}
			saved = *j.Preview
		} else {
			if j.Phase == "executing" || j.Status == "running" && p.Claim == token {
				return errPersonalConflict
			}
			p.Claim = token
			j.Phase = "preparing"
		}
		j.Status = "running"
		j.Updated = time.Now().UTC()
		req = s.personalStepRequest(j, p, p.Steps[p.Index])
		scheduled = req.Tool == "chat.ask" && a.isTaskJob(j)
		localOnly = a.personalHeadlessJob(j)
		if scheduled {
			runCtx = a.personalRunCtxFor(j)
		}
		approved = p.Approval
		readOK = p.ReadOK
		ask = p.Ask
		return nil
	})
	if err != nil {
		s.personalDropLease(token)
		return false, err
	}
	if localOnly {
		// 1.83 (AP K.4): no external provider without the person.
		parent = context.WithValue(parent, personalLocalOnlyKey{}, true)
	}
	if scheduled {
		parent = context.WithValue(parent, personalTaskModelKey{}, true)
		if runCtx != nil {
			parent = context.WithValue(parent, personalRunKey{}, runCtx)
		}
	}
	ctx, stop := s.personalWatch(parent, token, u, l.Job, req)
	defer stop()
	level, checkErr := s.personalWorkflowCheck(ctx, u, l.Job, req)
	t := s.personal.tools[req.Tool]
	var preview pa.Preview
	var result pa.Result
	state := "done"
	if checkErr != nil || staleSource {
		state = "denied"
	} else if !readOK && (level == pa.Ask || ask) {
		state = "permission"
		preview = pa.Preview{Title: t.Title, Text: req.Prompt, Sources: req.Sources}
		if t.Describe != nil {
			preview.Text = t.Describe(req)
		}
	} else {
		preview, checkErr = t.Prepare(ctx, u, req)
		var failure personalFailure
		if errors.As(checkErr, &failure) && personalFailures[string(failure)] {
			state = string(failure)
		} else if checkErr != nil {
			state = "failed"
		} else if len(preview.Text) > 128<<10 || len(preview.Data) > 128<<10 {
			state = "failed"
		} else if t.Apply != nil {
			digest := personalDigest(&preview)
			switch {
			case (t.Sensitive || level == pa.Ask || ask || t.MustApprove != nil && t.MustApprove(preview)) && approved != digest:
				state = "approval"
			case !apply:
				state = "ready"
			case personalDigest(&saved) != digest:
				state = "approval"
			default:
				// Fsync the irreversible fence before any external write. On a lost acknowledgement
				// or a process/power failure this action is never retried automatically.
				effect := ""
				if t.EffectKey != nil {
					effect = t.EffectKey(u, req, preview)
				} else if t.Sensitive {
					effect = personalDigest(preview)
				}
				if effect != "" {
					effect = personalDigest([]string{req.Tool, effect})
				}
				checkErr = s.personalFence(ctx, u, l.Job, token, req, readOK, effect)
				if checkErr == nil {
					commitCtx := s.personalCommitContext(ctx, u, l.Job, token, req)
					checkErr = pa.Reauthorize(commitCtx)
					if checkErr == nil {
						result, checkErr = t.Apply(commitCtx, u, req, preview)
					}
					if checkErr != nil {
						state = "uncertain"
						if errors.Is(checkErr, pa.ErrNoEffect) {
							state = "refused"
							if errors.Is(checkErr, pa.ErrAuthority) {
								state = "stopped"
							}
						}
					}
				} else {
					state = "denied"
					if errors.Is(checkErr, errPersonalDuplicate) {
						state = "duplicate"
					}
				}
			}
		} else {
			result = pa.Result{Silent: preview.Silent, Title: preview.Title, Text: preview.Text, Sources: preview.Sources, Data: preview.Data, Proposals: preview.Proposals, Read: preview.Read, ReadOwn: preview.ReadOwn}
		}
	}
	// A verified irreversible response remains a completed step even if the right was
	// withdrawn while the remote server acknowledged it. Do not expose returned data.
	if state == "done" {
		_, err := s.personalWorkflowCheck(ctx, u, l.Job, req)
		if ctx.Err() != nil || err != nil {
			state = "denied"
			if apply {
				state = "confirmed_after_revoke"
			}
		}
	} else if ctx.Err() != nil && state != "uncertain" && state != "refused" && state != "stopped" {
		state = "denied"
	}
	if state == "done" && (len(result.Text) > 128<<10 || len(result.Data) > 128<<10) {
		state = "failed"
		if apply {
			state = "uncertain"
		}
	}
	again, err := s.personalFinish(u, l.Job, token, state, preview, result)
	if !again {
		s.personalDropLease(token)
	}
	if err == nil && state == "done" && req.Tool == "chat.ask" && ctx.Err() == nil {
		// 1.83 (AP H.3): after the answer is saved, a long chat gets its
		// summary (only when due; the person does not wait for it).
		s.personalChatSummaryAfter(ctx, u, l.Job)
	}
	return again, err
}
func (s *Server) personalFence(ctx context.Context, u auth.User, id, token string, req pa.Request, readOK bool, effect string) error {
	l, err := s.personalWorkflowCheck(ctx, u, id, req)
	if err != nil {
		return err
	}
	if l == pa.Ask && !readOK {
		return errPersonalDenied
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.personalTxn(u, true, func(a *personalAccount) error {
		j, err := a.find(id)
		if err != nil {
			return err
		}
		p := a.Plans[id]
		stamp, err := s.personalGrantStamp(u)
		if err != nil || stamp != p.GrantStamp {
			return errPersonalDenied
		}
		if j.Phase != "ready" || j.Status != "running" || p.Claim != token || a.Settings.Paused {
			return errPersonalConflict
		}
		c := personalCap(s.personal.tools[req.Tool], a, s.personalFresh(u))
		if c.Effective == pa.Never || (c.Effective == pa.Ask && !p.ReadOK) {
			return errPersonalDenied
		}
		if ap := a.approvalForJob(id); ap != nil {
			// 1.83 (AP E.3): the last check before the external effect.
			// Only an approval the person approved before it expired, not
			// halted, with every predecessor executed, ever runs.
			if ap.State != pa.ApprovalApproved || personalApprovalsHalted(a) || len(a.approvalWaits(ap)) > 0 {
				return errPersonalDenied
			}
			ap.State = pa.ApprovalExecuting
		}
		if effect != "" {
			if a.Effects[effect] != "" {
				return errPersonalDuplicate
			}
			a.Effects[effect] = id
			p.Effect = effect
		}
		j.Phase = "executing"
		personalAudit(j, p, "executing")
		if j.Parent == "" && p.Approval == "" {
			// 1.83 (AP K.1): a change no answer of the model proposed (a step
			// of a skill, a mail watch) runs by the rights, without a card:
			// noted here, once this write is saved. Changes of answers are
			// noted when they become jobs, approvals when they are given.
			a.auditOut = append(a.auditOut, personalAuditLine{Trigger: "worker", Tool: req.Tool, Class: s.personalCallClass("", req.Tool),
				Decision: personalAuditAuto, ArgsHash: personalAuditArgsHash(j.Request.Args), Summary: req.Tool})
		}
		return nil
	})
}
func (s *Server) personalFinish(u auth.User, id, token, state string, preview pa.Preview, result pa.Result) (bool, error) {
	again := false
	notice := ""
	var push personalPush
	var proposed []string
	err := s.personalTxn(u, true, func(a *personalAccount) error {
		// Proposals of the model become jobs of the same chat once the
		// answer is done (personal_agent_loop.go). Enqueued last: the
		// jobs slice may grow and j must not be used after that.
		var follow []pa.Proposal
		var parent pa.Job
		defer func() {
			if len(follow) > 0 {
				proposed = s.personalEnqueueProposals(u, a, parent, follow)
			}
		}()
		j, err := a.find(id)
		if err != nil {
			return err
		}
		p := a.Plans[id]
		if p.Claim != token || j.Status != "running" {
			return errPersonalConflict
		}
		j.Updated = time.Now().UTC()
		personalAudit(j, p, state)
		j.Token = ""
		switch state {
		case "permission", "approval":
			j.Preview = &preview
			j.Status = "waiting"
			j.Phase = state
			j.Token = personalID()
			p.Approval = ""
			notice = j.Status
		case "stopped":
			if p.Effect != "" && a.Effects[p.Effect] == id {
				delete(a.Effects, p.Effect)
				p.Effect = ""
			}
			j.Preview, j.Result = nil, nil
			p.Approval = ""
			p.ReadOK = false
			switch {
			case p.CancelAfter:
				j.Status = "canceled"
				j.Phase = "complete"
			case p.PauseAfter || a.Settings.Paused:
				j.Status = "paused"
				j.Phase = "queued"
				p.PauseAfter = false
			default:
				j.Status = "failed"
				j.Phase = "complete"
				j.Error = "permission_revoked"
				p.Prior = ""
				notice = j.Status
			}
		case "confirmed_after_revoke":
			j.CompletedSteps = p.Index + 1
			j.Receipts = append(j.Receipts, pa.Receipt{Step: p.Index + 1, Tool: p.Steps[p.Index], Title: "Aktion bestätigt", At: j.Updated})
			j.Result = &pa.Result{Title: "Aktion bestätigt"}
			j.Preview = nil
			p.Prior = ""
			j.Status = "done"
			j.Phase = "complete"
			if p.Index+1 < len(p.Steps) {
				j.Status = "failed"
				j.Error = "permission_revoked"
			}
			notice = j.Status
		case "ready":
			j.Preview = &preview
			j.Phase = "ready"
			again = true
			l := s.personal.leases[token]
			l.Until = time.Now().Add(30 * time.Second)
			s.personal.leases[token] = l
		case "done":
			j.CompletedSteps = p.Index + 1
			j.Receipts = append(j.Receipts, pa.Receipt{Step: p.Index + 1, Tool: p.Steps[p.Index], Title: result.Title, At: j.Updated})
			j.Result = &result
			j.Preview = nil
			if result.Read != "" {
				// Own only while everything read so far was own data.
				p.ReadOwn = (p.Read == "" || p.ReadOwn) && result.ReadOwn
				if p.Read != "private" {
					p.Read = result.Read
				}
			}
			if len(result.Proposals) > 0 && p.Index+1 == len(p.Steps) {
				follow, parent = result.Proposals, *j
			}
			if p.Index+1 < len(p.Steps) {
				p.Index++
				p.Prior = personalLimitText(result.Text, 8192)
				if j.Parent != "" {
					// 1.45: the person approved the Agent's read; the answer
					// after it follows its own level.
					p.Ask = false
				}
				p.Approval = ""
				p.ReadOK = false
				p.Effect = ""
				j.Phase = "queued"
				j.Status = "planned"
				if p.CancelAfter {
					j.Status = "canceled"
					j.Phase = "complete"
				} else if p.PauseAfter {
					j.Status = "paused"
					p.PauseAfter = false
				}
			} else {
				j.Status = "done"
				j.Phase = "complete"
				observed := result.Text
				if p.Index > 0 && s.personal.tools[p.Steps[p.Index]].Apply != nil {
					observed = p.Prior
				}
				if !result.Silent && (p.Expected == "" || strings.TrimSpace(observed) != p.Expected) {
					notice = j.Status
				}
			}
		default:
			j.Status = "failed"
			j.Phase = "complete"
			if state != "uncertain" && state != "refused" {
				j.Preview = nil
			}
			j.Result = nil
			if state == "uncertain" {
				j.Phase = "uncertain"
				j.Error = "effect_unconfirmed"
			} else if state == "duplicate" {
				j.Error = "action_already_attempted"
			} else if state == "refused" {
				if p.Effect != "" && a.Effects[p.Effect] == id {
					delete(a.Effects, p.Effect)
					p.Effect = ""
				}
				j.Error = "effect_rejected"
			} else if state == "denied" {
				j.Error = "permission_revoked"
				p.Prior = ""
			} else if personalFailures[state] {
				j.Error = state
			} else {
				j.Error = "tool_failed"
			}
			notice = j.Status
			if step := p.Steps[p.Index]; s.personal.tools[step].Apply != nil {
				// 1.83 (AP K.1): a change that failed or whose effect is unclear.
				l := personalAuditLine{Trigger: "worker", Tool: step, Class: s.personalCallClass("", step), Decision: personalAuditError,
					ArgsHash: personalAuditArgsHash(j.Request.Args), Summary: step + ": " + j.Error}
				if ap := a.approvalForJob(j.ID); ap != nil {
					l.Run, l.Task = ap.RunID, ap.TaskID
				}
				a.auditOut = append(a.auditOut, l)
			}
		}
		if j.Status == "done" || j.Status == "waiting" || j.Status == "failed" {
			j.Seen = false
		}
		if notice == "failed" && a.isTaskJob(j) {
			// 1.83 (AP D.4): a run of a task is retried or reported once,
			// with its reason, when it ends (personalSettleRuns).
			notice = ""
		}
		if notice != "" && a.isTaskJob(j) && (a.approvalForJob(j.ID) != nil || notice == "waiting" && j.Parent != "" && a.personalRunForJob(j.ID) != nil) {
			// 1.83 (AP E.3.2 (4)): no message per card in a run without the
			// person; one bundle names every open approval (Vorgabe 5), the
			// continuation reports what came of them.
			notice = ""
		}
		if notice == "done" && slices.ContainsFunc(follow, func(p pa.Proposal) bool { return p.Approval != nil }) {
			notice = "" // the answer queued approvals: the bundle is its message
		}
		if notice == "done" && j.Parent == "" && a.isTaskJob(j) {
			if run := a.personalRunForJob(j.ID); run != nil && run.ApprovalResume > 0 {
				notice = "" // the final report of the task (personalSettleRuns)
			}
		}
		if notice != "" {
			// 1.83 (AP J): the class and text of the message (chat answer,
			// approval, failure or the result of a run without the person)
			// and its switch.
			var on bool
			if push, on = s.personalJobPush(a, j, notice); !on {
				notice = ""
			}
		}
		if !again {
			p.Claim = ""
		}
		return nil
	})
	if err == nil && notice != "" {
		s.personalPush(u, push)
	}
	_ = proposed
	return again, err
}
