package retire

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

func TestAgentStep(t *testing.T) {
	store := config.Open(t.TempDir())
	for name, data := range map[string]string{
		"system/agent-volume.json":               "{}",
		"system/agent-photos.key":                "k",
		"system/agent.json":                      "{}", // Kyce's tools still read it
		"system/personal-agent-web.json":         "{}",
		"users/alex/assist-consent.json":         "{}",
		"users/alex/kyce-archive-123.key":        "k",
		"users/alex/account.json":                "{}",
		"users/alex/personal-agent-model-1.json": "{}",
		"users/bea/personal-agent-epoch.json":    "{}",
	} {
		if err := store.Write(name, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	vol := t.TempDir()
	for _, p := range []string{".titanos/agent/alex", ".titanos/agent-v2", ".titanos/agent-old/x/KI-Agent", ".titanos/kyce-trash/alex", "KI-Agent/alex"} {
		if err := os.MkdirAll(filepath.Join(vol, p), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	missing := 1
	step := Agent(store, func() ([]string, int) { return []string{vol}, missing })
	if err := step.Do(t.Context()); err == nil {
		t.Fatal("a volume that is not mounted must keep the step open")
	}
	for _, gone := range []string{".titanos/agent", ".titanos/agent-v2"} {
		if _, err := os.Lstat(filepath.Join(vol, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s left: %v", gone, err)
		}
	}
	for _, kept := range []string{".titanos/agent-old/x/KI-Agent", ".titanos/kyce-trash/alex", "KI-Agent/alex"} {
		if _, err := os.Lstat(filepath.Join(vol, kept)); err != nil {
			t.Fatalf("%s taken: %v", kept, err)
		}
	}
	for _, gone := range []string{"system/agent-volume.json", "system/agent-photos.key", "users/alex/assist-consent.json", "users/alex/kyce-archive-123.key", "users/bea/personal-agent-epoch.json"} {
		if _, err := store.Read(gone); err == nil {
			t.Fatalf("%s left", gone)
		}
	}
	for _, kept := range []string{"system/agent.json", "system/personal-agent-web.json", "users/alex/account.json", "users/alex/personal-agent-model-1.json"} {
		if _, err := store.Read(kept); err != nil {
			t.Fatalf("%s taken: %v", kept, err)
		}
	}
	missing = 0
	if err := step.Do(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// A file named like the Agent's folder is not removed.
func TestAgentStepRefusesFile(t *testing.T) {
	vol := t.TempDir()
	if err := os.MkdirAll(filepath.Join(vol, ".titanos"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vol, ".titanos", "agent"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	step := Agent(config.Open(t.TempDir()), func() ([]string, int) { return []string{vol}, 0 })
	if err := step.Do(t.Context()); err == nil {
		t.Fatal("removed a file")
	}
}
