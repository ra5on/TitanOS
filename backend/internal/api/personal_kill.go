package api

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.83 (AP K.5): the emergency stop ("Not-Aus") of an account's Agent.
//
// POST /api/v1/personal-agent/kill (the person's web session, or an API
// token of the account with system:write; never the Agent itself, MCP or
// Home Assistant) at once:
//   - cancels every running and queued job of the account (chats and
//     runs; a run ends "cancelled") and the contexts of the answers being
//     prepared right now (personalWatch's cancel, no waiting for its tick);
//     an external write already begun ends as before (executing fence);
//   - pauses every task and every monitoring rule that was not paused and
//     remembers which (Settings.Kill);
//   - sets "Alle pausieren" (Settings.Paused): the broker refuses claim,
//     prepare and apply (personalClaim, personalStep, personalFence) – an
//     older titand stays paused too;
//   - leaves open approvals visible, but none can be approved or run
//     (personalApprovalsHalted; 409 agent_approval_paused).
//
// Nothing starts again by itself. POST …/kill/resume (web session only)
// lifts the stop; with {"all":true} it also continues the tasks and rules
// the stop paused (never those the person had paused before). Otherwise
// they stay paused until the person continues them one by one. The stop
// is one write of the account file when it is pressed, nothing cyclic.

var errPersonalKilled = errors.New("personal agent emergency stop is on")

// personalKilled: the emergency stop is on.
func personalKilled(a *personalAccount) bool { return a.Settings.Kill != nil }

// personalNotByAgent refuses requests titand makes in the name of an
// account (the Agent's catalog calls, Home Assistant): the emergency stop
// belongs to the person and her API tokens (K.6).
func personalNotByAgent(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, agent := r.Context().Value(inProcessIdentity{}).(string); agent {
			writeError(w, http.StatusForbidden, "browser_session_required", "this needs a web session or an API token")
			return
		}
		next(w, r)
	}
}

// personalKillView is the answer of the two routes.
type personalKillView struct {
	Kill      *pa.KillState `json:"kill,omitempty"`
	Paused    bool          `json:"paused"`
	Cancelled int           `json:"cancelled"`
	Tasks     int           `json:"tasks"`
	Rules     int           `json:"rules"`
}

func (s *Server) personalKillRoute(w http.ResponseWriter, r *http.Request) {
	by := "browser"
	if _, token := r.Context().Value(apiTokenIdentity{}).(string); token {
		by = "api"
	}
	out, err := s.personalKill(currentUser(r), by)
	personalRespond(w, out, err)
}

// personalKill is the emergency stop of one account.
func (s *Server) personalKill(u auth.User, by string) (personalKillView, error) {
	var out personalKillView
	err := s.personalTxn(u, true, func(a *personalAccount) error {
		now := s.personalNow().UTC()
		k := a.Settings.Kill
		if k == nil {
			k = &pa.KillState{At: now, By: by, WasPaused: a.Settings.Paused}
			for i := range a.Tasks {
				if !a.Tasks[i].Paused {
					a.Tasks[i].Paused = true
					k.Tasks = append(k.Tasks, a.Tasks[i].ID)
				}
			}
			for i := range a.MonitorRules {
				if !a.MonitorRules[i].Paused {
					a.MonitorRules[i].Paused = true
					a.MonitorRules[i].Updated = now
					k.Rules = append(k.Rules, a.MonitorRules[i].ID)
				}
			}
			a.Settings.Kill = k
		}
		a.Settings.Paused = true
		for i := range a.Jobs {
			j := &a.Jobs[i]
			if j.Status == "running" || j.Status == "planned" {
				personalCancelJob(j, a.Plans[j.ID])
				out.Cancelled++
			}
		}
		out.Kill, out.Paused, out.Tasks, out.Rules = k, true, len(k.Tasks), len(k.Rules)
		a.auditOut = append(a.auditOut, personalAuditLine{Trigger: by, Event: personalAuditEventKill, Decision: personalAuditBlocked,
			Summary: "Not-Aus: " + strconv.Itoa(out.Cancelled) + " Aufträge abgebrochen, " + strconv.Itoa(len(k.Tasks)) + " Aufgaben und " +
				strconv.Itoa(len(k.Rules)) + " Regeln pausiert / emergency stop"})
		return nil
	})
	// The answers being prepared now stop at once (their job is cancelled
	// already, their finish finds it so); the reply voice too – also when
	// the stop could not be saved (storage full or missing): an emergency
	// stop never leaves a run going.
	s.cancelPersonalRuns(u.Name, nil)
	s.stopPersonalReplyRuns(u.Name)
	if err != nil {
		return out, err
	}
	_ = s.personalAuditFlush(true)
	return out, nil
}

// personalKillResume is POST /api/v1/personal-agent/kill/resume.
func (s *Server) personalKillResume(w http.ResponseWriter, r *http.Request) {
	var body struct {
		All bool `json:"all"`
	}
	if r.ContentLength != 0 && !readPersonalJSON(w, r, &body) {
		return
	}
	u := currentUser(r)
	var out personalKillView
	err := s.personalTxn(u, true, func(a *personalAccount) error {
		k := a.Settings.Kill
		if k == nil {
			out.Paused = a.Settings.Paused
			return nil
		}
		a.Settings.Kill = nil
		a.Settings.Paused = k.WasPaused
		now := s.personalNow().UTC()
		if body.All {
			for i := range a.Tasks {
				if a.Tasks[i].Paused && slices.Contains(k.Tasks, a.Tasks[i].ID) {
					a.Tasks[i].Paused = false
					out.Tasks++
				}
			}
			for i := range a.MonitorRules {
				if a.MonitorRules[i].Paused && slices.Contains(k.Rules, a.MonitorRules[i].ID) {
					a.MonitorRules[i].Paused = false
					a.MonitorRules[i].Updated = now
					out.Rules++
				}
			}
		}
		out.Paused = a.Settings.Paused
		summary := "Not-Aus aufgehoben, Aufgaben und Regeln bleiben pausiert / emergency stop lifted"
		if body.All {
			summary = "Not-Aus aufgehoben, alles fortgesetzt: " + strconv.Itoa(out.Tasks) + " Aufgaben, " + strconv.Itoa(out.Rules) + " Regeln / lifted, all continued"
		}
		a.auditOut = append(a.auditOut, personalAuditLine{Trigger: "browser", Event: personalAuditEventResume, Summary: summary})
		return nil
	})
	personalRespond(w, out, err)
}
