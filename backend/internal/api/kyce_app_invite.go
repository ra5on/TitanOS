package api

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/tmail"
)

// calendar_invite (Kyce app, owner 07.12.2026 "alles kann Kyce"): invite
// someone to an appointment of an own calendar, or cancel the invitation,
// as a mail with the appointment (termin.ics) from a mailbox of the person.
// Until now only a job of the personal Agent (personal_pim_invite.go); the
// planning is the same, so both send the identical mail.

type kyceInviteArgs struct {
	Account    string `json:"account"`
	To         string `json:"to"`
	Collection string `json:"collection"`
	Object     string `json:"object"`
	Occurrence string `json:"occurrence,omitempty"`
	Cancel     bool   `json:"cancel,omitempty"`
}

func (a kyceInviteArgs) request() pa.Request {
	tool := "calendar.invite"
	if a.Cancel {
		tool = "calendar.cancelInvite"
	}
	args, _ := json.Marshal(map[string]string{"account": a.Account, "to": a.To})
	ref := map[string]string{"collection": a.Collection, "object": a.Object}
	if a.Occurrence != "" {
		ref["occurrence"] = a.Occurrence
	}
	return pa.Request{Tool: tool, Args: args, Sources: []pa.Source{{Kind: "calendar", Ref: ref}}}
}

func (s *Server) kyceInviteModelTool(u auth.User) *personalModelTool {
	if s.opts.Mail == nil || !s.agentMailFor(u.Name) {
		return nil
	}
	str := func(d string) map[string]any {
		return map[string]any{"type": "string", "maxLength": 512, "description": d}
	}
	parse := func(raw json.RawMessage) (kyceInviteArgs, error) {
		var a kyceInviteArgs
		if json.Unmarshal(raw, &a) != nil || a.Account == "" || a.To == "" || a.Collection == "" || a.Object == "" {
			return a, errors.New("account, to, collection and object are needed")
		}
		return a, nil
	}
	return &personalModelTool{Name: "calendar_invite", Cap: "calendar.invite", Area: "calendar", Change: true,
		Description: "Invite one person to an appointment of an own calendar (or cancel the invitation with cancel): a mail with the appointment from a mailbox of the person. collection and object from calendar_list.",
		Params: schema(map[string]any{
			"account": str("Sending mailbox (id from mail_folders)."), "to": str("Address of the person to invite."),
			"collection": str("Calendar of the appointment."), "object": str("The appointment."),
			"occurrence": str("Only for one date of a series."),
			"cancel":     map[string]any{"type": "boolean", "description": "Cancel the invitation instead."},
		}, "account", "to", "collection", "object"),
		plan: func(ctx context.Context, u auth.User, _ string, raw json.RawMessage) (personalPlanned, error) {
			a, err := parse(raw)
			if err != nil {
				return personalPlanned{}, err
			}
			if kyceCall(ctx) && s.kyceChoice(u, "mail", kyceActSend) == "never" {
				return personalPlanned{}, errKyceDenied
			}
			p, _, _, err := s.invitePlan(ctx, u, a.request())
			if err != nil {
				return personalPlanned{}, err
			}
			args, _ := json.Marshal(a)
			return personalPlanned{Summary: p.Title + "\n" + p.Text, Args: args, Always: true}, nil
		},
		do: func(ctx context.Context, u auth.User, planned personalPlanned) (string, error) {
			a, err := parse(planned.Args)
			if err != nil {
				return "", err
			}
			_, id, msg, err := s.invitePlan(ctx, u, a.request())
			if err != nil {
				return "", err
			}
			// The caller checked rights and the approved plan just before.
			msg.Authorize = nil
			if _, err := s.opts.Mail.Send(ctx, u.Name, id, msg); err != nil {
				if errors.Is(err, tmail.ErrSMTPUnconfirmed) {
					err = errMailUnconfirmed
				}
				return "", err
			}
			if a.Cancel {
				return "Absage gesendet an " + a.To, nil
			}
			return "Einladung gesendet an " + a.To, nil
		}}
}
