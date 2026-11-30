package notes

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func envelope(ct string) string {
	return LockedPrefix + `{"v":1,"iv":"` + base64.StdEncoding.EncodeToString(make([]byte, 12)) + `","ct":"` + base64.StdEncoding.EncodeToString([]byte(ct+strings.Repeat("x", 24))) + `"}`
}

// 1.62 (PLAN §147): a locked note keeps only its envelope; plain text is
// refused (also an Agent's append), no versions stay, the search finds
// the title only, nobody else sees it, it cannot be shared, the keyring
// lies beside index.json and survives its rewrite.
func TestNotesLock162(t *testing.T) {
	s, dir := testStore(t, accounts())
	n, _ := s.Create("anna", "", "# Tagebuch\ngeheimer Inhalt #privat")
	plain := "# Tagebuch\nmehr geheimer Inhalt"
	n2, err := s.Update("anna", n.ID, Change{Text: &plain, Rev: n.Rev})
	if err != nil {
		t.Fatal(err)
	}
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 40))
	plainAtt, _ := s.AddAttachment("anna", n.ID, "bild.png", bytes.NewReader(png))
	encAtt, err := s.AddAttachmentAs("anna", n.ID, "bild.png", bytes.NewReader([]byte("encrypted bytes")), true)
	if err != nil || !encAtt.Encrypted || encAtt.Type != "application/octet-stream" {
		t.Fatalf("encrypted attachment %+v %v", encAtt, err)
	}
	cur, _ := s.Get("anna", n.ID)
	env := envelope("tagebuch")
	// Not without Lock, not as a new note.
	if _, err := s.Update("anna", n.ID, Change{Text: &env, Rev: cur.Rev}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("envelope without lock: %v", err)
	}
	if _, err := s.Create("anna", "", env); !errors.Is(err, ErrInvalid) {
		t.Fatalf("create locked: %v", err)
	}
	locked, err := s.Update("anna", n.ID, Change{Text: &env, Rev: cur.Rev, Lock: true, Title: "Tagebuch"})
	if err != nil || !locked.Locked || locked.Title != "Tagebuch" || len(locked.Tags) != 0 {
		t.Fatalf("lock %+v %v", locked, err)
	}
	got, _ := s.Get("anna", n.ID)
	if len(got.Attachments) != 1 || got.Attachments[0].ID != encAtt.ID {
		t.Fatalf("plain attachment kept %+v", got.Attachments)
	}
	if _, err := os.Stat(filepath.Join(dir, "anna", "a", plainAtt.ID)); !os.IsNotExist(err) {
		t.Fatalf("plain attachment file left: %v", err)
	}
	if v, _ := s.Versions("anna", n.ID); len(v) != 0 {
		t.Fatalf("plain versions left %+v", v)
	}
	_ = n2
	// Plain text is refused – the Agent's append glues plain to the envelope.
	appended := *got.Text + "\n- [ ] Butter"
	if _, err := s.Update("anna", n.ID, Change{Text: &appended, Rev: got.Rev}); !errors.Is(err, ErrLocked) {
		t.Fatalf("plain into locked: %v", err)
	}
	// A new envelope keeps the title and adds no version.
	env2 := envelope("tagebuch 2")
	if v, err := s.Update("anna", n.ID, Change{Text: &env2, Rev: got.Rev}); err != nil || v.Title != "Tagebuch" {
		t.Fatalf("save locked %+v %v", v, err)
	}
	if v, _ := s.Versions("anna", n.ID); len(v) != 0 {
		t.Fatalf("version of a locked note %+v", v)
	}
	// Search by title only.
	if hits, _ := s.Search("anna", "geheimer"); len(hits) != 0 {
		t.Fatalf("found by its text")
	}
	if hits, _ := s.Search("anna", "tagebuch"); len(hits) != 1 || hits[0].Line != "" {
		t.Fatalf("title search %+v", hits)
	}
	// Not shareable, and a shared folder does not show it.
	if _, err := s.SetShares("anna", "note", n.ID, []GrantSpec{{Account: "bert"}}); !errors.Is(err, ErrLocked) {
		t.Fatalf("share locked: %v", err)
	}
	f, _ := s.CreateFolder("anna", "", "Privat")
	folder := f.ID
	if _, err := s.Update("anna", n.ID, Change{Folder: &folder}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetShares("anna", "folder", f.ID, []GrantSpec{{Account: "bert"}}); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.List("bert"); len(v.Notes) != 0 {
		t.Fatalf("recipient sees a locked note %+v", v.Notes)
	}
	// The keyring beside index.json, untouched when the index is written.
	if err := s.SetKeyring("anna", `{"v":1,"wraps":[{"kind":"recovery"}]}`); err != nil {
		t.Fatal(err)
	}
	_, _ = s.Create("anna", "", "# noch eine")
	if ring, _ := s.Keyring("anna"); !strings.Contains(ring, "recovery") {
		t.Fatalf("keyring %q", ring)
	}
	if err := s.SetKeyring("anna", "kein json"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad keyring: %v", err)
	}
	// Unlock with plain text: the encrypted attachment goes.
	cur, _ = s.Get("anna", n.ID)
	back := "# Tagebuch\nwieder offen"
	open, err := s.Update("anna", n.ID, Change{Text: &back, Rev: cur.Rev, Unlock: true})
	if err != nil || open.Locked || len(open.Attachments) != 0 {
		t.Fatalf("unlock %+v %v", open, err)
	}
	// The flag lost (an older version rewrote the index): the text still tells.
	cur, _ = s.Get("anna", n.ID)
	env3 := envelope("x")
	locked, _ = s.Update("anna", n.ID, Change{Text: &env3, Rev: cur.Rev, Lock: true, Title: "Tagebuch"})
	s.mu.Lock()
	_, m := s.accounts["anna"].note(n.ID)
	m.Locked = false
	s.mu.Unlock()
	if _, err := s.Update("anna", n.ID, Change{Text: &back, Rev: locked.Rev}); !errors.Is(err, ErrLocked) {
		t.Fatalf("lost flag: %v", err)
	}
}

func TestNotesPepper162(t *testing.T) {
	a := &App{}
	p1, err := a.Pepper("anna")
	p2, _ := a.Pepper("anna")
	p3, _ := a.Pepper("bert")
	if err != nil || p1 == "" || p1 != p2 || p1 == p3 {
		t.Fatalf("pepper %q %q %q %v", p1, p2, p3, err)
	}
}
