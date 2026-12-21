package retire

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

type kyceDocker struct{ calls []string }

func (f *kyceDocker) Run(_ context.Context, _ string, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, line)
	switch {
	case strings.HasPrefix(line, "docker ps"):
		return "k1\nk2\n", nil
	case line == "docker network ls --format {{.Name}} --filter name=titanos-kyce-":
		return "titanos-kyce-a_default\nmy-titanos-kyce-net\n", nil
	case line == "docker image ls -q --no-trunc ghcr.io/ra5on/kyce-server":
		return "sha256:b\nsha256:b\n", nil
	}
	return "", nil
}

// The containers of the Kyce app stop at once and are taken away with
// their data, never the data of the built-in Kyce (.titanos/kyce-agent).
func TestKyceAppStep(t *testing.T) {
	d := &kyceDocker{}
	if err := StopKyceApp(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if strings.Join(d.calls, ";") != "docker ps -q --filter label=titanos.kyce;docker stop k1 k2" {
		t.Fatalf("stop: %v", d.calls)
	}
	cfg := t.TempDir()
	store := config.Open(cfg)
	if err := store.WriteJSON(kyceInstances, map[string]any{"instances": []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	vol := t.TempDir()
	root := filepath.Join(vol, ".titanos", "docker")
	old := filepath.Join(vol, ".titanos", "kyce", "alex", "data")
	keep := filepath.Join(vol, ".titanos", "kyce-agent", "alex-0123456789")
	trash := filepath.Join(vol, ".titanos", "kyce-trash", "alex")
	for _, dir := range []string{root, old, keep, trash} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	d, nft := &kyceDocker{}, &kyceDocker{}
	step := KyceApp(store, d, nft, func() string { return root })
	if !step.Fresh || step.Name != "kyceapp" {
		t.Fatal("the step is fresh in 1.94")
	}
	if err := step.Do(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{"docker rm -f k1 k2", "docker network rm titanos-kyce-a_default", "docker image rm -f sha256:b"}
	for _, w := range want {
		if !strings.Contains(strings.Join(d.calls, ";"), w) {
			t.Errorf("missing %q in %v", w, d.calls)
		}
	}
	if strings.Contains(strings.Join(d.calls, ";"), "network rm my-") {
		t.Errorf("removed a network of someone else: %v", d.calls)
	}
	if strings.Count(strings.Join(d.calls, ";"), "image rm") != 1 {
		t.Errorf("image removed twice: %v", d.calls)
	}
	if strings.Join(nft.calls, ";") != "nft delete table inet titanos_kyce" {
		t.Errorf("nft: %v", nft.calls)
	}
	if _, err := os.Stat(filepath.Join(vol, ".titanos", "kyce")); !os.IsNotExist(err) {
		t.Fatalf("old data still there: %v", err)
	}
	for _, dir := range []string{keep, trash, root} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("%s removed: %v", dir, err)
		}
	}
	if _, err := os.Stat(filepath.Join(cfg, kyceInstances)); !os.IsNotExist(err) {
		t.Fatal("list on the stick stays")
	}
	// A root that is not .titanos/docker is refused.
	if err := KyceApp(store, d, nil, func() string { return filepath.Join(vol, "elsewhere") }).Do(context.Background()); err == nil {
		t.Fatal("removed next to a foreign root")
	}
	if besideDocker("/mnt/tank/.titanos/docker", "kyce") != "/mnt/tank/.titanos/kyce" || besideDocker("/", "kyce") != "" {
		t.Fatal("besideDocker")
	}
}

// A fresh step waits its own week, even when the release before settled
// long ago and its steps are done.
func TestFreshStepWaitsItsOwnGrace(t *testing.T) {
	store := config.Open(t.TempDir())
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	if err := store.WriteJSON(stateFile, state{Settled: now.Add(-30 * 24 * time.Hour), Done: []string{"nod"}}); err != nil {
		t.Fatal(err)
	}
	runs := 0
	r := &Runner{Store: store, Settled: func() bool { return true }, Now: func() time.Time { return now },
		Steps: []Step{{Name: "nod", Do: func(context.Context) error { t.Fatal("done step ran"); return nil }},
			{Name: "kyceapp", Fresh: true, Do: func(context.Context) error { runs++; return nil }}}}
	ctx := context.Background()
	if r.Once(ctx) || runs != 0 {
		t.Fatal("fresh step ran at once")
	}
	now = now.Add(Grace - time.Minute)
	if r.Once(ctx) || runs != 0 {
		t.Fatal("fresh step ran inside its week")
	}
	// The noted time survives a restart.
	r2 := &Runner{Store: store, Settled: r.Settled, Now: r.Now, Steps: r.Steps}
	now = now.Add(2 * time.Minute)
	if !r2.Once(ctx) || runs != 1 {
		t.Fatalf("fresh step after its week (runs %d)", runs)
	}
}
