package api

import (
	"net/http"

	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// accountData is what deleting an account takes along of T-Mail (1.05) and
// of T-Kalender, Kontakte and Erinnerungen (1.11, 1.13): the delete dialog
// names it before. Until 1.91 this was /users/{name}/agent-data, with the
// counts of the personal Agent; 1.92 has no such Agent.
type accountData struct {
	// MailAccounts are the account's mailboxes (from the settings in RAM).
	MailAccounts int `json:"mailAccounts"`
	// CalendarEvents, Contacts and Reminders are left out while they cannot
	// be counted (no data volume, the account's folder on another volume),
	// and CalendarUnknown says so: never 0 for data that is not known.
	CalendarEvents  *int `json:"calendarEvents,omitempty"`
	Contacts        *int `json:"contacts,omitempty"`
	Reminders       *int `json:"reminders,omitempty"`
	CalendarUnknown bool `json:"calendarUnknown,omitempty"`
}

func (s *Server) accountDataOf(name string) accountData {
	out := accountData{}
	if s.opts.Mail != nil {
		out.MailAccounts = s.opts.Mail.MailboxCount(name)
	}
	if s.opts.PIM != nil {
		events, contacts, err := s.opts.PIM.Counts(name)
		reminders, terr := s.opts.PIM.CountTasks(name)
		if err == nil && terr == nil {
			out.CalendarEvents, out.Contacts, out.Reminders = &events, &contacts, &reminders
		} else {
			out.CalendarUnknown = true
		}
	}
	return out
}

// handleAccountData answers GET /users/{name}/account-data for the question
// before an account is deleted.
func (s *Server) handleAccountData(w http.ResponseWriter, r *http.Request) {
	actor := currentUser(r)
	target, ok := s.opts.Users.Get(r.PathValue("name"))
	if !ok {
		writeAccountError(w, auth.ErrNotFound)
		return
	}
	if !mayManage(actor, target.Role) {
		writeError(w, http.StatusForbidden, "forbidden", "owners are only managed by owners")
		return
	}
	writeJSON(w, http.StatusOK, s.accountDataOf(target.Name))
}
