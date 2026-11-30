package notes

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// 1.58 (PLAN §146): saving every few seconds keeps one version, a change
// after 5 minutes or by another account keeps another, 20 at most, a
// shared reader sees them, deleting the note takes them along.
func TestNotesVersions158(t *testing.T) {
	s, dir := testStore(t, accounts())
	now := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	n, err := s.Create("anna", "", "v1")
	if err != nil {
		t.Fatal(err)
	}
	rev := n.Rev
	save := func(who, text string) {
		t.Helper()
		v, err := s.Update(who, n.ID, Change{Text: &text, Rev: rev})
		if err != nil {
			t.Fatalf("save %q: %v", text, err)
		}
		rev = v.Rev
	}
	// Typing with "Automatisch speichern": three saves within a minute.
	for i, text := range []string{"v1 a", "v1 ab", "v1 abc"} {
		now = now.Add(time.Duration(i+1) * 10 * time.Second)
		save("anna", text)
	}
	list, err := s.Versions("anna", n.ID)
	if err != nil || len(list) != 1 || list[0].Title != "v1" || list[0].Text != "" {
		t.Fatalf("versions after typing: %+v %v", list, err)
	}
	// Six minutes later: the text of then becomes a version.
	now = now.Add(6 * time.Minute)
	save("anna", "v2")
	list, _ = s.Versions("anna", n.ID)
	if len(list) != 2 || list[0].Title != "v1 abc" {
		t.Fatalf("after a pause: %+v", list)
	}
	full, err := s.VersionText("anna", n.ID, list[1].Rev)
	if err != nil || full.Text != "v1" {
		t.Fatalf("text of the first: %+v %v", full, err)
	}
	if _, err := s.VersionText("anna", n.ID, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown rev: %v", err)
	}
	if _, err := s.Versions("bert", n.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another account: %v", err)
	}
	// At most 20.
	for i := range 30 {
		now = now.Add(6 * time.Minute)
		save("anna", "Stand "+strconv.Itoa(i))
	}
	list, _ = s.Versions("anna", n.ID)
	if len(list) != MaxVersions || list[0].Title != "Stand 28" {
		t.Fatalf("limit: %d %+v", len(list), list[0])
	}
	st, err := os.Stat(filepath.Join(dir, "anna", "v", n.ID+".json"))
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("file %v %v", st, err)
	}
	// Into the Papierkorb (1.60) keeps them; deleting it from there takes them.
	for range 2 {
		if err := s.Delete("anna", n.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "anna", "v", n.ID+".json")); !os.IsNotExist(err) {
		t.Fatalf("versions left behind: %v", err)
	}
}
