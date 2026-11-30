package notes

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

// testStore is a store on a temporary "volume" with the accounts given.
func testStore(t *testing.T, accounts map[string]time.Time) (*Store, string) {
	t.Helper()
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "daten"), 0700); err != nil {
		t.Fatal(err)
	}
	s := &Store{
		Open: func() (*os.Root, string, error) {
			r, err := volumedata.Open(base, "daten", Feature, []string{"daten"})
			return r, "daten", err
		},
		Account: func(name string) (time.Time, bool) {
			c, ok := accounts[name]
			return c, ok
		},
	}
	return s, filepath.Join(base, "daten", ".titanos", Feature)
}

func accounts() map[string]time.Time {
	t0 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	return map[string]time.Time{"anna": t0, "bert": t0.Add(time.Hour), "cleo": t0.Add(2 * time.Hour)}
}

func TestNotesCreateUpdateConflict(t *testing.T) {
	s, dir := testStore(t, accounts())
	n, err := s.Create("anna", "", "# Einkauf\n- [ ] Milch\n")
	if err != nil {
		t.Fatal(err)
	}
	if n.Title != "Einkauf" || n.Rev != 1 {
		t.Fatalf("note %+v", n)
	}
	text := "# Einkauf\n- [x] Milch\n"
	up, err := s.Update("anna", n.ID, Change{Text: &text, Rev: 1})
	if err != nil || up.Rev != 2 {
		t.Fatalf("update %+v %v", up, err)
	}
	if _, err := s.Update("anna", n.ID, Change{Text: &text, Rev: 1}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale rev: %v", err)
	}
	got, err := s.Get("anna", n.ID)
	if err != nil || *got.Text != text {
		t.Fatalf("get %v %v", got, err)
	}
	// Private data: root's, 0700/0600, nothing for others.
	st, err := os.Stat(filepath.Join(dir, "anna", "n", n.ID+".md"))
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("text file %v %v", st, err)
	}
	if _, err := s.Get("bert", n.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another account read it: %v", err)
	}
	big := strings.Repeat("a", MaxNoteBytes+1)
	if _, err := s.Create("anna", "", big); !errors.Is(err, ErrTooBig) {
		t.Fatalf("too big: %v", err)
	}
	if _, err := s.Create("zoe", "", "x"); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("unknown account: %v", err)
	}
}

func TestNotesFoldersAndPins(t *testing.T) {
	s, _ := testStore(t, accounts())
	a, _ := s.CreateFolder("anna", "", "Arbeit")
	b, err := s.CreateFolder("anna", a.ID, "Projekte")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFolder("anna", "", "   "); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty name: %v", err)
	}
	// Never into itself or below itself.
	if _, err := s.UpdateFolder("anna", a.ID, nil, &b.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("moved into its own child: %v", err)
	}
	n, _ := s.Create("anna", b.ID, "Plan")
	pin := true
	if _, err := s.Update("anna", n.ID, Change{Pinned: &pin}); err != nil {
		t.Fatal(err)
	}
	m, _ := s.Create("anna", "", "Später")
	v, _ := s.List("anna")
	if len(v.Folders) != 2 || len(v.Notes) != 2 || v.Notes[0].ID != n.ID || !v.Notes[0].Pinned {
		t.Fatalf("list %+v", v)
	}
	folders, notes, _ := s.FolderContent("anna", a.ID)
	if folders != 1 || notes != 1 {
		t.Fatalf("content %d %d", folders, notes)
	}
	if err := s.DeleteFolder("anna", a.ID); err != nil {
		t.Fatal(err)
	}
	v, _ = s.List("anna")
	if len(v.Folders) != 0 || len(v.Notes) != 1 || v.Notes[0].ID != m.ID {
		t.Fatalf("after delete %+v", v)
	}
	// Depth is bounded.
	parent := ""
	for i := 0; i < MaxDepth; i++ {
		f, err := s.CreateFolder("anna", parent, "Tiefe")
		if err != nil {
			t.Fatalf("level %d: %v", i, err)
		}
		parent = f.ID
	}
	if _, err := s.CreateFolder("anna", parent, "zu tief"); !errors.Is(err, ErrFull) {
		t.Fatalf("depth: %v", err)
	}
}

func TestNotesShareNoteReadAndWrite(t *testing.T) {
	s, _ := testStore(t, accounts())
	n, _ := s.Create("anna", "", "Geheim")
	grants, err := s.SetShares("anna", "note", n.ID, []GrantSpec{{Account: "bert"}, {Account: "cleo", Write: true}})
	if err != nil || len(grants) != 2 {
		t.Fatalf("share %v %v", grants, err)
	}
	if _, err := s.SetShares("anna", "note", n.ID, []GrantSpec{{Account: "anna"}}); !errors.Is(err, ErrShareInvalid) {
		t.Fatalf("shared with itself: %v", err)
	}
	if _, err := s.SetShares("anna", "note", n.ID, []GrantSpec{{Account: "zoe"}}); !errors.Is(err, ErrShareInvalid) {
		t.Fatalf("unknown account: %v", err)
	}
	bv, _ := s.List("bert")
	if len(bv.Notes) != 1 || bv.Notes[0].SharedBy != "anna" || !bv.Notes[0].ReadOnly || bv.Notes[0].ID == n.ID {
		t.Fatalf("bert sees %+v", bv.Notes)
	}
	bh := bv.Notes[0].ID
	text := "Geändert"
	if _, err := s.Update("bert", bh, Change{Text: &text, Rev: 1}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only wrote: %v", err)
	}
	if err := s.Delete("bert", bh); !errors.Is(err, ErrOwnerOnly) {
		t.Fatalf("read-only deleted: %v", err)
	}
	// The owner's id means nothing to the others.
	if _, err := s.Get("bert", n.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("owner id reached: %v", err)
	}
	cv, _ := s.List("cleo")
	ch := cv.Notes[0].ID
	if _, err := s.Update("cleo", ch, Change{Text: &text, Rev: 1}); err != nil {
		t.Fatalf("write share: %v", err)
	}
	empty := ""
	if _, err := s.Update("cleo", ch, Change{Folder: &empty}); !errors.Is(err, ErrOwnerOnly) {
		t.Fatalf("recipient moved: %v", err)
	}
	if _, err := s.SetShares("cleo", "note", ch, nil); !errors.Is(err, ErrOwnerOnly) {
		t.Fatalf("recipient shared: %v", err)
	}
	got, _ := s.Get("anna", n.ID)
	if *got.Text != text || got.By != "cleo" {
		t.Fatalf("owner sees %+v", got)
	}
	// A pin of a recipient is its own.
	pin := true
	if _, err := s.Update("bert", bh, Change{Pinned: &pin}); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Get("anna", n.ID); v.Pinned {
		t.Fatal("pin of the recipient pinned the owner's note")
	}
	// Ending: at once.
	if _, err := s.SetShares("anna", "note", n.ID, []GrantSpec{{Account: "cleo", Write: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("bert", bh); !errors.Is(err, ErrNotFound) {
		t.Fatalf("still shared: %v", err)
	}
	if v, _ := s.List("cleo"); len(v.Notes) != 1 || v.Notes[0].ID != ch {
		t.Fatalf("cleo lost the id she knew: %+v", v.Notes)
	}
	if err := s.Leave("cleo", ch); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.List("cleo"); len(v.Notes) != 0 {
		t.Fatalf("left but still there: %+v", v.Notes)
	}
	if _, err := s.Get("anna", n.ID); err != nil {
		t.Fatalf("leaving deleted the note: %v", err)
	}
}

func TestNotesShareFolder(t *testing.T) {
	s, _ := testStore(t, accounts())
	top, _ := s.CreateFolder("anna", "", "Familie")
	sub, _ := s.CreateFolder("anna", top.ID, "Urlaub")
	in, _ := s.Create("anna", sub.ID, "Packliste")
	out, _ := s.Create("anna", "", "Privat")
	if _, err := s.SetShares("anna", "folder", top.ID, []GrantSpec{{Account: "bert", Write: true}}); err != nil {
		t.Fatal(err)
	}
	v, _ := s.List("bert")
	if len(v.Folders) != 2 || len(v.Notes) != 1 || v.Notes[0].Title != "Packliste" {
		t.Fatalf("bert sees %+v", v)
	}
	for _, n := range v.Notes {
		if strings.Contains(n.ID, out.ID) {
			t.Fatal("a note outside the folder is shared")
		}
	}
	var subHandle string
	for _, f := range v.Folders {
		if f.Name == "Urlaub" {
			subHandle = f.ID
			if f.Parent == "" || f.SharedBy != "anna" {
				t.Fatalf("sub folder %+v", f)
			}
		}
	}
	made, err := s.Create("bert", subHandle, "Von Bert")
	if err != nil {
		t.Fatalf("write share could not add: %v", err)
	}
	if _, err := s.CreateFolder("bert", subHandle, "Neu"); !errors.Is(err, ErrOwnerOnly) {
		t.Fatalf("recipient made a folder: %v", err)
	}
	if err := s.Delete("bert", made.ID); err != nil {
		t.Fatalf("write share could not delete: %v", err)
	}
	// The owner moves a note out of the folder: gone for bert.
	empty := ""
	if _, err := s.Update("anna", in.ID, Change{Folder: &empty}); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.List("bert"); len(v.Notes) != 0 {
		t.Fatalf("moved out but still shared: %+v", v.Notes)
	}
	// A handle of the grant with another note id is no way in.
	g := strings.Split(subHandle, ".")[0]
	if _, err := s.Get("bert", g+"."+out.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("note outside reached through the grant: %v", err)
	}
}

func TestNotesAccountBinding(t *testing.T) {
	acc := accounts()
	s, dir := testStore(t, acc)
	n, _ := s.Create("anna", "", "Alt")
	if _, err := s.SetShares("anna", "note", n.ID, []GrantSpec{{Account: "bert"}}); err != nil {
		t.Fatal(err)
	}
	// bert deleted and made anew: inherits nothing.
	acc["bert"] = acc["bert"].Add(24 * time.Hour)
	if v, _ := s.List("bert"); len(v.Notes) != 0 {
		t.Fatalf("new bert sees the old grant: %+v", v.Notes)
	}
	// anna made anew: the old folder is not hers and goes with her first write.
	acc["anna"] = acc["anna"].Add(24 * time.Hour)
	if v, _ := s.List("anna"); len(v.Notes) != 0 {
		t.Fatalf("new anna sees old notes: %+v", v.Notes)
	}
	if _, err := s.Create("anna", "", "Neu"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "anna", "n", n.ID+".md")); !os.IsNotExist(err) {
		t.Fatalf("old text kept: %v", err)
	}
	// A restart reads the same.
	s2 := &Store{Open: s.Open, Account: s.Account}
	if v, _ := s2.List("anna"); len(v.Notes) != 1 || v.Notes[0].Title != "Neu" {
		t.Fatalf("after restart %+v", v.Notes)
	}
}

func TestNotesForgetUser(t *testing.T) {
	s, dir := testStore(t, accounts())
	n, _ := s.Create("anna", "", "Teilen")
	if _, err := s.SetShares("anna", "note", n.ID, []GrantSpec{{Account: "bert"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("bert", "", "Bert"); err != nil {
		t.Fatal(err)
	}
	if err := s.ForgetUser("bert"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bert")); !os.IsNotExist(err) {
		t.Fatalf("folder of bert stays: %v", err)
	}
	if g, _ := s.Shares("anna", "note", n.ID); len(g) != 0 {
		t.Fatalf("grant stays: %v", g)
	}
}

func TestNotesAttachments(t *testing.T) {
	s, _ := testStore(t, accounts())
	n, _ := s.Create("anna", "", "Bild")
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 100)...)
	a, err := s.AddAttachment("anna", n.ID, `C:\Bilder\foto.png`, bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	if a.Type != "image/png" || a.Name != "foto.png" || !Inline(a.Type) {
		t.Fatalf("attachment %+v", a)
	}
	svg, err := s.AddAttachment("anna", n.ID, "x.svg", strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if Inline(svg.Type) {
		t.Fatalf("svg shown inline: %s", svg.Type)
	}
	info, f, err := s.OpenAttachment("anna", n.ID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(f)
	f.Close()
	if !bytes.Equal(data, png) || info.Size != int64(len(png)) {
		t.Fatal("attachment changed")
	}
	if _, _, err := s.OpenAttachment("bert", n.ID, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other account opened it: %v", err)
	}
	if _, err := s.SetShares("anna", "note", n.ID, []GrantSpec{{Account: "bert"}}); err != nil {
		t.Fatal(err)
	}
	v, _ := s.List("bert")
	if _, _, err := s.OpenAttachment("bert", v.Notes[0].ID, a.ID); err != nil {
		t.Fatalf("recipient cannot open: %v", err)
	}
	if _, err := s.AddAttachment("bert", v.Notes[0].ID, "y.png", bytes.NewReader(png)); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only added: %v", err)
	}
	if err := s.DeleteAttachment("anna", n.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.OpenAttachment("anna", n.ID, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted still there: %v", err)
	}
}

func TestNotesSearchAndTitle(t *testing.T) {
	s, _ := testStore(t, accounts())
	if _, err := s.Create("anna", "", "# Server\n\n```go\nfunc main() {}\n```\nPasswort im Tresor"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("anna", "", "Kuchen backen"); err != nil {
		t.Fatal(err)
	}
	hits, err := s.Search("anna", "tresor server")
	if err != nil || len(hits) != 1 || hits[0].Line != "Passwort im Tresor" {
		t.Fatalf("hits %+v %v", hits, err)
	}
	if hits, _ := s.Search("bert", "tresor"); len(hits) != 0 {
		t.Fatalf("bert found anna's: %+v", hits)
	}
	for in, want := range map[string]string{"\n\n## Titel\nText": "Titel", "- [ ] Milch": "Milch", "```\ncode\n```\nDanach": "code", "": ""} {
		if got := TitleOf(in); got != want {
			t.Errorf("TitleOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNotesWithoutVolume(t *testing.T) {
	s := &Store{Open: func() (*os.Root, string, error) { return nil, "", volumedata.ErrUnavailable }}
	if _, err := s.List("anna"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("no volume: %v", err)
	}
}

func TestAppSwitchKeepsVolume(t *testing.T) {
	mounted := []string{"daten", "web"}
	a := &App{Mounted: func() []string { return mounted }, Configured: func() []string { return []string{"daten", "web"} }, Choose: func() string { return "web" }, MountRoot: t.TempDir()}
	st, err := a.Install()
	if err != nil || st.Volume != "web" || !st.Enabled {
		t.Fatalf("install %+v %v", st, err)
	}
	if st, _ := a.Remove(); st.Enabled || st.Volume != "web" {
		t.Fatalf("remove %+v", st)
	}
	// The web apps went elsewhere: the notes stay where they are.
	a.Choose = func() string { return "daten" }
	if st, _ := a.Install(); st.Volume != "web" {
		t.Fatalf("volume chosen again: %+v", st)
	}
	// Not mounted: refused, never another volume.
	mounted = []string{"daten"}
	if _, err := a.Install(); !errors.Is(err, ErrVolumeMissing) {
		t.Fatalf("missing volume: %v", err)
	}
	if _, _, err := a.Open(); err == nil {
		t.Fatal("opened without its volume")
	}
}

func TestToolNotePreview(t *testing.T) {
	tool := "```titanos-note\n{\"kind\":\"slides\",\"slides\":[]}\n```"
	text := tool + "\n# [Werkstatt]{tn:serif:20}\n" + tool + "\nPlanung"
	if title, excerpt := TitleOf(text), excerptOf(text); title != "Werkstatt" || excerpt != "Planung" {
		t.Errorf("wrong preview: %q, %q", title, excerpt)
	}
	if TitleOf(tool) != "" {
		t.Fatal("tool payload in title")
	}
}
