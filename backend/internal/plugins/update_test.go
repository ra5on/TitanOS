package plugins

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdateStagesSignedPluginsAndKeepsRollback(t *testing.T) {
	m, _ := newTestManager(t)
	ctx := context.Background()
	if _, err := exec.LookPath("minisign"); err != nil {
		t.Skip("minisign unavailable")
	}
	keys := t.TempDir()
	m.keyDir = keys
	key := filepath.Join(keys, "test.key")
	command := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("minisign", args...).CombinedOutput(); err != nil {
			t.Fatalf("minisign: %v %s", err, out)
		}
	}
	command("-G", "-W", "-s", key, "-p", filepath.Join(keys, "test.pub"))
	old := plugin(t, filepath.Join(m.mountRoot, "data/media"), "gpu", func(p *Manifest) { p.Kernel = m.kernel })
	command("-S", "-s", key, "-m", old)
	if err := m.Install(ctx, old, "data", "", []string{"data"}); err != nil {
		t.Fatal(err)
	}
	m.Release = "0.1.0-beta.2"
	oldDir := m.dir("data")
	remote := t.TempDir()
	newPath := plugin(t, remote, "gpu", func(p *Manifest) { p.Kernel = "new-kernel"; p.Version = "0.1.0-beta.3" })
	command("-S", "-s", key, "-m", newPath)
	fetch := func(_ context.Context, url string, _ int64) ([]byte, error) {
		return os.ReadFile(filepath.Join(remote, strings.TrimPrefix(url, "https://release/")))
	}
	download := func(_ context.Context, url, dest, sum string, size int64) error {
		return copyFile(filepath.Join(remote, strings.TrimPrefix(url, "https://release/")), dest, 0o600)
	}
	prepare := func() error {
		return m.PrepareUpdate(ctx, "0.1.0-beta.3", "", "new-kernel", "", "https://release/", map[string]string{"gpu": "gpu.plugin.json"}, []string{"data"}, fetch, download)
	}
	if err := prepare(); err != nil {
		t.Fatal(err)
	}
	if m.dir("data") != oldDir {
		t.Fatal("preparation changed running plugins")
	}
	// Repeating an identical preparation is safe and does not replace a set.
	if err := prepare(); err != nil {
		t.Fatal(err)
	}
	m.Release = "0.1.0-beta.3"
	if m.dir("data") == oldDir || m.installed("data")["gpu"].Kernel != "new-kernel" {
		t.Fatal("new release did not select its plugins")
	}
	m.Release = "0.1.0-beta.2"
	if m.dir("data") != oldDir || m.installed("data")["gpu"].Kernel != m.kernel {
		t.Fatal("rollback lost old plugin")
	}
	// Tampering with metadata must abort before download or publishing .ready.
	os.WriteFile(newPath, []byte(`{"name":"gpu","size":100,"sha256":"bad"}`), 0o600)
	if err := m.PrepareUpdate(ctx, "0.1.0-beta.4", "", "new-kernel", "", "https://release/", map[string]string{"gpu": "gpu.plugin.json"}, []string{"data"}, fetch, download); err == nil {
		t.Fatal("accepted unsigned replacement")
	}
	if _, err := os.Stat(filepath.Join(m.releaseDir("data", "0.1.0-beta.4"), ".ready")); !os.IsNotExist(err) {
		t.Fatal("failed preparation published")
	}
}

func TestUpdateRefusesMissingKernelPluginAndOfflineVolume(t *testing.T) {
	m, _ := newTestManager(t)
	path := plugin(t, filepath.Join(m.mountRoot, "data/media"), "gpu", func(p *Manifest) { p.Kernel = m.kernel })
	if err := m.Install(context.Background(), path, "data", "gpu", []string{"data"}); err != nil {
		t.Fatal(err)
	}
	if err := m.PrepareUpdate(context.Background(), "1.0.0", "", "other", "", "", nil, []string{"data"}, nil, nil); !errors.Is(err, ErrInvalid) {
		t.Fatal("lost kernel plugin", err)
	}
	if err := m.PrepareUpdate(context.Background(), "1.0.0", "", m.kernel, "", "", nil, nil, nil, nil); !errors.Is(err, ErrUnknownVolume) {
		t.Fatal("wrote into RAM instead of volume", err)
	}
	if err := m.PrepareUpdate(context.Background(), "../../escape", "", m.kernel, "", "", nil, []string{"data"}, nil, nil); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestReleaseSettingsAndFirstMutationPreserveLegacyRollback(t *testing.T) {
	m, _ := newTestManager(t)
	ctx := context.Background()
	path := plugin(t, filepath.Join(m.mountRoot, "data/media"), "tools", nil)
	if err := m.Install(ctx, path, "data", "tools", []string{"data"}); err != nil {
		t.Fatal(err)
	}
	legacyDir := m.dir("data")
	m.Release = "1.1.0"
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if err := m.SetEnabled(ctx, "tools", false, []string{"data"}); err != nil {
		t.Fatal(err)
	}
	if m.dir("data") == legacyDir {
		t.Fatal("did not fork legacy files")
	}
	if err := m.Remove(ctx, "tools", []string{"data"}); err != nil {
		t.Fatal(err)
	}
	m.Release = ""
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if len(m.current().Enabled) != 1 || m.installed("data")["tools"].Name != "tools" {
		t.Fatal("changed legacy rollback")
	}
	m.Release = "1.1.0"
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if len(m.current().Enabled) != 0 || len(m.installed("data")) != 0 {
		t.Fatal("new release changes lost")
	}
	m.ChangeAllowed = func() bool { return false }
	if err := m.Install(ctx, path, "data", "tools", []string{"data"}); !errors.Is(err, ErrUpdatePending) {
		t.Fatal("mutation raced update", err)
	}
}

func TestRuntimeSettingsSerializeWithPluginLifecycle(t *testing.T) {
	m, _ := newTestManager(t)
	m.active["tailscale"] = Manifest{Name: "tailscale"}
	if err := m.RuntimeAction("tailscale", func() error {
		if m.actions.TryLock() {
			m.actions.Unlock()
			t.Fatal("runtime settings were not serialized")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	m.ChangeAllowed = func() bool { return false }
	if err := m.RuntimeAction("tailscale", func() error { t.Fatal("changed during pending update"); return nil }); !errors.Is(err, ErrUpdatePending) {
		t.Fatal(err)
	}
	m.UpdateAllowed = func() bool { return false }
	if err := m.PrepareUpdate(context.Background(), "1.0.0", "", m.kernel, "", "", nil, nil, nil, nil); !errors.Is(err, ErrBusy) {
		t.Fatal("update ignored routing trial", err)
	}
}

// The same version with the newer kernel keeps a plugin set of its own:
// both can lie in the two boot slots, each the fallback of the other.
func TestKernelVariantsKeepTheirOwnPluginSets(t *testing.T) {
	m, _ := newTestManager(t)
	ctx := context.Background()
	m.Release = "1.0.0"
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	path := plugin(t, filepath.Join(m.mountRoot, "data/media"), "tools", nil)
	if err := m.Install(ctx, path, "data", "tools", []string{"data"}); err != nil {
		t.Fatal(err)
	}
	if err := m.PrepareUpdate(ctx, "1.0.0", "", m.kernel, "", "", nil, []string{"data"}, nil, nil); !errors.Is(err, ErrInvalid) {
		t.Fatal("the running set was prepared again", err)
	}
	if err := m.PrepareUpdate(ctx, "1.0.0", "rc", m.kernel, "", "", nil, []string{"data"}, nil, nil); !errors.Is(err, ErrInvalid) {
		t.Fatal("unknown variant", err)
	}
	if err := m.PrepareUpdate(ctx, "1.0.0", "new", "6.16.0-test", "", "", nil, []string{"data"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	newSet := filepath.Join(m.baseDir("data"), "releases", "1.0.0+new")
	if _, err := os.Stat(filepath.Join(newSet, "tools.raw")); err != nil {
		t.Fatal("no plugin set for the new kernel", err)
	}
	if _, err := os.Stat(filepath.Join(m.baseDir("data"), "releases", "1.0.0", ".ready")); err != nil {
		t.Fatal("the stable set was touched", err)
	}
	// Started with the new kernel, the system uses its own set.
	m.Variant = "new"
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if m.dir("data") != newSet {
		t.Errorf("dir: %s", m.dir("data"))
	}
	// Cleanup lists it under its version and protects it with it.
	list, err := m.OldReleases([]string{"data"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, release := range list {
		if release.Version == "1.0.0+new" {
			found = release.Protected
		}
	}
	if !found {
		t.Errorf("set of the new kernel not protected: %+v", list)
	}
}

// changedSet prepares the plugins of 1.1.0 twice, with a newer build of the
// plugin the second time: the set of the first attempt stays behind.
func changedSet(t *testing.T) (m *Manager, dest, before, after string) {
	t.Helper()
	m, _ = newTestManager(t)
	ctx := context.Background()
	m.Release = "1.0.0"
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	path := plugin(t, filepath.Join(m.mountRoot, "data/media"), "tools", nil)
	if err := m.Install(ctx, path, "data", "tools", []string{"data"}); err != nil {
		t.Fatal(err)
	}
	prepare := func() {
		t.Helper()
		if err := m.PrepareUpdate(ctx, "1.1.0", "", m.kernel, "", "", nil, []string{"data"}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	prepare()
	dest = m.releaseDir("data", "1.1.0")
	before = m.readSet(t, dest)
	plugin(t, m.dir("data"), "tools", func(p *Manifest) { p.Version = "2.0" })
	prepare()
	after = m.readSet(t, m.dir("data"))
	if before == after {
		t.Fatal("the plugin did not change")
	}
	return m, dest, before, after
}

func (m *Manager) readSet(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "tools"+manifestSuffix))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func leftovers(t *testing.T, m *Manager) []string {
	t.Helper()
	list, err := filepath.Glob(filepath.Join(m.baseDir("data"), "releases", ".*"))
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// A set left by an earlier attempt (or by a version one went back from) made
// every further update to that base fail with ErrExists.
func TestAnotherSetOfTheTargetIsReplacedOnceItsSlotIsGone(t *testing.T) {
	m, dest, before, after := changedSet(t)
	// The other slot may still start with the old set: nothing changes yet.
	if got := m.readSet(t, dest); got != before {
		t.Fatalf("replaced while its slot can start: %s", got)
	}
	if err := m.ReplacePrepared("1.1.0", ""); err != nil {
		t.Fatal(err)
	}
	if got := m.readSet(t, dest); got != after {
		t.Fatalf("not replaced: %s", got)
	}
	if left := leftovers(t, m); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	// Nothing prepared, nothing to do.
	if err := m.ReplacePrepared("1.1.0", ""); err != nil {
		t.Fatal(err)
	}
	m.Release = "1.1.0"
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if m.installed("data")["tools"].Version != "2.0" || len(m.current().Enabled) != 1 {
		t.Fatalf("the new system does not find its plugins: %+v", m.current())
	}
}

func TestAFailedReplacementKeepsTheOldSet(t *testing.T) {
	m, dest, before, _ := changedSet(t)
	for _, stage := range leftovers(t, m) {
		if err := os.RemoveAll(stage); err != nil { // the volume went away, say
			t.Fatal(err)
		}
	}
	if err := m.ReplacePrepared("1.1.0", ""); err == nil {
		t.Fatal("no error")
	}
	if got := m.readSet(t, dest); got != before {
		t.Fatalf("lost the old set: %s", got)
	}
}

func TestASetInUseIsNeverReplaced(t *testing.T) {
	m, dest, before, _ := changedSet(t)
	if err := os.MkdirAll(m.extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dest, "tools.raw"), filepath.Join(m.extDir, "other.raw")); err != nil {
		t.Fatal(err)
	}
	if err := m.ReplacePrepared("1.1.0", ""); !errors.Is(err, ErrExists) {
		t.Fatalf("replaced a set in use: %v", err)
	}
	// Known before the update empties the slot.
	if err := m.PrepareUpdate(context.Background(), "1.1.0", "", m.kernel, "", "", nil, []string{"data"}, nil, nil); !errors.Is(err, ErrExists) {
		t.Fatalf("prepared over a set in use: %v", err)
	}
	if got := m.readSet(t, dest); got != before {
		t.Fatalf("lost the set in use: %s", got)
	}
}

func TestAFailedUpdateLeavesNothingBehind(t *testing.T) {
	m, dest, before, _ := changedSet(t)
	m.DropPrepared()
	if left := leftovers(t, m); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if err := m.ReplacePrepared("1.1.0", ""); err != nil || m.readSet(t, dest) != before {
		t.Fatalf("replaced with nothing: %v", err)
	}
}

// An attempt that broke off leaves its folder; the next one removes it.
func TestPreparationRemovesWhatAnEarlierOneLeft(t *testing.T) {
	m, _, _, after := changedSet(t)
	if got := len(leftovers(t, m)); got != 1 {
		t.Fatalf("%d prepared sets", got)
	}
	if err := m.PrepareUpdate(context.Background(), "1.1.0", "", m.kernel, "", "", nil, []string{"data"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if left := leftovers(t, m); len(left) != 1 || m.readSet(t, left[0]) != after {
		t.Fatalf("left behind: %v", left)
	}
}
