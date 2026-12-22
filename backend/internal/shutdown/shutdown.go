// Package shutdown ends the VMs, LXC containers and Docker apps of the NAS
// before it restarts or shuts down (owner request of 29 Oct 2026). systemd
// would end them too, but in a hurry (Docker: ten seconds per container)
// and without anyone seeing what hangs. Here the guests get their time,
// the web UI shows each of them, and a person can go on at any time or
// call the whole thing off, which starts again what was ended.
//
// A restart nobody watches (an update, the power schedule, Home Assistant)
// goes on by itself once the time is up; one asked for in the web UI waits
// for the person then – as long as someone still follows it there. When
// the dialog stops asking (the browser came through a Docker proxy that
// went down with the apps, the tab was closed), nobody can decide any
// more: after Unwatched the NAS goes on as if unattended. Owner decision
// of 23 Nov 2026, after a restart that waited for a whole morning.
package shutdown

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sort"
	"sync"
	"time"
)

// Workloads are the hooks into the managers of VMs, LXC and Docker.
type Workloads struct {
	// VMs lists the VMs that run.
	VMs     func() []string
	StopVM  func(ctx context.Context, name string) error
	StartVM func(ctx context.Context, name string) error
	// ForceVM switches off a VM that did not shut down within the waiting
	// time (or when the person goes on without waiting), so that no VM
	// still writes to a volume while the NAS goes down. Optional.
	ForceVM  func(ctx context.Context, name string) error
	LXC      func() []string
	StopLXC  func(ctx context.Context, name string) error
	StartLXC func(ctx context.Context, name string) error
	// Containers lists the Docker containers that run, by name.
	Containers func(ctx context.Context) []string
	// StopDocker ends the engine with all its containers. Containers are
	// not stopped one by one: those with "unless-stopped" would then count
	// as stopped on purpose and not come back after the restart.
	StopDocker  func(ctx context.Context) error
	StartDocker func(ctx context.Context) error
	// Scripts runs the person's shutdown scripts (package scripts) one
	// after the other, before the guests end, while the volumes and apps
	// are still there. Each reports running, then stopped or failed; each
	// has its own time limit. Optional.
	Scripts func(ctx context.Context, progress func(name, state string, err error))
}

// Item is one guest on the way down.
type Item struct {
	Kind  string `json:"kind"` // script, vm, lxc, docker
	Name  string `json:"name"`
	State string `json:"state"` // running (scripts), stopping, stopped, failed
	Error string `json:"error,omitempty"`
}

// Status is a preparation under way.
type Status struct {
	Action string `json:"action"` // reboot or poweroff
	By     string `json:"by"`
	// Phase: stopping; waiting (the time is up, the person decides);
	// going (the NAS goes down now); failed (the restart itself failed).
	Phase      string    `json:"phase"`
	Unattended bool      `json:"unattended"`
	Started    time.Time `json:"started"`
	Deadline   time.Time `json:"deadline"`
	Items      []Item    `json:"items"`
	Error      string    `json:"error,omitempty"`
}

var (
	// ErrBusy: a preparation runs already.
	ErrBusy = errors.New("shutdown: the NAS is already being prepared for going down")
	// ErrNone: nothing is being prepared.
	ErrNone = errors.New("shutdown: nothing is being prepared")
)

// Manager runs one preparation at a time.
type Manager struct {
	Workloads Workloads
	// Wait is how long the guests get (5 minutes, owner decision).
	Wait time.Duration
	// Poll is how often the state is looked at.
	Poll time.Duration
	// Unwatched is how long a preparation waits for a decision that nobody
	// follows any more (no Watch); then it goes on. 0 waits for ever.
	Unwatched time.Duration

	mu     sync.Mutex
	status *Status
	now    chan struct{}
	// owed is what titand ended and has not started again yet.
	owed guests
	// cancel ends the work under way (a preparation, or starting guests
	// again); done is closed when it is over. See take.
	cancel context.CancelFunc
	done   chan struct{}
	// seen is the last Watch, waiting when the decision was first asked for.
	seen, waiting time.Time
}

// startTries is how often a guest that is off is started before it is left
// alone: what it leaves behind may be in the way for a moment.
const startTries = 5

// guests are VMs and LXC containers by name, and the Docker engine.
type guests struct {
	vms, lxc []string
	docker   bool
}

func (g *guests) add(vms, lxc []string, docker bool) {
	for _, name := range vms {
		if !slices.Contains(g.vms, name) {
			g.vms = append(g.vms, name)
		}
	}
	for _, name := range lxc {
		if !slices.Contains(g.lxc, name) {
			g.lxc = append(g.lxc, name)
		}
	}
	g.docker = g.docker || docker
}

// New returns a manager with the default times.
func New(w Workloads) *Manager {
	return &Manager{Workloads: w, Wait: 5 * time.Minute, Poll: 2 * time.Second, Unwatched: 2 * time.Minute}
}

// Watch is Status for the person who follows the preparation in the web
// UI and can decide. Only these calls keep a waiting preparation waiting.
func (m *Manager) Watch() *Status {
	m.mu.Lock()
	if m.status != nil {
		m.seen = time.Now()
	}
	m.mu.Unlock()
	return m.Status()
}

// Status returns the preparation under way, or nil.
func (m *Manager) Status() *Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status == nil {
		return nil
	}
	s := *m.status
	s.Items = append([]Item{}, m.status.Items...)
	return &s
}

// Begin ends the guests and then runs power (systemctl reboot or poweroff).
// It returns at once; Status shows the progress.
func (m *Manager) Begin(action, by string, unattended bool, power func() error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status != nil && m.status.Phase != "failed" {
		return ErrBusy
	}
	ctx, before, finish := m.take()
	now := time.Now()
	m.status = &Status{Action: action, By: by, Phase: "stopping", Unattended: unattended, Started: now, Deadline: now.Add(m.Wait), Items: []Item{}}
	m.now = make(chan struct{})
	m.seen, m.waiting = time.Time{}, time.Time{}
	slog.Info("preparing to go down", "action", action, "by", by, "unattended", unattended)
	down := m.now
	go func() {
		defer finish()
		m.settle(ctx, before, down)
		m.run(ctx, down, power)
	}()
	return nil
}

// take ends the work under way and makes room for the next: its context,
// the end of what was under way (nil if nothing was), and what to call when
// it is over itself. m.mu is held.
func (m *Manager) take() (ctx context.Context, before <-chan struct{}, finish func()) {
	if m.cancel != nil {
		m.cancel()
	}
	ctx, m.cancel = context.WithCancel(context.Background())
	previous, done := m.done, make(chan struct{})
	m.done = done
	return ctx, previous, func() {
		if previous != nil {
			<-previous
		}
		close(done)
	}
}

// settle waits until the work before has ended, so that no guest is started
// and ended at the same time. It was told to stop; one that does not is not
// waited for longer than for a guest.
func (m *Manager) settle(ctx context.Context, before, now <-chan struct{}) {
	if before == nil {
		return
	}
	timer := time.NewTimer(m.Wait)
	defer timer.Stop()
	select {
	case <-before:
	case <-ctx.Done():
	case <-now:
	case <-timer.C:
	}
}

// Now goes down without waiting any longer for the guests.
func (m *Manager) Now() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status == nil || m.status.Phase == "going" {
		return ErrNone
	}
	select {
	case <-m.now:
	default:
		close(m.now)
	}
	slog.Info("going down without waiting for the guests", "action", m.status.Action)
	return nil
}

// Cancel calls the preparation off and starts again what it ended, in the
// background: a guest that is still shutting down first has to be off.
func (m *Manager) Cancel() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status == nil || m.status.Phase == "going" {
		return ErrNone
	}
	m.status = nil
	slog.Info("going down called off; starting the guests again", "vms", len(m.owed.vms), "lxc", len(m.owed.lxc), "docker", m.owed.docker)
	m.startOwed()
	return nil
}

// StartAgain starts guests titand ended for another reason, as Cancel does.
// While the NAS is going down they wait: they come back if that is called
// off.
func (m *Manager) StartAgain(vms, lxc []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.owed.add(vms, lxc, false)
	if m.status == nil {
		m.startOwed()
	}
}

// startOwed starts the guests in m.owed in the background; m.mu is held.
func (m *Manager) startOwed() {
	ctx, before, finish := m.take()
	go func() {
		defer finish()
		m.settle(ctx, before, nil)
		m.start(ctx)
	}()
}

// start starts the guests in m.owed, each once it is off. It ends when all
// are started or given up, after Wait (a guest that still runs then never
// reacted and simply goes on), or with ctx: what is left stays owed. A start
// under way is not cut off by ctx: half of the Docker apps or a container
// halfway up would be worse than the moment the next preparation waits.
func (m *Manager) start(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	w, whole := m.Workloads, context.WithoutCancel(ctx)
	m.mu.Lock()
	docker := m.owed.docker && w.StartDocker != nil
	m.mu.Unlock()
	if docker {
		err := w.StartDocker(whole)
		if ctx.Err() != nil {
			return // still owed: its containers may not be listed as running yet
		}
		if err != nil {
			slog.Warn("docker engine not started again", "err", err)
		}
		m.mu.Lock()
		m.owed.docker = false
		m.mu.Unlock()
	}
	kinds := []struct {
		kind    string
		owed    *[]string
		running func() []string
		start   func(ctx context.Context, name string) error
	}{{"lxc", &m.owed.lxc, w.LXC, w.StartLXC}, {"vm", &m.owed.vms, w.VMs, w.StartVM}}
	tries := map[string]int{}
	deadline := time.Now().Add(m.Wait)
	ticker := time.NewTicker(m.Poll)
	defer ticker.Stop()
	for {
		late, left := time.Now().After(deadline), 0
		for _, k := range kinds {
			m.mu.Lock()
			names := slices.Clone(*k.owed)
			m.mu.Unlock()
			if len(names) == 0 {
				continue
			}
			running := k.running()
			for _, name := range names {
				if slices.Contains(running, name) {
					if !late {
						left++
						continue
					}
					slog.Info("guest did not shut down and goes on running", "kind", k.kind, "name", name)
				} else if err := k.start(whole, name); err != nil {
					if ctx.Err() != nil {
						return
					}
					if tries[k.kind+name]++; tries[k.kind+name] < startTries && !late {
						left++
						continue
					}
					slog.Warn("guest not started again", "kind", k.kind, "name", name, "err", err)
				}
				m.mu.Lock()
				*k.owed = slices.DeleteFunc(*k.owed, func(n string) bool { return n == name })
				m.mu.Unlock()
				if ctx.Err() != nil {
					return
				}
			}
		}
		if left == 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *Manager) run(ctx context.Context, now <-chan struct{}, power func() error) {
	w := m.Workloads
	if w.Scripts != nil {
		m.runScripts(ctx, now)
		if ctx.Err() != nil {
			return
		}
	}
	list := func(f func() []string) []string {
		if f == nil {
			return nil
		}
		names := f()
		sort.Strings(names)
		return names
	}
	vms, lxc := list(w.VMs), list(w.LXC)
	var containers []string
	if w.Containers != nil {
		containers = w.Containers(ctx)
		sort.Strings(containers)
	}
	m.mu.Lock()
	if ctx.Err() != nil {
		m.mu.Unlock()
		return // called off meanwhile: nothing was ended
	}
	for _, name := range vms {
		m.status.Items = append(m.status.Items, Item{Kind: "vm", Name: name, State: "stopping"})
	}
	for _, name := range lxc {
		m.status.Items = append(m.status.Items, Item{Kind: "lxc", Name: name, State: "stopping"})
	}
	for _, name := range containers {
		m.status.Items = append(m.status.Items, Item{Kind: "docker", Name: name, State: "stopping"})
	}
	m.owed.add(vms, lxc, len(containers) > 0)
	m.mu.Unlock()

	// Everything at once: they do not depend on each other.
	set := func(kind, name, state string, err error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.status == nil || ctx.Err() != nil {
			return
		}
		for i := range m.status.Items {
			it := &m.status.Items[i]
			if it.Kind == kind && (name == "" || it.Name == name) && it.State != "stopped" {
				it.State = state
				if err != nil {
					it.Error = err.Error()
				}
			}
		}
	}
	var stopping sync.WaitGroup
	defer stopping.Wait()
	for _, name := range vms {
		if err := w.StopVM(ctx, name); err != nil && ctx.Err() == nil {
			set("vm", name, "failed", err)
		}
	}
	for _, name := range lxc {
		stopping.Go(func() {
			if err := w.StopLXC(ctx, name); err != nil {
				if ctx.Err() == nil {
					set("lxc", name, "failed", err)
				}
				return
			}
			set("lxc", name, "stopped", nil)
		})
	}
	if len(containers) > 0 {
		stopping.Go(func() {
			if err := w.StopDocker(ctx); err != nil {
				if ctx.Err() == nil {
					set("docker", "", "failed", err)
				}
				return
			}
			set("docker", "", "stopped", nil)
		})
	}

	ticker := time.NewTicker(m.Poll)
	defer ticker.Stop()
	for {
		// A VM is down once its QEMU is gone, however it got there.
		running := map[string]bool{}
		for _, name := range list(w.VMs) {
			running[name] = true
		}
		for _, name := range vms {
			if !running[name] {
				set("vm", name, "stopped", nil)
			}
		}
		m.mu.Lock()
		if m.status == nil || ctx.Err() != nil {
			m.mu.Unlock()
			return
		}
		done := true
		for _, it := range m.status.Items {
			if it.Kind != "script" && it.State != "stopped" {
				done = false
			}
		}
		late := time.Now().After(m.status.Deadline)
		if !done && late && m.status.Phase == "stopping" {
			if m.status.Unattended {
				done = true
				slog.Warn("guests still running after the waiting time; going down anyway", "action", m.status.Action)
			} else {
				m.status.Phase = "waiting"
				m.waiting = time.Now()
				slog.Warn("guests still running after the waiting time; waiting for a decision", "action", m.status.Action)
			}
		}
		if !done && m.status.Phase == "waiting" && m.Unwatched > 0 {
			last := m.waiting
			if m.seen.After(last) {
				last = m.seen
			}
			if time.Since(last) > m.Unwatched {
				done = true
				slog.Warn("nobody follows the decision any more; going down anyway", "action", m.status.Action, "unwatched", m.Unwatched)
			}
		}
		m.mu.Unlock()
		if done {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-now:
		case <-ticker.C:
			continue
		}
		break
	}

	m.forceVMs(ctx, vms, set)

	m.mu.Lock()
	if m.status == nil || ctx.Err() != nil {
		m.mu.Unlock()
		return
	}
	m.status.Phase = "going"
	action := m.status.Action
	m.mu.Unlock()
	slog.Info("guests ended; going down", "action", action)
	if err := power(); err != nil {
		slog.Error("going down failed", "action", action, "err", err)
		m.mu.Lock()
		if m.status != nil {
			m.status.Phase, m.status.Error = "failed", err.Error()
		}
		m.mu.Unlock()
	}
}

// forceVMs switches off the VMs that still run after the wait.
func (m *Manager) forceVMs(ctx context.Context, vms []string, set func(kind, name, state string, err error)) {
	w := m.Workloads
	if w.ForceVM == nil || w.VMs == nil || len(vms) == 0 {
		return
	}
	running := map[string]bool{}
	for _, name := range w.VMs() {
		running[name] = true
	}
	for _, name := range vms {
		if !running[name] || ctx.Err() != nil {
			continue
		}
		slog.Warn("VM did not shut down in time, switching it off", "vm", name)
		if err := w.ForceVM(ctx, name); err != nil {
			set("vm", name, "failed", err)
			continue
		}
		set("vm", name, "stopped", nil)
	}
}

// runScripts runs the shutdown scripts and shows each as an item. "Now"
// ends the one that runs and skips the rest. The guests get their full
// waiting time afterwards.
func (m *Manager) runScripts(ctx context.Context, now <-chan struct{}) {
	scriptCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-now:
			cancel()
		case <-scriptCtx.Done():
		}
	}()
	m.Workloads.Scripts(scriptCtx, func(name, state string, err error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.status == nil {
			return
		}
		item := Item{Kind: "script", Name: name, State: state}
		if err != nil {
			item.Error = err.Error()
		}
		for i := range m.status.Items {
			if it := &m.status.Items[i]; it.Kind == "script" && it.Name == name && it.State == "running" {
				*it = item
				return
			}
		}
		m.status.Items = append(m.status.Items, item)
	})
	m.mu.Lock()
	if m.status != nil {
		m.status.Deadline = time.Now().Add(m.Wait)
	}
	m.mu.Unlock()
}
