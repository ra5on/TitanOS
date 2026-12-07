package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.91: the levels of the file roots (KI-Agent › Einstellungen › Speicher).
func sharesFixture(t *testing.T) (*testServer, string, func(tool, args string) (pa.Level, error)) {
	t.Helper()
	ts := personalFixture(t)
	dir := ts.withShare()
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"rights": map[string]string{"nas.files.read": "auto", "nas.files.change": "auto"}})
	u, _ := ts.users.Get("alex")
	check := func(tool, args string) (pa.Level, error) {
		capID := personalToolCaps[tool]
		raw, _ := json.Marshal(map[string]any{"tool": tool, "args": json.RawMessage(args)})
		return ts.server.personalCheck(context.Background(), u, pa.Request{Tool: capID, Args: raw})
	}
	return ts, dir, check
}

func TestPersonalSharesDefaultReadAndDocumentFolder(t *testing.T) {
	ts, dir, check := sharesFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "Alt.txt"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	view := personalHTTP[personalSharesView](t, ts, ts.client, "GET", "/shares", nil)
	if len(view.Shares) == 0 || view.Shares[0].Level != shareRead || view.DocRoot != "share/Docs" || view.DocPath != "Kyce" {
		t.Fatalf("defaults: %+v", view)
	}
	if l, err := check("files_search", `{"root":"share/Docs","query":"Alt"}`); err != nil || l != pa.Auto {
		t.Fatal("reading at the default level", l, err)
	}
	// A new file in the document folder goes without a card.
	if l, err := check("file_write", `{"root":"share/Docs","path":"Kyce/Brief.docx","content":"Hallo"}`); err != nil || l != pa.Auto {
		t.Fatal("new document in the Kyce folder", l, err)
	}
	// Elsewhere the default level only reads.
	_, err := check("file_write", `{"root":"share/Docs","path":"Brief.docx","content":"Hallo"}`)
	var denied errShareDenied
	if !errors.As(err, &denied) || !errors.Is(err, errPersonalDenied) || !strings.Contains(err.Error(), "Speicher") {
		t.Fatal("writing outside the document folder at read", err)
	}
	// Overwriting in the document folder is a change, not a new file.
	if err := os.MkdirAll(filepath.Join(dir, "Kyce"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Kyce", "Brief.docx"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := check("file_write", `{"root":"share/Docs","path":"Kyce/Brief.docx","content":"Neu","replace":true}`); err == nil {
		t.Fatal("replacing a file at read")
	}
}

func TestPersonalSharesLevels(t *testing.T) {
	ts, dir, check := sharesFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "Liste.xlsx"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	set := func(level string) {
		personalHTTP[personalSharesView](t, ts, ts.client, "PUT", "/shares", map[string]any{"shares": map[string]string{"share/Docs": level}})
	}
	set(shareEdit)
	if l, err := check("file_write", `{"root":"share/Docs","path":"Neu.pdf","content":"x"}`); err != nil || l != pa.Auto {
		t.Fatal("new file at edit", l, err)
	}
	if l, err := check("document_edit", `{"root":"share/Docs","path":"Liste.xlsx"}`); err != nil || l != pa.Ask {
		t.Fatal("a change at edit always asks", l, err)
	}
	set(shareCreate)
	if l, err := check("file_write", `{"root":"share/Docs","path":"Neu.pdf","content":"x"}`); err != nil || l != pa.Auto {
		t.Fatal("new file at create", l, err)
	}
	if _, err := check("document_edit", `{"root":"share/Docs","path":"Liste.xlsx"}`); err == nil {
		t.Fatal("changing at create")
	}
	set(shareNone)
	if _, err := check("files_search", `{"root":"share/Docs","query":"Liste"}`); err == nil {
		t.Fatal("searching a share at none")
	}
	if _, err := check("file_write", `{"root":"share/Docs","path":"Kyce/x.pdf","content":"x"}`); err == nil {
		t.Fatal("the document folder of a share at none")
	}
	u, _ := ts.users.Get("alex")
	mt, _ := ts.server.personalModelTool(u, "files_list")
	text, err := mt.read(context.Background(), u, json.RawMessage(`{}`))
	if err != nil || strings.Contains(text, "share/Docs") {
		t.Fatal("a share at none is listed", text, err)
	}
	search, _ := ts.server.personalModelTool(u, "search_all")
	text, err = search.read(context.Background(), u, json.RawMessage(`{"query":"Liste"}`))
	if err != nil || strings.Contains(text, "Liste.xlsx") {
		t.Fatal("search_all found a file in a share at none", text, err)
	}
	// Only roots of the account and known levels.
	for _, body := range []map[string]any{
		{"shares": map[string]string{"share/Fremd": shareRead}},
		{"shares": map[string]string{"share/Docs": "all"}},
		{"docRoot": "share/Fremd", "docPath": "x"},
	} {
		if res, _ := ts.request("PUT", personalBase+"/shares", body); res.StatusCode != 400 {
			t.Fatal("accepted", body, res.StatusCode)
		}
	}
}

func TestPersonalSearchAllFindsFilesByNameAndWords(t *testing.T) {
	ts, dir, _ := sharesFixture(t)
	if err := os.MkdirAll(filepath.Join(dir, "Rechnungen", "2026"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Rechnungen/2026/Telekom-Rechnung-Maerz.pdf", "Rechnungen/2026/Vodafone.pdf", "Urlaub.jpg"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	u, _ := ts.users.Get("alex")
	search, ok := ts.server.personalModelTool(u, "search_all")
	if !ok {
		t.Fatal("search_all missing")
	}
	text, err := search.read(context.Background(), u, json.RawMessage(`{"query":"die Telekom Rechnung vom März"}`))
	if err != nil {
		t.Fatal(err)
	}
	first := strings.Index(text, "Telekom-Rechnung-Maerz.pdf")
	other := strings.Index(text, "Vodafone.pdf")
	if first < 0 || other >= 0 && other < first || strings.Contains(text, "Urlaub.jpg") {
		t.Fatal("ranking", text)
	}
	if _, err := search.read(context.Background(), u, json.RawMessage(`{"query":"im"}`)); err == nil {
		t.Fatal("a query without words")
	}
}

func TestFileWritePowerPoint(t *testing.T) {
	req := writeRequest{Path: "Plan.pptx", Content: "# Plan 2027\n- **Ziel** eins\n\n## Zweite Folie\n* Punkt"}
	if err := normalizeWrite(&req); err != nil || req.Format != "pptx" {
		t.Fatal(req, err)
	}
	data, err := req.render()
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	slides := 0
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") {
			slides++
			rc, _ := f.Open()
			var b bytes.Buffer
			_, _ = b.ReadFrom(rc)
			rc.Close()
			if strings.Contains(b.String(), "**") || strings.Contains(b.String(), "# ") {
				t.Fatal("markdown marks left", b.String())
			}
		}
	}
	if slides != 2 {
		t.Fatal("slides", slides)
	}
	if deckOutline("- a\n* b") != "• a\n• b" {
		t.Fatal(deckOutline("- a\n* b"))
	}
}
