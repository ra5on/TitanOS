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

// 1.98: a step for a feature that came back is noted as done at once, even
// on trial, so that 1.92–1.97 after a fall-back skip it (their runner reads
// the same file and does only what is not done).
func TestRunnerNotesKeptStepsAtOnce(t *testing.T) {
	store := config.Open(t.TempDir())
	if err := store.WriteJSON(stateFile, state{Done: []string{"agent"}}); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Store: store, Settled: func() bool { return false }, Kept: []string{"nod"},
		Steps: []Step{{Name: "kyce-app", Do: func(context.Context) error { return nil }}}}
	r.Once(context.Background())
	var st state
	if err := store.ReadJSON(stateFile, &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Done) != 2 || st.Done[0] != "agent" || st.Done[1] != "nod" {
		t.Fatalf("done: %v", st.Done)
	}
	// A runner of 1.97 with its step "nod" leaves the Nod alone.
	ran := false
	old := &Runner{Store: store, Settled: func() bool { return true }, Now: func() time.Time { return time.Now().Add(30 * 24 * time.Hour) },
		Steps: []Step{{Name: "nod", Do: func(context.Context) error { ran = true; return nil }}}}
	if !old.Once(context.Background()) || ran {
		t.Fatalf("the old step ran (%v)", ran)
	}
}
