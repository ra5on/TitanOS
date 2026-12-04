package tmail

import (
	"context"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"slices"
	"strings"
)

// InboxCursor identifies the mailbox generation and first unprocessed UID of a watch.
type InboxCursor struct {
	Validity uint32 `json:"validity"`
	Next     uint32 `json:"next"`
}

// AgentInbox examines at most one bounded range of new UIDs in the specified account's
// INBOX. On creation or UIDVALIDITY rollover the baseline starts at the next new
// message. The native IMAP session enforces account grants, connection and response limits.
func (m *Manager) AgentInbox(ctx context.Context, user, id, sender string, from InboxCursor) (InboxCursor, []Summary, error) {
	return m.AgentInboxMatch(ctx, user, id, InboxMatch{Senders: []string{sender}}, from)
}

// InboxMatch (1.83, AP F.4) is what a watch looks for: a mail from one of
// the senders (exact addresses) whose subject contains Subject (any
// subject when empty). At least one sender is required.
type InboxMatch struct {
	Senders []string
	Subject string
}

// matches checks a found mail again: the server's search is a substring
// search, the rule wants the exact address.
func (w InboxMatch) matches(r Summary) bool {
	if !slices.ContainsFunc(w.Senders, func(s string) bool { return strings.EqualFold(r.From.Addr, s) }) {
		return false
	}
	return w.Subject == "" || strings.Contains(strings.ToLower(r.Subject), strings.ToLower(w.Subject))
}

// criteria is the search of the rule: FROM one of the senders (an OR of
// them), the subject as a header search.
func (w InboxMatch) criteria() imap.SearchCriteria {
	var c imap.SearchCriteria
	from := make([]imap.SearchCriteria, 0, len(w.Senders))
	for _, s := range w.Senders {
		from = append(from, imap.SearchCriteria{Header: []imap.SearchCriteriaHeaderField{{Key: "FROM", Value: s}}})
	}
	for len(from) > 1 {
		pair := imap.SearchCriteria{Or: [][2]imap.SearchCriteria{{from[0], from[1]}}}
		from = append([]imap.SearchCriteria{pair}, from[2:]...)
	}
	if len(from) == 1 {
		c = from[0]
	}
	if w.Subject != "" {
		c.Header = append(c.Header, imap.SearchCriteriaHeaderField{Key: "SUBJECT", Value: w.Subject})
	}
	return c
}

// AgentInboxMatch is AgentInbox for a rule of several senders and a subject.
func (m *Manager) AgentInboxMatch(ctx context.Context, user, id string, match InboxMatch, from InboxCursor) (InboxCursor, []Summary, error) {
	if len(match.Senders) == 0 {
		return from, nil, ErrInvalid
	}
	next := from
	rows := []Summary{}
	err := m.withIMAP(ctx, user, id, commandTimeout, func(c *imapclient.Client, s *session) error {
		if _, err := selectFolder(c, s, "INBOX"); err != nil {
			return err
		}
		status, err := c.Status("INBOX", &imap.StatusOptions{UIDValidity: true, UIDNext: true}).Wait()
		if err != nil {
			return err
		}
		if status.UIDValidity == 0 || status.UIDNext == 0 {
			return ErrInvalid
		}
		if from.Validity != status.UIDValidity || from.Next == 0 {
			next = InboxCursor{status.UIDValidity, uint32(status.UIDNext)}
			return nil
		}
		if from.Next >= uint32(status.UIDNext) {
			return nil
		}
		stop := uint32(min(uint64(from.Next)+127, uint64(status.UIDNext)-1))
		criteria := match.criteria()
		criteria.UID = []imap.UIDSet{{{Start: imap.UID(from.Next), Stop: imap.UID(stop)}}}
		hits, err := uidSearch(c, &criteria, true)
		if err != nil {
			return err
		}
		ids := uidsFrom(hits.All, from.Next, 16)
		if len(ids) > 0 {
			messages, err := collect(c.Fetch(uidSet(ids...), &imap.FetchOptions{UID: true, Envelope: true}))
			if err != nil {
				return err
			}
			for _, msg := range messages {
				r := summaryOf(msg)
				if r.UID >= from.Next && r.UID <= stop && match.matches(r) && (r.MessageID != "" || !r.Date.IsZero()) {
					rows = append(rows, r)
				}
			}
			if len(ids) == 16 {
				stop = ids[len(ids)-1]
			}
		}
		next.Next = stop + 1
		return nil
	})
	return next, rows, err
}
