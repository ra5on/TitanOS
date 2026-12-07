package retire

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

func TestRunnerWaitsForSettledAndGrace(t *testing.T) {
	store := config.Open(t.TempDir())
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	settled, runs, fail := false, 0, true
	r := &Runner{Store: store, Settled: func() bool { return settled }, Now: func() time.Time { return now },
		Steps: []Step{{Name: "x", Do: func(context.Context) error {
			runs++
			if fail {
				return errors.New("not yet")
			}
			return nil
		}}}}
	ctx := context.Background()
	if r.Once(ctx) || runs != 0 {
		t.Fatal("ran while on trial")
	}
	settled = true
	if r.Once(ctx) || runs != 0 {
		t.Fatal("ran at once after settling")
	}
	now = now.Add(Grace - time.Minute)
	if r.Once(ctx) || runs != 0 {
		t.Fatal("ran inside the grace")
	}
	now = now.Add(2 * time.Minute)
	if r.Once(ctx) || runs != 1 {
		t.Fatalf("failed step reported done (runs %d)", runs)
	}
	fail = false
	if !r.Once(ctx) || runs != 2 {
		t.Fatalf("step not done (runs %d)", runs)
	}
	if !r.Once(ctx) || runs != 2 {
		t.Fatal("done step ran again")
	}
}

type fakeDocker struct{ calls []string }

func (f *fakeDocker) Run(_ context.Context, _ string, name string, args ...string) (string, error) {
	line := strings.Join(args, " ")
	f.calls = append(f.calls, line)
	switch {
	case strings.HasPrefix(line, "ps -aq"):
		return "c1\nc2\n", nil
	case line == "network ls -q --filter name=titanos-nod-":
		return "n1\n", nil
	case strings.HasPrefix(line, "image ls -q --no-trunc ghcr.io/ra5on/titanos-nod-server"):
		return "sha256:a\nsha256:a\n", nil
	}
	return "", nil
}

func TestNodStep(t *testing.T) {
	cfg := t.TempDir()
	store := config.Open(cfg)
	if err := store.WriteJSON(nodSettings, map[string]any{"accounts": []map[string]string{{"user": "anna", "id": "ab12", "mcpToken": "tok1"}}}); err != nil {
		t.Fatal(err)
	}
	vol := t.TempDir()
	root := filepath.Join(vol, ".titanos", "docker")
	nodDir := filepath.Join(vol, ".titanos", "nod", "ab12")
	if err := os.MkdirAll(nodDir, 0o700); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(vol, ".titanos", "kyce-trash")
	if err := os.MkdirAll(kept, 0o700); err != nil {
		t.Fatal(err)
	}
	d := &fakeDocker{}
	var revoked []string
	step := Nod(store, d, func() string { return root }, func(user, id string) error {
		revoked = append(revoked, user+"/"+id)
		return nil
	})
	if err := step.Do(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"rm -f c1 c2", "network rm n1", "image rm -f sha256:a"} {
		if !slices.Contains(d.calls, want) {
			t.Errorf("missing docker %q in %q", want, d.calls)
		}
	}
	if n := strings.Count(strings.Join(d.calls, "\n"), "image rm"); n != 1 {
		t.Errorf("image removed %d times", n)
	}
	if !slices.Equal(revoked, []string{"anna/tok1"}) {
		t.Errorf("revoked %q", revoked)
	}
	if _, err := os.Stat(filepath.Join(vol, ".titanos", "nod")); !os.IsNotExist(err) {
		t.Errorf("nod folder still there: %v", err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("other data touched: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg, "nod")); !os.IsNotExist(err) {
		t.Errorf("settings still there: %v", err)
	}
	// Again: nothing there, still fine.
	if err := step.Do(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Without Docker's volume it waits.
	if err := Nod(store, d, func() string { return "" }, nil).Do(context.Background()); err == nil {
		t.Fatal("no error without docker's volume")
	}
}
