package docker

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

type fakeRunner struct {
	mu       sync.Mutex
	commands []string
	stdin    []string
	fail     string
}

func (r *fakeRunner) Run(_ context.Context, stdin string, name string, args ...string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	command := name + " " + strings.Join(args, " ")
	r.commands = append(r.commands, command)
	r.stdin = append(r.stdin, stdin)
	if r.fail != "" && strings.Contains(command, r.fail) {
		return "services.web.image must be a string", errors.New("exit status 15")
	}
	return "", nil
}

// frame encodes text the way the logs endpoint does.
func frame(stream byte, text string) []byte {
	header := []byte{stream, 0, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(header[4:], uint32(len(text)))
	return append(header, text...)
}

// fakeEngine answers like the Docker Engine API on a unix socket.
func fakeEngine(t *testing.T) (socket string, calls *[]string) {
	t.Helper()
	socket = filepath.Join(t.TempDir(), "docker.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	var log []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1.43/version", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"Version":"26.1.5"}`)) })
	mux.HandleFunc("GET /v1.43/containers/json", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[
		 {"Id":"aaaaaaaaaaaa1111","Names":["/whoami-web-1"],"Image":"traefik/whoami","ImageID":"sha256:img1","State":"running",
		  "Labels":{"com.docker.compose.project":"whoami","com.docker.compose.service":"web","titanos.webui":"8080","titanos.public-url":"https://cloud.example.org/app","titanos.icon":"https://example.org/icon.png"},
		  "Ports":[{"IP":"0.0.0.0","PrivatePort":80,"PublicPort":8080,"Type":"tcp"},{"IP":"::","PrivatePort":80,"PublicPort":8080,"Type":"tcp"},{"PrivatePort":443,"Type":"tcp"}]},
		 {"Id":"bbbbbbbbbbbb2222","Names":["/alt"],"Image":"busybox","ImageID":"sha256:img2","State":"exited","Labels":{},"Ports":[]}]`))
	})
	mux.HandleFunc("GET /v1.43/images/{id}/json", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"RepoDigests":["traefik/whoami@sha256:old"]}`))
	})
	mux.HandleFunc("GET /v1.43/distribution/{ref...}", func(w http.ResponseWriter, r *http.Request) {
		log = append(log, "registry "+r.PathValue("ref"))
		digest := "sha256:old"
		if r.PathValue("ref") == "traefik/whoami/json" {
			digest = "sha256:new"
		}
		w.Write([]byte(`{"Descriptor":{"digest":"` + digest + `"}}`))
	})
	mux.HandleFunc("GET /v1.43/containers/{id}/json", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"RestartCount":4,"State":{"StartedAt":"2026-05-01T10:00:00Z","FinishedAt":"2026-05-01T09:00:00Z"}}`))
	})
	mux.HandleFunc("GET /v1.43/containers/{id}/stats", func(w http.ResponseWriter, r *http.Request) {
		// Each call: 50 ms more CPU time of 1 s system time on 2 CPUs → 10 %.
		n := uint64(len(log)+1) * 1000000000
		log = append(log, "stats")
		w.Write([]byte(`{"cpu_stats":{"cpu_usage":{"total_usage":` + itoa(n/20) + `},"system_cpu_usage":` + itoa(n) + `,"online_cpus":2},"memory_stats":{"usage":104857600,"stats":{"inactive_file":4857600}}}`))
	})
	mux.HandleFunc("GET /v1.43/containers/{id}/logs", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("tail") == "" {
			t.Error("logs requested without a limit")
		}
		w.Write(append(frame(1, "erste Zeile\n"), frame(2, "ein Fehler\n")...))
	})
	mux.HandleFunc("POST /v1.43/containers/{id}/{action}", func(w http.ResponseWriter, r *http.Request) {
		log = append(log, r.PathValue("action")+" "+r.PathValue("id"))
		if r.PathValue("id") == "cccccccccccc3333" {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"message":"No such container"}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /v1.43/containers/{id}", func(w http.ResponseWriter, r *http.Request) {
		log = append(log, "delete "+r.PathValue("id")+" force="+r.URL.Query().Get("force"))
		w.WriteHeader(http.StatusNoContent)
	})
	server := &http.Server{Handler: mux}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	return socket, &log
}

func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for ; n > 0; n /= 10 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
	}
	return string(digits)
}

func newTestManager(t *testing.T) (*Manager, *fakeRunner, *[]string) {
	t.Helper()
	dir := t.TempDir()
	socket, calls := fakeEngine(t)
	configDir := filepath.Join(dir, "config")
	os.MkdirAll(configDir, 0o700)
	m := NewManager(config.Open(configDir), configDir)
	runner := &fakeRunner{}
	m.runner = runner
	m.api = newClient(socket)
	m.mountRoot = filepath.Join(dir, "mnt")
	m.daemonConfig = filepath.Join(dir, "etc/docker/daemon.json")
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	return m, runner, calls
}

func TestEngineFollowsSettingsAndVolume(t *testing.T) {
	m, runner, _ := newTestManager(t)
	ctx := context.Background()

	if err := m.SetSettings(Settings{Enabled: true, Volume: "nope"}, []string{"data"}); !errors.Is(err, ErrUnknownVolume) {
		t.Fatalf("unknown volume: %v", err)
	}
	if err := m.SetSettings(Settings{Enabled: true, Volume: "data"}, []string{"data"}); err != nil {
		t.Fatal(err)
	}

	// Enabled, but the volume is not mounted: the engine must stay off.
	if err := m.reconcile(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if all := strings.Join(runner.commands, "\n"); strings.Contains(all, "start") {
		t.Errorf("engine started without its volume:\n%s", all)
	}
	if _, err := os.Stat(filepath.Join(m.mountRoot, "data")); err == nil {
		t.Error("a data folder was created for a volume that is not mounted")
	}

	// The volume appears.
	if err := m.reconcile(ctx, []string{"data"}); err != nil {
		t.Fatal(err)
	}
	if last := runner.commands[len(runner.commands)-1]; last != "systemctl start docker.service" {
		t.Errorf("last command = %q", last)
	}
	daemon, _ := os.ReadFile(m.daemonConfig)
	if !strings.Contains(string(daemon), `"cdi": true`) {
		t.Error("GPU plugins cannot provide native CDI devices")
	}
	if !strings.Contains(string(daemon), `"data-root": "`+filepath.Join(m.mountRoot, "data/.titanos/docker")+`"`) || !strings.Contains(string(daemon), `"max-size": "10m"`) {
		t.Errorf("daemon.json:\n%s", daemon)
	}
	// Nothing changed: nothing is run.
	before := len(runner.commands)
	m.reconcile(ctx, []string{"data"})
	if len(runner.commands) != before {
		t.Errorf("reconcile without a change ran %v", runner.commands[before:])
	}
	// The volume goes away: the engine is stopped.
	m.reconcile(ctx, nil)
	if last := runner.commands[len(runner.commands)-1]; last != "systemctl stop docker.socket docker.service" {
		t.Errorf("after losing the volume: %q", last)
	}

	// The settings survive a restart of titand.
	again := NewManager(m.store, m.configDir)
	if err := again.Load(); err != nil || again.current() != (Settings{Enabled: true, Volume: "data"}) {
		t.Errorf("reloaded settings = %+v, %v", again.current(), err)
	}
}

func TestStatusAndSampling(t *testing.T) {
	m, _, _ := newTestManager(t)
	ctx := context.Background()
	m.applied = "/somewhere"
	m.store.Write("apps/whoami/compose.yaml", []byte("services: {}"))

	m.sample(ctx)
	m.sample(ctx)
	status := m.Status(ctx)
	if !status.Running || status.Version != "26.1.5" || len(status.Containers) != 2 {
		t.Fatalf("status = %+v", status)
	}
	stopped, web := status.Containers[0], status.Containers[1]
	if web.Name != "whoami-web-1" || web.App != "whoami" || web.Service != "web" || !web.Managed {
		t.Errorf("container = %+v", web)
	}
	// One entry per published port, although Docker lists IPv4 and IPv6; unpublished ports are left out.
	if !slices.Equal(web.Ports, []Port{{Host: 8080, Container: 80, Protocol: "tcp"}}) {
		t.Errorf("ports = %+v", web.Ports)
	}
	if web.CPUPercent < 9.9 || web.CPUPercent > 10.1 || web.MemoryBytes != 100000000 || len(web.CPUHistory) != 2 {
		t.Errorf("cpu = %v, memory = %d, history = %v", web.CPUPercent, web.MemoryBytes, web.CPUHistory)
	}
	if !web.Since.Equal(time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)) || !stopped.Since.Equal(time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("since: running %v, stopped %v", web.Since, stopped.Since)
	}
	if web.RestartCount != 4 {
		t.Errorf("restarts = %d", web.RestartCount)
	}
	if stopped.Managed || stopped.CPUPercent != 0 || !slices.Equal(status.Apps, []string{"whoami"}) {
		t.Errorf("stopped = %+v, apps = %v", stopped, status.Apps)
	}
}

func TestActionsAndLogs(t *testing.T) {
	m, _, calls := newTestManager(t)
	ctx := context.Background()

	if err := m.Action(ctx, "aaaaaaaaaaaa1111", "restart"); err != nil {
		t.Fatal(err)
	}
	if err := m.Action(ctx, "cccccccccccc3333", "start"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown container: %v", err)
	}
	// Only the three actions, and only something that looks like an ID, reach the engine.
	before := len(*calls)
	for _, bad := range [][2]string{{"aaaaaaaaaaaa1111", "kill"}, {"../../version", "start"}, {"aaaaaaaaaaaa1111/exec", "start"}, {"", "stop"}} {
		if err := m.Action(ctx, bad[0], bad[1]); !errors.Is(err, ErrNotFound) {
			t.Errorf("Action(%q, %q) = %v", bad[0], bad[1], err)
		}
	}
	if len(*calls) != before {
		t.Errorf("invalid requests reached the engine: %v", (*calls)[before:])
	}
	if err := m.Remove(ctx, "bbbbbbbbbbbb2222"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(*calls, "restart aaaaaaaaaaaa1111") || !slices.Contains(*calls, "delete bbbbbbbbbbbb2222 force=true") {
		t.Errorf("engine calls = %v", *calls)
	}

	logs, err := m.Logs(ctx, "aaaaaaaaaaaa1111", 100)
	if err != nil || logs != "erste Zeile\nein Fehler\n" {
		t.Errorf("logs = %q, %v", logs, err)
	}

	m.Disabled = true
	if err := m.Action(ctx, "aaaaaaaaaaaa1111", "stop"); !errors.Is(err, ErrDisabled) {
		t.Errorf("development mode: %v", err)
	}
}

func TestDemuxPlainText(t *testing.T) {
	// A container with a terminal sends its output without frames.
	text, _ := demux(bufio.NewReader(strings.NewReader("Welcome to the shell\n$ ")))
	if text != "Welcome to the shell\n$ " {
		t.Errorf("demux = %q", text)
	}
}

func TestApps(t *testing.T) {
	m, runner, _ := newTestManager(t)
	ctx := context.Background()
	compose := "services:\n  web:\n    image: traefik/whoami\n    volumes:\n      - ./data:/data\n"

	if err := m.CreateApp(ctx, "whoami", compose, nil); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("without the engine: %v", err)
	}
	m.SetSettings(Settings{Enabled: true, Volume: "data"}, []string{"data"})
	m.applied = m.dataRoot("data")

	for name, want := range map[string]error{"Whoami": ErrInvalidName, "../x": ErrInvalidName, "": ErrInvalidName} {
		if err := m.CreateApp(ctx, name, compose, nil); !errors.Is(err, want) {
			t.Errorf("CreateApp(%q) = %v", name, err)
		}
	}
	if err := m.CreateApp(ctx, "whoami", "  ", nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty compose file: %v", err)
	}

	// A file Docker rejects is not kept.
	runner.fail = "config --quiet"
	var invalid *InvalidComposeError
	if err := m.CreateApp(ctx, "kaputt", "services: 42", nil); !errors.As(err, &invalid) || !strings.Contains(invalid.Detail, "must be a string") {
		t.Errorf("rejected compose file: %v", err)
	}
	if _, err := m.Compose("kaputt"); !errors.Is(err, ErrNotFound) {
		t.Error("a rejected compose file was stored")
	}
	runner.fail = ""

	for _, env := range []map[string]string{{"1BAD": "x"}, {"TOKEN": "it's"}, {"TOKEN": "two\nlines"}} {
		if err := m.CreateApp(ctx, "whoami", compose, env); !errors.Is(err, ErrInvalidEnv) {
			t.Errorf("CreateApp with %v = %v", env, err)
		}
	}
	if err := m.CreateApp(ctx, "whoami", compose, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.CreateApp(ctx, "whoami", compose, nil); !errors.Is(err, ErrExists) {
		t.Errorf("duplicate: %v", err)
	}
	// The setup runs in the background.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && m.Status(ctx).Jobs["whoami"].State == "running" {
		time.Sleep(10 * time.Millisecond)
	}
	if job := m.Status(ctx).Jobs["whoami"]; job.State != "done" {
		t.Errorf("job = %+v", job)
	}
	up := "docker compose --project-name whoami --file " + filepath.Join(m.configDir, "apps/whoami/compose.yaml") +
		" --project-directory " + filepath.Join(m.mountRoot, "data/appdata/whoami") + " up --detach --remove-orphans --quiet-pull"
	if !slices.Contains(runner.commands, up) {
		t.Errorf("missing %q in %v", up, runner.commands)
	}
	// Missing images are pulled first with progress, before "up".
	all := strings.Join(runner.commands, "\n")
	if pull := strings.Index(all, "compose --progress plain --project-name whoami"); pull < 0 || !strings.Contains(all, "pull --policy missing --ignore-buildable --ignore-pull-failures") || pull > strings.Index(all, " up --detach") {
		t.Errorf("no pull with progress before up:\n%s", all)
	}
	if stored, err := m.Compose("whoami"); err != nil || stored != compose {
		t.Errorf("stored compose file = %q, %v", stored, err)
	}

	// Secrets go into a file of their own, which Compose is pointed to.
	if err := m.CreateApp(ctx, "geheim", "services:\n  web:\n    image: traefik/whoami\n    environment:\n      TOKEN: ${TOKEN}\n", map[string]string{"TOKEN": "s3cr3t", "A_KEY": "x y"}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) && m.Status(ctx).Jobs["geheim"].State == "running" {
		time.Sleep(10 * time.Millisecond)
	}
	if env, err := m.store.Read("apps/geheim/.env"); err != nil || string(env) != "A_KEY='x y'\nTOKEN='s3cr3t'\n" {
		t.Errorf(".env = %q, %v", env, err)
	}
	withEnv := "--env-file " + filepath.Join(m.configDir, "apps/geheim/.env") + " up --detach"
	if !slices.ContainsFunc(runner.commands, func(c string) bool { return strings.Contains(c, withEnv) }) {
		t.Errorf("no %q in %v", withEnv, runner.commands)
	}
	if stored, _ := m.Compose("geheim"); strings.Contains(stored, "s3cr3t") {
		t.Error("the secret is in the compose file")
	}

	// Removing the app keeps its data folder.
	data := filepath.Join(m.mountRoot, "data/appdata/whoami")
	os.WriteFile(filepath.Join(data, "wichtig.db"), []byte("x"), 0o644)
	if err := m.RemoveApp(ctx, "whoami", false); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(runner.commands, func(c string) bool { return strings.HasSuffix(c, "down --remove-orphans") }) {
		t.Errorf("no compose down in %v", runner.commands)
	}
	if _, err := os.Stat(filepath.Join(data, "wichtig.db")); err != nil {
		t.Error("removing the app deleted its data")
	}
	if _, err := m.Compose("whoami"); !errors.Is(err, ErrNotFound) {
		t.Error("compose file still stored")
	}
	if err := m.RemoveApp(ctx, "whoami", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("remove twice: %v", err)
	}

	// Removing it with its data leaves nothing behind for a new install.
	geheimData := filepath.Join(m.mountRoot, "data/appdata/geheim")
	os.WriteFile(filepath.Join(geheimData, "alt.db"), []byte("x"), 0o644)
	// Not while the engine does not run (the volume is locked): nothing
	// could be taken down, and the app would only look removed.
	m.mu.Lock()
	applied := m.applied
	m.applied = ""
	m.mu.Unlock()
	if err := m.RemoveApp(ctx, "geheim", true); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("removal with data without the engine: %v", err)
	}
	if _, err := m.Compose("geheim"); err != nil {
		t.Fatalf("the app was forgotten although nothing was removed: %v", err)
	}
	m.mu.Lock()
	m.applied = applied
	m.mu.Unlock()
	runner.fail = "--rmi all"
	if err := m.RemoveApp(ctx, "geheim", true); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(runner.commands, func(c string) bool { return strings.HasSuffix(c, "down --remove-orphans --volumes") }) {
		t.Errorf("no compose down with volumes in %v", runner.commands)
	}
	if _, err := os.Stat(geheimData); !os.IsNotExist(err) {
		t.Errorf("data folder kept: %v", err)
	}
	if _, err := m.store.Read("apps/geheim/.env"); err == nil {
		t.Error("secrets kept")
	}
	if err := m.CreateApp(ctx, "geheim", "services:\n  web:\n    image: traefik/whoami\n", nil); err != nil {
		t.Errorf("installing again: %v", err)
	}
}

func TestUpdateHints(t *testing.T) {
	m, runner, calls := newTestManager(t)
	ctx := context.Background()
	m.applied = "/somewhere"
	m.SetSettings(Settings{Enabled: true, Volume: "data"}, []string{"data"})
	m.store.Write("apps/whoami/compose.yaml", []byte("services: {}"))

	// Before the registries were asked nothing is claimed.
	for _, c := range m.Status(ctx).Containers {
		if c.UpdateAvailable {
			t.Errorf("%s: update claimed without a check", c.Name)
		}
	}
	if err := m.CheckUpdates(ctx); err != nil {
		t.Fatal(err)
	}
	status := m.Status(ctx)
	stopped, web := status.Containers[0], status.Containers[1]
	// The registry has "new" for traefik/whoami while the container runs "old".
	if !web.UpdateAvailable || stopped.UpdateAvailable || status.UpdatesChecked.IsZero() {
		t.Errorf("update hints: web=%v stopped=%v checked=%v", web.UpdateAvailable, stopped.UpdateAvailable, status.UpdatesChecked)
	}
	if web.PublicURL != "https://cloud.example.org/app" || web.Icon != "https://example.org/icon.png" {
		t.Fatalf("app metadata lost: %+v", web)
	}
	if web.WebUI != "8080" {
		t.Errorf("webui = %q", web.WebUI)
	}
	if !slices.Contains(*calls, "registry traefik/whoami/json") {
		t.Errorf("registry not asked: %v", *calls)
	}

	if err := m.UpdateApp(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("updating an unknown app: %v", err)
	}
	if err := m.UpdateApp(ctx, "whoami"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && m.Status(ctx).Jobs["whoami"].State == "running" {
		time.Sleep(10 * time.Millisecond)
	}
	all := strings.Join(runner.commands, "\n")
	pull := strings.Index(all, "pull --quiet")
	up := strings.Index(all, "up --detach")
	if pull < 0 || up < pull {
		t.Errorf("update must pull, then recreate:\n%s", all)
	}
}

func TestSetCompose(t *testing.T) {
	m, runner, _ := newTestManager(t)
	ctx := context.Background()
	m.SetSettings(Settings{Enabled: true, Volume: "data"}, []string{"data"})
	m.applied = m.dataRoot("data")
	m.store.Write("apps/whoami/compose.yaml", []byte("services:\n  web:\n    image: old\n"))

	if err := m.SetCompose(ctx, "nope", "services: {}"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown app: %v", err)
	}
	runner.fail = "config --quiet"
	if err := m.SetCompose(ctx, "whoami", "services: 1"); !errors.Is(err, ErrInvalid) {
		t.Errorf("rejected file: %v", err)
	}
	if stored, _ := m.Compose("whoami"); !strings.Contains(stored, "image: old") {
		t.Error("a rejected compose file replaced the stored one")
	}
	runner.fail = ""
	if err := m.SetCompose(ctx, "whoami", "services:\n  web:\n    image: new\n"); err != nil {
		t.Fatal(err)
	}
	if stored, _ := m.Compose("whoami"); !strings.Contains(stored, "image: new") {
		t.Errorf("stored = %q", stored)
	}
	// A second change while the first is being applied has to wait.
	if err := m.SetCompose(ctx, "whoami", "services:\n  web:\n    image: newer\n"); err != nil && !errors.Is(err, ErrBusy) {
		t.Errorf("concurrent change: %v", err)
	}
}

func TestEngineDoesNotReportReadyBeforeDataRootApplied(t *testing.T) {
	m, _, _ := newTestManager(t)
	if m.Status(context.Background()).Running {
		t.Fatal("socket answering before reconciliation is not ready for app installation")
	}
	m.applied = m.dataRoot("data")
	if !m.Status(context.Background()).Running {
		t.Fatal("applied engine should be ready")
	}
}

func TestDismissJob(t *testing.T) {
	m := &Manager{jobs: map[string]*Job{
		"failed":  {State: "failed", Output: "unauthorized"},
		"running": {State: "running"},
	}}
	if err := m.DismissJob("failed"); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.jobs["failed"]; ok {
		t.Error("failed job still there")
	}
	if err := m.DismissJob("running"); !errors.Is(err, ErrBusy) {
		t.Errorf("running job: %v, want ErrBusy", err)
	}
	if err := m.DismissJob("unknown"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown job: %v, want ErrNotFound", err)
	}
}

func TestRestartOfTitandKeepsTheEngineRunning(t *testing.T) {
	m, runner, _ := newTestManager(t)
	ctx := context.Background()
	if err := m.SetSettings(Settings{Enabled: true, Volume: "data"}, []string{"data"}); err != nil {
		t.Fatal(err)
	}
	if err := m.reconcile(ctx, []string{"data"}); err != nil {
		t.Fatal(err)
	}

	// titand starts again, as after an app update; the engine still runs.
	again := NewManager(m.store, m.configDir)
	again.runner, again.api, again.mountRoot, again.daemonConfig = runner, m.api, m.mountRoot, m.daemonConfig
	if err := again.Load(); err != nil {
		t.Fatal(err)
	}
	runner.commands = nil
	if err := again.reconcile(ctx, []string{"data"}); err != nil {
		t.Fatal(err)
	}
	for _, command := range runner.commands {
		if strings.Contains(command, "stop") || strings.Contains(command, "systemctl start") {
			t.Errorf("the engine was restarted with titand: %v", runner.commands)
		}
	}
	if !again.engineRunning() {
		t.Error("the running engine was not taken over")
	}

	// An engine that is not running is started as before.
	third := NewManager(m.store, m.configDir)
	third.runner, third.api, third.mountRoot, third.daemonConfig = runner, m.api, m.mountRoot, m.daemonConfig
	third.Load()
	runner.commands, runner.fail = nil, "is-active"
	if err := third.reconcile(ctx, []string{"data"}); err != nil {
		t.Fatal(err)
	}
	if last := runner.commands[len(runner.commands)-1]; last != "systemctl start docker.service" {
		t.Errorf("a stopped engine was not started: %v", runner.commands)
	}
}

// The configuration of an older titand lacks the shutdown timeout. After an
// app update the engine takes it with a reload: its containers keep running.
func TestOlderEngineConfigurationIsReloadedNotRestarted(t *testing.T) {
	m, runner, _ := newTestManager(t)
	ctx := context.Background()
	m.SetSettings(Settings{Enabled: true, Volume: "data"}, []string{"data"})
	if err := m.reconcile(ctx, []string{"data"}); err != nil {
		t.Fatal(err)
	}
	current, _ := os.ReadFile(m.daemonConfig)
	if !strings.Contains(string(current), `"shutdown-timeout": 60`) {
		t.Fatalf("daemon.json: %s", current)
	}
	var older map[string]any
	json.Unmarshal(current, &older)
	delete(older, "shutdown-timeout")
	data, _ := json.MarshalIndent(older, "", "  ")
	os.WriteFile(m.daemonConfig, data, 0o644)

	again := NewManager(m.store, m.configDir)
	again.runner, again.api, again.mountRoot, again.daemonConfig = runner, m.api, m.mountRoot, m.daemonConfig
	again.Load()
	runner.commands = nil
	if err := again.reconcile(ctx, []string{"data"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(runner.commands, "systemctl reload docker.service") || slices.ContainsFunc(runner.commands, func(c string) bool { return strings.Contains(c, "stop") }) {
		t.Fatalf("commands: %v", runner.commands)
	}
	if current, _ := os.ReadFile(m.daemonConfig); !strings.Contains(string(current), `"shutdown-timeout"`) {
		t.Fatal("timeout not written")
	}
	// Anything else that differs still restarts the engine.
	if sameDaemon([]byte(`{"data-root":"/a"}`), []byte(`{"data-root":"/b","shutdown-timeout":60}`)) {
		t.Fatal("other data root taken as the same")
	}
}

// A registry error must never become a false "all current" result.
func TestUpdateFailureRemainsUnknown(t *testing.T) {
	m, _, _ := newTestManager(t)
	m.applied = "/somewhere"
	m.SetSettings(Settings{Enabled: true, Volume: "data"}, []string{"data"})
	original := m.api.http.Transport
	m.api.http.Transport = updateFailTransport{base: original}
	if err := m.CheckUpdates(context.Background()); err != nil {
		t.Fatal(err)
	}
	state := m.Status(context.Background())
	if len(state.Containers) != 2 {
		t.Fatalf("no containers: %+v", state)
	}
	for _, c := range state.Containers {
		if c.UpdateState != "failed" || c.UpdateError == "" || c.UpdateAvailable {
			t.Fatalf("false result: %+v", c)
		}
	}
	if state.UpdatesChecked.IsZero() {
		t.Fatal("missing check time")
	}
}

type updateFailTransport struct{ base http.RoundTripper }

func (r updateFailTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.Contains(req.URL.Path, "/distribution/") {
		return nil, errors.New("registry unavailable")
	}
	return r.base.RoundTrip(req)
}

func TestJobLogKeepsOneLinePerImageAndLayer(t *testing.T) {
	var log jobLog
	for _, line := range []string{
		"web Pulling",
		"034d6572bf28 Pulling fs layer",
		"034d6572bf28 Downloading [>     ]  32.1kB/2.206MB",
		"034d6572bf28 Downloading [===>  ]  1.703MB/2.206MB",
		"Container web-1 Created",
		"034d6572bf28 Pull complete",
		"web Pulled",
	} {
		log.add(line)
	}
	want := "web Pulled\n034d6572bf28 Pull complete\nContainer web-1 Created"
	if got := log.String(); got != want {
		t.Errorf("log = %q, want %q", got, want)
	}
}

// An engine that accepts the exec connection but never answers must not
// hold the console request forever.
func TestExecStartGivesUpWithContext(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "docker.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { conn.Close() })
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		stream, err := newClient(socket).execStart(ctx, "abc")
		if stream != nil {
			stream.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("execStart succeeded without an answer")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("execStart still waits for an engine that does not answer")
	}
}

// After the handshake the terminal has no deadline, even once the context
// of the request that opened it is over.
func TestExecStartTerminalOutlivesHandshake(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "docker.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		req, err := http.ReadRequest(reader)
		if err != nil {
			return
		}
		req.Body.Close()
		conn.Write([]byte("HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n"))
		time.Sleep(300 * time.Millisecond)
		conn.Write([]byte("hello"))
	}()
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := newClient(socket).execStart(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	cancel()
	buf := make([]byte, 5)
	if _, err := io.ReadFull(stream, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("terminal read %q, %v", buf, err)
	}
}

// A build that prints without end must not grow titand's memory.
func TestJobLogIsBounded(t *testing.T) {
	var log jobLog
	log.add("034d6572bf28 Pulling fs layer")
	for i := range 100000 {
		log.add("step " + itoa(uint64(i)) + strings.Repeat("x", 10))
	}
	log.add(strings.Repeat("y", 1<<20))
	log.add("034d6572bf28 Pull complete")
	log.add("last line")
	if len(log.lines) > jobLogLines {
		t.Errorf("job log keeps %d lines", len(log.lines))
	}
	for _, line := range log.lines {
		if len(line) > jobLineMax+len("…") {
			t.Fatalf("job log keeps a line of %d bytes", len(line))
		}
	}
	if !strings.HasSuffix(log.String(), "\n034d6572bf28 Pull complete\nlast line") {
		t.Errorf("tail of the log: %q", log.String()[len(log.String())-80:])
	}
	// The index still points at the right lines after trimming.
	log.add("034d6572bf28 Already exists")
	if !strings.HasSuffix(log.String(), "\n034d6572bf28 Already exists\nlast line") {
		t.Errorf("progress line not updated in place: %q", log.String()[len(log.String())-80:])
	}
}

// ctxRunner fails commands whose context is already over, like exec does.
type ctxRunner struct{ fakeRunner }

func (r *ctxRunner) Run(ctx context.Context, stdin string, name string, args ...string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return r.fakeRunner.Run(ctx, stdin, name, args...)
}

// Closing the page that removes an app must not stop "down" halfway.
func TestRemoveAppOutlivesRequest(t *testing.T) {
	m, _, _ := newTestManager(t)
	runner := &ctxRunner{}
	m.runner = runner
	m.applied = "/somewhere"
	m.SetSettings(Settings{Enabled: true, Volume: "data"}, []string{"data"})
	m.store.Write("apps/whoami/compose.yaml", []byte("services: {}"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.RemoveApp(ctx, "whoami", false); err != nil {
		t.Fatalf("remove with a closed request: %v", err)
	}
	if !slices.ContainsFunc(runner.commands, func(c string) bool { return strings.HasSuffix(c, "down --remove-orphans") }) {
		t.Errorf("no compose down in %v", runner.commands)
	}
	if _, err := m.Compose("whoami"); !errors.Is(err, ErrNotFound) {
		t.Error("compose file still stored")
	}
}
