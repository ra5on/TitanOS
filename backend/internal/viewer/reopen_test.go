package viewer

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"
)

// within fails the test when nothing arrives in time, so that a deadlock
// ends it.
func within[T any](t *testing.T, what string, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: nothing after 5 s", what)
		panic("unreachable")
	}
}

type opened struct {
	lease *Lease
	err   error
}

func openIn(ctx context.Context, m *Manager, user, app string) <-chan opened {
	c := make(chan opened, 1)
	go func() {
		lease, err := m.Open(ctx, user, app)
		c <- opened{lease, err}
	}()
	return c
}

// The view of an account and app has fixed names: a window that comes back
// while the old container still ends waits for it, or the end would take
// network and policy of the new view away.
func TestReopenWaitsForTheEndOfTheOldView(t *testing.T) {
	engine := newFakeEngine()
	gate := make(chan struct{})
	engine.hold, engine.removing = map[string]chan struct{}{"v1": gate}, make(chan string, 4)
	engine.appAddress = "127.0.0.1" // nothing listens: no wait for a TLS handshake
	m := testManager(t, engine)
	m.Policy = func(origin string) ([]byte, error) { return []byte(origin), nil }
	first, err := m.Open(t.Context(), "anna", "immich")
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	go func() { first.Close(false); close(closed) }()
	within(t, "end of the old view", engine.removing)

	again := openIn(t.Context(), m, "anna", "immich")
	// A window that goes away stops waiting.
	gone, cancel := context.WithCancel(t.Context())
	left := openIn(gone, m, "anna", "immich")
	time.AfterFunc(20*time.Millisecond, cancel)
	if got := within(t, "cancelled window", left); !errors.Is(got.err, context.Canceled) {
		t.Errorf("cancelled window: %v", got.err)
	}
	// Other views start meanwhile: another account, another app.
	for _, other := range [][2]string{{"ben", "immich"}, {"anna", "files"}} {
		got := within(t, "view of "+other[0]+" on "+other[1], openIn(t.Context(), m, other[0], other[1]))
		if got.err != nil {
			t.Fatal(got.err)
		}
		defer got.lease.Close(false)
	}
	select {
	case <-again:
		t.Error("the new view started beside the old one")
		again = openIn(t.Context(), m, "anna", "immich")
	default:
	}
	close(gate)
	within(t, "old view", closed)
	got := within(t, "new view", again)
	if got.err != nil {
		t.Fatal(got.err)
	}

	// The new view has everything the old one had.
	name := m.ContainerName("anna", "immich")
	engine.mu.Lock()
	network, attached := slices.Contains(engine.networks, name), engine.attached[name+"|app1"]
	policy := engine.created[len(engine.created)-1].Policy
	engine.mu.Unlock()
	if !network || !attached {
		t.Errorf("network %v, app on it %v", network, attached)
	}
	if _, err := os.Stat(policy); err != nil {
		t.Errorf("policy: %v", err)
	}
	if err := got.lease.Check(t.Context()); err != nil {
		t.Errorf("new view: %v", err)
	}
	got.lease.Close(false)
}

// Stop returns once every view it means has ended, also those another
// caller is ending already (the profiles are deleted next), and one slow
// container does not hold up the others.
func TestStopWaitsForAllViews(t *testing.T) {
	engine := newFakeEngine()
	gates := map[string]chan struct{}{"v1": make(chan struct{}), "v2": make(chan struct{})}
	engine.hold, engine.removing = gates, make(chan string, 4)
	engine.appAddress = "127.0.0.1" // nothing listens: no wait for a TLS handshake
	m := testManager(t, engine)
	for _, app := range []string{"immich", "files"} {
		if _, err := m.Open(t.Context(), "anna", app); err != nil {
			t.Fatal(err)
		}
	}
	stop := func() <-chan struct{} {
		done := make(chan struct{})
		go func() { m.Stop("anna", ""); close(done) }()
		return done
	}
	first := stop()
	ending := []string{within(t, "first view", engine.removing), within(t, "second view", engine.removing)}
	slices.Sort(ending)
	if !slices.Equal(ending, []string{"v1", "v2"}) {
		t.Fatalf("ending: %v", ending)
	}
	second := stop()
	close(gates["v1"])
	select {
	case <-first:
		t.Error("returned with a view still ending")
	case <-second:
		t.Error("the second call did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	close(gates["v2"])
	within(t, "first call", first)
	within(t, "second call", second)
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if len(engine.viewers) != 0 || len(engine.networks) != 0 {
		t.Errorf("left: %v %v", engine.viewers, engine.networks)
	}
}
