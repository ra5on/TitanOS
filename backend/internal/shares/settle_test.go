package shares

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// 1.80: Settle returns only after a round of Apply that began after the
// call (a round under way may still have had the old state), and gives up
// at its deadline.
func TestSettleWaitsForAFreshRound(t *testing.T) {
	m := &Manager{kick: make(chan struct{}, 1)}
	var rounds atomic.Int32
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-m.kick:
				time.Sleep(20 * time.Millisecond) // the round's work
				m.markApplied(0)
				rounds.Add(1)
			}
		}
	}()
	if !m.Settle(context.Background(), 5*time.Second) {
		t.Fatal("not settled")
	}
	if n := rounds.Load(); n < 2 {
		t.Fatalf("settled after %d rounds", n)
	}
	// Nothing applies: false at the deadline.
	idle := &Manager{kick: make(chan struct{}, 1)}
	begin := time.Now()
	if idle.Settle(context.Background(), 200*time.Millisecond) {
		t.Fatal("settled without a round")
	}
	if time.Since(begin) > 2*time.Second {
		t.Fatal("waited past the deadline")
	}
	if !(&Manager{Disabled: true}).Settle(context.Background(), time.Millisecond) {
		t.Fatal("a disabled manager has nothing to wait for")
	}
}
