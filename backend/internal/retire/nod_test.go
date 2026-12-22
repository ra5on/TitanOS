package retire

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

// nodDocker answers like a NAS with one Nod; down: Docker does not run.
type nodDocker struct {
	calls []string
	down  bool
	gone  bool
}

func (f *nodDocker) Run(_ context.Context, _ string, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, line)
	if f.down {
		return "", errors.New("cannot connect to the Docker daemon")
	}
	if f.gone {
		return "", nil
	}
	switch line {
	case "docker ps -q --filter label=titanos.nod":
		return "c1\n", nil
	case "docker ps -aq --filter label=titanos.nod":
		return "c1\nc2\n", nil
	case "docker inspect --type container --format {{.Image}} c1 c2":
		return "sha256:server\nsha256:postgres\n", nil
	case "docker network ls --format {{.Name}} --filter name=titanos-nod-":
		return "titanos-nod-ab12cd34ef_backend\nx-titanos-nod-y\n", nil
	case "docker image ls -q --no-trunc ghcr.io/ra5on/titanos-nod-server":
		return "sha256:server\nsha256:server\n", nil
	case "docker image rm sha256:postgres":
		return "", errors.New("conflict: an app uses this image")
	}
	return "", nil
}

func TestStopNod(t *testing.T) {
	d, nft := &nodDocker{}, &nodDocker{}
	if err := StopNod(t.Context(), d, nft); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(d.calls, ";"); got != "docker ps -q --filter label=titanos.nod;docker stop c1" {
		t.Errorf("docker: %s", got)
	}
	if got := strings.Join(nft.calls, ";"); got != "nft delete table inet titanos_nod" {
		t.Errorf("nft: %s", got)
	}
	// While the browsers may still run, the rule stays.
	nft = &nodDocker{}
	if err := StopNod(t.Context(), &nodDocker{down: true}, nft); err == nil || len(nft.calls) != 0 {
		t.Errorf("without Docker: %v, nft %v", err, nft.calls)
	}
}

func TestNodStep(t *testing.T) {
	runtime := nodRuntime
	nodRuntime = filepath.Join(t.TempDir(), "nod")
	defer func() { nodRuntime = runtime }()
	cfg, vol := t.TempDir(), t.TempDir()
	store := config.Open(cfg)
	if err := store.WriteJSON("nod/settings.json", map[string]any{"accounts": map[string]any{"anna": map[string]string{"id": "ab12cd34ef"}}}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(vol, ".titanos", "docker")
	data := filepath.Join(vol, ".titanos", "nod", "ab12cd34ef")
	other := filepath.Join(vol, ".titanos", "kyce-agent")
	for _, dir := range []string{root, data, other, nodRuntime} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	there := func(path string) bool { _, err := os.Stat(path); return err == nil }
	revoked := 0
	revoke := func() error { revoked++; return nil }

	// Without Docker, without its volume or beside a foreign root nothing goes.
	for name, c := range map[string]struct {
		d    *nodDocker
		root string
	}{
		"docker down": {&nodDocker{down: true}, root},
		"no volume":   {&nodDocker{}, ""},
		"foreign":     {&nodDocker{}, filepath.Join(vol, "elsewhere")},
	} {
		err := Nod(store, c.d, nil, func() string { return c.root }, revoke).Do(t.Context())
		if err == nil || !there(data) || !there(filepath.Join(cfg, "nod")) || revoked != 0 {
			t.Errorf("%s: %v, revoked %d", name, err, revoked)
		}
		if slices.ContainsFunc(c.d.calls, func(l string) bool { return strings.Contains(l, " rm ") }) {
			t.Errorf("%s: removed something: %v", name, c.d.calls)
		}
	}

	d, nft := &nodDocker{}, &nodDocker{}
	step := Nod(store, d, nft, func() string { return root }, revoke)
	if !step.Fresh || step.Name == "nod" {
		t.Fatalf("step %q, fresh %v: the name \"nod\" is noted as done on every NAS since 1.98", step.Name, step.Fresh)
	}
	if err := step.Do(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"docker rm -f c1 c2", "docker network rm titanos-nod-ab12cd34ef_backend", "docker image rm -f sha256:server", "docker image rm sha256:postgres"} {
		if !slices.Contains(d.calls, want) {
			t.Errorf("missing %q in %q", want, d.calls)
		}
	}
	if slices.Contains(d.calls, "docker network rm x-titanos-nod-y") {
		t.Error("removed a network of someone else")
	}
	if !slices.Equal(nft.calls, []string{"nft delete table inet titanos_nod"}) || revoked != 1 {
		t.Errorf("nft %q, revoked %d", nft.calls, revoked)
	}
	if there(filepath.Join(vol, ".titanos", "nod")) || there(filepath.Join(cfg, "nod")) || there(nodRuntime) {
		t.Error("data, settings or sockets still there")
	}
	if !there(root) || !there(other) {
		t.Error("other data touched")
	}
	// Again, with nothing left: still fine (a restart in the middle).
	if err := Nod(store, &nodDocker{gone: true}, nil, func() string { return root }, nil).Do(t.Context()); err != nil {
		t.Fatal(err)
	}
}
