package notes

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

// 1.61 (PLAN §147): everything out as a ZIP of Markdown files and back in;
// a Joplin export comes in with its folders and pictures.
func TestNotesExportImport161(t *testing.T) {
	s, _ := testStore(t, accounts())
	f, _ := s.CreateFolder("anna", "", "Reise")
	n, _ := s.Create("anna", f.ID, "# Urlaub 2027\n- [ ] Koffer\n")
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 64))
	a, err := s.AddAttachment("anna", n.ID, "karte.png", bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	text := "# Urlaub 2027\n- [ ] Koffer\n![karte.png](att:" + a.ID + ")\n"
	if _, err := s.Update("anna", n.ID, Change{Text: &text, Rev: 1}); err != nil {
		t.Fatal(err)
	}
	_, _ = s.Create("anna", "", "# Oben")
	var out bytes.Buffer
	if err := s.Export("anna", &out); err != nil {
		t.Fatal(err)
	}
	z, _ := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	names := map[string]bool{}
	for _, e := range z.File {
		names[e.Name] = true
	}
	if !names["Reise/Urlaub 2027.md"] || !names["Reise/Urlaub 2027.dateien/karte.png"] || !names["Oben.md"] {
		t.Fatalf("zip %v", names)
	}
	// Back in, for another account.
	res, err := s.Import("bert", "zip", bytes.NewReader(out.Bytes()))
	if err != nil || res.Notes != 2 || res.Folders != 1 || res.Attachments != 1 {
		t.Fatalf("import %+v %v", res, err)
	}
	v, _ := s.List("bert")
	var got NoteView
	for _, x := range v.Notes {
		if x.Title == "Urlaub 2027" {
			got = x
		}
	}
	full, _ := s.Get("bert", got.ID)
	if len(full.Attachments) != 1 || !strings.Contains(*full.Text, "](att:"+full.Attachments[0].ID+")") {
		t.Fatalf("picture link %q %+v", *full.Text, full.Attachments)
	}
	if _, err := s.Import("bert", "zip", strings.NewReader("kein zip")); err == nil {
		t.Fatal("not a zip")
	}
}

func TestPDFPassageSurvivesTransfer(t *testing.T) {
	s, _ := testStore(t, accounts())
	n, err := s.Create("anna", "", "# Plan")
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.AddAttachment("anna", n.ID, "Plan A.pdf", strings.NewReader("%PDF-1.4 example"))
	if err != nil {
		t.Fatal(err)
	}
	text := "# Plan\n```titanos-note\n{\"kind\":\"pdf\",\"attachment\":\"" + a.ID + "\",\"page\":2,\"caption\":\"A\"}\n```"
	if _, err = s.Update("anna", n.ID, Change{Text: &text, Rev: n.Rev}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = s.Export("anna", &out); err != nil {
		t.Fatal(err)
	}
	res, err := s.Import("bert", "zip", &out)
	if err != nil || res.Attachments != 1 {
		t.Fatalf("import %+v %v", res, err)
	}
	v, _ := s.List("bert")
	full, err := s.Get("bert", v.Notes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Attachments) != 1 || full.Attachments[0].ID == a.ID || !strings.Contains(*full.Text, full.Attachments[0].ID) || !strings.Contains(*full.Text, `"page":2`) {
		t.Fatalf("incorrect source: %s", *full.Text)
	}
}

func TestNotesJoplin161(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	add := func(name, body string) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	folder := strings.Repeat("a", 32)
	note := strings.Repeat("b", 32)
	res := strings.Repeat("c", 32)
	add(folder+".md", "Haushalt\n\nid: "+folder+"\nparent_id: \ntype_: 2")
	add(note+".md", "Einkauf\n\n- [ ] Milch\n![bild](:/"+res+")\n\nid: "+note+"\nparent_id: "+folder+"\nis_todo: 0\ntype_: 1")
	add(res+".md", "bild.png\n\nid: "+res+"\nmime: image/png\ntype_: 4")
	add("resources/"+res+".png", "\x89PNG\r\n\x1a\n"+strings.Repeat("y", 40))
	_ = tw.Close()
	s, _ := testStore(t, accounts())
	r, err := s.Import("anna", "jex", bytes.NewReader(buf.Bytes()))
	if err != nil || r.Notes != 1 || r.Folders != 1 || r.Attachments != 1 {
		t.Fatalf("joplin %+v %v", r, err)
	}
	v, _ := s.List("anna")
	var n NoteView
	for _, x := range v.Notes {
		if x.Title == "Einkauf" {
			n = x
		}
	}
	full, _ := s.Get("anna", n.ID)
	if !strings.Contains(*full.Text, "- [ ] Milch") || !strings.Contains(*full.Text, "(att:") {
		t.Fatalf("text %q", *full.Text)
	}
	names := map[string]string{}
	for _, f := range v.Folders {
		names[f.ID] = f.Name
	}
	if names[n.Folder] != "Haushalt" {
		t.Fatalf("folder %v %s", names, n.Folder)
	}
}

// A file uploaded without a saved Markdown link still belongs to the page.
// Native exports can also distinguish a Markdown attachment from its own page.
func TestNotesTransferUnlinkedFilesAndPlainText(t *testing.T) {
	s, _ := testStore(t, accounts())
	folder, err := s.CreateFolder("anna", "", "Leer")
	if err != nil || folder.ID == "" {
		t.Fatal(folder, err)
	}
	const text = "Anschluss prüfen\nZweite Zeile"
	n, err := s.Create("anna", "", text)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Messung.yaml", "Hinweis.md"} {
		if _, err := s.AddAttachment("anna", n.ID, name, strings.NewReader("Text "+name)); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := s.Export("anna", &out); err != nil {
		t.Fatal(err)
	}
	r, err := s.Import("bert", "zip", bytes.NewReader(out.Bytes()))
	if err != nil || r.Notes != 1 || r.Attachments != 2 || r.Folders != 1 {
		t.Fatalf("native import %+v %v", r, err)
	}
	v, err := s.List("bert")
	if err != nil || len(v.Notes) != 1 {
		t.Fatal(v, err)
	}
	n, err = s.Get("bert", v.Notes[0].ID)
	if err != nil || *n.Text != text {
		t.Fatal(n, err)
	}
	for _, a := range n.Attachments {
		_, file, err := s.OpenAttachment("bert", n.ID, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		file.Close()
		if err != nil || string(data) != "Text "+a.Name {
			t.Fatal(a.Name, err)
		}
	}
	var old bytes.Buffer
	w := zip.NewWriter(&old)
	for name, data := range map[string]string{"Werkstatt.md": "# Werkstatt", "Werkstatt.dateien/Messung.yaml": "alter Anhang"} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(f, data); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	r, err = s.Import("cleo", "zip", bytes.NewReader(old.Bytes()))
	if err != nil || r.Notes != 1 || r.Attachments != 1 {
		t.Fatalf("legacy import %+v %v", r, err)
	}
}
