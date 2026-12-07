package api

import (
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// Recurring tasks (PLAN 44, Runde 3), triggers from Home Assistant and the
// agent's own initiative on notifications of the NAS. All of them start a
// chat of their own, with the rights of the account they belong to.

// agentLocation is the time zone of the NAS as set now. Go keeps the zone
// it found when titand started; tasks, reminders and the morning report
// would otherwise run on the old one until a restart.
func (s *Server) agentLocation() *time.Location {
	env := s.agentEnv()
	if env.settings != nil {
		if zone, err := time.LoadLocation(env.settings.CurrentTimezone()); err == nil {
			return zone
		}
	}
	return time.Local
}

func (s *Server) firstOwner() string {
	env := s.agentEnv()
	for _, u := range env.users.List() {
		if u.Role == auth.RoleOwner && !u.Disabled {
			return u.Name
		}
	}
	return ""
}
