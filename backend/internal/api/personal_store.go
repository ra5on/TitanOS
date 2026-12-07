package api

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/nettest"
)

type personalRuntime struct {
	localModel *agent.Ollama // shared loopback connection; model preference remains per account
	// modelTests are the stored self-tests per model (nil: not read yet),
	// guarded by modelHealthMu; metrics the counts not written yet (1.83).
	// clock is the time of the schedules' proposals, previews and
	// approvals; nil is the real clock (tests move it past midnight).
	clock func() time.Time

	web    *personalWebSettings    // guarded by personalWebMu (1.45)
	tuning *personalTuningSettings // guarded by personalTuningMu (1.54)
	// Tests replace the measurements of the network (1.50); nil is real.
	ping  func(context.Context, string) (nettest.Ping, error)
	speed func(context.Context, string, func(string)) (nettest.Speed, error)
	// The last speed test on the NAS and the least time to the next
	// (zero: personalSpeedGap; tests set their own).
	speedMu   sync.Mutex
	speedLast *personalSpeedLast
	speedGap  time.Duration
	facts     *personalFactsBase // weather and football services (1.54); nil is real
}

func (s *Server) personalNow() time.Time {
	if s.personal.clock != nil {
		return s.personal.clock()
	}
	return time.Now()
}

var errPersonalDenied = errors.New("personal agent permission denied")
