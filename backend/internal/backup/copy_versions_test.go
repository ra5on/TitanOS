package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

func copyEnv(t *testing.T) (*Manager, string, string, *time.Time) {
	t.Helper()
	source, target := t.TempDir(), t.TempDir()
	m := NewManager(config.Open(t.TempDir()))
	m.mountRoot = t.TempDir()
	m.Sources = func() []Source { return []Source{{Name: "docs", Volume: "tank", Path: source}} }
	now := time.Date(2026, 10, 1, 3, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	m.Timezone = func() string { return "UTC" }
	m.states["copy"] = &State{}
	return m, source, target, &now
}

func runCopy(t *testing.T, m *Manager, job Job, target string) error {
	t.Helper()
	root, _ := os.OpenRoot(target)
	defer root.Close()
	return m.copyTo(context.Background(), job, root)
}

func TestDatedRunsLinkUnchangedFilesAndKeepVersions(t *testing.T) {
	m, source, target, now := copyEnv(t)
	os.WriteFile(filepath.Join(source, "same"), []byte("same"), 0o600)
	os.WriteFile(filepath.Join(source, "edit"), []byte("v1"), 0o600)
	job := Job{ID: "copy", Sources: []string{"docs"}, Destination: Destination{Type: "usb-copy", Folder: "b"}, Copy: &CopyOptions{Dated: true}, Keep: Keep{Daily: 2}}
	for day := 1; day <= 3; day++ {
		*now = time.Date(2026, 10, day, 3, 0, 0, 0, time.UTC)
		if day == 2 {
			os.WriteFile(filepath.Join(source, "edit"), []byte("v2"), 0o600)
		}
		if err := runCopy(t, m, job, target); err != nil {
			t.Fatal(err)
		}
	}
	runs := datedRuns(mustRoot(t, target), "b", time.UTC)
	if len(runs) != 2 || runs[0].name != "2026-10-02_0300" || runs[1].name != "2026-10-03_0300" {
		t.Fatalf("runs %v", runs)
	}
	a, _ := os.Stat(filepath.Join(target, "b/2026-10-02_0300/docs/same"))
	b, _ := os.Stat(filepath.Join(target, "b/2026-10-03_0300/docs/same"))
	if !os.SameFile(a, b) {
		t.Fatal("unchanged file not linked")
	}
	if data, _ := os.ReadFile(filepath.Join(target, "b/2026-10-03_0300/docs/edit")); string(data) != "v2" {
		t.Fatal("changed file wrong")
	}
	if st := a.Sys().(*syscall.Stat_t); st.Nlink != 2 {
		t.Fatalf("links %d", st.Nlink)
	}
}

func TestDatedRunsMakeRoomOnlyWithLeave(t *testing.T) {
	m, source, target, now := copyEnv(t)
	os.WriteFile(filepath.Join(source, "f"), make([]byte, 1000), 0o600)
	job := Job{ID: "copy", Sources: []string{"docs"}, Destination: Destination{Type: "usb-copy", Folder: "b"}, Copy: &CopyOptions{Dated: true}, Keep: Keep{Mode: "rolling"}}
	for day := 1; day <= 3; day++ {
		*now = time.Date(2026, 10, day, 3, 0, 0, 0, time.UTC)
		os.WriteFile(filepath.Join(source, "f"), make([]byte, 1000+day), 0o600)
		if err := runCopy(t, m, job, target); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { freeSpace = statfsFree })
	room := 0
	freeSpace = func(root *os.Root) (uint64, bool) {
		room++
		if len(datedRuns(root, "b", time.UTC)) > 1 {
			return 10, true
		}
		return 1 << 20, true
	}
	*now = time.Date(2026, 10, 4, 3, 0, 0, 0, time.UTC)
	os.WriteFile(filepath.Join(source, "f"), make([]byte, 2000), 0o600)
	job.Keep = Keep{Daily: 30}
	if err := runCopy(t, m, job, target); err == nil || !strings.Contains(err.Error(), "not enough space") {
		t.Fatalf("without leave: %v", err)
	}
	job.Keep.WhenFull = "oldest"
	if err := runCopy(t, m, job, target); err != nil {
		t.Fatal(err)
	}
	runs := datedRuns(mustRoot(t, target), "b", time.UTC)
	if len(runs) != 2 || runs[0].name != "2026-10-03_0300" {
		t.Fatalf("runs %v", runs)
	}
}

func TestMirrorMovesDeletedFilesAside(t *testing.T) {
	m, source, target, now := copyEnv(t)
	os.MkdirAll(filepath.Join(source, "sub"), 0o700)
	os.WriteFile(filepath.Join(source, "keep"), []byte("k"), 0o600)
	os.WriteFile(filepath.Join(source, "sub/gone"), []byte("g"), 0o600)
	job := Job{ID: "copy", Sources: []string{"docs"}, Destination: Destination{Type: "usb-copy", Folder: "b"}, Copy: &CopyOptions{Mirror: true, MirrorDays: 7}}
	if err := runCopy(t, m, job, target); err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(filepath.Join(source, "sub"))
	if err := runCopy(t, m, job, target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "b/docs/sub")); !os.IsNotExist(err) {
		t.Fatal("deleted folder still in the copy")
	}
	if data, _ := os.ReadFile(filepath.Join(target, "b/_gelöscht/2026-10-01/docs/sub/gone")); string(data) != "g" {
		t.Fatal("deleted file not kept aside")
	}
	// A share that is not there leaves its copy alone.
	m.Sources = func() []Source { return nil }
	job.Sources = []string{"docs", "other"}
	m.Sources = func() []Source { return []Source{{Name: "other", Volume: "tank", Path: t.TempDir()}} }
	if err := runCopy(t, m, job, target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "b/docs/keep")); err != nil {
		t.Fatal("copy of a missing share was touched")
	}
	// After the days, what was set aside goes for good.
	*now = now.AddDate(0, 0, 8)
	if err := runCopy(t, m, job, target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "b/_gelöscht/2026-10-01")); !os.IsNotExist(err) {
		t.Fatal("old deletions not emptied")
	}
}

func mustRoot(t *testing.T, dir string) *os.Root {
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

// The deleted folder of a day may hold an entry of the same name, or a file
// where a folder is needed: both versions stay and the run goes on.
func TestMirrorKeepsEveryVersionDeletedOnOneDay(t *testing.T) {
	m, source, target, _ := copyEnv(t)
	job := Job{ID: "copy", Sources: []string{"docs"}, Destination: Destination{Type: "usb-copy", Folder: "b"}, Copy: &CopyOptions{Mirror: true, MirrorDays: 7}}
	run := func() {
		t.Helper()
		if err := runCopy(t, m, job, target); err != nil {
			t.Fatal(err)
		}
		if state := m.states["copy"]; len(state.Problems) != 0 {
			t.Errorf("problems: %+v", state.Problems)
		}
	}
	write := func(name, text string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(filepath.Join(source, name)), 0o700)
		if err := os.WriteFile(filepath.Join(source, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(name string) {
		t.Helper()
		if err := os.RemoveAll(filepath.Join(source, name)); err != nil {
			t.Fatal(err)
		}
	}
	write("stays", "s")
	// A file, twice.
	for _, text := range []string{"first", "second"} {
		write("note", text)
		run()
		remove("note")
		run()
	}
	// A folder, twice; then a folder in the place of a file deleted before.
	for _, text := range []string{"one", "two"} {
		write("dir/file", text)
		run()
		remove("dir")
		run()
	}
	write("note/keep", "k")
	write("note/inside", "deeper")
	run()
	remove("note/inside")
	run()

	bin := filepath.Join(target, "b/_gelöscht/2026-10-01/docs")
	for name, want := range map[string]string{
		"note": "first", "note-2": "second", "dir/file": "one", "dir-2/file": "two", "note-3/inside": "deeper",
	} {
		if data, err := os.ReadFile(filepath.Join(bin, name)); string(data) != want {
			t.Errorf("%s: %q %v", name, data, err)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(target, "b/docs/note/keep")); string(data) != "k" {
		t.Error("the copy itself changed")
	}
}

func TestCopyTakesWholeVolumesAndFoldersOutsideShares(t *testing.T) {
	m, _, target, _ := copyEnv(t)
	vol := filepath.Join(m.mountRoot, "tank")
	for _, dir := range []string{"scans/alt", ".titanos/backup", ".snapshots/x", "appdata"} {
		os.MkdirAll(filepath.Join(vol, dir), 0o700)
	}
	os.WriteFile(filepath.Join(vol, "scans/alt/a.pdf"), []byte("a"), 0o600)
	os.WriteFile(filepath.Join(vol, ".titanos/backup/secret"), []byte("s"), 0o600)
	os.WriteFile(filepath.Join(vol, ".snapshots/x/old"), []byte("o"), 0o600)
	os.WriteFile(filepath.Join(vol, "appdata/db"), []byte("d"), 0o600)
	mounts := filepath.Join(t.TempDir(), "mounts")
	os.WriteFile(mounts, []byte("/dev/md0 "+vol+" ext4 rw 0 0\n"), 0o644)
	m.mountsFile = mounts
	m.Sources = func() []Source { return nil }

	job := Job{ID: "copy", Places: []string{"tank/scans"}, Destination: Destination{Type: "usb-copy", Folder: "b"}}
	if err := runCopy(t, m, job, target); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(target, "b/Volume-tank/scans/alt/a.pdf")); string(data) != "a" {
		t.Fatal("folder outside shares not copied")
	}
	if _, err := os.Stat(filepath.Join(target, "b/Volume-tank/appdata")); !os.IsNotExist(err) {
		t.Fatal("more than the chosen folder copied")
	}
	job.Places, job.Volumes = nil, []string{"tank"}
	if err := runCopy(t, m, job, target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "b/Volume-tank/appdata/db")); err != nil {
		t.Fatal("whole volume not copied")
	}
	for _, never := range []string{".titanos", ".snapshots"} {
		if _, err := os.Stat(filepath.Join(target, "b/Volume-tank", never)); !os.IsNotExist(err) {
			t.Fatalf("%s copied", never)
		}
	}
	if checkSelection(Job{Volumes: []string{"tank"}, Places: []string{"tank/scans"}}) == nil {
		t.Fatal("folder on a whole volume accepted twice")
	}
	if checkSelection(Job{Places: []string{"tank/.titanos"}}) == nil {
		t.Fatal("private data accepted")
	}
}

func TestResticSelectionOfVolumesAndLXC(t *testing.T) {
	m, _, _, _ := copyEnv(t)
	vol := filepath.Join(m.mountRoot, "tank")
	os.MkdirAll(filepath.Join(vol, "lxc"), 0o700)
	mounts := filepath.Join(t.TempDir(), "mounts")
	os.WriteFile(mounts, []byte("/dev/md0 "+vol+" ext4 rw 0 0\n"), 0o644)
	m.mountsFile = mounts
	sel := m.selection(Job{Volumes: []string{"tank", "gone"}, Extras: []string{"lxc"}, Destination: Destination{Type: "s3"}})
	if !slices.Contains(sel.paths, vol) || !slices.Contains(sel.paths, filepath.Join(vol, "lxc")) {
		t.Fatalf("paths %v", sel.paths)
	}
	if !slices.Contains(sel.excludes, filepath.Join(vol, ".titanos")) || !slices.Contains(sel.missing, "gone") {
		t.Fatalf("excludes %v missing %v", sel.excludes, sel.missing)
	}
}

// A share whose volume is not there in a run is copied "not at all" that
// night. The versions that still hold it must not be thrown away for runs
// that never had it: after a week nothing of it would be left on the drive.
func TestMissingShareDoesNotPushItsVersionsOut(t *testing.T) {
	m, source, target, now := copyEnv(t)
	photos := t.TempDir()
	os.WriteFile(filepath.Join(source, "doc"), []byte("doc"), 0o600)
	os.WriteFile(filepath.Join(photos, "foto"), []byte("foto"), 0o600)
	both := func() []Source {
		return []Source{{Name: "docs", Volume: "tank", Path: source}, {Name: "fotos", Volume: "pool", Path: photos}}
	}
	m.Sources = both
	job := Job{ID: "copy", Sources: []string{"docs", "fotos"}, Destination: Destination{Type: "usb-copy", Folder: "b"}, Copy: &CopyOptions{Dated: true}, Keep: Keep{Last: 2}}
	if err := runCopy(t, m, job, target); err != nil {
		t.Fatal(err)
	}
	// The volume of the photos is gone for the next nights.
	m.Sources = func() []Source { return both()[:1] }
	for day := 2; day <= 5; day++ {
		*now = time.Date(2026, 10, day, 3, 0, 0, 0, time.UTC)
		if err := runCopy(t, m, job, target); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(target, "b/2026-10-01_0300/fotos/foto")); err != nil {
		t.Fatalf("the only version with the photos was deleted: %v", err)
	}
}

// A run that broke off is no version: its folder keeps the ending
// ".partial", is not counted and goes with the next run.
func TestBrokenRunIsNoVersion(t *testing.T) {
	m, source, target, now := copyEnv(t)
	os.WriteFile(filepath.Join(source, "doc"), []byte("doc"), 0o600)
	job := Job{ID: "copy", Sources: []string{"docs"}, Destination: Destination{Type: "usb-copy", Folder: "b"}, Copy: &CopyOptions{Dated: true}, Keep: Keep{Last: 2}}
	if err := runCopy(t, m, job, target); err != nil {
		t.Fatal(err)
	}
	// What a run left behind that died half way.
	broken := filepath.Join(target, "b/2026-10-02_0300.partial/docs")
	os.MkdirAll(broken, 0o700)
	os.WriteFile(filepath.Join(broken, "half"), []byte("ha"), 0o600)
	if runs := datedRuns(mustRoot(t, target), "b", time.UTC); len(runs) != 1 {
		t.Fatalf("the broken run counts as a version: %v", runs)
	}
	*now = time.Date(2026, 10, 3, 3, 0, 0, 0, time.UTC)
	if err := runCopy(t, m, job, target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "b/2026-10-02_0300.partial")); !os.IsNotExist(err) {
		t.Fatalf("the broken run was not removed: %v", err)
	}
	runs := datedRuns(mustRoot(t, target), "b", time.UTC)
	if len(runs) != 2 || runs[0].name != "2026-10-01_0300" || runs[1].name != "2026-10-03_0300" {
		t.Fatalf("runs %v", runs)
	}
	if entries, _ := os.ReadDir(filepath.Join(target, "b")); len(entries) != 2 {
		t.Fatalf("something else is left in the folder: %v", entries)
	}
}

func TestDatedCopyKeepsPreviousIfPublishedDirectoryCannotBeSynced(t *testing.T) {
	m, source, target, now := copyEnv(t)
	name := filepath.Join(source, "record")
	if err := os.WriteFile(name, []byte("first complete version"), 0600); err != nil {
		t.Fatal(err)
	}
	job := Job{ID: "copy", Sources: []string{"docs"}, Destination: Destination{Type: "usb-copy", Folder: "b"}, Copy: &CopyOptions{Dated: true}, Keep: Keep{Last: 1}}
	if err := runCopy(t, m, job, target); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(target, "b", now.Format("2006-01-02_1504"), "docs", "record")
	*now = now.Add(time.Hour)
	newFile := filepath.Join(target, "b", now.Format("2006-01-02_1504"), "docs", "record")
	if err := os.WriteFile(name, []byte("second complete version"), 0600); err != nil {
		t.Fatal(err)
	}
	m.syncCopyTarget = func(dest *os.Root) error {
		if _, err := os.Stat(newFile); err == nil {
			return syscall.EIO
		}
		return syncTarget(dest)
	}
	if err := runCopy(t, m, job, target); !errors.Is(err, syscall.EIO) {
		t.Fatalf("unexpected result: %v", err)
	}
	if data, err := os.ReadFile(oldFile); err != nil || string(data) != "first complete version" {
		t.Fatalf("older complete run lost: %q, %v", data, err)
	}
}
