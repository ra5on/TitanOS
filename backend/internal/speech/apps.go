package speech

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/docker"
)

// Speech over Docker apps (1.52, PLAN §138-2, decisions of the owner of
// 29.11.2026): the page "Sprache" chooses one app per direction among the
// apps of the catalog it finds installed – speech to text: Whisper
// (Wyoming); text to speech: Piper (Wyoming) or Phonon. The choice holds
// for the whole NAS: the KI-Agent, the personal agent, Home Assistant.
//
// Whisper and Piper stay without the internet as the managed services were:
// they mount the folders of .titanos/speech (titand downloads the models and
// voices there with size and checksum), hang only on the internal network
// titanos-speech and publish no port. TitanOS enters model, voice, speed and
// graphics card into the app's compose file and brings it up again – only
// when an owner or administrator saves the page or moves to the apps, never
// on its own. What is handed Home Assistant's ports is checked against the
// container as it runs (inspect), not against the file: a changed app that
// has the internet, other folders of .titanos or another image gets nothing.
// Phonon loads its model from Hugging Face itself; its token stays in the
// app.

// The directions.
const (
	RoleSTT = "stt"
	RoleTTS = "tts"
)

// The engines of the apps on offer.
const (
	EngineWhisper = "whisper"
	EnginePiper   = "piper"
	EnginePhonon  = "phonon"
)

// The apps of the catalog "Zu Apps umziehen" installs.
const (
	WhisperApp = "whisper-wyoming"
	PiperApp   = "piper-wyoming"
)

// AppHost is what speech needs of Docker's apps (docker.Manager).
type AppHost interface {
	SpeechApps(ctx context.Context) ([]docker.SpeechApp, error)
	Compose(name string) (string, error)
	SetCompose(ctx context.Context, name, compose string) error
	CreateApp(ctx context.Context, name, compose string, env map[string]string) error
	AppJob(name string) (docker.Job, bool)
	SpeechNetworkID(ctx context.Context) (string, error)
}

// Errors of the apps.
var (
	ErrNoApp      = errors.New("speech: no such speech app is installed")
	ErrNotSpeech  = errors.New("speech: the app is not a speech app TitanOS knows")
	ErrNoMigrate  = errors.New("speech: the speech services are not switched on; there is nothing to move")
	ErrMigrating  = errors.New("speech: the move to apps runs already")
	errAppRefused = errors.New("speech: the app was changed in a way TitanOS does not hand speech to")
)

//go:embed apps/*.yaml
var templates embed.FS

// embeddedTemplate is the compose file of a catalog app as this version of
// TitanOS knows it: the move works also while the catalog cannot be read.
func embeddedTemplate(id string) (string, error) {
	data, err := templates.ReadFile("apps/" + id + ".yaml")
	return string(data), err
}

func appOf(s Settings, role string) string {
	if role == RoleSTT {
		return s.STTApp
	}
	return s.TTSApp
}

// Active says whether speech is in use: a managed service switched on or
// an app chosen for a direction.
func (s Settings) Active() bool { return s.Enabled || s.STTApp != "" || s.TTSApp != "" }

// engineRole is the direction an engine serves.
func engineRole(engine string) string {
	if engine == EngineWhisper {
		return RoleSTT
	}
	return RoleTTS
}

// AppView is a speech app as the page shows it.
type AppView struct {
	Name    string `json:"name"`
	Role    string `json:"role"`
	Engine  string `json:"engine"`
	Running bool   `json:"running"`
	// Busy while Docker sets it up or changes it.
	Busy bool `json:"busy,omitempty"`
	// Problem says why TitanOS hands it nothing: "image", "network",
	// "privileged", "mounts"; "setup" while TitanOS has not entered its
	// folder yet (it is chosen and saved, or moved to).
	Problem string `json:"problem,omitempty"`
	// Token: Phonon has a Hugging Face token (German needs one). Only
	// whether it has one; the token stays in the app.
	Token *bool `json:"token,omitempty"`
	// Internet: the app loads its model itself (Phonon).
	Internet bool `json:"internet,omitempty"`
}

// Migration is the move from the managed services to the apps.
type Migration struct {
	// State: running, done, failed.
	State string `json:"state"`
	// Step while it runs: install, wait.
	Step  string `json:"step,omitempty"`
	Error string `json:"error,omitempty"`
}

// imageRepository is an image reference without tag and digest.
func imageRepository(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if colon := strings.LastIndex(image, ":"); colon > strings.LastIndex(image, "/") {
		image = image[:colon]
	}
	return image
}

// pinnedImage is the image TitanOS enters for an engine; "" for Phonon,
// whose image the app keeps.
func pinnedImage(engine, device string) string {
	switch engine {
	case EngineWhisper:
		if device != "" && device != DeviceCPU {
			return WhisperRepository + ":" + WhisperVersion + "@" + WhisperGPUDigest
		}
		return WhisperRepository + ":" + WhisperVersion + "@" + WhisperDigest
	case EnginePiper:
		return PiperRepository + ":" + PiperVersion + "@" + PiperDigest
	}
	return ""
}

func engineRepository(engine string) string {
	switch engine {
	case EngineWhisper:
		return WhisperRepository
	case EnginePiper:
		return PiperRepository
	}
	return docker.PhononRepository
}

func engineDir(engine string) string {
	if engine == EngineWhisper {
		return whisperDir
	}
	return piperDir
}

// facts are what the checks of the apps compare a container with, read
// once per look from Docker.
type facts struct {
	// ids are the IDs of the pinned images here (repository@digest → ID).
	ids map[string]string
	// network is the ID of the network of the speech services, only if it
	// is that network (internal, its label); "" if there is none.
	network string
	// gpu are the CDI names of the chosen graphics card.
	gpu []string
}

func (m *Manager) lookFacts(ctx context.Context, s Settings) facts {
	f := facts{ids: map[string]string{}}
	if m.Engine != nil {
		for _, ref := range []string{WhisperRepository + "@" + WhisperDigest, WhisperRepository + "@" + WhisperGPUDigest, PiperRepository + "@" + PiperDigest} {
			ictx, cancel := context.WithTimeout(ctx, 10*time.Second)
			id, err := m.Engine.NVRImageID(ictx, ref)
			cancel()
			if err == nil && id != "" {
				f.ids[ref] = id
			}
		}
	}
	if m.Apps != nil {
		nctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		f.network, _ = m.Apps.SpeechNetworkID(nctx)
		cancel()
	}
	f.gpu, _ = m.cdi(ctx, s.Device)
	return f
}

// problem says why an app's container gets no connection, "" if none. It
// looks at the container as it runs (inspect), whatever its file says:
// "image", "network", "privileged", "mounts"; "setup" while TitanOS has not
// entered its folder yet.
func (m *Manager) problem(a docker.SpeechApp, s Settings, f facts) string {
	if imageRepository(a.Image) != engineRepository(a.Engine) || engineRole(a.Engine) != a.Role {
		return "image"
	}
	if a.Privileged || len(a.CapAdd) > 0 || a.HostSpaces || a.Unconfined || a.Devices > 0 {
		return "privileged"
	}
	if a.Engine == EnginePhonon {
		// Phonon loads its model from Hugging Face: it has a network with a
		// way out by design – so never the network of the services without
		// one, no device, and only folders of its own.
		if _, on := a.Networks[docker.SpeechNetwork]; on || len(a.CDI) > 0 {
			return "network"
		}
		for _, mount := range a.Mounts {
			if !m.ownAppFolder(a.App, mount.Source) {
				return "mounts"
			}
		}
		return ""
	}
	// Whisper and Piper: only the internal network (the real one), no port
	// of the NAS.
	if a.HostNetwork || a.Published || len(a.Networks) != 1 || f.network == "" || a.NetworkIDs[docker.SpeechNetwork] != f.network {
		return "network"
	}
	// The image this version pins for the engine and the device.
	want := WhisperRepository + "@" + WhisperDigest
	switch {
	case a.Engine == EnginePiper:
		want = PiperRepository + "@" + PiperDigest
	case s.Device != DeviceCPU && s.Device != "":
		want = WhisperRepository + "@" + WhisperGPUDigest
	}
	if f.ids[want] == "" || a.ImageID != f.ids[want] {
		return "image"
	}
	// A graphics card only for speech to text, only the chosen one.
	for _, name := range a.CDI {
		if a.Engine != EngineWhisper || !slices.Contains(f.gpu, name) {
			return "privileged"
		}
	}
	// Their only folder is their own of .titanos/speech at /config.
	own := m.hostPath(engineDir(a.Engine))
	configured, other := false, false
	for _, mount := range a.Mounts {
		source := filepath.Clean(mount.Source)
		switch {
		case s.Volume != "" && source == own && mount.Destination == "/config":
			configured = true
		case m.seesTitanOS(source):
			return "mounts"
		default:
			other = true
		}
	}
	if !configured {
		return "setup"
	}
	if other {
		return "mounts"
	}
	return ""
}

// ownAppFolder says whether a folder mounted into an app (Phonon) is one of
// its own: below its folder of appdata on a volume, one of its named
// volumes, or the clock. Links are followed first.
func (m *Manager) ownAppFolder(app, source string) bool {
	source = filepath.Clean(source)
	if source == "/etc/localtime" {
		return true
	}
	if real, err := filepath.EvalSymlinks(source); err == nil {
		source = real
	}
	if m.Mounted == nil {
		return false
	}
	for _, v := range m.Mounted() {
		own := filepath.Join(m.MountRoot, v, "appdata", app)
		// Named volumes of the project: <volume>/.titanos/docker/volumes/<app>_<name>.
		named := filepath.Join(m.MountRoot, v, ".titanos", "docker", "volumes", app+"_")
		if strings.HasPrefix(source+"/", own+"/") || strings.HasPrefix(source, named) {
			return true
		}
	}
	return false
}

// seesTitanOS says whether a folder of the NAS is or holds private data of
// TitanOS: a folder of .titanos, one above it (a volume, /mnt, /).
func (m *Manager) seesTitanOS(source string) bool {
	source = filepath.Clean(source)
	if source == "/" || strings.Contains(source+"/", "/.titanos/") {
		return true
	}
	var volumes []string
	if m.Mounted != nil {
		volumes = m.Mounted()
	}
	for _, v := range append(volumes, m.Settings().Volume) {
		if v == "" {
			continue
		}
		if strings.HasPrefix(filepath.Join(m.MountRoot, v, ".titanos")+"/", source+"/") {
			return true
		}
	}
	return false
}

// lookApps reads the speech apps and judges the chosen one of each
// direction: whether it answers, at which address. In the regular look
// (tick): Docker's API only, never the stick.
func (m *Manager) lookApps(ctx context.Context, s Settings) {
	if m.Apps == nil {
		return
	}
	lctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	list, err := m.Apps.SpeechApps(lctx)
	cancel()
	if err != nil {
		m.mu.Lock()
		m.appsErr = err.Error()
		m.mu.Unlock()
		for _, role := range []string{RoleSTT, RoleTTS} {
			if appOf(s, role) != "" {
				m.setApp(role, "error", "docker", "", "")
			}
		}
		return
	}
	seen := m.lookFacts(ctx, s)
	views := []AppView{}
	for _, a := range list {
		v := AppView{Name: a.App, Role: a.Role, Engine: a.Engine, Running: a.Running, Problem: m.problem(a, s, seen)}
		if job, ok := m.Apps.AppJob(a.App); ok && job.State == "running" {
			v.Busy = true
		}
		if a.Engine == EnginePhonon {
			token := a.Token
			v.Token, v.Internet = &token, true
		}
		views = append(views, v)
	}
	m.mu.Lock()
	m.appViews, m.appsErr = views, ""
	m.mu.Unlock()
	mounted := m.Mounted != nil && slices.Contains(m.Mounted(), s.Volume)
	for _, role := range []string{RoleSTT, RoleTTS} {
		name := appOf(s, role)
		if name == "" {
			m.setApp(role, "off", "", "", "")
			continue
		}
		i := slices.IndexFunc(list, func(a docker.SpeechApp) bool { return a.App == name && a.Role == role })
		if i < 0 {
			m.setApp(role, "missing", "", "", "")
			continue
		}
		a := list[i]
		problem := m.problem(a, s, seen)
		// While Docker sets the app up or changes it, its container may be
		// replaced: nothing is handed to it until the next look after that.
		job, _ := m.Apps.AppJob(a.App)
		switch {
		case job.State == "running":
			m.setApp(role, "starting", "", "", a.Engine)
			continue
		case problem == "setup" && (s.WhisperModel == "" && a.Engine == EngineWhisper || s.Voice == "" && a.Engine == EnginePiper):
			m.setApp(role, "model", "", "", a.Engine)
			continue
		case problem != "":
			m.setApp(role, "refused", problem, "", a.Engine)
			continue
		case a.Engine != EnginePhonon && !mounted:
			m.setApp(role, "error", "volume", "", a.Engine)
			continue
		}
		if !a.Running {
			m.setApp(role, "stopped", "", "", a.Engine)
			continue
		}
		ip := a.Networks[docker.SpeechNetwork]
		if a.Engine == EnginePhonon {
			ip = ""
			for _, addr := range a.Networks {
				if addr != "" {
					ip = addr
					break
				}
			}
		}
		if ip == "" {
			m.setApp(role, "starting", "", "", a.Engine)
			continue
		}
		address := net.JoinHostPort(ip, strconv.Itoa(a.Wyoming))
		if !m.answers(address) {
			m.setApp(role, "starting", "", "", a.Engine)
			// Soon again while it loads its model, less often the longer it
			// does not answer (2 s up to half a minute).
			m.mu.Lock()
			tries := m.appSvc[role].starts
			m.appSvc[role].starts++
			m.mu.Unlock()
			time.AfterFunc(2*time.Second<<min(tries, 4), m.Kick)
			continue
		}
		m.setApp(role, "running", "", address, a.Engine)
	}
}

func (m *Manager) setApp(role, phase, message, address, engine string) {
	m.mu.Lock()
	svc := m.appSvc[role]
	before := svc.address
	svc.phase, svc.message, svc.address, svc.engine = phase, message, address, engine
	if phase == "running" {
		svc.starts = 0
	}
	m.mu.Unlock()
	// Another container or none any more: what is still connected to the
	// one before ends.
	if before != "" && before != address {
		g := m.whisper
		if role == RoleTTS {
			g = m.piper
		}
		g.drop()
	}
}

// Apps are the speech apps found at the last look.
func (m *Manager) AppViews() []AppView {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.appViews)
}

// CheckChoice refuses an app for a direction that is not one of the speech
// apps found for it.
func (m *Manager) CheckChoice(ctx context.Context, role, name string) error {
	if name == "" {
		return nil
	}
	if m.Apps == nil {
		return ErrNoApp
	}
	list, err := m.Apps.SpeechApps(ctx)
	if err != nil {
		return err
	}
	for _, a := range list {
		if a.App == name && a.Role == role {
			return nil
		}
	}
	return ErrNoApp
}

// ---------- entering the settings into the apps ----------

// appEnv is what TitanOS enters into the environment of an app; ok is
// false while there is nothing to enter (no model, no voice yet).
func (m *Manager) appEnv(s Settings, engine string) (env [][2]string, ok bool) {
	owner := [][2]string{{"PUID", strconv.Itoa(os.Geteuid())}, {"PGID", strconv.Itoa(os.Getegid())}, {"LOCAL_ONLY", "1"}}
	switch engine {
	case EngineWhisper:
		models, _ := m.Installed()
		if s.WhisperModel == "" || !slices.Contains(models, s.WhisperModel) {
			return nil, false
		}
		return append(owner, [2]string{"WHISPER_MODEL", "/config/" + s.WhisperModel}, [2]string{"WHISPER_LANG", s.Language}, [2]string{"WHISPER_BEAM", "1"}), true
	case EnginePiper:
		_, voices := m.Installed()
		if s.Voice == "" || !slices.Contains(voices, s.Voice) {
			return nil, false
		}
		speed := s.Speed
		if speed == 0 {
			speed = 1
		}
		return append(owner, [2]string{"PIPER_VOICE", s.Voice}, [2]string{"PIPER_LENGTH", strconv.FormatFloat(1/speed, 'f', 2, 64)}), true
	case EnginePhonon:
		if s.PhononLanguage == "" {
			return nil, true
		}
		return [][2]string{{"PHONON_LANG", s.PhononLanguage}}, true
	}
	return nil, false
}

// appCompose is the compose file of an app with the settings entered.
func (m *Manager) appCompose(ctx context.Context, s Settings, text, role, engine string) (string, bool, error) {
	env, ok := m.appEnv(s, engine)
	if !ok {
		return text, false, nil
	}
	cfg := appConfig{engine: engine, env: env}
	if engine != EnginePhonon {
		// The folder only on a volume that is there.
		if s.Volume == "" || m.Mounted == nil || !slices.Contains(m.Mounted(), s.Volume) {
			return "", false, ErrNoVolume
		}
		cfg.image = pinnedImage(engine, s.Device)
		cfg.data = m.hostPath(engineDir(engine))
		if engine == EngineWhisper && s.Device != DeviceCPU && s.Device != "" {
			if _, ok := m.cdi(ctx, s.Device); !ok {
				return "", false, ErrDevice
			}
			cfg.hardware = []string{s.Device}
		}
	}
	out, err := configureCompose(text, role, cfg)
	return out, true, err
}

// ErrDevice: the chosen graphics card is not there.
var ErrDevice = errors.New("speech: the chosen graphics card is not available")

// ApplyApps enters the settings into the chosen apps and brings those up
// again whose compose file changed. Called when the page saves and after
// the move – never in the regular look, so a change that keeps failing
// does not write the stick again and again.
func (m *Manager) ApplyApps(ctx context.Context) error {
	if m.Apps == nil {
		return nil
	}
	s := m.Settings()
	var errs []error
	for _, role := range []string{RoleSTT, RoleTTS} {
		name := appOf(s, role)
		if name == "" {
			continue
		}
		if err := m.applyApp(ctx, s, role, name); err != nil {
			errs = append(errs, err)
		}
	}
	m.Kick()
	return errors.Join(errs...)
}

func (m *Manager) applyApp(ctx context.Context, s Settings, role, name string) error {
	list, err := m.Apps.SpeechApps(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(a docker.SpeechApp) bool { return a.App == name && a.Role == role })
	if i < 0 {
		return ErrNoApp
	}
	text, err := m.Apps.Compose(name)
	if err != nil {
		return err
	}
	out, ok, err := m.appCompose(ctx, s, text, role, list[i].Engine)
	if err != nil || !ok || out == text {
		return err
	}
	if job, busy := m.Apps.AppJob(name); busy && job.State == "running" {
		return fmt.Errorf("speech: %s is being set up or changed; try again in a moment", name)
	}
	slog.Info("speech: settings entered into app", "app", name, "role", role)
	return m.Apps.SetCompose(ctx, name, out)
}

// ---------- the move from the managed services ----------

// MigrationState is the last move to the apps, nil if none ran.
func (m *Manager) MigrationState() *Migration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.migration == nil {
		return nil
	}
	out := *m.migration
	return &out
}

// Migrate moves from the managed services to the apps of the catalog
// (button "Zu Apps umziehen"): it installs Whisper (Wyoming) and Piper
// (Wyoming) with the model and voice of today, which they take from the
// same folders – nothing is downloaded or copied, nothing deleted. Once
// both answer it chooses them and switches the managed services off, which
// removes their containers; the ports 10300 and 10200 stay. Until then the
// managed services run on unchanged; a failure leaves them so.
func (m *Manager) Migrate() error {
	s := m.Settings()
	if m.Apps == nil || m.Engine == nil {
		return ErrNotRunning
	}
	if !s.Enabled {
		return ErrNoMigrate
	}
	root, err := m.root()
	if err != nil {
		return err
	}
	root.Close()
	m.mu.Lock()
	if m.migration != nil && m.migration.State == "running" {
		m.mu.Unlock()
		return ErrMigrating
	}
	m.migration = &Migration{State: "running", Step: "install"}
	m.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
		defer cancel()
		err := m.migrate(ctx)
		m.mu.Lock()
		m.holdWhisper = false
		if err != nil {
			m.migration = &Migration{State: "failed", Error: err.Error()}
			slog.Warn("speech: move to apps failed; the speech services run on", "err", err)
		} else {
			m.migration = &Migration{State: "done"}
			slog.Info("speech: moved to apps")
		}
		m.mu.Unlock()
		m.Kick()
	}()
	return nil
}

type migrateTarget struct{ name, role, engine string }

func (m *Manager) migrate(ctx context.Context) error {
	s := m.Settings()
	targets := []migrateTarget{{WhisperApp, RoleSTT, EngineWhisper}, {PiperApp, RoleTTS, EnginePiper}}
	list, err := m.Apps.SpeechApps(ctx)
	if err != nil {
		return err
	}
	// On a graphics card two Whisper with a large model would not fit:
	// the managed one stops first (it comes back if the move fails).
	if s.Device != DeviceCPU && s.Device != "" {
		m.mu.Lock()
		m.holdWhisper = true
		m.mu.Unlock()
		m.Kick()
	}
	for _, t := range targets {
		chosen := s
		if t.role == RoleSTT {
			chosen.STTApp = t.name
		} else {
			chosen.TTSApp = t.name
		}
		if i := slices.IndexFunc(list, func(a docker.SpeechApp) bool { return a.App == t.name }); i >= 0 {
			// Installed already (from the app store, or a move that stopped
			// halfway): taken over if it is that app.
			if list[i].Role != t.role || list[i].Engine != t.engine {
				return fmt.Errorf("%w: %s", ErrNotSpeech, t.name)
			}
			if err := m.applyApp(ctx, chosen, t.role, t.name); err != nil {
				return err
			}
			continue
		}
		text, err := m.template(ctx, chosen, t)
		if err != nil {
			return err
		}
		if err := m.Apps.CreateApp(ctx, t.name, text, nil); err != nil {
			if errors.Is(err, docker.ErrExists) {
				return fmt.Errorf("%w: an app named %s exists and is not %s", ErrNotSpeech, t.name, t.engine)
			}
			return err
		}
	}
	m.mu.Lock()
	m.migration.Step = "wait"
	m.mu.Unlock()
	// The setups end (the images are the ones of the managed services:
	// nothing to download), then both must answer.
	deadline := time.Now().Add(30 * time.Minute)
	for _, t := range targets {
		for {
			job, ok := m.Apps.AppJob(t.name)
			if !ok || job.State == "done" {
				break
			}
			if job.State == "failed" {
				return fmt.Errorf("speech: %s could not be set up: %s", t.name, lastLines(job.Output, 400))
			}
			if err := waitUntil(ctx, deadline); err != nil {
				return err
			}
		}
	}
	chosen := s
	chosen.STTApp, chosen.TTSApp = WhisperApp, PiperApp
	for {
		ready := true
		list, err := m.Apps.SpeechApps(ctx)
		if err != nil {
			return err
		}
		seen := m.lookFacts(ctx, chosen)
		for _, t := range targets {
			// A direction without a model or voice has nothing to answer
			// with; it is chosen all the same and says so on the page.
			if _, ok := m.appEnv(s, t.engine); !ok {
				continue
			}
			i := slices.IndexFunc(list, func(a docker.SpeechApp) bool { return a.App == t.name })
			if i < 0 {
				return fmt.Errorf("%w: %s has no container", ErrNoApp, t.name)
			}
			a := list[i]
			if p := m.problem(a, chosen, seen); p != "" {
				return fmt.Errorf("%w (%s): %s", errAppRefused, p, t.name)
			}
			ip := a.Networks[docker.SpeechNetwork]
			if !a.Running || ip == "" || !m.answers(net.JoinHostPort(ip, strconv.Itoa(a.Wyoming))) {
				ready = false
			}
		}
		if ready {
			break
		}
		if err := waitUntil(ctx, deadline); err != nil {
			return errors.New("speech: the apps did not answer in time; the speech services run on")
		}
	}
	// Both answer: choose them, the managed services go (tick removes their
	// containers). The models and voices stay where they are.
	now := m.Settings()
	now.STTApp, now.TTSApp, now.Enabled = WhisperApp, PiperApp, false
	return m.SetSettings(now)
}

func waitUntil(ctx context.Context, deadline time.Time) error {
	if time.Now().After(deadline) {
		return context.DeadlineExceeded
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(2 * time.Second):
		return nil
	}
}

// template is the compose file to install an app of the move with: the
// one of the catalog, else (offline, an older catalog) the one this
// version knows – with the settings entered.
func (m *Manager) template(ctx context.Context, s Settings, t migrateTarget) (string, error) {
	var tries []string
	if m.Template != nil {
		if text, err := m.Template(t.name); err == nil {
			tries = append(tries, text)
		}
	}
	text, err := embeddedTemplate(t.name)
	if err != nil {
		return "", err
	}
	tries = append(tries, text)
	var last error
	for _, text := range tries {
		out, ok, err := m.appCompose(ctx, s, text, t.role, t.engine)
		if err == nil && !ok {
			// Nothing to enter yet: the folder all the same, so the app is
			// set up for the page to choose a model or voice later.
			out, err = configureCompose(text, t.role, appConfig{engine: t.engine, image: pinnedImage(t.engine, DeviceCPU), data: m.hostPath(engineDir(t.engine))})
		}
		if err == nil {
			return out, nil
		}
		if errors.Is(err, ErrDevice) {
			return "", err
		}
		last = err
	}
	return "", last
}
