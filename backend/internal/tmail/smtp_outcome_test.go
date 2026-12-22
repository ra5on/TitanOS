package tmail

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/emersion/go-smtp"
)

func TestSMTPSubmissionBudgetPreservesAcceptanceBoundary(t *testing.T) {
	for _, cause := range []error{io.EOF, ErrTLS, ErrTooLarge, context.DeadlineExceeded} {
		err := smtpBudgetOutcome(true, smtpSubmissionError(t.Context(), cause), true)
		if !errors.Is(err, ErrSMTPUnconfirmed) {
			t.Fatal("submission uncertainty was lost", cause, err)
		}
	}
	rejected := smtpSubmissionError(t.Context(), &smtp.SMTPError{Code: 554, Message: "fixture rejected DATA"})
	if err := smtpBudgetOutcome(true, rejected, true); !errors.Is(err, ErrSMTPRejected) || errors.Is(err, ErrSMTPUnconfirmed) {
		t.Fatal(err)
	}
	if err := smtpBudgetOutcome(true, nil, true); err != nil {
		t.Fatal("QUIT response invalidated confirmed DATA", err)
	}
	if err := smtpBudgetOutcome(true, ErrTLS, true); !errors.Is(err, ErrTooLarge) || errors.Is(err, ErrSMTPUnconfirmed) {
		t.Fatal("pre-DATA failure", err)
	}
}

// A mail whose acceptance is unknown has a code of its own, whatever broke
// the connection: "not accepted" would have the person send it twice.
func TestUnconfirmedSendHasItsOwnCode(t *testing.T) {
	for _, cause := range []error{io.EOF, ErrTLS, context.DeadlineExceeded} {
		err := smtpSubmissionError(t.Context(), cause)
		if Code(err) != "mail_send_unconfirmed" || VagueCode(err) != "mail_send_unconfirmed" {
			t.Errorf("%v: %s, vague %s", cause, Code(err), VagueCode(err))
		}
	}
	if err := smtpBudgetOutcome(true, smtpSubmissionError(t.Context(), io.EOF), true); Code(err) != "mail_send_unconfirmed" {
		t.Errorf("answer over the budget: %s", Code(err))
	}

	e := newEnv(t)
	id := e.addMailbox()
	out := Outgoing{To: []Address{{Addr: "bob@example.net"}}, Subject: "Angebot", Text: "x"}
	uid, _, err := e.m.SaveDraft(t.Context(), "alex", id, out)
	if err != nil {
		t.Fatal(err)
	}
	out.DraftUID = uid
	e.srv.RejectData.Store(true)
	if _, err := e.m.Send(t.Context(), "alex", id, out); Code(err) != "mail_send_failed" {
		t.Fatalf("refused: %s %v", Code(err), err)
	}
	e.srv.RejectData.Store(false)
	e.srv.LoseDataReply.Store(true)
	if _, err := e.m.Send(t.Context(), "alex", id, out); Code(err) != "mail_send_unconfirmed" {
		t.Fatalf("answer lost: %s %v", Code(err), err)
	}
	// The server took it once, and the draft stays.
	if len(e.sentMails()) != 1 || e.count("Drafts") != 1 {
		t.Fatalf("sent %d, drafts %d", len(e.sentMails()), e.count("Drafts"))
	}
}
