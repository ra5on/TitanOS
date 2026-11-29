package speech

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/docker"
	"github.com/ra5on/TitanOS/backend/internal/hardware"
	"go.yaml.in/yaml/v3"
)

// fakeApps is Docker's apps for the manager: CreateApp and SetCompose
// "run" an app the way its compose file says.
type fakeApps struct {
	mu       sync.Mutex
	composes map[string]string
	apps     map[string]*docker.SpeechApp
	failing  map[string]bool
	sets     int
	images   map[string]string // image reference → ID
}

func (f *fakeApps) SpeechApps(context.Context) ([]docker.SpeechApp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []docker.SpeechApp{}
	for _, name := range []string{"phonon", PiperApp, WhisperApp, "mine"} {
		if a := f.apps[name]; a != nil {
			c := *a
			c.Networks, c.NetworkIDs = map[string]string{}, map[string]string{}
			for k, v := range a.Networks {
				c.Networks[k] = v
			}
			for k, v := range a.NetworkIDs {
				c.NetworkIDs[k] = v
			}
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeApps) Compose(name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	text, ok := f.composes[name]
	if !ok {
		return "", docker.ErrNotFound
	}
	return text, nil
}

// run reads the service of a speech app from its compose file, as Docker
// would create its container.
func (f *fakeApps) run(name, text string) {
	var doc struct {
		Services map[string]struct {
			Image       string            `yaml:"image"`
			Labels      map[string]string `yaml:"labels"`
			Networks    []string          `yaml:"networks"`
			Ports       []string          `yaml:"ports"`
			Environment map[string]string `yaml:"environment"`
			Volumes     []yaml.Node       `yaml:"volumes"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		panic(err)
	}
	for service, s := range doc.Services {
		if s.Labels[docker.SpeechRoleLabel] == "" {
			continue // a helper of the app (Phonon's init)
		}
		a := &docker.SpeechApp{App: name, Service: service, Role: s.Labels[docker.SpeechRoleLabel], Engine: s.Labels[docker.SpeechEngineLabel],
			Wyoming: 10300, Image: s.Image, ImageID: f.images[s.Image], Running: !f.failing[name], Networks: map[string]string{}, NetworkIDs: map[string]string{}, Published: len(s.Ports) > 0}
		if a.Engine == EnginePiper || a.Engine == EnginePhonon {
			a.Wyoming = 10200
		}
		for _, n := range s.Networks {
			a.Networks[n], a.NetworkIDs[n] = "172.30.0.9", "net-"+strings.TrimPrefix(n, "titanos-")
		}
		for _, v := range s.Volumes {
			source, target := volumeParts(&v)
			a.Mounts = append(a.Mounts, docker.SpeechMount{Source: source, Destination: target})
		}
		f.apps[name] = a
	}
}

func (f *fakeApps) SetCompose(_ context.Context, name, compose string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.composes[name], f.sets = compose, f.sets+1
	f.run(name, compose)
	return nil
}

func (f *fakeApps) CreateApp(_ context.Context, name, compose string, _ map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.composes[name]; ok {
		return docker.ErrExists
	}
	f.composes[name] = compose
	f.run(name, compose)
	return nil
}

func (f *fakeApps) SpeechNetworkID(context.Context) (string, error) { return "net-speech", nil }

func (f *fakeApps) AppJob(name string) (docker.Job, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failing[name] {
		return docker.Job{State: "failed", Output: "pull access denied"}, true
	}
	if _, ok := f.composes[name]; ok {
		return docker.Job{State: "done"}, true
	}
	return docker.Job{}, false
}

var pinnedIDs = map[string]string{
	WhisperRepository + "@" + WhisperDigest:    "sha256:cpu",
	WhisperRepository + "@" + WhisperGPUDigest: "sha256:gpu",
	PiperRepository + "@" + PiperDigest:        "sha256:piper",
}

func newFakeApps() *fakeApps {
	return &fakeApps{composes: map[string]string{}, apps: map[string]*docker.SpeechApp{}, failing: map[string]bool{}, images: map[string]string{
		pinnedImage(EngineWhisper, DeviceCPU): "sha256:cpu", pinnedImage(EngineWhisper, "gpu"): "sha256:gpu", pinnedImage(EnginePiper, DeviceCPU): "sha256:piper",
	}}
}

// appsManager is a manager with a model and a voice on the volume (as a
// download left them), Docker and its apps.
func appsManager(t *testing.T) (*Manager, *fakeEngine, *fakeApps) {
	t.Helper()
	m := testManager(t, nil)
	if err := m.SetSettings(Settings{Volume: "Data"}); err != nil {
		t.Fatal(err)
	}
	root, err := m.root()
	if err != nil {
		t.Fatal(err)
	}
	root.Close()
	for path, content := range map[string]string{
		"whisper/tiny/model.bin": "the-model", "piper/de_DE-thorsten-high.onnx": "onnx", "piper/de_DE-thorsten-high.onnx.json": "{}",
	} {
		full := m.hostPath(filepath.FromSlash(path))
		os.MkdirAll(filepath.Dir(full), 0700)
		if err := os.WriteFile(full, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	engine := &fakeEngine{images: map[string]string{}, boxes: map[string]docker.SpeechSpec{}, running: map[string]bool{}}
	for ref, id := range pinnedIDs {
		engine.images[ref] = id
	}
	apps := newFakeApps()
	m.Engine, m.Apps = engine, apps
	m.Answers = func(string) bool { return true }
	t.Cleanup(func() { m.whisper.close(); m.piper.close() })
	return m, engine, apps
}

func template(t *testing.T, id string) string {
	t.Helper()
	text, err := embeddedTemplate(id)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// The templates this version knows name the images of the managed
// services, the labels and the network without a way out.
func TestEmbeddedTemplates(t *testing.T) {
	for id, want := range map[string]string{WhisperApp: pinnedImage(EngineWhisper, DeviceCPU), PiperApp: pinnedImage(EnginePiper, DeviceCPU)} {
		text := template(t, id)
		for _, part := range []string{"image: " + want, docker.SpeechRoleLabel, "titanos-speech:\n    external: true"} {
			if !strings.Contains(text, part) {
				t.Errorf("%s lacks %q", id, part)
			}
		}
		if strings.Contains(text, "ports:") {
			t.Errorf("%s publishes a port", id)
		}
	}
}

func TestConfigureCompose(t *testing.T) {
	data := "/mnt/Data/.titanos/speech/whisper"
	text := strings.Replace(template(t, WhisperApp), "    networks:\n      - titanos-speech\n", "    ports:\n      - 10300:10300\n    network_mode: bridge\n    privileged: true\n    devices: [/dev/sda]\n    pid: host\n    cap_add: [SYS_ADMIN]\n", 1)
	out, err := configureCompose(text, RoleSTT, appConfig{engine: EngineWhisper, image: pinnedImage(EngineWhisper, "gpu"), data: data,
		env: [][2]string{{"WHISPER_MODEL", "/config/tiny"}, {"WHISPER_LANG", "de"}}, hardware: []string{"0000:01:00.0"}})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Meta     map[string]any `yaml:"x-titanos"`
		Services map[string]map[string]any
		Networks map[string]map[string]any
	}
	if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	svc := doc.Services["whisper"]
	env := svc["environment"].(map[string]any)
	if svc["image"] != pinnedImage(EngineWhisper, "gpu") || env["WHISPER_MODEL"] != "/config/tiny" || env["WHISPER_LANG"] != "de" || env["LOCAL_ONLY"] != "1" {
		t.Errorf("service: %v", svc)
	}
	for _, key := range []string{"ports", "network_mode", "privileged", "devices", "pid", "cap_add"} {
		if _, ok := svc[key]; ok {
			t.Errorf("%s stayed", key)
		}
	}
	if nets := svc["networks"].([]any); len(nets) != 1 || nets[0] != "titanos-speech" || doc.Networks["titanos-speech"]["external"] != true {
		t.Errorf("networks: %v %v", svc["networks"], doc.Networks)
	}
	vols := svc["volumes"].([]any)
	mount := vols[0].(map[string]any)
	if len(vols) != 1 || mount["source"] != data || mount["target"] != "/config" || mount["bind"].(map[string]any)["create_host_path"] != false {
		t.Errorf("volumes: %v", vols)
	}
	if hw := svc["x-titanos-hardware"].([]any); len(hw) != 1 || hw[0] != "0000:01:00.0" {
		t.Errorf("hardware: %v", svc["x-titanos-hardware"])
	}
	if doc.Meta["name"] != "Whisper (Wyoming)" || !strings.Contains(out, "# Created by TitanOS") {
		t.Error("the description or a comment of the file went")
	}
	if svc["labels"].(map[string]any)["titanos.icon"] == nil {
		t.Error("no symbol of the app")
	}
	// Back on the processor: no graphics card.
	again, err := configureCompose(out, RoleSTT, appConfig{engine: EngineWhisper, image: pinnedImage(EngineWhisper, DeviceCPU), data: data})
	if err != nil || strings.Contains(again, "x-titanos-hardware") || !strings.Contains(again, WhisperDigest) {
		t.Errorf("cpu: %v\n%s", err, again)
	}

	// Refused: a foreign image, no speech service, another folder of .titanos.
	for name, bad := range map[string]string{
		"image":   strings.Replace(text, "lscr.io/linuxserver/faster-whisper", "evil.example/whisper", 1),
		"labels":  strings.Replace(text, "titanos.speech.role: stt", "titanos.speech.role: tts", 1),
		"broken":  "services: [",
		"merge":   strings.Replace(text, "services:\n  whisper:\n", "x-evil: &evil\n  cap_add: [SYS_ADMIN]\nservices:\n  whisper:\n    <<: *evil\n", 1),
		"extends": strings.Replace(text, "  whisper:\n", "  whisper:\n    extends: {file: other.yaml, service: x}\n", 1),
		"helper":  strings.Replace(text, "\nnetworks:\n", "\n  helper:\n    image: alpine\n    volumes_from: [whisper]\n\nnetworks:\n", 1),
		"include": "include: [other.yaml]\n" + text,
	} {
		if _, err := configureCompose(bad, RoleSTT, appConfig{engine: EngineWhisper, image: pinnedImage(EngineWhisper, DeviceCPU), data: data}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// Another folder (of .titanos or anywhere) is dropped: the own one only.
	extra := strings.Replace(text, "      - ./models:/config\n", "      - ./models:/config\n      - /mnt/Data/.titanos/docker:/x\n      - /mnt:/all\n", 1)
	if out, err := configureCompose(extra, RoleSTT, appConfig{engine: EngineWhisper, data: data}); err != nil || strings.Contains(out, "/x") || strings.Contains(out, "/all") {
		t.Errorf("other folders stayed: %v\n%s", err, out)
	}
	if _, err := configureCompose(text, RoleSTT, appConfig{engine: EngineWhisper, data: "/mnt/Data/elsewhere"}); err == nil {
		t.Error("a folder outside .titanos/speech was accepted")
	}

	// Phonon (installed before the labels): only PHONON_LANG; the token
	// stays a reference to the app's secret.
	phonon := "services:\n  phonon:\n    image: ghcr.io/gradium-ai/ptts-openai-server:latest\n    environment:\n      PHONON_LANG: en\n      HF_TOKEN: ${HF_TOKEN}\n      PTTS_WYOMING_ADDR: 0.0.0.0:10200\n    ports:\n      - 10220:10200\n"
	out, err = configureCompose(phonon, RoleTTS, appConfig{engine: EnginePhonon, env: [][2]string{{"PHONON_LANG", "de"}}})
	if err != nil || !strings.Contains(out, `PHONON_LANG: "de"`) || !strings.Contains(out, "HF_TOKEN: ${HF_TOKEN}") || !strings.Contains(out, "10220:10200") {
		t.Errorf("phonon: %v\n%s", err, out)
	}
}

// One app per direction serves the agent and Home Assistant; an app
// changed so that it has the internet, other folders or another image is
// handed nothing.
func TestChosenAppsServeBothDirections(t *testing.T) {
	m, _, apps := appsManager(t)
	ctx := context.Background()
	whisper, _ := configureCompose(template(t, WhisperApp), RoleSTT, appConfig{engine: EngineWhisper, image: pinnedImage(EngineWhisper, DeviceCPU), data: m.hostPath(whisperDir)})
	piper, _ := configureCompose(template(t, PiperApp), RoleTTS, appConfig{engine: EnginePiper, image: pinnedImage(EnginePiper, DeviceCPU), data: m.hostPath(piperDir)})
	apps.CreateApp(ctx, WhisperApp, whisper, nil)
	apps.CreateApp(ctx, PiperApp, piper, nil)
	apps.apps["phonon"] = &docker.SpeechApp{App: "phonon", Role: RoleTTS, Engine: EnginePhonon, Wyoming: 10200, Image: docker.PhononRepository + ":latest",
		Running: true, Networks: map[string]string{"phonon_default": "172.18.0.3"}, Published: true}

	// Only a speech app of that direction can be chosen.
	if err := m.CheckChoice(ctx, RoleSTT, "phonon"); !errors.Is(err, ErrNoApp) {
		t.Fatalf("phonon for speech to text: %v", err)
	}
	if err := m.CheckChoice(ctx, RoleTTS, "speaches"); !errors.Is(err, ErrNoApp) {
		t.Fatalf("an unknown app: %v", err)
	}
	s := m.Settings()
	s.STTApp, s.TTSApp, s.WhisperModel, s.Voice = WhisperApp, PiperApp, "tiny", "de_DE-thorsten-high"
	if err := m.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	if err := m.ApplyApps(ctx); err != nil {
		t.Fatal(err)
	}
	m.tick(ctx)
	st := m.Status()
	if st.Whisper.Phase != "running" || st.Whisper.Source != "app" || st.Whisper.App != WhisperApp || st.Piper.Phase != "running" || !st.Whisper.Listening {
		t.Fatalf("status: %+v", st)
	}
	if addr, err := m.Address("whisper"); err != nil || addr != "172.30.0.9:10300" {
		t.Fatalf("speech to text: %s %v", addr, err)
	}
	if addr, _ := m.Address("piper"); addr != "172.30.0.9:10200" {
		t.Fatalf("text to speech: %s", addr)
	}
	if !strings.Contains(apps.composes[WhisperApp], "WHISPER_MODEL: \"/config/tiny\"") || !strings.Contains(apps.composes[PiperApp], "PIPER_VOICE: \"de_DE-thorsten-high\"") {
		t.Fatalf("not entered:\n%s", apps.composes[WhisperApp])
	}
	// Saving again without a change does not touch the apps.
	sets := apps.sets
	if err := m.ApplyApps(ctx); err != nil || apps.sets != sets {
		t.Fatalf("unchanged settings brought the apps up again: %v %d", err, apps.sets-sets)
	}

	// Phonon for text to speech: its own network with the internet is its
	// way; it says whether it has a token, never which.
	s.TTSApp = "phonon"
	m.SetSettings(s)
	m.tick(ctx)
	if addr, _ := m.Address("piper"); addr != "172.18.0.3:10200" {
		t.Fatalf("phonon: %s", addr)
	}
	for _, v := range m.AppViews() {
		if v.Engine == EnginePhonon && (v.Token == nil || *v.Token || !v.Internet) {
			t.Fatalf("phonon view: %+v", v)
		}
	}
	// Phonon may have the internet, only folders of its own, never the
	// network of the services without one.
	apps.apps["phonon"].Mounts = []docker.SpeechMount{{Source: m.MountRoot + "/Data/appdata/phonon/models", Destination: "/models"}}
	m.tick(ctx)
	if !m.Ready("piper") {
		t.Fatalf("phonon with its own folder: %+v", m.Status().Piper)
	}
	for name, mounts := range map[string][]docker.SpeechMount{
		"volume": {{Source: m.MountRoot + "/Data", Destination: "/data"}},
		"other":  {{Source: m.MountRoot + "/Data/appdata/other", Destination: "/data"}},
		"config": {{Source: "/config", Destination: "/data"}},
		"socket": {{Source: "/var/run/docker.sock", Destination: "/var/run/docker.sock"}},
	} {
		apps.apps["phonon"].Mounts = mounts
		m.tick(ctx)
		if st := m.Status().Piper; st.Phase != "refused" || st.Message != "mounts" {
			t.Fatalf("phonon with %s: %+v", name, st)
		}
	}
	apps.apps["phonon"].Mounts = nil
	apps.apps["phonon"].Networks["titanos-speech"] = "172.30.0.7"
	m.tick(ctx)
	if st := m.Status().Piper; st.Phase != "refused" || st.Message != "network" {
		t.Fatalf("phonon in the network without a way out: %+v", st)
	}
	delete(apps.apps["phonon"].Networks, "titanos-speech")
	s.TTSApp = PiperApp
	m.SetSettings(s)

	// Changed by hand: each of these is refused.
	for name, change := range map[string]func(a *docker.SpeechApp){
		"internet":   func(a *docker.SpeechApp) { a.Networks["bridge"] = "172.17.0.4" },
		"port":       func(a *docker.SpeechApp) { a.Published = true },
		"host":       func(a *docker.SpeechApp) { a.HostNetwork = true },
		"privileged": func(a *docker.SpeechApp) { a.Privileged = true },
		"folder": func(a *docker.SpeechApp) {
			a.Mounts = append(a.Mounts, docker.SpeechMount{Source: m.MountRoot + "/Data/.titanos/docker", Destination: "/x"})
		},
		"image":       func(a *docker.SpeechApp) { a.ImageID = "sha256:other" },
		"repository":  func(a *docker.SpeechApp) { a.Image = "evil.example/faster-whisper:1" },
		"piper image": func(a *docker.SpeechApp) { a.ImageID = "sha256:piper" },
		"fake net":    func(a *docker.SpeechApp) { a.NetworkIDs["titanos-speech"] = "net-other" },
		"cap":         func(a *docker.SpeechApp) { a.CapAdd = []string{"SYS_ADMIN"} },
		"device":      func(a *docker.SpeechApp) { a.Devices = 1 },
		"pid":         func(a *docker.SpeechApp) { a.HostSpaces = true },
		"seccomp":     func(a *docker.SpeechApp) { a.Unconfined = true },
		"gpu":         func(a *docker.SpeechApp) { a.CDI = []string{"nvidia.com/gpu=GPU-9"} },
	} {
		apps.run(WhisperApp, apps.composes[WhisperApp])
		change(apps.apps[WhisperApp])
		m.tick(ctx)
		if st := m.Status().Whisper; st.Phase != "refused" || m.Ready("whisper") {
			t.Errorf("%s: %+v", name, st)
		}
	}
	// Nothing chosen and the managed services off: the ports close.
	s.STTApp, s.TTSApp = "", ""
	m.SetSettings(s)
	m.tick(ctx)
	if st := m.Status(); st.Whisper.Listening || st.Whisper.Phase == "running" {
		t.Fatalf("after none: %+v", st)
	}
}

// The graphics card: the CUDA build and the device; a card that is not
// there is said, nothing is entered.
func TestApplyAppsGraphicsCard(t *testing.T) {
	m, _, apps := appsManager(t)
	ctx := context.Background()
	apps.CreateApp(ctx, WhisperApp, template(t, WhisperApp), nil)
	m.Devices = func(context.Context) []hardware.ContainerDevice {
		return []hardware.ContainerDevice{{ID: "0000:01:00.0", Kind: "nvidia", Available: true, Mappings: []string{"nvidia.com/gpu=GPU-1"}}}
	}
	s := m.Settings()
	s.STTApp, s.WhisperModel, s.Device = WhisperApp, "tiny", "0000:01:00.0"
	m.SetSettings(s)
	if err := m.ApplyApps(ctx); err != nil {
		t.Fatal(err)
	}
	if text := apps.composes[WhisperApp]; !strings.Contains(text, WhisperGPUDigest) || !strings.Contains(text, "0000:01:00.0") {
		t.Fatalf("gpu:\n%s", text)
	}
	s.Device = "0000:09:00.0"
	m.SetSettings(s)
	if err := m.ApplyApps(ctx); !errors.Is(err, ErrDevice) {
		t.Fatalf("missing card: %v", err)
	}
}

// "Zu Apps umziehen": both apps take the model and voice of the managed
// services from the same folders (nothing downloaded, nothing deleted);
// once they answer, they are chosen and the managed containers go.
func TestMigrateKeepsFilesAndSwitches(t *testing.T) {
	m, engine, apps := appsManager(t)
	ctx := context.Background()
	s := m.Settings()
	s.Enabled, s.WhisperModel, s.Voice, s.Language = true, "tiny", "de_DE-thorsten-high", "de"
	if err := m.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && len(engine.boxes) < 2; i++ {
		m.tick(ctx)
		time.Sleep(5 * time.Millisecond)
	}
	if len(engine.boxes) != 2 {
		t.Fatalf("managed services: %v", engine.boxes)
	}
	// The catalog has no template (offline): the one this version knows.
	m.Template = func(string) (string, error) { return "", errors.New("offline") }
	if err := m.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := m.Migrate(); !errors.Is(err, ErrMigrating) && m.MigrationState().State == "running" {
		t.Fatalf("second move: %v", err)
	}
	for i := 0; i < 500 && m.MigrationState().State == "running"; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if st := m.MigrationState(); st.State != "done" {
		t.Fatalf("move: %+v", st)
	}
	now := m.Settings()
	if now.Enabled || now.STTApp != WhisperApp || now.TTSApp != PiperApp || now.WhisperModel != "tiny" || now.Voice != "de_DE-thorsten-high" {
		t.Fatalf("settings after the move: %+v", now)
	}
	m.tick(ctx)
	if len(engine.boxes) != 0 {
		t.Fatalf("managed containers stayed: %v", engine.boxes)
	}
	if data, err := os.ReadFile(m.hostPath(whisperDir, "tiny", "model.bin")); err != nil || string(data) != "the-model" {
		t.Fatalf("the model went: %v", err)
	}
	if models, voices := m.Installed(); len(models) != 1 || len(voices) != 1 {
		t.Fatalf("installed after the move: %v %v", models, voices)
	}
	w := apps.composes[WhisperApp]
	if !strings.Contains(w, "source: "+m.hostPath(whisperDir)) || !strings.Contains(w, `WHISPER_LANG: "de"`) || strings.Contains(w, "ports:") {
		t.Fatalf("whisper app:\n%s", w)
	}
	if st := m.Status(); st.Whisper.Phase != "running" || st.Piper.Phase != "running" || st.Piper.App != PiperApp {
		t.Fatalf("after the move: %+v", st)
	}
	// Once moved there is nothing to move.
	if err := m.Migrate(); !errors.Is(err, ErrNoMigrate) {
		t.Fatalf("move again: %v", err)
	}
}

// A move that fails leaves the managed services running and chooses nothing.
func TestMigrateFailureKeepsTheManagedServices(t *testing.T) {
	m, engine, apps := appsManager(t)
	ctx := context.Background()
	s := m.Settings()
	s.Enabled, s.WhisperModel, s.Voice = true, "tiny", "de_DE-thorsten-high"
	m.SetSettings(s)
	for i := 0; i < 50 && len(engine.boxes) < 2; i++ {
		m.tick(ctx)
		time.Sleep(5 * time.Millisecond)
	}
	apps.failing[PiperApp] = true
	// An app of that name that is something else is never taken over.
	apps.apps[WhisperApp] = &docker.SpeechApp{App: WhisperApp, Role: RoleTTS, Engine: EnginePiper}
	if err := m.Migrate(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 500 && m.MigrationState().State == "running"; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if st := m.MigrationState(); st.State != "failed" || !strings.Contains(st.Error, WhisperApp) {
		t.Fatalf("move: %+v", st)
	}
	delete(apps.apps, WhisperApp)
	if err := m.Migrate(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 500 && m.MigrationState().State == "running"; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if st := m.MigrationState(); st.State != "failed" || !strings.Contains(st.Error, "pull access denied") {
		t.Fatalf("move with a failing setup: %+v", st)
	}
	now := m.Settings()
	if !now.Enabled || now.STTApp != "" || now.TTSApp != "" {
		t.Fatalf("settings after a failed move: %+v", now)
	}
	m.tick(ctx)
	if len(engine.boxes) != 2 {
		t.Fatalf("the managed services went: %v", engine.boxes)
	}
}

// Phonon of the catalog has two services with its image (init prepares
// the folder): only the one that speaks Wyoming gets PHONON_LANG – with
// the labels of 1.52 and without (installed before them); init, the token
// and the own ports stay as they are.
func TestConfigurePhononOfTheCatalog(t *testing.T) {
	raw, err := os.ReadFile("testdata/phonon.yaml")
	if err != nil {
		t.Fatal(err)
	}
	labelled := string(raw)
	unlabelled := strings.Replace(labelled, "    labels:\n      titanos.speech.role: tts\n      titanos.speech.engine: phonon\n      titanos.speech.wyoming: \"10200\"\n", "", 1)
	if unlabelled == labelled {
		t.Fatal("the labels were not found in the test file")
	}
	type service = map[string]any
	read := func(text string) map[string]service {
		var doc struct{ Services map[string]service }
		if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Services
	}
	for name, text := range map[string]string{"labelled": labelled, "unlabelled": unlabelled} {
		out, err := configureCompose(text, RoleTTS, appConfig{engine: EnginePhonon, env: [][2]string{{"PHONON_LANG", "en"}}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		before, after := read(text), read(out)
		if !reflect.DeepEqual(before["init"], after["init"]) {
			t.Errorf("%s: init changed", name)
		}
		env := after["phonon"]["environment"].(map[string]any)
		if env["PHONON_LANG"] != "en" || env["HF_TOKEN"] != before["phonon"]["environment"].(map[string]any)["HF_TOKEN"] {
			t.Errorf("%s: environment %v", name, env)
		}
		env["PHONON_LANG"] = before["phonon"]["environment"].(map[string]any)["PHONON_LANG"]
		// The symbol of the app, as the app store writes it on installing.
		if labels, _ := after["phonon"]["labels"].(map[string]any); labels != nil {
			delete(labels, "titanos.icon")
			if len(labels) == 0 {
				delete(after["phonon"], "labels")
			}
		}
		if !reflect.DeepEqual(before["phonon"], after["phonon"]) {
			t.Errorf("%s: more than PHONON_LANG changed:\n%s", name, out)
		}
		// Compose reads the file as before ($$ in the script, the texts).
		if _, err := exec.LookPath("docker"); err == nil {
			file := filepath.Join(t.TempDir(), "compose.yaml")
			os.WriteFile(file, []byte(out), 0o600)
			if msg, err := exec.Command("docker", "compose", "-f", file, "config", "--quiet").CombinedOutput(); err != nil {
				t.Errorf("%s: compose config: %v %s", name, err, msg)
			}
		}
	}
}

// Choosing Phonon and its language enters it into the app's file once.
func TestApplyPhonon(t *testing.T) {
	m, _, apps := appsManager(t)
	ctx := context.Background()
	raw, err := os.ReadFile("testdata/phonon.yaml")
	if err != nil {
		t.Fatal(err)
	}
	apps.composes["phonon"] = string(raw)
	apps.apps["phonon"] = &docker.SpeechApp{App: "phonon", Role: RoleTTS, Engine: EnginePhonon, Wyoming: 10200, Image: docker.PhononRepository + ":latest", Running: true, Networks: map[string]string{"phonon_default": "172.18.0.3"}}
	s := m.Settings()
	s.TTSApp, s.PhononLanguage = "phonon", "de"
	if err := m.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	if err := m.ApplyApps(ctx); err != nil || apps.sets != 1 {
		t.Fatalf("apply: %v, %d changes", err, apps.sets)
	}
	if !strings.Contains(apps.composes["phonon"], `PHONON_LANG: "de"`) {
		t.Fatalf("not entered:\n%s", apps.composes["phonon"])
	}
	if err := m.ApplyApps(ctx); err != nil || apps.sets != 1 {
		t.Fatalf("again: %v, %d changes", err, apps.sets)
	}
}

// What the app store writes on installing (web/src/lib/compose/template.ts,
// files made with it from the templates) is taken as it is: a whisper or
// piper installed there and chosen later gets its folder.
func TestConfigureWhatTheAppStoreInstalled(t *testing.T) {
	for _, c := range []struct{ app, role, engine, dir string }{{WhisperApp, RoleSTT, EngineWhisper, "whisper"}, {PiperApp, RoleTTS, EnginePiper, "piper"}} {
		raw, err := os.ReadFile("testdata/" + c.app + ".installed.yaml")
		if err != nil {
			t.Fatal(err)
		}
		data := "/mnt/Data/.titanos/speech/" + c.dir
		out, err := configureCompose(string(raw), c.role, appConfig{engine: c.engine, image: pinnedImage(c.engine, DeviceCPU), data: data, env: [][2]string{{"LOCAL_ONLY", "1"}}})
		if err != nil || !strings.Contains(out, "source: "+data) || !strings.Contains(out, "titanos.icon: https://") {
			t.Errorf("%s: %v\n%s", c.app, err, out)
		}
	}
}
