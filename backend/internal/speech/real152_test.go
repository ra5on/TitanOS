package speech

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
	"github.com/ra5on/TitanOS/backend/internal/docker"
)

// realApps are apps on the Docker of this machine, brought up with the real
// docker compose; their compose files live in a /config of the test.
type realApps struct {
	store    *config.Store
	projects string
}

func (r realApps) manager() *docker.Manager { return docker.NewManager(r.store, r.store.Dir()) }

func (r realApps) SpeechApps(ctx context.Context) ([]docker.SpeechApp, error) {
	// A fresh manager: its list of apps is read once and kept.
	return r.manager().SpeechApps(ctx)
}
func (r realApps) Compose(name string) (string, error) { return r.manager().Compose(name) }
func (r realApps) SpeechNetworkID(ctx context.Context) (string, error) {
	return r.manager().SpeechNetworkID(ctx)
}
func (r realApps) AppJob(name string) (docker.Job, bool) {
	if _, err := r.Compose(name); err != nil {
		return docker.Job{}, false
	}
	return docker.Job{State: "done"}, true
}
func (r realApps) CreateApp(ctx context.Context, name, compose string, _ map[string]string) error {
	if _, err := r.Compose(name); err == nil {
		return docker.ErrExists
	}
	return r.SetCompose(ctx, name, compose)
}
func (r realApps) SetCompose(ctx context.Context, name, compose string) error {
	if err := r.store.Write("apps/"+name+"/compose.yaml", []byte(compose)); err != nil {
		return err
	}
	if err := r.manager().SpeechNetworkEnsure(ctx); err != nil {
		return err
	}
	dir := filepath.Join(r.projects, name)
	os.MkdirAll(dir, 0o700)
	out, err := exec.CommandContext(ctx, "docker", "compose", "--project-name", name, "--file", filepath.Join(r.store.Dir(), "apps", name, "compose.yaml"),
		"--project-directory", dir, "up", "--detach", "--remove-orphans").CombinedOutput()
	if err != nil {
		return &docker.InvalidComposeError{Detail: string(out)}
	}
	return nil
}
func (r realApps) down(name string) {
	exec.Command("docker", "compose", "--project-name", name, "--file", filepath.Join(r.store.Dir(), "apps", name, "compose.yaml"),
		"--project-directory", filepath.Join(r.projects, name), "down").Run()
}

// TestRealSpeechApps (1.52) runs the move from the managed services to the
// apps against the real Docker of this machine, the real images and Hugging
// Face: the managed services with the smallest model and a German voice,
// then "Zu Apps umziehen" – Whisper (Wyoming) and Piper (Wyoming) with real
// docker compose from the embedded templates (as without the catalog) on
// the same folders, nothing downloaded again –, a sentence spoken and
// written down again through the apps, no way out of the NAS from inside
// the apps, the managed containers gone, the models still there. Not part
// of the normal run (opens the ports 10300 and 10200, starts containers):
//
//	TITANOS_SPEECH_REAL=<empty folder> go test ./internal/speech -run TestRealSpeechApps -v -timeout 40m
func TestRealSpeechApps(t *testing.T) {
	root := os.Getenv("TITANOS_SPEECH_REAL")
	if root == "" {
		t.Skip("set TITANOS_SPEECH_REAL to a folder to run the speech apps for real")
	}
	if err := os.MkdirAll(filepath.Join(root, "tank"), 0o755); err != nil {
		t.Fatal(err)
	}
	store := config.Open(t.TempDir())
	m := New(store)
	engine := realEngine{docker.NewManager(store, store.Dir())}
	apps := realApps{store: store, projects: t.TempDir()}
	m.Engine, m.Apps, m.MountRoot = engine, apps, root
	m.Mounted = func() []string { return []string{"tank"} }
	m.Template = func(string) (string, error) { return "", os.ErrNotExist }
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	wait := func(what string, limit time.Duration, ok func(Status) bool) Status {
		t.Helper()
		deadline := time.Now().Add(limit)
		for {
			st := m.Status()
			if ok(st) {
				return st
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %+v migration %+v", what, st, m.MigrationState())
			}
			time.Sleep(time.Second)
		}
	}
	defer func() {
		s := m.Settings()
		s.Enabled, s.STTApp, s.TTSApp = false, "", ""
		_ = m.SetSettings(s)
		time.Sleep(3 * time.Second)
		cancel()
		<-done
		for _, name := range []string{WhisperApp, PiperApp} {
			apps.down(name)
		}
		for _, name := range []string{whisperService, piperService} {
			_ = engine.SpeechRemove(context.Background(), name)
		}
	}()

	if err := m.SetSettings(Settings{Volume: "tank"}); err != nil {
		t.Fatal(err)
	}
	for _, d := range [][2]string{{"model", "tiny"}, {"voice", "de_DE-thorsten-low"}} {
		if err := m.Download(ctx, d[0], d[1]); err != nil {
			t.Fatal(err)
		}
	}
	for deadline := time.Now().Add(15 * time.Minute); len(m.Jobs()) > 0; time.Sleep(time.Second) {
		for k, j := range m.Jobs() {
			if j.Error != "" {
				t.Fatalf("download %s: %s", k, j.Error)
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("downloads: %+v", m.Jobs())
		}
	}
	model := m.hostPath(whisperDir, "tiny", "model.bin")
	before, err := os.Stat(model)
	if err != nil {
		t.Fatal(err)
	}

	// 1.51: the managed services.
	s := Settings{Enabled: true, Volume: "tank", WhisperModel: "tiny", Language: "de", Voice: "de_DE-thorsten-low", Speed: 1, Reach: ReachHA, Agent: true}
	if err := m.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	wait("managed running", 25*time.Minute, func(st Status) bool {
		return st.Whisper.Phase == "running" && st.Piper.Phase == "running" && st.Whisper.Source == "managed"
	})

	// The move.
	if err := m.Migrate(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Minute); m.MigrationState().State == "running"; time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			t.Fatal("the move did not end")
		}
	}
	if st := m.MigrationState(); st.State != "done" {
		t.Fatalf("move: %+v", st)
	}
	st := wait("apps running", 5*time.Minute, func(st Status) bool {
		return st.Whisper.Phase == "running" && st.Piper.Phase == "running" && st.Whisper.Source == "app" && st.Piper.Source == "app"
	})
	t.Logf("after the move: %+v", st)
	wait("managed gone", 2*time.Minute, func(Status) bool {
		w, _ := engine.SpeechInspect(ctx, whisperService)
		p, _ := engine.SpeechInspect(ctx, piperService)
		return !w.Exists && !p.Exists
	})
	if now, err := os.Stat(model); err != nil || !now.ModTime().Equal(before.ModTime()) || now.Size() != before.Size() {
		t.Fatalf("the model changed or went: %v", err)
	}

	// Spoken and heard through the apps.
	var audio Audio
	for deadline := time.Now().Add(3 * time.Minute); ; time.Sleep(2 * time.Second) {
		sctx, c := context.WithTimeout(ctx, 30*time.Second)
		audio, err = m.Say(sctx, "Hallo, hier ist das NAS. Das Licht im Flur ist aus.", "")
		c()
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("say: %v", err)
		}
	}
	text, err := m.Hear(ctx, audio, "de")
	t.Logf("heard through the apps: %q %v", text, err)
	if err != nil || !strings.Contains(strings.ToLower(text), "licht") {
		t.Fatalf("heard: %q %v", text, err)
	}

	// No way out from inside the apps: only the internal network.
	list, err := apps.SpeechApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if len(a.Networks) != 1 || a.Published {
			t.Errorf("%s: networks %v, published %v", a.App, a.Networks, a.Published)
		}
		out, err := exec.Command("docker", "exec", a.Container, "sh", "-c",
			"(curl -sS -m 8 -o /dev/null https://huggingface.co || wget -q -T 8 -O /dev/null https://huggingface.co) 2>&1; echo rc=$?").CombinedOutput()
		t.Logf("%s to the internet: %s", a.App, strings.TrimSpace(string(out)))
		if err != nil || strings.Contains(string(out), "rc=0") {
			t.Errorf("%s reached the internet: %s %v", a.App, out, err)
		}
	}
	// The compose file of the app names the folder of the models, no port.
	w, _ := apps.Compose(WhisperApp)
	if !strings.Contains(w, "source: "+m.hostPath(whisperDir)) || strings.Contains(w, "ports:") {
		t.Fatalf("whisper app:\n%s", w)
	}
}
