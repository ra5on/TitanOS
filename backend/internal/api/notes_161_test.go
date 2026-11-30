package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/notes"
)

// 1.61 (PLAN §147): the card of a link is read by the NAS (title, site,
// description and the picture inline); a page on the home network is not
// read; export and import go through the web session.
func TestNotesPreviewExportImport161(t *testing.T) {
	ts := notesServer(t, true)
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("p", 80)
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bild.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = io.WriteString(w, png)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<html><head><title>Fallback</title><meta property="og:title" content="Home Assistant &amp; TitanOS"><meta property="og:site_name" content="Beispiel"><meta name="description" content="Eine Anleitung."><meta property="og:image" content="/bild.png"></head><body></body></html>`)
	}))
	defer page.Close()
	ts.server.agentWebFactory = func() *agent.Web {
		w := agent.NewWeb()
		w.Check = func(a netip.Addr) bool { return a.IsLoopback() }
		w.Ports = append(w.Ports, page.URL[strings.LastIndex(page.URL, ":")+1:])
		return w
	}
	p := notesJSON[agent.Preview](t, ts, ts.client, "GET", "/api/v1/notes/preview?url="+page.URL+"/anleitung", nil, 200)
	if p.Title != "Home Assistant & TitanOS" || p.Site != "Beispiel" || p.Description != "Eine Anleitung." || !strings.HasPrefix(p.Image, "data:image/png;base64,") {
		t.Fatalf("preview %+v", p)
	}
	// The guard of the web tools: a home network address is not read.
	ts.server.agentWebFactory = nil
	if res, _ := ts.do(ts.client, "GET", "/api/v1/notes/preview?url=http://192.168.1.1/x", nil); res.StatusCode != 404 {
		t.Fatalf("home network: %d", res.StatusCode)
	}
	if res, _ := ts.do(ts.client, "GET", "/api/v1/notes/preview?url=file:///etc/passwd", nil); res.StatusCode != 400 {
		t.Fatalf("file: %d", res.StatusCode)
	}
	// Export, then import of the same ZIP.
	notesJSON[notes.NoteView](t, ts, ts.client, "POST", "/api/v1/notes/notes", map[string]any{"text": "# Hallo\nWelt"}, 201)
	res, body := ts.do(ts.client, "GET", "/api/v1/notes/export", nil)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/zip" || !strings.Contains(res.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("export %d %v", res.StatusCode, res.Header)
	}
	req, _ := http.NewRequest("POST", ts.url+"/api/v1/notes/import?kind=zip", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/zip")
	resp, err := ts.client.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("import %v %v", err, resp)
	}
}
