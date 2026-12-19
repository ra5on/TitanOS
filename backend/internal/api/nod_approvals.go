package api

// Asking for Nod (2.03, owner 11.12.2026: "Das Modell … konnten die
// Berechtigung nicht akzeptieren, also greifen die nicht richtig"). Until
// 2.02 a call that asked waited 40 seconds and then answered "Wartet auf
// Bestätigung"; the approval was bound to the exact summary and
// arguments, and the call ran only when the model repeated it with the
// very same arguments – which models rarely do: they reorder fields, add
// default values or do not repeat at all, so every repeat opened a new
// card and nothing ever ran.
//
// Now:
//   - the approval is bound to the tool and its arguments in canonical
//     form (sorted, trimmed, empty and default values left out; for a
//     change the arguments as planned), never to the wording;
//   - TitanOS runs the action itself as soon as the person confirms (rights
//     checked again, a change planned again and compared), whether or not
//     a call still waits; the waiting call, an equivalent later call or the
//     tool pending_result gets the result;
//   - a call waits up to nodApprovalWait (4 minutes, below the 5 minutes
//     after which Nod's HTTP client gives up on the answer's headers), so
//     usually the first call already returns the result.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// nodOutcome is what a call of Nod answers: text, or an error with status.
type nodOutcome struct {
	Text   string
	Status int
	Err    error
}

func (o nodOutcome) values() (string, int, error) { return o.Text, o.Status, o.Err }

// nodRunTimeout bounds the run of an approved action.
const nodRunTimeout = 2 * time.Minute

// nodCanonical is the canonical form of a call's arguments: keys sorted,
// strings trimmed, null, false, "", 0, [] and {} and values equal to the
// schema's default left out at the top (an omitted field means its zero or
// default value), nested objects the same without the defaults.
func nodCanonical(params map[string]any, args json.RawMessage) string {
	var v any
	if json.Unmarshal(args, &v) != nil {
		return strings.TrimSpace(string(args))
	}
	props, _ := params["properties"].(map[string]any)
	v = nodCanon(v, props)
	if v == nil {
		v = map[string]any{}
	}
	out, _ := json.Marshal(v)
	return string(out)
}

func nodCanon(v any, props map[string]any) any {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case []any:
		out := make([]any, 0, len(x))
		for _, e := range x {
			out = append(out, nodCanon(e, nil))
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			e = nodCanon(e, nil)
			if p, ok := props[k].(map[string]any); ok {
				if d, ok := p["default"]; ok && reflect.DeepEqual(nodCanon(d, nil), e) {
					continue
				}
			}
			if nodEmpty(e) {
				continue
			}
			out[k] = e
		}
		return out
	}
	return v
}

func nodEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case string:
		return x == ""
	case float64:
		return x == 0
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// nodPendingText is the answer while the person has not decided yet. Not
// an error: Nod hands errors to the model as a failed tool.
func nodPendingText(tool string) string {
	return "Wartet auf Bestätigung: Die Person wurde in TitanOS gefragt (Mitteilung und Karte „Nod fragt“). Noch nichts ausgeführt. " +
		"Sobald sie bestätigt, führt TitanOS die Aktion selbst aus. Danach " + tool + " mit denselben Argumenten erneut aufrufen oder pending_result aufrufen; das liefert das Ergebnis. " +
		"Die Person nicht bitten, Einstellungen zu ändern; ihr nur sagen, dass sie in TitanOS bestätigen muss.\n" +
		"Waiting for the person to confirm in TitanOS. Nothing ran yet; TitanOS runs it itself once they confirm. " +
		"Call this tool again with the same arguments after they confirmed (or call pending_result); do not ask them to change settings."
}

// nodAsk asks the person for a call of the account's Nod and waits up to
// nodApprovalWait: the result of the run once approved, the refusal once
// declined, else the pending text. An equivalent open or answered call
// (same tool, same key) is reused instead of a new card.
func (s *Server) nodAsk(ctx context.Context, u auth.User, tool, summary, key string, args json.RawMessage, run func(context.Context) nodOutcome) (string, int, error) {
	a, ok := s.nodApprovalAsk(u, tool, summary, key, args, run)
	if !ok {
		return "", http.StatusTooManyRequests, toolcatalog.Errorf("Fehler: Zu viele offene Bestätigungen; die Person muss erst die anderen in TitanOS entscheiden. / Too many open approvals.")
	}
	timer := time.NewTimer(nodApprovalWait)
	defer timer.Stop()
	select {
	case <-a.done:
		if out, ok := s.nodApprovalTake(a.ID); ok {
			return out.values()
		}
		// Another call took it at the same moment: that one answers.
		return nodPendingText(tool), http.StatusAccepted, nil
	case <-timer.C:
	case <-ctx.Done():
	}
	return nodPendingText(tool), http.StatusAccepted, nil
}

// nodApprovalAsk finds the open or answered approval of the same call or
// records a new one and tells the devices of the account.
func (s *Server) nodApprovalAsk(u auth.User, tool, summary, key string, args json.RawMessage, run func(context.Context) nodOutcome) (*kyceApproval, bool) {
	st := &s.kyceAppSt
	now := time.Now()
	st.mu.Lock()
	if st.approvals == nil {
		st.approvals = map[string]*kyceApproval{}
	}
	s.kyceApprovalsPrune(now)
	open := 0
	for _, a := range st.approvals {
		if a.Account != u.Name {
			continue
		}
		if a.By == nodAgent && a.Tool == tool && a.key == key && a.done != nil {
			st.mu.Unlock()
			return a, true
		}
		if a.State == "pending" {
			open++
		}
	}
	if open >= kyceApprovalPending {
		st.mu.Unlock()
		return nil, false
	}
	b := make([]byte, 16)
	rand.Read(b)
	a := &kyceApproval{ID: hex.EncodeToString(b), Account: u.Name, By: nodAgent, Tool: tool, Summary: summary, Args: args,
		State: "pending", Created: now, Expires: now.Add(kyceApprovalTTL), key: key, run: run, done: make(chan struct{})}
	st.approvals[a.ID] = a
	st.mu.Unlock()
	if s.opts.Notify != nil {
		// 1.98: the card opens wherever TitanOS is (ApprovalCards).
		s.opts.Notify.NotifyTo(notify.Info, "nod", "Nod fragt: "+personalLimitText(summary, 300), []notify.Target{{User: u.Name, Push: true}}, false, notify.About{Ref: "nod-approval-" + a.ID, Link: "/?approval=" + a.ID})
	}
	return a, true
}

// nodApprovalDecided runs an approved call of Nod in TitanOS itself, or
// records the refusal; the waiting or a later call gets the outcome.
func (s *Server) nodApprovalDecided(id string, approved bool) {
	st := &s.kyceAppSt
	st.mu.Lock()
	a := st.approvals[id]
	if a == nil || a.By != nodAgent || a.done == nil || a.result != nil {
		st.mu.Unlock()
		return
	}
	run := a.run
	st.mu.Unlock()
	finish := func(out nodOutcome) {
		st.mu.Lock()
		a.result = &out
		// The outcome waits for Nod as long as an approval would.
		a.Expires = time.Now().Add(kyceApprovalTTL)
		a.run = nil
		st.mu.Unlock()
		close(a.done)
	}
	if !approved {
		finish(nodOutcome{Status: http.StatusForbidden, Err: toolcatalog.Errorf("Fehler: Die Person hat das in TitanOS abgelehnt (%s). Nicht erneut versuchen, außer die Person verlangt es. / The person declined.", a.Summary)})
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), nodCallKey{}, true), nodRunTimeout)
		defer cancel()
		finish(run(ctx))
	}()
}

// nodApprovalTake hands out the outcome of a decided call once.
func (s *Server) nodApprovalTake(id string) (nodOutcome, bool) {
	st := &s.kyceAppSt
	st.mu.Lock()
	defer st.mu.Unlock()
	a := st.approvals[id]
	if a == nil || a.result == nil {
		return nodOutcome{}, false
	}
	delete(st.approvals, id)
	return *a.result, true
}

// nodPendingResults is the tool pending_result: the outcomes of the
// account's decided calls (handed out once) and the calls still waiting.
func (s *Server) nodPendingResults(u auth.User) string {
	st := &s.kyceAppSt
	st.mu.Lock()
	s.kyceApprovalsPrune(time.Now())
	type entry struct {
		at   time.Time
		text string
	}
	var done, waiting []entry
	for id, a := range st.approvals {
		if a.Account != u.Name || a.By != nodAgent || a.done == nil {
			continue
		}
		switch {
		case a.result != nil:
			text, _, err := a.result.values()
			if err != nil {
				text = err.Error()
			}
			done = append(done, entry{a.Created, fmt.Sprintf("- %s (%s): %s", a.Tool, a.Summary, text)})
			delete(st.approvals, id)
		case a.State == "approved":
			waiting = append(waiting, entry{a.Created, fmt.Sprintf("- %s (%s): bestätigt, läuft gerade / confirmed, running", a.Tool, a.Summary)})
		default:
			waiting = append(waiting, entry{a.Created, fmt.Sprintf("- %s (%s): wartet auf Bestätigung / waiting for confirmation", a.Tool, a.Summary)})
		}
	}
	st.mu.Unlock()
	order := func(l []entry) []string {
		sort.Slice(l, func(i, j int) bool { return l[i].at.Before(l[j].at) })
		out := make([]string, len(l))
		for i, e := range l {
			out[i] = e.text
		}
		return out
	}
	if len(done) == 0 && len(waiting) == 0 {
		return "Keine bestätigten oder wartenden Aufrufe. / Nothing confirmed or waiting."
	}
	var b strings.Builder
	if len(done) > 0 {
		b.WriteString("Ergebnisse der in TitanOS entschiedenen Aufrufe / Results of the calls decided in TitanOS:\n")
		b.WriteString(strings.Join(order(done), "\n"))
		b.WriteString("\n")
	}
	if len(waiting) > 0 {
		b.WriteString("Noch offen / Still open:\n")
		b.WriteString(strings.Join(order(waiting), "\n"))
	}
	return strings.TrimSpace(b.String())
}
