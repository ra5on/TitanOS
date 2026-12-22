// Package docker runs the Docker engine on a volume and manages
// containers and Compose apps.
//
// Everything Docker stores (images, containers, volumes) lives on a volume
// the administrator picks, never in the RAM overlay. The engine therefore
// only runs while that volume is mounted.
package docker

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
	"github.com/ra5on/TitanOS/backend/internal/diskwake"
	"github.com/ra5on/TitanOS/backend/internal/hardware"
	"github.com/ra5on/TitanOS/backend/internal/run"
)

const (
	settingsFile = "docker/settings.json"
	appsDir      = "apps"
	socketPath   = "/run/docker.sock"
	daemonConfig = "/etc/docker/daemon.json"
	// historyLength is the number of CPU samples kept per container for
	// the sparkline (one every sampleInterval).
	historyLength  = 30
	sampleInterval = 5 * time.Second
	// updateInterval is how often the registries are asked for newer images.
	// Registries limit anonymous requests, so not too often.
	updateInterval = 12 * time.Hour
)

var (
	ErrNotLoaded     = errors.New("docker: configuration could not be read from /config")
	ErrUnknownVolume = errors.New("docker: no such volume")
	ErrNotRunning    = errors.New("docker: the engine is not running")
	ErrInvalidName   = errors.New("docker: invalid app name")
	ErrExists        = errors.New("docker: an app with this name exists")
	ErrNotFound      = errors.New("docker: not found")
	ErrBusy          = errors.New("docker: the app is being set up")
	ErrInvalid       = errors.New("docker: invalid compose file")
	ErrInvalidEnv    = errors.New("docker: invalid variable")
	ErrDisabled      = errors.New("docker: not available in development mode")
)

// Settings is /config/docker/settings.json.
type Settings struct {
	Enabled bool `json:"enabled"`
	// Volume holds Docker's data and the apps' data folders.
	Volume string `json:"volume"`
}

// Port is a published port of a container.
type Port struct {
	Host      int    `json:"host"`
	Container int    `json:"container"`
	Protocol  string `json:"protocol"`
}

// Container is a container as shown in the UI.
type Container struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image"`
	// State is Docker's: running, exited, created, restarting, paused, dead.
	State string `json:"state"`
	// Since is when the container started, or stopped if it is not running.
	Since time.Time `json:"since"`
	// StatusText is Docker's own status text with health and exit code
	// ("Up 2 hours (unhealthy)", "Exited (1) 3 minutes ago"); 1.83, from
	// the same list, no further call.
	StatusText string `json:"statusText,omitempty"`
	// RestartCount is how often the restart policy started it again since
	// it was last started by hand or with the engine.
	RestartCount int    `json:"restartCount,omitempty"`
	Ports        []Port `json:"ports"`
	// HostNetwork containers use the NAS's network directly and publish no
	// ports; the firewall cannot tell which of the NAS's ports are theirs.
	HostNetwork bool `json:"hostNetwork,omitempty"`
	// App is the Compose project the container belongs to, if any.
	App     string `json:"app"`
	Service string `json:"service"`
	// Managed is true for apps whose compose file TitanOS keeps in /config.
	Managed     bool      `json:"managed"`
	CPUPercent  float64   `json:"cpuPercent"`
	MemoryBytes uint64    `json:"memoryBytes"`
	CPUHistory  []float64 `json:"cpuHistory"`
	// WebUI is the address of the app's own web interface, from the label
	// "titanos.webui": a host port ("8096"), a port with a path
	// ("8096/admin") or a full URL. Empty if the label is not set.
	WebUI     string `json:"webui"`
	PublicURL string `json:"publicUrl"`
	// ProxyURL is the app's own HTTPS name through titand, if it has one
	// (see package appproxy); the API fills it in.
	ProxyURL string `json:"proxyUrl,omitempty"`
	// TailnetURL is the app's own device in the tailnet
	// (https://<name>.<tailnet>.ts.net) while it runs; the API fills it in.
	TailnetURL string `json:"tailnetUrl,omitempty"`
	Icon       string `json:"icon"`
	// UpdateAvailable is true when the registry has a newer image for the
	// container's tag than the one it runs.
	UpdateAvailable bool   `json:"updateAvailable"`
	UpdateState     string `json:"updateState"`
	UpdateError     string `json:"updateError,omitempty"`
}

// WebUILabel tells TitanOS where the web interface of a container is.
const WebUILabel = "titanos.webui"

// Job is the setup of an app: pulling images and creating containers.
type Job struct {
	State  string `json:"state"` // running, done, failed
	Output string `json:"output"`
	// Code names a known cause of a failed job for the page: "timeout"
	// when docker compose was stopped at its time limit. Empty otherwise.
	Code string `json:"code,omitempty"`
}

// Status is everything the Docker page shows.
type Status struct {
	Settings Settings `json:"settings"`
	// Running is whether the engine answers.
	Running    bool           `json:"running"`
	Version    string         `json:"version"`
	Containers []Container    `json:"containers"`
	Apps       []string       `json:"apps"`
	Jobs       map[string]Job `json:"jobs"`
	// UpdatesChecked is when the registries were last asked; zero if never.
	UpdatesChecked time.Time `json:"updatesChecked"`
}

type sample struct {
	cpu, system uint64
	history     []float64
	memory      uint64
	since       time.Time
	restarts    int
}

// Manager keeps the engine in line with the settings and answers the UI.
type Manager struct {
	NetworkResolver func(string) (string, string, bool)
	NetworkLease    func() (func(), error)
	lanMu           sync.Mutex
	lanUsers        sync.RWMutex
	lan             []LANNetwork
	lanErrors       map[string]string
	Ready           func() bool // drivers must be active before Docker autostarts containers
	// KeepImages names the images features of TitanOS keep while they are
	// set up (digest → reason, "nvr" or "speech"; N-102-29): the cleanup
	// leaves them even when no container uses them (switched off, volume
	// missing). Called without locks
	// of this manager held.
	KeepImages      func() map[string]string
	HardwareDevices func(context.Context) []hardware.ContainerDevice
	RefreshCDI      func(context.Context) error
	// hardwareMu guards only short critical sections: GPU leases, the
	// composing count and engine/container lifecycle calls. Long work
	// (compose up, app backups) runs without it. A container stop or a VM
	// start holds it for as long as they take: the loops do not wait for
	// it (reconcile tries, LeasedHardware reads leasedNow).
	hardwareMu     sync.Mutex
	hardwareRunDir string
	gpuLeases      map[string]gpuLease
	// leasedNow is a copy of the devices in gpuLeases, renewed with every
	// change of the leases; guarded by leasedMu, not hardwareMu.
	leasedMu  sync.Mutex
	leasedNow map[string]bool
	// composing holds the hardware of each running `docker compose up`,
	// resolved against the leases of its start; guarded by hardwareMu.
	composing map[string]composeUse

	store  *config.Store
	runner run.Runner
	api    *client
	// Disabled leaves the system alone. Set in development mode.
	Disabled bool
	// ViewerNamePrefix replaces ViewerPrefix for the viewer's own objects
	// (tests next to real viewers); empty keeps it.
	ViewerNamePrefix string
	// Timezone names the time zone of the NAS for the update window.
	Timezone func() string
	// ExternalBusy holds automatic updates back while other NAS work runs.
	ExternalBusy func() bool
	// OnEvent reports automatic updates (notifications).
	OnEvent func(severity, kind, subject string)
	auto    autoUpdates
	// df caches the slow disk usage answer of the engine (resources.go).
	df dfCache
	// configDir is where /config lives, for the paths given to docker compose.
	configDir    string
	mountRoot    string
	daemonConfig string

	mu       sync.Mutex
	settings Settings
	loaded   bool
	applied  string // the data root the engine was last started with
	samples  map[string]*sample
	jobs     map[string]*Job
	appList  []string // apps in /config; nil until read
	// opens caches x-titanos.opens per app (opens.go); nil with appList.
	opens map[string]openEntry
	// appsGeneration grows with every forgetApps (opens.go).
	appsGeneration uint64
	backups        int // open BackupLeases; no container lifecycle changes
	// cleaning counts running cleanups of images and volumes (resources.go);
	// no app job starts meanwhile, or it could lose an image it just pulled.
	cleaning int
	// backupStopped are containers the open backup stopped and will start
	// again; a VM must not take their hardware meanwhile.
	backupStopped map[string]bool

	// What the registries said the last time they were asked.
	remote         map[string]string   // image reference → digest
	local          map[string][]string // image ID → digests it is known under
	updatesChecked time.Time
	updateErrors   map[string]string // image reference or image ID → problem
	// imageRefs: container ID → image reference, see imageRef.
	imageRefMu sync.Mutex
	imageRefs  map[string]string
	// checkingUpdates is set while the loop's update check runs beside it.
	checkingUpdates atomic.Bool
	// loadTries and loadAfter pace the reading of unreadable settings.
	loadTries int
	loadAfter time.Time
}

// NewManager returns a manager working on the real system.
func NewManager(store *config.Store, configDir string) *Manager {
	return &Manager{hardwareRunDir: "/run/titanos-hardware", gpuLeases: map[string]gpuLease{}, composing: map[string]composeUse{}, backupStopped: map[string]bool{},
		store: store, runner: run.Exec{}, api: newClient(socketPath), configDir: configDir, mountRoot: "/mnt", daemonConfig: daemonConfig,
		samples: map[string]*sample{}, jobs: map[string]*Job{}, remote: map[string]string{}, local: map[string][]string{}, imageRefs: map[string]string{},
	}
}

// Load reads the settings from /config.
func (m *Manager) Load() error {
	var lan []LANNetwork
	if err := m.store.ReadJSON(lanFile, &lan); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	m.lanMu.Lock()
	m.lan = lan
	m.lanErrors = map[string]string{}
	m.lanMu.Unlock()
	var settings Settings
	err := m.store.ReadJSON(settingsFile, &settings)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings = settings
	m.loaded = true
	return nil
}

// Loaded reports whether the settings were read from /config; until then an
// empty answer says nothing.
func (m *Manager) Loaded() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loaded
}

// SetSettings turns Docker on or off and picks its volume.
func (m *Manager) SetSettings(settings Settings, volumes []string) error {
	if m.Disabled {
		return ErrDisabled
	}
	if settings.Enabled && !slices.Contains(volumes, settings.Volume) {
		return ErrUnknownVolume
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.loaded {
		return ErrNotLoaded
	}
	if err := m.store.WriteJSON(settingsFile, settings); err != nil {
		return err
	}
	m.settings = settings
	return nil
}

// Current returns the settings in use.
func (m *Manager) Current() Settings { return m.current() }

func (m *Manager) current() Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settings
}

// dataRoot is where Docker keeps its data on the volume.
func (m *Manager) dataRoot(volume string) string {
	return filepath.Join(m.mountRoot, volume, ".titanos", "docker")
}

// appData is the folder relative paths in an app's compose file refer to.
func (m *Manager) appData(volume, app string) string {
	return filepath.Join(m.mountRoot, volume, "appdata", app)
}

// Run starts and stops the engine as settings and mounted volumes change,
// and samples the containers, until ctx is done.
func (m *Manager) Run(ctx context.Context, mounted func() []string) {
	ticker := time.NewTicker(sampleInterval)
	defer ticker.Stop()
	for {
		m.mu.Lock()
		loaded := m.loaded
		m.mu.Unlock()
		if !loaded {
			m.retryLoad(time.Now())
		} else if !m.Disabled {
			if err := m.reconcile(ctx, mounted()); err != nil {
				slog.Error("docker engine", "err", err)
			}
			m.ReconcileLAN(ctx)
			m.sample(ctx)
			m.mu.Lock()
			due := m.applied != "" && time.Since(m.updatesChecked) > updateInterval
			m.mu.Unlock()
			if due {
				m.checkUpdatesBeside(ctx)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// retryLoad reads the settings again while they could not be read, at
// first every round, then less often (up to every ten minutes): the stick
// is not read every five seconds for a file that stays broken.
func (m *Manager) retryLoad(now time.Time) {
	m.mu.Lock()
	wait := now.Before(m.loadAfter)
	m.mu.Unlock()
	if wait {
		return
	}
	if err := m.Load(); err == nil {
		return
	}
	m.mu.Lock()
	m.loadTries++
	m.loadAfter = now.Add(min(sampleInterval<<min(m.loadTries, 7), 10*time.Minute))
	m.mu.Unlock()
}

// checkUpdatesBeside asks the registries without holding the loop up (the
// check may take two minutes); one check at a time.
func (m *Manager) checkUpdatesBeside(ctx context.Context) {
	if !m.checkingUpdates.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer m.checkingUpdates.Store(false)
		_ = m.CheckUpdates(ctx) // only refreshes the update hints; the next round tries again
	}()
}

// reconcile makes the engine run exactly when Docker is enabled and its
// volume is mounted. While a container action or a VM start holds
// hardwareMu it does nothing; the next round tries again.
func (m *Manager) reconcile(ctx context.Context, mounted []string) error {
	if !m.hardwareMu.TryLock() {
		return nil
	}
	defer m.hardwareMu.Unlock()
	settings := m.current()
	want := ""
	if settings.Enabled && slices.Contains(mounted, settings.Volume) {
		want = m.dataRoot(settings.Volume)
	}
	m.mu.Lock()
	applied := m.applied
	m.mu.Unlock()
	if want == applied {
		return nil
	}
	// A running compose up or app backup owns the containers; retry on the
	// next tick. Only a vanished data volume stops the engine regardless.
	if (len(m.composing) > 0 || m.backupActive()) && !(applied != "" && !slices.Contains(mounted, settings.Volume)) {
		return nil
	}

	daemon, _ := json.MarshalIndent(map[string]any{
		"data-root":  want,
		"log-driver": "json-file",
		// Optional GPU plugins publish CDI descriptions in /run/cdi. Docker
		// reads them at container start; enabling a plugin needs no restart.
		"features": map[string]bool{"cdi": true},
		// Logs live on the volume too; keep them from growing without end.
		"log-opts": map[string]string{"max-size": "10m", "max-file": "3"},
		// Before a restart or shutdown titand stops the engine (package
		// shutdown): each container gets a minute to end, not ten seconds.
		"shutdown-timeout": shutdownTimeout,
	}, "", "  ")
	daemon = append(daemon, '\n')
	// titand was restarted (an app update), the engine was not: it runs
	// with exactly this configuration, and its containers keep running.
	if applied == "" && want != "" {
		if current, err := os.ReadFile(m.daemonConfig); err == nil && sameDaemon(current, daemon) {
			if _, err := m.runner.Run(ctx, "", "systemctl", "is-active", "--quiet", "docker.service"); err == nil {
				// Written by an older titand, without the shutdown timeout:
				// the engine takes that one without a restart.
				if string(current) != string(daemon) {
					if err := os.WriteFile(m.daemonConfig, daemon, 0o644); err == nil {
						_, _ = m.runner.Run(ctx, "", "systemctl", "reload", "docker.service") // the engine keeps running with the old settings until its next start
					}
				}
				m.mu.Lock()
				m.applied = want
				m.mu.Unlock()
				slog.Info("docker engine runs already", "data", want)
				return nil
			}
		}
	}
	// A fresh start waits for Ready (plugins healthy, PLAN 73: TitanOS ready
	// with its shares); an engine that runs already was adopted above.
	if want != "" && m.Ready != nil && !m.Ready() {
		return nil
	}
	if want != "" && len(m.gpuLeases) > 0 {
		return fmt.Errorf("%w: return VM GPUs before restarting Docker", ErrInvalid)
	}
	// Stop first: the engine must never run with a data root that is gone,
	// and a changed data root needs a restart anyway.
	if _, err := m.runner.Run(ctx, "", "systemctl", "stop", "docker.socket", "docker.service"); err != nil {
		return err
	}
	if want != "" {
		if err := os.MkdirAll(want, 0o710); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(m.daemonConfig), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(m.daemonConfig, daemon, 0o644); err != nil {
			return err
		}
		if _, err := m.runner.Run(ctx, "", "systemctl", "start", "docker.service"); err != nil {
			return err
		}
		slog.Info("docker engine started", "data", want)
	} else if applied != "" {
		slog.Info("docker engine stopped")
	}
	m.mu.Lock()
	m.applied = want
	m.mu.Unlock()
	return nil
}

// shutdownTimeout is how long the engine gives each container to end
// when it stops (seconds). docker.service may take longer than that.
const shutdownTimeout = 60

// sameDaemon says whether two engine configurations differ at most in
// what the engine reloads without a restart (the shutdown timeout).
func sameDaemon(a, b []byte) bool {
	var x, y map[string]any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	delete(x, "shutdown-timeout")
	delete(y, "shutdown-timeout")
	xs, _ := json.Marshal(x)
	ys, _ := json.Marshal(y)
	return string(xs) == string(ys)
}

// RunningContainers names the containers that run, for the list shown
// while the NAS is prepared for going down.
func (m *Manager) RunningContainers(ctx context.Context) []string {
	m.mu.Lock()
	ready := m.applied != ""
	m.mu.Unlock()
	if m.Disabled || !ready {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	containers, err := m.api.containers(ctx)
	if err != nil {
		return nil
	}
	var names []string
	for _, c := range containers {
		if c.State == "running" && len(c.Names) > 0 {
			names = append(names, strings.TrimPrefix(c.Names[0], "/"))
		}
	}
	return names
}

// ContainerNames maps the ids of all containers to their names, for the
// task manager (which container a process belongs to). Nil while Docker
// is off or not ready.
func (m *Manager) ContainerNames(ctx context.Context) map[string]string {
	m.mu.Lock()
	ready := m.applied != ""
	m.mu.Unlock()
	if m.Disabled || !ready {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	containers, err := m.api.containers(ctx)
	if err != nil {
		return nil
	}
	names := make(map[string]string, len(containers))
	for _, c := range containers {
		if len(c.Names) > 0 {
			names[c.ID] = strings.TrimPrefix(c.Names[0], "/")
		}
	}
	return names
}

// StopEngine ends the engine and so all containers, each with its stop
// timeout. Unlike stopping them one by one this keeps their restart
// policies: apps with "unless-stopped" come back after the restart.
func (m *Manager) StopEngine(ctx context.Context) error {
	if m.Disabled {
		return nil
	}
	_, err := m.runner.Run(ctx, "", "systemctl", "stop", "docker.socket", "docker.service")
	return err
}

// StartEngine starts it again when going down was called off.
func (m *Manager) StartEngine(ctx context.Context) error {
	m.mu.Lock()
	applied := m.applied
	m.mu.Unlock()
	if m.Disabled || applied == "" {
		return nil
	}
	diskwake.NotePath(applied, diskwake.DockerData, "")
	_, err := m.runner.Run(ctx, "", "systemctl", "start", "docker.service")
	return err
}

// noteStart says that a container is about to be started from the data
// root: it is what woke the disks of Docker's volume if they slept (RAM
// only, no I/O). Volumes the container mounts from elsewhere are not known
// here.
func (m *Manager) noteStart(what string) {
	m.mu.Lock()
	applied := m.applied
	m.mu.Unlock()
	diskwake.NotePath(applied, diskwake.ContainerStart, what)
}

// DataRoot is the folder the engine runs on ("" while it does not run),
// from RAM.
func (m *Manager) DataRoot() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applied
}

// sample reads CPU and memory of the running containers.
func (m *Manager) sample(ctx context.Context) {
	m.mu.Lock()
	running := m.applied != ""
	m.mu.Unlock()
	if !running {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, sampleInterval)
	defer cancel()
	containers, err := m.api.containers(ctx)
	if err != nil {
		return
	}
	seen := map[string]bool{}
	for _, c := range containers {
		seen[c.ID] = true
		var inspect apiInspect
		_ = m.api.getJSON(ctx, "/containers/"+c.ID+"/json", nil, &inspect) // a container that cannot be inspected keeps the zero time
		since := inspect.State.FinishedAt
		var stats apiStats
		var statsErr error
		if c.State == "running" {
			since = inspect.State.StartedAt
			stats, statsErr = m.api.stats(ctx, c.ID)
		}

		m.mu.Lock()
		s := m.samples[c.ID]
		if s == nil {
			s = &sample{}
			m.samples[c.ID] = s
		}
		s.restarts = inspect.RestartCount
		if statsErr != nil {
			// No answer this round: CPU and memory stay as they were
			// instead of dropping to 0.
			s.since = since
			m.mu.Unlock()
			continue
		}
		percent := 0.0
		if c.State == "running" && s.system > 0 && stats.CPUStats.SystemUsage > s.system && stats.CPUStats.CPUUsage.TotalUsage >= s.cpu {
			cpus := max(stats.CPUStats.OnlineCPUs, 1)
			percent = 100 * float64(cpus) * float64(stats.CPUStats.CPUUsage.TotalUsage-s.cpu) / float64(stats.CPUStats.SystemUsage-s.system)
		}
		s.cpu, s.system = stats.CPUStats.CPUUsage.TotalUsage, stats.CPUStats.SystemUsage
		s.history = append(s.history, percent)
		if len(s.history) > historyLength {
			s.history = s.history[len(s.history)-historyLength:]
		}
		// What `docker stats` shows: usage without the page cache.
		s.memory = stats.MemoryStats.Usage
		if cache := stats.MemoryStats.Stats["inactive_file"]; cache < s.memory {
			s.memory -= cache
		}
		s.since = since
		m.mu.Unlock()
	}
	m.mu.Lock()
	for id := range m.samples {
		if !seen[id] {
			delete(m.samples, id)
		}
	}
	m.mu.Unlock()
}

// Status returns settings, engine state, containers and apps.
func (m *Manager) Status(ctx context.Context) Status {
	status := Status{Settings: m.current(), Containers: []Container{}, Apps: []string{}, Jobs: map[string]Job{}}
	m.mu.Lock()
	for name, job := range m.jobs {
		status.Jobs[name] = *job
	}
	apps := m.knownApps()
	ready := m.applied != ""
	m.mu.Unlock()
	status.Apps = apps
	if m.Disabled || !ready {
		return status
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	version, err := m.api.version(ctx)
	if err != nil {
		return status
	}
	containers, err := m.api.containers(ctx)
	if err != nil {
		// Without the list the page would take every app for one
		// without containers.
		return status
	}
	status.Running, status.Version = true, version
	m.forgetImageRefs(containers)
	for i := range containers {
		// Without an answer the ID stays, and the next status asks again.
		containers[i].Image, _ = m.imageRef(ctx, containers[i])
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	status.UpdatesChecked = m.updatesChecked
	for _, c := range containers {
		container := Container{
			ID: c.ID, Image: c.Image, State: c.State, StatusText: c.Status, Ports: []Port{}, CPUHistory: []float64{},
			App: c.Labels["com.docker.compose.project"], Service: c.Labels["com.docker.compose.service"],
		}
		if len(c.Names) > 0 {
			container.Name = strings.TrimPrefix(c.Names[0], "/")
		}
		container.Managed = slices.Contains(apps, container.App)
		container.HostNetwork = c.HostConfig.NetworkMode == "host"
		container.WebUI = c.Labels[WebUILabel]
		container.PublicURL = c.Labels["titanos.public-url"]
		container.Icon = c.Labels["titanos.icon"]
		container.UpdateState = "not_checked"
		fixed := fixedImage(c.Image, c.ImageID)
		if fixed {
			container.UpdateState = "pinned"
		} else if problem := cmp.Or(m.updateErrors[c.Image], m.updateErrors[c.ImageID]); problem != "" {
			container.UpdateState = "failed"
			container.UpdateError = problem
		}
		if remote := m.remote[c.Image]; remote != "" && !fixed {
			if digests, known := m.local[c.ImageID]; known && len(digests) > 0 && container.UpdateError == "" {
				container.UpdateState = "current"
				if !slices.Contains(digests, remote) {
					container.UpdateAvailable = true
					container.UpdateState = "available"
				}
			}
		}
		for _, p := range c.Ports {
			port := Port{Host: p.PublicPort, Container: p.PrivatePort, Protocol: p.Type}
			// Docker lists a port once per address family.
			if p.PublicPort != 0 && !slices.Contains(container.Ports, port) {
				container.Ports = append(container.Ports, port)
			}
		}
		sort.Slice(container.Ports, func(i, j int) bool { return container.Ports[i].Host < container.Ports[j].Host })
		if s := m.samples[c.ID]; s != nil {
			container.Since = s.since
			container.RestartCount = s.restarts
			container.MemoryBytes = s.memory
			container.CPUHistory = slices.Clone(s.history)
			if n := len(s.history); n > 0 {
				container.CPUPercent = s.history[n-1]
			}
		}
		status.Containers = append(status.Containers, container)
	}
	sort.Slice(status.Containers, func(i, j int) bool { return status.Containers[i].Name < status.Containers[j].Name })
	return status
}

var containerIDRE = regexp.MustCompile(`^[a-f0-9]{12,64}$`)

// Action starts, stops or restarts a container.
func (m *Manager) Action(ctx context.Context, id, action string) error {
	if m.Disabled {
		return ErrDisabled
	}
	if !containerIDRE.MatchString(id) || !slices.Contains([]string{"start", "stop", "restart"}, action) {
		return ErrNotFound
	}
	// Viewers of the remote view are no apps (docs/FERNANSICHT.md).
	if m.isViewerContainer(ctx, id) {
		return ErrNotFound
	}
	if action != "stop" {
		m.noteStart(id[:min(12, len(id))])
	}
	m.hardwareMu.Lock()
	defer m.hardwareMu.Unlock()
	if m.backupActive() {
		return errBackupRunning
	}
	if action != "stop" {
		if err := m.canStartContainer(ctx, id); err != nil {
			return err
		}
	}
	err := m.api.post(ctx, "/containers/"+id+"/"+action, nil)
	if action == "start" && err != nil && strings.Contains(err.Error(), "nvidia.com/gpu=") && strings.Contains(err.Error(), "no such file or directory") {
		if repaired, repairErr := m.recreateLegacyCDI(ctx, id); repaired {
			return repairErr
		}
	}
	return mapAPIError(err)
}

// Remove stops and deletes a container. Its data in mounted folders stays.
func (m *Manager) Remove(ctx context.Context, id string) error {
	if m.Disabled {
		return ErrDisabled
	}
	if !containerIDRE.MatchString(id) {
		return ErrNotFound
	}
	// Viewers of the remote view are no apps (docs/FERNANSICHT.md).
	if m.isViewerContainer(ctx, id) {
		return ErrNotFound
	}
	res, err := m.api.do(ctx, "DELETE", "/containers/"+id, map[string][]string{"force": {"true"}})
	if err == nil {
		res.Body.Close()
	}
	return mapAPIError(err)
}

// Logs returns the last lines of a container's output.
func (m *Manager) Logs(ctx context.Context, id string, tail int) (string, error) {
	if m.Disabled {
		return "", ErrDisabled
	}
	if !containerIDRE.MatchString(id) {
		return "", ErrNotFound
	}
	// Viewers of the remote view are no apps (docs/FERNANSICHT.md).
	if m.isViewerContainer(ctx, id) {
		return "", ErrNotFound
	}
	text, err := m.api.logs(ctx, id, min(max(tail, 1), 2000))
	return text, mapAPIError(err)
}

func mapAPIError(err error) error {
	var api *apiError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &api) && api.Status == 404:
		return ErrNotFound
	case errors.As(err, &api):
		return err
	default:
		return fmt.Errorf("%w: %v", ErrNotRunning, err)
	}
}

// CheckUpdates asks the registries whether the images of the containers
// have newer versions. It needs the network and can take a while.
func (m *Manager) CheckUpdates(ctx context.Context) error {
	if m.Disabled {
		return ErrDisabled
	}
	asked := ctx
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	containers, err := m.api.containers(ctx)
	if err != nil {
		return mapAPIError(err)
	}
	remote := map[string]string{}
	local := map[string][]string{}
	problems := map[string]string{}
	for _, c := range containers {
		if c.Image, err = m.imageRef(ctx, c); err != nil {
			slog.Debug("update check: image name", "container", c.ID, "err", err)
		}
		// An image named by its ID or digest has no tag that could move.
		if fixedImage(c.Image, c.ImageID) {
			continue
		}
		// Containers with the same reference may run different images:
		// problems of the local image are kept by its ID.
		if _, done := local[c.ImageID]; !done {
			digests, err := m.api.imageDigests(ctx, c.ImageID)
			local[c.ImageID] = digests
			if err != nil {
				problems[c.ImageID] = "local image digest: " + err.Error()
			} else if len(digests) == 0 {
				problems[c.ImageID] = "local image has no comparable digest"
			}
		}
		if _, done := remote[c.Image]; !done {
			digest, err := m.api.remoteDigest(ctx, c.Image)
			if err != nil {
				slog.Debug("update check", "image", c.Image, "err", err)
				problems[c.Image] = "registry: " + err.Error()
			}
			remote[c.Image] = digest
		}
	}
	// A check whose asker went away (the page was closed) found nothing:
	// it must not replace the last result with "context canceled".
	if err := asked.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	m.remote, m.local, m.updatesChecked = remote, local, time.Now()
	m.updateErrors = problems
	m.mu.Unlock()
	return nil
}

// Console opens a shell inside a running container: "bash", "sh" or, with
// an empty name, bash where the image has it and sh everywhere else. The
// returned function tells the shell the size of the terminal.
func (m *Manager) Console(ctx context.Context, id, shell, user string) (io.ReadWriteCloser, func(cols, rows int), error) {
	if m.Disabled {
		return nil, nil, ErrDisabled
	}
	if !containerIDRE.MatchString(id) {
		return nil, nil, ErrNotFound
	}
	// Viewers of the remote view are no apps (docs/FERNANSICHT.md).
	if m.isViewerContainer(ctx, id) {
		return nil, nil, ErrNotFound
	}
	command := []string{"/bin/sh", "-c", "command -v bash >/dev/null 2>&1 && exec bash || exec sh"}
	switch shell {
	case "":
	case "bash", "sh":
		command = []string{shell}
	default:
		return nil, nil, ErrNotFound
	}
	// The user to run the shell as: empty is the one of the image; else a
	// name, UID or UID:GID that Docker resolves inside the container.
	if user != "" && !consoleUserRE.MatchString(user) {
		return nil, nil, ErrInvalid
	}
	exec, err := m.api.execCreate(ctx, id, command, user)
	if err != nil {
		return nil, nil, mapAPIError(err)
	}
	stream, err := m.api.execStart(ctx, exec)
	if err != nil {
		return nil, nil, mapAPIError(err)
	}
	resize := func(cols, rows int) {
		if cols > 0 && rows > 0 && cols <= 1000 && rows <= 1000 {
			rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			_ = m.api.execResize(rctx, exec, cols, rows) // a failed resize keeps the old terminal size
			cancel()
		}
	}
	return stream, resize, nil
}

// AppsWithUpdates returns the managed apps that have a container with a
// newer image available.
func (m *Manager) AppsWithUpdates(ctx context.Context) []string {
	var apps []string
	for _, c := range m.Status(ctx).Containers {
		if c.Managed && c.UpdateAvailable && !slices.Contains(apps, c.App) {
			apps = append(apps, c.App)
		}
	}
	return apps
}

// consoleUserRE is a user name, a UID or UID:GID for a container console.
var consoleUserRE = regexp.MustCompile(`^([a-z_][a-z0-9_-]{0,31}|[0-9]{1,10})(:[0-9]{1,10})?$`)

var errBackupRunning = fmt.Errorf("%w: an app backup is running", ErrBusy)

// ErrHardwareBusy refuses a VM start whose devices a Docker app is being
// started on, or that containers stopped by a running app backup need.
var ErrHardwareBusy = errors.New("docker: the hardware is needed by a starting app or an app backup")

// backupActive reports an open BackupLease.
func (m *Manager) backupActive() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.backups > 0
}

// Busy reports known backend-owned app work without querying the engine.
func (m *Manager) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, job := range m.jobs {
		if job.State == "running" {
			return true
		}
	}
	return false
}
