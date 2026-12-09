package api

// The schedules of Kyce (docs/KYCE-AGENT-SPEC.md "Zeitpläne"): titand looks
// every half minute at the schedules of the accounts (in RAM after the
// first read) and starts what is due as a fresh run without history in a
// chat of its own, "Geplant · Titel". The result comes as a notification.
// A schedule missed while the NAS was off runs once when it is back.

import (
	"context"
	"log/slog"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/kyce"
)

const kyceScheduleTick = 30 * time.Second

// kyceFire starts the run of a schedule now.
// With a project the run happens in a new chat of that project (gone
// meanwhile: in a chat of its own).
func (s *Server) kyceFire(u auth.User, x kyce.Schedule) (kyceStarted, error) {
	project := x.Project
	if project != "" {
		if _, err := s.kyceStore(u).Project(project); err != nil {
			project = ""
		}
	}
	return s.kyceStart(kyceTask{u: u, kind: kyce.KindScheduled, prompt: kyce.ExpandPrompt(x, time.Now(), s.kyceZone()), title: "Geplant · " + x.Title, schedule: x.ID, skills: x.Skills, project: project})
}

func (s *Server) startKyceScheduler() {
	if s.opts.Users == nil {
		return
	}
	// Not a goJob: it runs as long as the server, and jobs are what Close
	// and the tests wait for. The root context ends it.
	go func(ctx context.Context) {
		tick := time.NewTicker(kyceScheduleTick)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				s.kyceScheduleDue(time.Now())
			}
		}
	}(s.ctx)
}

// kyceScheduleDue starts the schedules that are due.
func (s *Server) kyceScheduleDue(now time.Time) {
	if s.kyceApp().Stopped {
		return
	}
	zone := s.kyceZone()
	for _, u := range s.opts.Users.List() {
		if u.Disabled || s.kyceStopped(u) || s.kyceModelsFor(u).Text.Name == "" {
			continue
		}
		store := s.kyceStore(u)
		list, err := store.Schedules()
		if err != nil {
			continue
		}
		for _, x := range list {
			if x.Paused || x.Next.IsZero() || x.Next.After(now) {
				continue
			}
			started, err := s.kyceFire(u, x)
			errText := ""
			if err != nil {
				// Busy or stopped: tried again at the next run time.
				errText = "Konnte nicht starten."
				slog.Info("Kyce schedule not started", "account", u.Name, "schedule", x.ID, "err", err)
			}
			if err := store.NoteFired(x.ID, started.Chat, errText, false, now, zone); err != nil {
				slog.Warn("Kyce schedule not updated", "account", u.Name, "err", err)
			}
		}
	}
}
