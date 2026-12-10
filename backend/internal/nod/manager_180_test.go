package nod

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

// hookEngine is fakeEngine with switches for the failures of 1.80.
type hookEngine struct {
	*fakeEngine
	// pull blocks or fails a pull; nil: fine.
	pull func(ctx context.Context) error
	// upFails: so many "up" fail before one works.
	upFails atomic.Int32
	// down: the server container does not run in Docker.
	down atomic.Bool
	// noOllama: no Ollama app runs.
	noOllama    atomic.Bool
	backupFails atomic.Bool
}

func (h *hookEngine) Pull(ctx context.Context, ref string) error {
	if h.pull != nil {
		if err := h.pull(ctx); err != nil {
			return err
		}
	}
	return h.fakeEngine.Pull(ctx, ref)
}

func (h *hookEngine) Compose(ctx context.Context, project, file string, args ...string) ([]byte, error) {
	if args[0] == "up" && h.upFails.Load() > 0 {
		h.upFails.Add(-1)
		h.mu.Lock()
		h.compose = append(h.compose, project+" up-failed")
		h.mu.Unlock()
		return nil, errors.New("up failed")
	}
	if args[0] == "up" {
		h.down.Store(false)
	}
	return h.fakeEngine.Compose(ctx, project, file, args...)
}

func (h *hookEngine) Exec(ctx context.Context, container string, cmd ...string) ([]byte, error) {
	if h.backupFails.Load() {
		return nil, errors.New("pg_dump failed")
	}
	return h.fakeEngine.Exec(ctx, container, cmd...)
}

func (h *hookEngine) Running(context.Context, string) (bool, error) { return !h.down.Load(), nil }

func (h *hookEngine) Ollama(ctx context.Context) (string, string, bool) {
	if h.noOllama.Load() {
		return "", "", false
	}
	return h.fakeEngine.Ollama(ctx)
}

func (h *hookEngine) count(what string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, c := range h.compose {
		if strings.HasSuffix(c, " "+what) {
			n++
		}
	}
	return n
}

type testNod struct {
	m       *Manager
	engine  *hookEngine
	root    string
	mu      sync.Mutex
	revoked []string
	tokens  int
	gone    bool
}

func newTestNod(t *testing.T) *testNod {
	t.Helper()
	tn := &testNod{root: t.TempDir(), engine: &hookEngine{fakeEngine: &fakeEngine{servers: map[int]*http.Server{}, dump: []byte("PGDMP")}}}
	created := time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)
	var published []Published
	tn.m = &Manager{
		Store: config.Open(t.TempDir()), Engine: tn.engine,
		DockerRoot:   func() string { return filepath.Join(tn.root, "vol", ".titanos", "docker") },
		DockerSocket: "/nonexistent.sock", RuntimeRoot: filepath.Join(tn.root, "run"),
		Lookup: func(name string) (Account, bool) {
			tn.mu.Lock()
			defer tn.mu.Unlock()
			if name != "bea" || tn.gone {
				return Account{}, false
			}
			return Account{Name: "bea", UID: 1003, Created: created}, true
		},
		URL: func(app string) string {
			tn.mu.Lock()
			defer tn.mu.Unlock()
			for _, p := range published {
				if p.App == app {
					return "https://" + app + ".titan.local"
				}
			}
			return ""
		},
		Publish: func(p []Published) { tn.mu.Lock(); published = p; tn.mu.Unlock() },
		Token: func(string) (string, string, error) {
			tn.mu.Lock()
			defer tn.mu.Unlock()
			tn.tokens++
			return "tok", "plain", nil
		},
		Revoke: func(user, id string) { tn.mu.Lock(); tn.revoked = append(tn.revoked, user+"/"+id); tn.mu.Unlock() },
		Version: Version{Version: "0.10.6", Tag: "nod-v0.10.6", Images: Images{
			Server:    "ghcr.io/ra5on/titanos-nod-server@sha256:" + strings.Repeat("1", 64),
			Browser:   "ghcr.io/ra5on/titanos-nod-browser@sha256:" + strings.Repeat("2", 64),
			Workspace: "ghcr.io/ra5on/titanos-nod-workspace@sha256:" + strings.Repeat("3", 64)}},
	}
	if err := tn.m.Load(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	tn.m.ctx = ctx
	t.Cleanup(func() {
		cancel()
		tn.engine.mu.Lock()
		defer tn.engine.mu.Unlock()
		for _, srv := range tn.engine.servers {
			srv.Close()
		}
	})
	return tn
}

func (tn *testNod) state() (string, string) {
	s, ok := tn.m.Status(context.Background(), "bea", false)
	if !ok {
		return "", ""
	}
	return s.State, s.Error
}

func (tn *testNod) dir() string {
	return filepath.Join(tn.root, "vol", ".titanos", "nod", ID("bea", 1003, time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)))
}

// Switched off (or the account deleted) while the images still come: the
// setup stops, starts nothing and leaves no data behind.
func TestNodOffDuringSetup(t *testing.T) {
	for _, how := range []string{"off", "deleted"} {
		t.Run(how, func(t *testing.T) {
			tn := newTestNod(t)
			pulling := make(chan struct{})
			var once sync.Once
			tn.engine.pull = func(ctx context.Context) error {
				once.Do(func() { close(pulling) })
				<-ctx.Done()
				return ctx.Err()
			}
			if err := tn.m.Enable("bea", Model{Kind: "later"}); err != nil {
				t.Fatal(err)
			}
			<-pulling
			if how == "off" {
				if err := tn.m.Disable("bea", true); err != nil {
					t.Fatal(err)
				}
			} else {
				tn.mu.Lock()
				tn.gone = true
				tn.mu.Unlock()
				tn.m.tick(context.Background())
			}
			eventually(t, "removed", func() bool { _, ok := tn.m.entry("bea"); return !ok })
			time.Sleep(50 * time.Millisecond)
			if n := tn.engine.count("up"); n != 0 {
				t.Errorf("started %d times after switching off", n)
			}
			if _, err := os.Stat(tn.dir()); !os.IsNotExist(err) {
				t.Errorf("data left: %v", err)
			}
			if s, _ := tn.state(); s != "" {
				t.Errorf("state %q", s)
			}
		})
	}
}

// A failed start is tried again: at once with Retry, by itself after a
// pause; a Nod shown as running that Docker does not run starts again.
func TestNodFailedComesBack(t *testing.T) {
	tn := newTestNod(t)
	tn.engine.upFails.Store(1)
	if err := tn.m.Enable("bea", Model{Kind: "later"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "failed", func() bool { s, e := tn.state(); return s == "failed" && e == "start" })
	if err := tn.m.Retry("bea"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "running after retry", func() bool { s, _ := tn.state(); return s == "running" })
	if err := tn.m.Retry("bea"); err != ErrBusy {
		t.Errorf("retry of a running Nod: %v", err)
	}

	// By itself: not before the pause, then once it is over.
	tn.engine.upFails.Store(1)
	tn.engine.down.Store(true)
	tn.m.tick(context.Background())
	eventually(t, "failed again", func() bool { s, _ := tn.state(); return s == "failed" })
	tn.m.tick(context.Background())
	time.Sleep(50 * time.Millisecond)
	if s, _ := tn.state(); s != "failed" {
		t.Fatalf("tried again before the pause: %s", s)
	}
	tn.m.mu.Lock()
	tn.m.state["bea"].failedAt = time.Now().Add(-time.Hour)
	tn.m.mu.Unlock()
	tn.m.tick(context.Background())
	eventually(t, "running by itself", func() bool { s, _ := tn.state(); return s == "running" })
	if retryAfter(1) != time.Minute || retryAfter(3) != 4*time.Minute || retryAfter(20) != time.Hour {
		t.Errorf("pauses %v %v %v", retryAfter(1), retryAfter(3), retryAfter(20))
	}
}

// A database copy that fails keeps the Nod running on its version; a token
// that cannot be renewed keeps it running too.
func TestNodKeepsRunningOnUpdateAndTokenErrors(t *testing.T) {
	tn := newTestNod(t)
	if err := tn.m.Enable("bea", Model{Kind: "later"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "running", func() bool { s, _ := tn.state(); return s == "running" })
	tn.engine.backupFails.Store(true)
	tn.m.Version.Version = "0.10.7"
	if err := tn.m.Update(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "backup error", func() bool { s, e := tn.state(); return s == "running" && e == "backup" })
	if s, _ := tn.m.Status(context.Background(), "bea", false); s.Version != "0.10.6" || !s.Update {
		t.Errorf("after a failed copy %+v", s)
	}
	if v, ok := tn.m.View("nod-" + ID("bea", 1003, time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC))); !ok || !v.Running {
		t.Errorf("view of a running Nod: %+v", v)
	}
	tn.m.Token = func(string) (string, string, error) { return "", "", errors.New("no token") }
	tn.m.renew("bea")
	if s, e := tn.state(); s != "running" || e != "token" {
		t.Errorf("after a failed renewal: %s %s", s, e)
	}
}

// The browsers' rule is loaded again and again; when it cannot be, the
// Nods stop.
func TestNodGuardLoop(t *testing.T) {
	tn := newTestNod(t)
	var loads atomic.Int32
	var broken atomic.Bool
	tn.m.Guard = func(context.Context) error {
		loads.Add(1)
		if broken.Load() {
			return errors.New("nft failed")
		}
		return nil
	}
	if err := tn.m.Enable("bea", Model{Kind: "later"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "running", func() bool { s, _ := tn.state(); return s == "running" })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go tn.m.guardLoop(ctx, 10*time.Millisecond)
	start := loads.Load()
	eventually(t, "rule loaded again", func() bool { return loads.Load() > start+2 })
	broken.Store(true)
	eventually(t, "stopped", func() bool { s, e := tn.state(); return s == "failed" && e == "guard" })
	if tn.engine.count("stop") == 0 {
		t.Error("the stack was not stopped")
	}
}

// Ollama that starts after the Nod: the Nod joins its network later.
func TestNodJoinsOllamaLater(t *testing.T) {
	tn := newTestNod(t)
	tn.engine.noOllama.Store(true)
	if err := tn.m.Enable("bea", Model{Kind: "ollama", Model: "gpt-oss:20b"}); err != nil {
		t.Fatal(err)
	}
	// Its setup needs Ollama: failed, and not stale while Ollama is away.
	eventually(t, "waits for Ollama", func() bool { s, e := tn.state(); return s == "failed" && e == "setup" })
	tn.engine.noOllama.Store(false)
	if err := tn.m.Retry("bea"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "running", func() bool { s, _ := tn.state(); return s == "running" })
	compose, _ := os.ReadFile(filepath.Join(tn.dir(), "compose.json"))
	if !strings.Contains(string(compose), "ollama_default") {
		t.Error("not in Ollama's network")
	}
	if tn.m.stale(context.Background(), "bea") {
		t.Error("stale although joined")
	}
	tn.m.mu.Lock()
	tn.m.state["bea"].ollama = false
	tn.m.mu.Unlock()
	if !tn.m.stale(context.Background(), "bea") {
		t.Error("not joined later")
	}
}

// Switching on checks RAM and room on Docker's volume.
func TestNodRoomFor(t *testing.T) {
	tn := newTestNod(t)
	tn.m.MemAvailable = func() int64 { return 512 << 20 }
	if err := tn.m.Enable("bea", Model{Kind: "later"}); !errors.Is(err, ErrMemory) {
		t.Errorf("little RAM: %v", err)
	}
	tn.m.MemAvailable = func() int64 { return 4 << 30 }
	tn.m.DiskFree = func(string) int64 { return 5 << 30 } // images missing: 10 GB needed
	if err := tn.m.Enable("bea", Model{Kind: "later"}); !errors.Is(err, ErrDisk) {
		t.Errorf("little room: %v", err)
	}
	tn.m.DiskFree = func(string) int64 { return 20 << 30 }
	if err := tn.m.Enable("bea", Model{Kind: "later"}); err != nil {
		t.Errorf("enough: %v", err)
	}
}

// A Nod on an older version (stored before a release with a newer Nod) is
// started with the new images only after a copy of its database; without
// the copy it does not start.
func TestNodNewVersionOnlyAfterCopy(t *testing.T) {
	tn := newTestNod(t)
	if err := tn.m.Enable("bea", Model{Kind: "later"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "running", func() bool { s, _ := tn.state(); return s == "running" })
	tn.m.Version.Version = "0.10.7"
	tn.engine.backupFails.Store(true)
	tn.engine.down.Store(true) // Docker lost it: Run starts it again
	ups := tn.engine.count("up")
	tn.m.tick(context.Background())
	eventually(t, "no start without a copy", func() bool { s, e := tn.state(); return s == "failed" && e == "backup" })
	if n := tn.engine.count("up"); n != ups {
		t.Errorf("started without a copy: %d ups", n-ups)
	}
	tn.engine.backupFails.Store(false)
	if err := tn.m.Retry("bea"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "new version", func() bool {
		s, _ := tn.m.Status(context.Background(), "bea", false)
		return s.State == "running" && s.Version == "0.10.7"
	})
	dumps, _ := filepath.Glob(filepath.Join(tn.dir(), "backups", "*-0.10.6.dump"))
	if len(dumps) != 1 {
		t.Errorf("copies %v", dumps)
	}
}
