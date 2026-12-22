package files

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// stages returns the unfinished work of titand below dir.
func stages(t *testing.T, dir string) []string {
	t.Helper()
	list, err := filepath.Glob(filepath.Join(dir, ".titanos-*"+partSuffix))
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// sweepAsAfterCrash checks that the one piece of unfinished work in dir
// survives a sweep of the titand that is at it, and one after a restart
// until it is a day old.
func sweepAsAfterCrash(t *testing.T, m *Manager, volume, dir string) {
	t.Helper()
	list := stages(t, dir)
	if len(list) != 1 {
		t.Fatalf("unfinished work: %v", list)
	}
	restarted := NewManager(os.Getgid())
	restarted.MountRoot = m.MountRoot
	restarted.SweepUploads([]string{volume})
	if len(stages(t, dir)) != 1 {
		t.Fatal("swept before its time")
	}
	past := time.Now().Add(-48 * time.Hour)
	os.Chtimes(list[0], past, past)
	m.SweepUploads([]string{volume})
	if len(stages(t, dir)) != 1 {
		t.Fatal("swept what titand is working on")
	}
	restarted.SweepUploads([]string{volume})
	if left := stages(t, dir); len(left) != 0 {
		t.Errorf("left after a crash: %v", left)
	}
	if notes, _ := os.ReadDir(filepath.Join(m.MountRoot, volume, uploadNotes)); len(notes) != 0 {
		t.Errorf("notes left: %v", notes)
	}
}

func volumeRoot(t *testing.T) (*Manager, Root, string) {
	t.Helper()
	m, root, base := newRoot(t)
	m.MountRoot, root.Volume = filepath.Dir(base), filepath.Base(base)
	return m, root, base
}

// held makes the first file written by m wait: entered is closed there.
func held(m *Manager) (entered, release chan struct{}) {
	entered, release = make(chan struct{}), make(chan struct{})
	first := true
	m.syncFile = func(f *os.File) error {
		if first {
			first = false
			close(entered)
			<-release
		}
		return f.Sync()
	}
	return entered, release
}

func noNotes(t *testing.T, base string) {
	t.Helper()
	// A job counts as done a moment before it has cleaned up.
	deadline := time.Now().Add(2 * time.Second)
	for {
		notes, _ := os.ReadDir(filepath.Join(base, uploadNotes))
		if len(notes) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("finished work kept its note: %v", notes)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestSweepRemovesTheRestOfAnExtraction(t *testing.T) {
	m, root, base := volumeRoot(t)
	f, err := os.Create(filepath.Join(root.Dir, "a.zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, _ := z.Create("ordner/datei.txt")
	w.Write([]byte("inhalt"))
	z.Close()
	f.Close()
	listing, err := m.ArchiveList(root, "a.zip")
	if err != nil {
		t.Fatal(err)
	}
	extract := func(name string) Job {
		t.Helper()
		job, err := m.StartExtract(root, "a.zip", listing.Version, []string{"ordner/datei.txt"}, root, "urlaub", name, "alex", os.Getuid())
		if err != nil {
			t.Fatal(err)
		}
		return job
	}
	finish(t, m, extract("fertig").ID)
	noNotes(t, base)

	entered, release := held(m)
	job := extract("halb")
	<-entered
	sweepAsAfterCrash(t, m, root.Volume, filepath.Join(root.Dir, "urlaub"))
	close(release)
	finish(t, m, job.ID)
	if data, err := os.ReadFile(filepath.Join(root.Dir, "urlaub/fertig/ordner/datei.txt")); string(data) != "inhalt" {
		t.Errorf("the finished extraction: %q %v", data, err)
	}
}

func TestSweepRemovesTheRestOfAWebDAVSave(t *testing.T) {
	m, root, base := volumeRoot(t)
	dav := m.DAV(root, "alex", os.Getuid())
	save := func(name string) *davWrite {
		t.Helper()
		f, err := dav.OpenFile(context.Background(), name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte("neu")); err != nil {
			t.Fatal(err)
		}
		return f.(*davWrite)
	}
	if err := save("urlaub/fertig.txt").Close(); err != nil {
		t.Fatal(err)
	}
	broken := save("urlaub/abgebrochen.txt")
	broken.failed = true
	broken.Close()
	noNotes(t, base)
	if info, err := os.Stat(filepath.Join(root.Dir, "urlaub/fertig.txt")); err != nil || info.Mode().Perm() != 0o660 {
		t.Errorf("saved file: %v %v", info, err)
	}
	f := save("urlaub/strand.jpg")
	sweepAsAfterCrash(t, m, root.Volume, filepath.Join(root.Dir, "urlaub"))
	f.File.Close()
	if data, _ := os.ReadFile(filepath.Join(root.Dir, "urlaub/strand.jpg")); string(data) != "strand" {
		t.Errorf("the old version: %q", data)
	}
}

func TestSweepRemovesTheRestOfAnUndo(t *testing.T) {
	m, root, base := volumeRoot(t)
	os.MkdirAll(filepath.Join(root.Dir, "weg/tief"), 0o700)
	os.WriteFile(filepath.Join(root.Dir, "weg/tief/datei"), []byte("inhalt"), 0o600)
	undo := func(original string) error {
		sr, _ := os.OpenRoot(root.Dir)
		dr, _ := os.OpenRoot(root.Dir)
		defer sr.Close()
		defer dr.Close()
		stamp, err := treeStamp(context.Background(), sr, "weg", false)
		if err != nil {
			return err
		}
		return m.undoAcrossFilesystems(context.Background(), sr, dr, UndoMove{CurrentRoot: root, OriginalRoot: root, Current: "weg", Original: original, stamp: stamp}, os.Getuid())
	}
	entered, release := held(m)
	done := make(chan error)
	go func() { done <- undo("urlaub/zurück") }()
	<-entered
	sweepAsAfterCrash(t, m, root.Volume, filepath.Join(root.Dir, "urlaub"))
	close(release)
	if err := <-done; err == nil {
		t.Error("published although its files are gone")
	}
	if data, _ := os.ReadFile(filepath.Join(root.Dir, "weg/tief/datei")); string(data) != "inhalt" {
		t.Fatalf("the source: %q", data)
	}
	if err := undo("urlaub/zurück"); err != nil {
		t.Fatal(err)
	}
	noNotes(t, base)
	if data, _ := os.ReadFile(filepath.Join(root.Dir, "urlaub/zurück/tief/datei")); string(data) != "inhalt" {
		t.Errorf("undone: %q", data)
	}
}

// Whatever a note says: only a folder that titand made for this very work
// is removed, never through a link.
func TestSweepLeavesForeignFolders(t *testing.T) {
	m, root, base := volumeRoot(t)
	notes := filepath.Join(base, uploadNotes)
	os.MkdirAll(notes, 0o700)
	past := time.Now().Add(-48 * time.Hour)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "datei"), nil, 0o600)
	os.MkdirAll(filepath.Join(root.Dir, "echt"), 0o755)
	os.Symlink("echt", filepath.Join(root.Dir, "verweis"))
	var kept []string
	add := func(id, name string, mode os.FileMode, at string) {
		t.Helper()
		dir := filepath.Join(root.Dir, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, "datei"), nil, 0o600)
		os.Chmod(dir, mode)
		os.Chtimes(dir, past, past)
		if at == "" {
			at = name
		}
		os.WriteFile(filepath.Join(notes, id), []byte("share/"+at), 0o600)
		kept = append(kept, filepath.Join(dir, "datei"))
	}
	add("0123456789abcdef01234567", ".titanos-extract-0123456789abcdef01234567.titanos-part", 0o770, "")
	add("1123456789abcdef01234567", ".film-1123456789abcdef01234567.titanos-part", 0o700, "")
	add("2123456789abcdef01234567", ".titanos-undo-3123456789abcdef01234567.titanos-part", 0o700, "")
	add("4123456789abcdef01234567", "echt/.titanos-undo-4123456789abcdef01234567.titanos-part", 0o700, "verweis/.titanos-undo-4123456789abcdef01234567.titanos-part")
	link := ".titanos-extract-5123456789abcdef01234567.titanos-part"
	os.Symlink(outside, filepath.Join(root.Dir, link))
	os.WriteFile(filepath.Join(notes, "5123456789abcdef01234567"), []byte("share/"+link), 0o600)
	kept = append(kept, filepath.Join(outside, "datei"))
	inside := ".titanos-undo-6123456789abcdef01234567.titanos-part"
	os.Mkdir(filepath.Join(root.Dir, inside), 0o700)
	os.Symlink(outside, filepath.Join(root.Dir, inside, "verweis"))
	os.Chtimes(filepath.Join(root.Dir, inside), past, past)
	os.WriteFile(filepath.Join(notes, "6123456789abcdef01234567"), []byte("share/"+inside), 0o600)

	m.SweepUploads([]string{root.Volume})
	for _, file := range kept {
		if _, err := os.Stat(file); err != nil {
			t.Errorf("%s was removed: %v", file, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(root.Dir, inside)); !os.IsNotExist(err) {
		t.Errorf("titand's own folder stayed: %v", err)
	}
}
