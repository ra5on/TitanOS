package notes

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNotesTags160(t *testing.T) {
	got := TagsOf("# Titel\nEinkauf #Haushalt und #urlaub/2027, nicht #1\n```\n#kein-tag\n```\n`#auchnicht` #haushalt")
	if !slices.Equal(got, []string{"haushalt", "urlaub/2027"}) {
		t.Fatalf("tags %v", got)
	}
	if links := LinksOf("Siehe [[Urlaub 2027]] und [[Einkauf|die Liste]]."); !slices.Equal(links, []string{"urlaub 2027", "einkauf"}) {
		t.Fatalf("links %v", links)
	}
}

// Deleting goes into the Papierkorb: gone from the list, the search and
// the recipients, back with Restore, gone for good from there or after 30
// days; a deleted folder's notes go there too.
func TestNotesTrash160(t *testing.T) {
	s, _ := testStore(t, accounts())
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	f, _ := s.CreateFolder("anna", "", "Reise")
	a, _ := s.Create("anna", f.ID, "# Urlaub 2027\n#reise Koffer")
	b, _ := s.Create("anna", "", "# Packliste\nSiehe [[Urlaub 2027]]")
	if _, err := s.SetShares("anna", "note", a.ID, []GrantSpec{{Account: "bert"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("anna", a.ID); err != nil {
		t.Fatal(err)
	}
	v, _ := s.List("anna")
	if len(v.Notes) != 1 || v.Notes[0].ID != b.ID {
		t.Fatalf("list after trash %+v", v.Notes)
	}
	if hits, _ := s.Search("anna", "koffer"); len(hits) != 0 {
		t.Fatalf("search found a trashed note")
	}
	if bv, _ := s.List("bert"); len(bv.Notes) != 0 {
		t.Fatalf("recipient still sees it %+v", bv.Notes)
	}
	trash, _ := s.Trash("anna")
	if len(trash) != 1 || trash[0].Trashed.IsZero() || !slices.Equal(trash[0].Tags, []string{"reise"}) {
		t.Fatalf("trash %+v", trash)
	}
	text := "x"
	if _, err := s.Update("anna", a.ID, Change{Text: &text, Rev: a.Rev}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("edit in the trash: %v", err)
	}
	if _, err := s.Update("anna", a.ID, Change{Restore: true}); err != nil {
		t.Fatal(err)
	}
	if links, _ := s.Backlinks("anna", a.ID); len(links) != 1 || links[0].ID != b.ID {
		t.Fatalf("backlinks %+v", links)
	}
	// The folder goes: its note into the Papierkorb, restored at the top.
	if err := s.DeleteFolder("anna", f.ID); err != nil {
		t.Fatal(err)
	}
	if trash, _ = s.Trash("anna"); len(trash) != 1 || trash[0].Folder != "" {
		t.Fatalf("folder's note %+v", trash)
	}
	// 31 days later it is gone for good.
	now = now.Add(31 * 24 * time.Hour)
	if trash, _ = s.Trash("anna"); len(trash) != 0 {
		t.Fatalf("not purged %+v", trash)
	}
	if _, err := s.Get("anna", a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("purged note still there: %v", err)
	}
	// Empty the Papierkorb; templates are the owner's.
	_ = s.Delete("anna", b.ID)
	if n, err := s.EmptyTrash("anna"); n != 1 || err != nil {
		t.Fatalf("empty %d %v", n, err)
	}
	c, _ := s.Create("anna", "", "# Besprechung\n## Punkte")
	on := true
	if v, err := s.Update("anna", c.ID, Change{Template: &on}); err != nil || !v.Template {
		t.Fatalf("template %+v %v", v, err)
	}
	if !strings.Contains(c.Title, "Besprechung") {
		t.Fatal(c.Title)
	}
}
