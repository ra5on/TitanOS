package api

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

const (
	personalRunsPerTask    = 30
	personalRunsPerAccount = 300
)

// A run is bound to the task and to the already-authorized worker job. The
// scheduler never copies prompts, results, approvals' tokens or tool arguments
// into the journal.
func personalRunID(taskID, mark string) string {
	return personalDigest([]string{"task-run", taskID, mark})[:32]
}

func (a *personalAccount) activeTaskRun(t *pa.Task) bool {
	for _, run := range a.RunRecords {
		if run.TaskID != t.ID || !run.Ended.IsZero() {
			continue
		}
		if run.Status == "waiting_approval" {
			// 1.83 (AP E.12): a run waiting for approvals does not block the
			// next one; an open approval with the same action is superseded
			// by the new run's (personalApprovalMake). Task.WaitForApprovals
			// keeps the old rule: no new run while approvals are open.
			if t.WaitForApprovals {
				return true
			}
			continue
		}
		return true // running, or waiting for its retry (D.7)
	}
	// Upgrade while an older scheduled job is still pending.
	j, err := a.find(t.LastJob)
	return err == nil && personalRunJobActive(j.Status)
}

func personalRunJobActive(status string) bool {
	switch status {
	case "planned", "running", "paused", "waiting":
		return true
	}
	return false
}

func (a *personalAccount) recordTaskRun(run pa.RunRecord) {
	a.RunRecords = append(a.RunRecords, run)
	count := 0
	for _, r := range a.RunRecords {
		if r.TaskID == run.TaskID {
			count++
		}
	}
	for i := 0; i < len(a.RunRecords) && count > personalRunsPerTask; {
		r := a.RunRecords[i]
		if r.TaskID == run.TaskID && !r.Ended.IsZero() {
			a.RunRecords = slices.Delete(a.RunRecords, i, i+1)
			count--
		} else {
			i++
		}
	}
	for len(a.RunRecords) > personalRunsPerAccount {
		// The record just added stays (1.83: a skipped occurrence at the
		// limit is logged); the per-task cap above still bounds the list.
		idx := slices.IndexFunc(a.RunRecords[:len(a.RunRecords)-1], func(r pa.RunRecord) bool { return !r.Ended.IsZero() })
		if idx < 0 {
			break // live runs are never evicted (enqueue also has a hard cap)
		}
		a.RunRecords = slices.Delete(a.RunRecords, idx, idx+1)
	}
}

// Reconcile at the same persistence boundary as every job transition, including
// cancel, lease recovery and approval. No separate write can get out of sync.
func (a *personalAccount) refreshTaskRuns() {
	if !slices.ContainsFunc(a.RunRecords, func(r pa.RunRecord) bool { return r.Ended.IsZero() }) {
		return
	}
	reminders := map[string]bool{}
	for _, t := range a.Tasks {
		if t.Action == personalRemindAction {
			reminders[t.ID] = true
		}
	}
	// 1.83 (AP E.3): a job that is an approval counts by its approval: an
	// open one keeps the run waiting, a decided one is an outcome for the
	// continuation, not a failure or a cancel of the run.
	approvalOf := map[string]*pa.Approval{}
	for i := range a.Approvals {
		approvalOf[a.Approvals[i].JobID] = &a.Approvals[i]
	}
	jobs := map[string]*pa.Job{}
	children := map[string][]*pa.Job{}
	for i := range a.Jobs {
		j := &a.Jobs[i]
		jobs[j.ID] = j
		if j.Parent != "" {
			children[j.Parent] = append(children[j.Parent], j)
		}
	}
	for i := range a.RunRecords {
		r := &a.RunRecords[i]
		if !r.Ended.IsZero() {
			continue
		}
		if r.JobID == "" && reminders[r.TaskID] {
			// 1.83 (B.2): a reminder has no job; its dispatch ends the
			// record. One left open by a stop in between is uncertain.
			if time.Since(r.Queued) > personalReminderOpen {
				r.Status, r.Error, r.Ended = "uncertain", "interrupted", time.Now().UTC()
			}
			continue
		}
		j := jobs[r.JobID]
		if j == nil {
			r.Status, r.Error, r.Ended = "cancelled", "job_removed", time.Now().UTC()
			continue
		}
		r.PendingApprovals = nil
		if r.Started.IsZero() {
			for _, e := range j.Audit {
				if e.State == "preparing" {
					r.Started = e.Time
					break
				}
			}
			if r.Started.IsZero() && j.Status == "running" {
				r.Started = j.Updated
			}
		}
		active, childFailed, childCancelled := false, false, false
		ended := j.Updated
		if j.Status == "waiting" {
			r.PendingApprovals = append(r.PendingApprovals, j.ID)
		}
		queue := slices.Clone(children[j.ID])
		seen := map[string]bool{j.ID: true}
		for len(queue) > 0 {
			child := queue[0]
			queue = queue[1:]
			if seen[child.ID] {
				continue
			}
			seen[child.ID] = true
			queue = append(queue, children[child.ID]...)
			if child.Updated.After(ended) {
				ended = child.Updated
			}
			if ap := approvalOf[child.ID]; ap != nil && slices.Contains(r.Approvals, ap.ID) {
				if personalApprovalOpen(ap.State) {
					r.PendingApprovals = append(r.PendingApprovals, ap.ID)
				}
				continue
			}
			active = active || personalRunJobActive(child.Status)
			childFailed = childFailed || child.Status == "failed"
			childCancelled = childCancelled || child.Status == "canceled"
			if child.Status == "waiting" {
				r.PendingApprovals = append(r.PendingApprovals, child.ID)
			}
		}
		if r.Started.IsZero() && !personalRunJobActive(j.Status) && len(r.PendingApprovals) == 0 {
			// The audit of a long job keeps its last 200 entries only.
			r.Started = r.Queued
		}
		switch {
		case len(r.PendingApprovals) > 0:
			r.Status = "waiting_approval"
		case personalRunJobActive(j.Status) || active:
			r.Status = "running"
		default:
			r.Ended = ended
			switch {
			case j.Status == "canceled" || j.Status == "done" && childCancelled && !childFailed:
				r.Status = "cancelled"
			case j.Error == string(errModelTimeout):
				r.Status, r.Error = "timeout", j.Error
			case j.Error == string(errModelTools) || j.Error == string(errModelUnconfirmed) || j.Error == string(errUnattendedOff):
				// 1.83 (I.1, AP D.4): no run without a model that can use
				// tools (or one the person confirmed), never a guessed answer:
				// a lasting failure with its reason, not retried, reported.
				r.Status, r.Error = "failed", j.Error
			case j.Status == "done" && !childFailed:
				r.Status = "done"
			default:
				r.Status = "failed"
				switch {
				case childFailed:
					r.Error = "step_failed"
				case personalFailures[j.Error], j.Error == "effect_unconfirmed", j.Error == "permission_revoked", j.Error == "interrupted":
					r.Error = j.Error
				default:
					r.Error = "task_failed"
				}
			}
		}
	}
}

// Only the worker assigns this context marker. Existing scheduled jobs
// continue to be local-only on upgrade, including a follow-up chat.ask
// after a child read receives approval.
type personalTaskModelKey struct{}

func (a *personalAccount) isTaskJob(j *pa.Job) bool {
	for depth := 0; j != nil && depth < len(a.Jobs); depth++ {
		if strings.HasPrefix(j.Request.RequestID, "task:") || strings.HasPrefix(j.Request.RequestID, "run:") {
			return true // run: a continuation after approvals (1.83, AP E.3)
		}
		if j.Parent == "" {
			return false
		}
		j, _ = a.find(j.Parent)
	}
	return false
}

// personalLocalOnlyKey (1.83, AP K.4) marks a job that runs without the
// person: only the worker sets it (personalStep), from the request id of
// the job's root, which clients cannot choose for task: and run: (and
// which the server gives mail watches and scheduled skills).
type personalLocalOnlyKey struct{}

// personalHeadlessJob: the job or the job it came from was started by
// titand, not by the person in a chat: a run of a task (also a retry, a
// continuation, an answer after an approved read in a run), a mail watch
// or a scheduled skill.
func (a *personalAccount) personalHeadlessJob(j *pa.Job) bool {
	for depth := 0; j != nil && depth <= len(a.Jobs); depth++ {
		for _, prefix := range []string{"task:", "run:", "mail:", "schedule:"} {
			if strings.HasPrefix(j.Request.RequestID, prefix) {
				return true
			}
		}
		if j.Parent == "" {
			return false
		}
		j, _ = a.find(j.Parent)
	}
	return false
}

// personalCloudInteractive: an external provider may answer – only in an
// answer of a chat the person asked herself (AP K.4: no cloud in runs,
// reminders, monitoring, mail watches or scheduled skills).
func personalCloudInteractive(ctx context.Context) bool {
	if scheduled, _ := ctx.Value(personalTaskModelKey{}).(bool); scheduled {
		return false
	}
	local, _ := ctx.Value(personalLocalOnlyKey{}).(bool)
	return !local
}

func personalTaskRunTrigger(mark string) string {
	switch {
	case strings.HasPrefix(mark, "event:"):
		return "event"
	case strings.HasPrefix(mark, "monitor:"):
		// 1.83 (AP G.5): the analysis of an alarm of a monitoring rule.
		return "monitor"
	case strings.HasPrefix(mark, "manual:"), strings.HasPrefix(mark, "now:"):
		return "manual"
	default:
		return "time"
	}
}

func (s *Server) personalTaskRuns(w http.ResponseWriter, r *http.Request) {
	taskID, runID := r.PathValue("id"), r.PathValue("runId")
	u := currentUser(r)
	out := []pa.RunRecord{}
	var detail personalRunDetail
	err := s.personalTxnRoot(u, false, func(root *os.Root, a *personalAccount) error {
		if !slices.ContainsFunc(a.Tasks, func(t pa.Task) bool { return t.ID == taskID }) {
			return errPersonalMissing
		}
		for i := len(a.RunRecords) - 1; i >= 0; i-- {
			run := a.RunRecords[i]
			if run.TaskID == taskID && (runID == "" || run.ID == runID) {
				run.ProposalKeys = nil // internal
				out = append(out, run)
			}
		}
		if runID == "" {
			return nil
		}
		if len(out) == 0 {
			return errPersonalMissing
		}
		// 1.83 (AP D.1): the full protocol of the run, from its journal.
		// The id was checked against the account's own runs above.
		detail.RunRecord = out[0]
		if j, err := personalRunJournalRead(root, personalKey(u), runID); err == nil && j.Run.ID == runID {
			detail.ToolCalls = personalRunToolCalls(j.Entries)
			detail.Entries = j.Entries
			detail.Answer = j.Answer
			detail.Notices = j.Notices
		} else {
			detail.Log = false
		}
		return nil
	})
	if runID != "" && err == nil {
		personalRespond(w, detail, nil)
		return
	}
	personalRespond(w, out, err)
}

// personalRunDetail is one run with its journal (GET …/runs/{runId}).
type personalRunDetail struct {
	pa.RunRecord
	Entries []personalRunEntry `json:"entries,omitempty"`
	Answer  string             `json:"answer,omitempty"`
	Notices []personalRunNote  `json:"notices,omitempty"`
}
