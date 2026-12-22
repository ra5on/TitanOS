package shutdown

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

// fake is a NAS with VMs, LXC containers and Docker apps that end when
// asked, unless they are stubborn.
type fake struct {
	mu        sync.Mutex
	vms       map[string]bool // running
	stubborn  map[string]bool // ignores the request to shut down
	lxc       map[string]bool
	docker    []string
	dockerOn  bool
	dockerErr error
	// broken guests fail to start that many times.
	broken  map[string]int
	started []string
	powered chan string
}

func newFake() *fake {
	return &fake{
		vms: map[string]bool{"haos": true, "win": true}, stubborn: map[string]bool{},
		lxc: map[string]bool{"pihole": true}, docker: []string{"immich-server", "immich-db"}, dockerOn: true,
		broken:  map[string]int{},
		powered: make(chan string, 1),
	}
}

var errRunning = errors.New("the guest is running")

// start starts a guest as the managers do: one that still runs is refused.
func (f *fake) start(set map[string]bool, kind, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if set[name] {
		return errRunning
	}
	if f.broken[name] > 0 {
		f.broken[name]--
		return errors.New("cannot start")
	}
	set[name] = true
	f.started = append(f.started, kind+":"+name)
	return nil
}

// ends lets a guest that was asked to shut down end at last.
func (f *fake) ends(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vms[name] = false
}

func (f *fake) startedNow() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	list := slices.Clone(f.started)
	slices.Sort(list)
	return list
}

func (f *fake) waitStarted(t *testing.T, want ...string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !slices.Equal(f.startedNow(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("started %v, want %v", f.startedNow(), want)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (f *fake) workloads() Workloads {
	running := func(set map[string]bool) func() []string {
		return func() []string {
			f.mu.Lock()
			defer f.mu.Unlock()
			var names []string
			for name, on := range set {
				if on {
					names = append(names, name)
				}
			}
			return names
		}
	}
	return Workloads{
		VMs: running(f.vms),
		StopVM: func(_ context.Context, name string) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.stubborn[name] {
				f.vms[name] = false
			}
			return nil
		},
		StartVM: func(_ context.Context, name string) error { return f.start(f.vms, "vm", name) },
		LXC:     running(f.lxc),
		StopLXC: func(_ context.Context, name string) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.lxc[name] = false
			return nil
		},
		StartLXC: func(_ context.Context, name string) error { return f.start(f.lxc, "lxc", name) },
		Containers: func(context.Context) []string {
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.dockerOn {
				return nil
			}
			return slices.Clone(f.docker)
		},
		StopDocker: func(context.Context) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.dockerErr != nil {
				return f.dockerErr
			}
			f.dockerOn = false
			return nil
		},
		StartDocker: func(context.Context) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.dockerOn = true
			f.started = append(f.started, "docker")
			return nil
		},
	}
}

func (f *fake) power(action string) func() error {
	return func() error { f.powered <- action; return nil }
}

func testManager(f *fake, wait time.Duration) *Manager {
	m := New(f.workloads())
	m.Wait, m.Poll = wait, 5*time.Millisecond
	return m
}

func powered(t *testing.T, f *fake, within time.Duration) string {
	t.Helper()
	select {
	case action := <-f.powered:
		return action
	case <-time.After(within):
		return ""
	}
}

func TestEverythingEndsThenTheNASGoesDown(t *testing.T) {
	f := newFake()
	m := testManager(f, time.Minute)
	if err := m.Begin("reboot", "alex", false, f.power("reboot")); err != nil {
		t.Fatal(err)
	}
	if err := m.Begin("poweroff", "alex", false, f.power("poweroff")); !errors.Is(err, ErrBusy) {
		t.Fatalf("second: %v", err)
	}
	if got := powered(t, f, 2*time.Second); got != "reboot" {
		t.Fatalf("powered %q", got)
	}
	s := m.Status()
	if s.Phase != "going" || len(s.Items) != 5 {
		t.Fatalf("status %+v", s)
	}
	for _, it := range s.Items {
		if it.State != "stopped" {
			t.Errorf("%+v", it)
		}
	}
}

func TestNothingRunningGoesDownAtOnce(t *testing.T) {
	f := newFake()
	f.vms, f.lxc, f.dockerOn = map[string]bool{}, map[string]bool{}, false
	m := testManager(f, time.Minute)
	m.Begin("poweroff", "alex", false, f.power("poweroff"))
	if got := powered(t, f, time.Second); got != "poweroff" {
		t.Fatalf("powered %q", got)
	}
}

// A VM that ignores the request: the person decides, an update does not wait.
func TestAStubbornGuest(t *testing.T) {
	f := newFake()
	f.stubborn["win"] = true
	m := testManager(f, 50*time.Millisecond)
	m.Begin("reboot", "alex", false, f.power("reboot"))
	if got := powered(t, f, 300*time.Millisecond); got != "" {
		t.Fatal("went down while a VM still ran and the person watches")
	}
	s := m.Status()
	if s.Phase != "waiting" {
		t.Fatalf("phase %q", s.Phase)
	}
	for _, it := range s.Items {
		if (it.Name == "win") != (it.State == "stopping") {
			t.Errorf("%+v", it)
		}
	}
	// "Go down anyway".
	if err := m.Now(); err != nil {
		t.Fatal(err)
	}
	if got := powered(t, f, time.Second); got != "reboot" {
		t.Fatalf("powered %q", got)
	}

	// Unattended (an update): after the time it goes on by itself.
	f = newFake()
	f.stubborn["win"] = true
	m = testManager(f, 50*time.Millisecond)
	m.Begin("reboot", "update", true, f.power("reboot"))
	if got := powered(t, f, time.Second); got != "reboot" {
		t.Fatalf("unattended: powered %q", got)
	}
}

func TestADockerEngineThatFailsToStopIsShown(t *testing.T) {
	f := newFake()
	f.dockerErr = errors.New("timeout")
	m := testManager(f, 30*time.Millisecond)
	m.Begin("poweroff", "alex", false, f.power("poweroff"))
	time.Sleep(150 * time.Millisecond)
	s := m.Status()
	failed := 0
	for _, it := range s.Items {
		if it.Kind == "docker" && it.State == "failed" && it.Error == "timeout" {
			failed++
		}
	}
	if s.Phase != "waiting" || failed != 2 {
		t.Fatalf("status %+v", s)
	}
}

// Calling it off starts again exactly what was ended; a VM that is still
// shutting down as soon as it is off.
func TestCancelStartsTheGuestsAgain(t *testing.T) {
	f := newFake()
	f.stubborn["win"] = true
	m := testManager(f, time.Minute)
	m.Begin("reboot", "alex", false, f.power("reboot"))
	time.Sleep(50 * time.Millisecond)
	if err := m.Cancel(); err != nil {
		t.Fatal(err)
	}
	if m.Status() != nil {
		t.Fatal("status after cancel")
	}
	if got := powered(t, f, 100*time.Millisecond); got != "" {
		t.Fatal("went down after cancel")
	}
	f.waitStarted(t, "docker", "lxc:pihole", "vm:haos")
	f.ends("win")
	f.waitStarted(t, "docker", "lxc:pihole", "vm:haos", "vm:win")
	if err := m.Cancel(); !errors.Is(err, ErrNone) {
		t.Fatalf("second cancel: %v", err)
	}
	// A new start is possible again.
	if err := m.Begin("reboot", "alex", true, f.power("reboot")); err != nil {
		t.Fatal(err)
	}
}

// Going down again while guests are being started: none is started any
// more, and none is forgotten when that is called off too.
func TestGoingDownAgainKeepsWhatIsStillToStart(t *testing.T) {
	f := newFake()
	f.stubborn["win"], f.stubborn["haos"] = true, true
	m := testManager(f, time.Minute)
	m.Begin("reboot", "alex", false, f.power("reboot"))
	time.Sleep(30 * time.Millisecond)
	m.Cancel()
	f.waitStarted(t, "docker", "lxc:pihole")
	if err := m.Begin("reboot", "alex", false, f.power("reboot")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	f.ends("win")
	time.Sleep(50 * time.Millisecond)
	if got := f.startedNow(); !slices.Equal(got, []string{"docker", "lxc:pihole"}) {
		t.Fatalf("started while going down: %v", got)
	}
	m.Cancel()
	f.waitStarted(t, "docker", "docker", "lxc:pihole", "lxc:pihole", "vm:win")
}

// A start under way is not cut off by the second preparation, which waits
// for it and then ends that guest too.
func TestGoingDownAgainWhileGuestsStart(t *testing.T) {
	for _, slow := range []string{"docker", "win"} {
		t.Run(slow, func(t *testing.T) {
			f := newFake()
			f.stubborn["haos"] = true
			w := f.workloads()
			starting, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			hold := func(ctx context.Context) {
				once.Do(func() {
					close(starting)
					<-release
					if ctx.Err() != nil {
						t.Error("the start was cut off")
					}
				})
			}
			startDocker := w.StartDocker
			w.StartDocker = func(ctx context.Context) error {
				if slow == "docker" {
					hold(ctx)
				}
				return startDocker(ctx)
			}
			w.StartVM = func(ctx context.Context, name string) error {
				if slow == name {
					hold(ctx)
				}
				return f.start(f.vms, "vm", name)
			}
			m := New(w)
			m.Wait, m.Poll = time.Minute, 5*time.Millisecond
			m.Begin("reboot", "alex", false, f.power("reboot"))
			time.Sleep(30 * time.Millisecond)
			m.Cancel()
			<-starting
			m.Begin("reboot", "alex", false, f.power("reboot"))
			time.Sleep(30 * time.Millisecond)
			if items := m.Status().Items; len(items) != 0 {
				t.Errorf("did not wait for the start: %+v", items)
			}
			close(release)
			deadline := time.Now().Add(2 * time.Second)
			for len(f.workloads().VMs()) != 1 || len(f.workloads().LXC()) != 0 || len(m.Status().Items) == 0 {
				if time.Now().After(deadline) {
					t.Fatalf("the guests started meanwhile still run: %+v", m.Status())
				}
				time.Sleep(2 * time.Millisecond)
			}
			f.mu.Lock()
			f.started = nil
			f.mu.Unlock()
			m.Cancel()
			f.waitStarted(t, "docker", "lxc:pihole", "vm:win")
		})
	}
}

// A VM that never reacts just goes on running. Switched off by hand later,
// it stays off.
func TestAGuestThatNeverEndedIsLeftAlone(t *testing.T) {
	f := newFake()
	f.stubborn["win"] = true
	m := testManager(f, 60*time.Millisecond)
	m.Begin("reboot", "alex", false, f.power("reboot"))
	time.Sleep(20 * time.Millisecond)
	m.Cancel()
	f.waitStarted(t, "docker", "lxc:pihole", "vm:haos")
	time.Sleep(150 * time.Millisecond)
	f.ends("win")
	time.Sleep(50 * time.Millisecond)
	f.waitStarted(t, "docker", "lxc:pihole", "vm:haos")
}

// What a guest leaves behind may keep it from starting for a moment.
func TestAFailedStartIsTriedAgain(t *testing.T) {
	f := newFake()
	f.broken["haos"], f.broken["pihole"] = 2, 1<<30
	m := testManager(f, time.Minute)
	m.Begin("reboot", "alex", false, func() error { return errors.New("systemctl failed") })
	time.Sleep(50 * time.Millisecond)
	m.Cancel()
	f.waitStarted(t, "docker", "vm:haos", "vm:win")
}

// Guests ended for another reason (a volume that was to be locked).
func TestStartAgainWaitsWhileTheNASGoesDown(t *testing.T) {
	f := newFake()
	f.vms["win"], f.lxc["pihole"], f.dockerOn = false, false, false
	m := testManager(f, time.Minute)
	m.StartAgain([]string{"win"}, []string{"pihole"})
	f.waitStarted(t, "lxc:pihole", "vm:win")

	f = newFake()
	f.vms["win"], f.dockerOn, f.stubborn["haos"] = false, false, true
	m = testManager(f, time.Minute)
	m.Begin("reboot", "alex", false, f.power("reboot"))
	m.StartAgain([]string{"win"}, nil)
	time.Sleep(50 * time.Millisecond)
	if got := f.startedNow(); len(got) != 0 {
		t.Fatalf("started while going down: %v", got)
	}
	m.Cancel()
	f.waitStarted(t, "lxc:pihole", "vm:win")
}

// Called off while the running containers are still being listed.
func TestCancelBeforeAnythingEnded(t *testing.T) {
	f := newFake()
	w := f.workloads()
	listing, answer := make(chan struct{}), make(chan struct{})
	w.Containers = func(context.Context) []string {
		close(listing)
		<-answer
		return []string{"immich-db"}
	}
	m := New(w)
	m.Wait, m.Poll = time.Minute, 5*time.Millisecond
	m.Begin("reboot", "alex", false, f.power("reboot"))
	<-listing
	if err := m.Cancel(); err != nil {
		t.Fatal(err)
	}
	close(answer)
	time.Sleep(50 * time.Millisecond)
	if got := f.startedNow(); len(got) != 0 {
		t.Errorf("started %v although nothing was ended", got)
	}
	if running := f.workloads().VMs(); len(running) != 2 {
		t.Errorf("ended after it was called off, left %v", running)
	}
}

func TestAFailedRestartCanBeTriedAgain(t *testing.T) {
	f := newFake()
	f.vms, f.lxc, f.dockerOn = map[string]bool{}, map[string]bool{}, false
	m := testManager(f, time.Minute)
	m.Begin("reboot", "alex", false, func() error { return errors.New("systemctl failed") })
	deadline := time.Now().Add(time.Second)
	for m.Status().Phase != "failed" {
		if time.Now().After(deadline) {
			t.Fatalf("status %+v", m.Status())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := m.Begin("reboot", "alex", false, f.power("reboot")); err != nil {
		t.Fatal(err)
	}
	if got := powered(t, f, time.Second); got != "reboot" {
		t.Fatalf("powered %q", got)
	}
}

// A VM that ignores ACPI is switched off once the waiting time is up (or
// the person goes on), before the NAS is asked to go down; the order is
// guests first, then power.
func TestAStubbornVMIsSwitchedOffBeforeGoingDown(t *testing.T) {
	for _, unattended := range []bool{true, false} {
		f := newFake()
		f.stubborn["win"] = true
		var order []string
		w := f.workloads()
		w.ForceVM = func(_ context.Context, name string) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.vms[name] = false
			order = append(order, "force:"+name)
			return nil
		}
		m := New(w)
		m.Wait, m.Poll = 40*time.Millisecond, 5*time.Millisecond
		m.Begin("reboot", "update", unattended, func() error {
			f.mu.Lock()
			order = append(order, "power")
			f.mu.Unlock()
			f.powered <- "reboot"
			return nil
		})
		if !unattended {
			time.Sleep(100 * time.Millisecond)
			if err := m.Now(); err != nil {
				t.Fatal(err)
			}
		}
		if got := powered(t, f, time.Second); got != "reboot" {
			t.Fatalf("unattended=%v: powered %q", unattended, got)
		}
		f.mu.Lock()
		if !slices.Equal(order, []string{"force:win", "power"}) {
			t.Errorf("unattended=%v: order %v", unattended, order)
		}
		f.mu.Unlock()
		for _, it := range m.Status().Items {
			if it.State != "stopped" {
				t.Errorf("unattended=%v: %+v", unattended, it)
			}
		}
	}
}

// VMs that shut down by themselves are never switched off.
func TestObedientVMsAreNotSwitchedOff(t *testing.T) {
	f := newFake()
	w := f.workloads()
	w.ForceVM = func(_ context.Context, name string) error {
		t.Errorf("switched off %s", name)
		return nil
	}
	m := New(w)
	m.Wait, m.Poll = time.Minute, 5*time.Millisecond
	m.Begin("poweroff", "alex", false, f.power("poweroff"))
	if got := powered(t, f, time.Second); got != "poweroff" {
		t.Fatalf("powered %q", got)
	}
}

// Asked for in the web UI, but nobody follows the dialog any more (the
// browser came through a Docker proxy that went down with the apps): the
// NAS does not wait for ever, it switches the VM off and goes down.
func TestADecisionNobodyFollowsDoesNotWaitForEver(t *testing.T) {
	f := newFake()
	f.stubborn["win"] = true
	w := f.workloads()
	var forced []string
	w.ForceVM = func(_ context.Context, name string) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.vms[name] = false
		forced = append(forced, name)
		return nil
	}
	m := New(w)
	m.Wait, m.Poll, m.Unwatched = 40*time.Millisecond, 5*time.Millisecond, 80*time.Millisecond
	m.Begin("reboot", "alex", false, f.power("reboot"))
	if got := powered(t, f, 60*time.Millisecond); got != "" {
		t.Fatal("went down before the waiting time")
	}
	if got := powered(t, f, 2*time.Second); got != "reboot" {
		t.Fatalf("powered %q", got)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(forced, []string{"win"}) {
		t.Errorf("forced %v", forced)
	}
}

// As long as the dialog asks, the person decides: the NAS keeps waiting.
func TestAWatchedDecisionKeepsWaiting(t *testing.T) {
	f := newFake()
	f.stubborn["win"] = true
	m := testManager(f, 30*time.Millisecond)
	m.Unwatched = 60 * time.Millisecond
	m.Begin("reboot", "alex", false, f.power("reboot"))
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		if s := m.Watch(); s == nil || s.Phase == "going" {
			t.Fatalf("status %+v while watched", s)
		}
		select {
		case got := <-f.powered:
			t.Fatalf("went down (%q) while someone watched", got)
		case <-time.After(10 * time.Millisecond):
		}
	}
	if s := m.Status(); s.Phase != "waiting" {
		t.Fatalf("phase %q", s.Phase)
	}
	// Once the dialog stops asking, the time runs.
	if got := powered(t, f, 2*time.Second); got != "reboot" {
		t.Fatalf("powered %q after the watching stopped", got)
	}
}
