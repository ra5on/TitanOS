package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/notify"
)

// Approvals of Kyce (owner 07.12.2026: titand enforces them). A change
// that needs the person runs only with an approval the person gave in
// TitanOS itself, signed in as themselves: the run asks and waits
// (kyceBox.approve), never approves. One approval is one change:
// bound to account, tool, summary and arguments, used once, and gone after
// kyceApprovalTTL. They live in RAM: a restart of titand asks again.

const (
	kyceApprovalTTL     = 15 * time.Minute
	kyceApprovalPending = 50 // per account
)

type kyceApproval struct {
	ID      string `json:"id"`
	Account string `json:"-"`
	Tool    string `json:"tool"`
	// By is who asks: "kyce" or "nod" (1.98, an account's Nod over MCP).
	By      string          `json:"by"`
	Summary string          `json:"summary"`
	Args    json.RawMessage `json:"-"`
	State   string          `json:"state"` // pending, approved, denied
	Created time.Time       `json:"created"`
	Expires time.Time       `json:"expires"`
	// Nod (2.03, nod_approvals.go): the call is bound to the tool and its
	// arguments in canonical form (key), and TitanOS runs it itself once
	// the person decides (run); done is closed when result is there.
	key    string
	run    func(context.Context) nodOutcome
	done   chan struct{}
	result *nodOutcome
}

func (s *Server) kyceApprovalsPrune(now time.Time) {
	for id, a := range s.kyceAppSt.approvals {
		if now.After(a.Expires) {
			delete(s.kyceAppSt.approvals, id)
		}
	}
}

// kyceApprovalAsk records a pending approval for a planned change and tells
// the devices of the account. An open one for the same change is reused.
func (s *Server) kyceApprovalAsk(u auth.User, tool, summary string, args json.RawMessage) (kyceApproval, bool) {
	return s.approvalAsk(u, "kyce", tool, summary, args)
}

// approvalAsk is kyceApprovalAsk for an agent: kyce or nod.
func (s *Server) approvalAsk(u auth.User, by, tool, summary string, args json.RawMessage) (kyceApproval, bool) {
	st := &s.kyceAppSt
	now := time.Now()
	st.mu.Lock()
	if st.approvals == nil {
		st.approvals = map[string]*kyceApproval{}
	}
	s.kyceApprovalsPrune(now)
	open := 0
	for _, a := range st.approvals {
		if a.Account != u.Name || a.State == "denied" || a.State != "pending" && by != nodAgent {
			continue
		}
		// The same change asked again: its open card, or for Nod also its
		// approval given meanwhile (1.98: Nod repeats a call that waited;
		// Kyce waits for the decision itself and asks pending ones only).
		if a.By == by && a.Tool == tool && a.Summary == summary && sameJSON(a.Args, args) {
			v := *a
			st.mu.Unlock()
			return v, true
		}
		if a.State == "pending" {
			open++
		}
	}
	if open >= kyceApprovalPending {
		st.mu.Unlock()
		return kyceApproval{}, false
	}
	b := make([]byte, 16)
	rand.Read(b)
	a := &kyceApproval{ID: hex.EncodeToString(b), Account: u.Name, By: by, Tool: tool, Summary: summary, Args: args, State: "pending", Created: now, Expires: now.Add(kyceApprovalTTL)}
	st.approvals[a.ID] = a
	v := *a
	st.mu.Unlock()
	if s.opts.Notify != nil {
		if by == nodAgent {
			// 1.98: the card opens wherever TitanOS is (ApprovalCards).
			s.opts.Notify.NotifyTo(notify.Info, "nod", "Nod fragt: "+personalLimitText(summary, 300), []notify.Target{{User: u.Name, Push: true}}, false, notify.About{Ref: "nod-approval-" + v.ID, Link: "/?approval=" + v.ID})
		} else {
			s.opts.Notify.NotifyTo(notify.Info, "kyce", "Kyce: "+personalLimitText(summary, 300), []notify.Target{{User: u.Name, Push: true}}, false, notify.About{Ref: "kyce-approval-" + v.ID, Link: "/settings/kyce?approval=" + v.ID})
		}
	}
	return v, true
}

// kyceApprovalDrop forgets a decided approval (a denial was answered).
func (s *Server) kyceApprovalDrop(id string) {
	st := &s.kyceAppSt
	st.mu.Lock()
	delete(st.approvals, id)
	st.mu.Unlock()
}

// kyceApprovalUse consumes the approval of exactly this change.
func (s *Server) kyceApprovalUse(u auth.User, id, tool, summary string, args json.RawMessage) bool {
	st := &s.kyceAppSt
	st.mu.Lock()
	defer st.mu.Unlock()
	s.kyceApprovalsPrune(time.Now())
	a := st.approvals[id]
	if a == nil || a.Account != u.Name || a.State != "approved" || a.Tool != tool || a.Summary != summary || !sameJSON(a.Args, args) {
		return false
	}
	delete(st.approvals, id)
	return true
}

// kyceApprovalsMine is GET /api/v1/kyce-app/approvals: the open approvals
// of the signed-in person, newest first.
func (s *Server) kyceApprovalsMine(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	st := &s.kyceAppSt
	st.mu.Lock()
	s.kyceApprovalsPrune(time.Now())
	out := []kyceApproval{}
	for _, a := range st.approvals {
		if a.Account == u.Name && a.State == "pending" {
			out = append(out, *a)
		}
	}
	st.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	writeJSON(w, http.StatusOK, map[string]any{"approvals": out})
}

// kyceApprovalDecide is POST /api/v1/kyce-app/approvals/{id} with
// {"approve": true|false}: only the person of the account decides.
func (s *Server) kyceApprovalDecide(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var in struct {
		Approve bool `json:"approve"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	st := &s.kyceAppSt
	st.mu.Lock()
	s.kyceApprovalsPrune(time.Now())
	a := st.approvals[r.PathValue("id")]
	if a == nil || a.Account != u.Name || a.State != "pending" {
		st.mu.Unlock()
		writeError(w, http.StatusNotFound, "not_found", "no such open approval")
		return
	}
	a.State = "denied"
	if in.Approve {
		a.State = "approved"
	}
	v := *a
	st.mu.Unlock()
	s.kyceOnApproval(u.Name, v.ID, in.Approve)
	s.nodApprovalDecided(v.ID, in.Approve)
	writeJSON(w, http.StatusOK, v)
}
