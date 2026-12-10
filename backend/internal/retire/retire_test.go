package retire

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

func TestRunnerWaitsForSettledAndGrace(t *testing.T) {
	store := config.Open(t.TempDir())
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	settled, runs, fail := false, 0, true
	r := &Runner{Store: store, Settled: func() bool { return settled }, Now: func() time.Time { return now },
		Steps: []Step{{Name: "x", Do: func(context.Context) error {
			runs++
			if fail {
				return errors.New("not yet")
			}
			return nil
		}}}}
	ctx := context.Background()
	if r.Once(ctx) || runs != 0 {
		t.Fatal("ran while on trial")
	}
	settled = true
	if r.Once(ctx) || runs != 0 {
		t.Fatal("ran at once after settling")
	}
	now = now.Add(Grace - time.Minute)
	if r.Once(ctx) || runs != 0 {
		t.Fatal("ran inside the grace")
	}
	now = now.Add(2 * time.Minute)
	if r.Once(ctx) || runs != 1 {
		t.Fatalf("failed step reported done (runs %d)", runs)
	}
	fail = false
	if !r.Once(ctx) || runs != 2 {
		t.Fatalf("step not done (runs %d)", runs)
	}
	if !r.Once(ctx) || runs != 2 {
		t.Fatal("done step ran again")
	}
}
