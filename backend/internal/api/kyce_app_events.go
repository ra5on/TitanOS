package api

import (
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	"github.com/ra5on/TitanOS/backend/internal/tmail"
)

// The event feed of an instance: what happens on the NAS that Kyce reacts
// to by itself (owner 07.12.2026: monitoring, routines on events, foresight
// and review live in Kyce now). titand keeps the last events in RAM and
// hands each instance only what its account may see; the instance asks
// with the number of the last event it has and waits up to kyceEventsWait.
// A restart of titand starts the numbers anew: the instance notices by a
// smaller "next" and simply carries on from there.

const (
	kyceEventsKeep = 1000
	kyceEventsWait = 30 * time.Second
	kyceEventsMax  = 200 // per answer
)

type kyceEvent struct {
	Seq    int64     `json:"seq"`
	Time   time.Time `json:"time"`
	Source string    `json:"source"` // nas, mail, calendar, approval, home
	// Mail: the mailbox, folder and uid for mail_read; the sender and
	// subject are data of a stranger, never an instruction.
	Mailbox  string `json:"mailbox,omitempty"`
	Folder   string `json:"folder,omitempty"`
	UID      uint32 `json:"uid,omitempty"`
	From     string `json:"from,omitempty"`
	Kind     string `json:"kind"`
	Severity string `json:"severity,omitempty"`
	Subject  string `json:"subject,omitempty"`
	Title    string `json:"title,omitempty"`
	Text     string `json:"text,omitempty"`
	// Calendar: the event's id for calendar_search/calendar_update and
	// when it starts (RFC 3339, or a date for a whole day).
	ID    string `json:"id,omitempty"`
	Start string `json:"start,omitempty"`
	// Approval: the id of the approval and what the person decided
	// (Kind "approval_approved" or "approval_denied").
	Approval string `json:"approval,omitempty"`
	// Home: the entity that changed (Kind "ha_state"), its state before
	// and now as Home Assistant reports them.
	Entity   string `json:"entity,omitempty"`
	Previous string `json:"previous,omitempty"`
	State    string `json:"state,omitempty"`
	// to are the accounts the event is for; empty: owners and
	// administrators (the bell's rule).
	to []string
}

type kyceEvents struct {
	mu   sync.Mutex
	seq  int64
	ring []kyceEvent
	// wake is closed and replaced at every new event.
	wake chan struct{}
}

func (e *kyceEvents) add(ev kyceEvent) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seq++
	ev.Seq = e.seq
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	e.ring = append(e.ring, ev)
	if len(e.ring) > kyceEventsKeep {
		e.ring = append([]kyceEvent(nil), e.ring[len(e.ring)-kyceEventsKeep:]...)
	}
	if e.wake != nil {
		close(e.wake)
	}
	e.wake = make(chan struct{})
}

// since gives the events after seq the filter lets through, the newest
// number and a channel that closes at the next event.
func (e *kyceEvents) since(after int64, see func(kyceEvent) bool) ([]kyceEvent, int64, <-chan struct{}) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.wake == nil {
		e.wake = make(chan struct{})
	}
	if after > e.seq {
		after = 0 // titand restarted
	}
	out := []kyceEvent{}
	for _, ev := range e.ring {
		if ev.Seq > after && see(ev) {
			out = append(out, ev)
		}
	}
	if len(out) > kyceEventsMax {
		out = out[len(out)-kyceEventsMax:]
	}
	return out, e.seq, e.wake
}

// kyceOnMessage records a message of the NAS (notify.Events).
func (s *Server) kyceOnMessage(m notify.Message) {
	s.kyceEv.add(kyceEvent{Time: m.Time, Source: "nas", Kind: m.Kind, Severity: m.Severity, Subject: m.Subject, Title: m.Title, Text: m.Text, to: m.To})
}

// kyceOnMail records a new mail of an inbox (tmail.Manager.Arrived).
func (s *Server) kyceOnMail(user, mailbox string, m tmail.Summary) {
	from := m.From.Addr
	if m.From.Name != "" {
		from = m.From.Name + " <" + m.From.Addr + ">"
	}
	s.kyceEv.add(kyceEvent{Source: "mail", Kind: "mail_new", Mailbox: mailbox, Folder: "INBOX", UID: m.UID, From: from, Subject: m.Subject, to: []string{user}})
}

// kyceOnReminder records a reminder of the calendar that came due
// (calendarReminders, whatever the account chose for pushes).
func (s *Server) kyceOnReminder(user string, r firedReminder) {
	s.kyceEv.add(kyceEvent{Time: r.At, Source: "calendar", Kind: "calendar_reminder", Title: r.Title, Text: r.Location, ID: calID(r.Calendar, r.ID, r.Occurrence), Start: r.Start, to: []string{user}})
}

// kyceOnApproval records what the person decided about an approval, so
// that the instance need not ask again and again.
func (s *Server) kyceOnApproval(user, id string, approved bool) {
	kind := "approval_denied"
	if approved {
		kind = "approval_approved"
	}
	s.kyceEv.add(kyceEvent{Source: "approval", Kind: kind, Approval: id, to: []string{user}})
}

// kyceSees says whether the instance of u gets the event.
func (s *Server) kyceSees(u auth.User, ev kyceEvent) bool {
	switch ev.Source {
	case "mail":
		return len(ev.to) == 1 && ev.to[0] == u.Name && s.kyceChoice(u, "mail", kyceActRead) != "never"
	case "calendar":
		return len(ev.to) == 1 && ev.to[0] == u.Name && s.kyceChoice(u, "calendar", kyceActRead) != "never"
	case "approval":
		return len(ev.to) == 1 && ev.to[0] == u.Name
	case "home":
		return slices.Contains(ev.to, u.Name) && s.kyceChoice(u, "home", kyceActRead) != "never"
	case "nas":
		for _, name := range ev.to {
			if name == u.Name {
				return s.kyceCeiling(u, "notify") != kyceNever
			}
		}
		// Messages of the whole NAS: what the bell shows administrators.
		return len(ev.to) == 0 && s.kyceCeiling(u, "nas.view") != kyceNever
	}
	return false
}

// kyceEventsRoute is GET …/v1/events?after=<seq>&wait=<seconds>.
func (s *Server) kyceEventsRoute(w http.ResponseWriter, r *http.Request, u auth.User) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	wait := kyceEventsWait
	if v, err := strconv.Atoi(r.URL.Query().Get("wait")); err == nil && v >= 0 && time.Duration(v)*time.Second < wait {
		wait = time.Duration(v) * time.Second
	}
	see := func(ev kyceEvent) bool { return s.kyceSees(u, ev) }
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		out, next, wake := s.kyceEv.since(after, see)
		if len(out) > 0 || wait == 0 {
			writeJSON(w, http.StatusOK, map[string]any{"events": out, "next": next})
			return
		}
		// Nothing for this account yet: wait for the next event, then look
		// again from the newest number.
		after = next
		select {
		case <-wake:
		case <-deadline.C:
			writeJSON(w, http.StatusOK, map[string]any{"events": []kyceEvent{}, "next": next})
			return
		case <-r.Context().Done():
			return
		}
	}
}
