package api

import (
	"context"
	"time"

	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// personalRunCtx is the run an answer of a scheduled job belongs to: set
// by personalStep, read by personalAgentAnswer (limits, keys, journal).
type personalRunCtx struct {
	RunID, TaskID, JobID string
	Attempt              int
	Rounds, Calls        int
	Time                 time.Duration
	// Keys are the ProposalKeys of the run when the answer began.
	Keys map[string]bool
	// Trigger (1.83, AP E) is the trigger of the run record: the origin of
	// the run without the person (personalUnattendedOrigin). Allow is the
	// task's Allow list for the origin check of E.6.
	Trigger string
	Allow   []string
	// Monitor (1.83, AP G.5): the run belongs to the analysis of alarms
	// (its task is of kind monitor, also in a continuation): every change
	// it proposes waits for approval, whatever a level says.
	Monitor bool
	// Approvals (1.83, AP E.3) are the approvals of the run's chain when
	// the answer began; ApprovalResume counts the continuations after
	// approvals in the chain (personalQueueApproval).
	Approvals      []personalRunApproval
	ApprovalResume int
	// MailSeen (1.83, AP F.1) is how far the task's digests read before
	// this answer; mailNext what the digests of this answer covered. It is
	// saved with the task in the write at the end of the answer, and only
	// when the answer ended without error (personalRunTrace).
	MailSeen []pa.MailSeen
	mailNext []pa.MailSeen
}

type personalRunKey struct{}

func personalRunOf(ctx context.Context) *personalRunCtx {
	rc, _ := ctx.Value(personalRunKey{}).(*personalRunCtx)
	return rc
}
