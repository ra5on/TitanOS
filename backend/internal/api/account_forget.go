package api

import (
	"context"
	"log/slog"

	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// forgetAccount removes what this NAS keeps of an account that is gone:
// deleted here, deleted or made anew on another node of the cluster, or an
// earlier one whose name a new account takes now. A new account inherits
// nothing (docs/rules/ACCOUNTS-ACCESS.md). Whatever a feature keeps by the
// name of an account has its line here and only here, so that the ways an
// account goes cannot differ.
//
// It runs before the answer: most features remove by name, and a removal
// still running after an account of the same name was made could take its
// first entries along. Only the end of the remote views, which can take
// seconds, runs behind it.
func (s *Server) forgetAccount(u auth.User) {
	name := u.Name
	s.sessionStore().DeleteUser(name, "")
	if err := s.tokens.RemoveUser(name); err != nil {
		slog.Error("remove API tokens of the removed account", "user", name, "err", err)
	}
	s.davArea().forgetWebDAV(name)
	s.goJob(func(context.Context) { s.viewerArea().viewerForgetUser(name) })
	s.nvrArea().nvrForgetUser(name)
	s.kyceForget(u)
	// T-Mail: connections end, settings, passwords and the address book go.
	s.mailForgetUser(name)
	// T-Kalender, Kontakte, Notizen and the paired devices.
	s.pimForgetUser(name)
	s.prefs.forget(name)
	s.opts.Notify.ForgetPersonal(name)
	s.opts.Notify.ForgetBell(name)
	if s.opts.WebPush != nil {
		if err := s.opts.WebPush.ForgetUser(name); err != nil {
			slog.Error("remove push devices of the removed account", "user", name, "err", err)
		}
	}
	if err := s.opts.Shares.ForgetUser(name); err != nil {
		slog.Error("remove account from shares", "user", name, "err", err)
	}
}
