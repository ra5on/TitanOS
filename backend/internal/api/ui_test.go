package api

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

// uiTestFS is a small build of the UI: a large script, a small one, a
// picture, a text file without a known type and index.html.
func uiTestFS() (fstest.MapFS, []byte) {
	script := []byte(strings.Repeat("export const text = 'Abbrechen Speichern Fertig';\n", 200))
	return fstest.MapFS{
		"index.html":                  {Data: []byte(`<!doctype html><html><head><link rel="manifest" href="/manifest.webmanifest"><link rel="apple-touch-icon" href="/icons/app-180.png"><meta name="apple-mobile-web-app-title" content="TitanOS"></head><body>` + strings.Repeat("<div>TitanOS</div>", 100) + `</body></html>`)},
		"_app/immutable/chunks/de.js": {Data: script},
		"_app/immutable/small.js":     {Data: []byte("export {};\n")},
		"icons/app-180.png":           {Data: bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, 600)},
		"manual/docs/X.md":            {Data: []byte(strings.Repeat("# Handbuch\n\nText.\n", 200))},
	}, script
}

func uiGet(t *testing.T, h http.Handler, method, target string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func gunzip(t *testing.T, data []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("not gzip: %v", err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// 1.81: the files of the UI go out gzip-compressed to a browser that accepts
// it, with Vary and an ETag of their content; a second load is a 304; the
// cache headers stay as they were.
func TestUIGzipAndETag(t *testing.T) {
	ui, script := uiTestFS()
	h := uiHandler(ui)
	gz := map[string]string{"Accept-Encoding": "gzip, deflate, br"}

	w := uiGet(t, h, "GET", "/_app/immutable/chunks/de.js", gz)
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("script: %d %q", w.Code, w.Header().Get("Content-Encoding"))
	}
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("type of the gzip form: %q", w.Header().Get("Content-Type"))
	}
	if !strings.Contains(w.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("no Vary: %q", w.Header().Values("Vary"))
	}
	if w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("cache of a hashed file: %q", w.Header().Get("Cache-Control"))
	}
	if w.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
		t.Fatalf("length %q for %d bytes", w.Header().Get("Content-Length"), w.Body.Len())
	}
	if w.Body.Len() >= len(script)/2 || !bytes.Equal(gunzip(t, w.Body.Bytes()), script) {
		t.Fatalf("gzip form: %d bytes for %d", w.Body.Len(), len(script))
	}
	gzTag := w.Header().Get("ETag")
	if !strings.HasSuffix(gzTag, `-gz"`) {
		t.Fatalf("ETag of the gzip form: %q", gzTag)
	}

	// The same file plain: another ETag, the same Vary, no encoding.
	plain := uiGet(t, h, "GET", "/_app/immutable/chunks/de.js", nil)
	if plain.Header().Get("Content-Encoding") != "" || !bytes.Equal(plain.Body.Bytes(), script) {
		t.Fatalf("plain: %q %d", plain.Header().Get("Content-Encoding"), plain.Body.Len())
	}
	plainTag := plain.Header().Get("ETag")
	if plainTag == "" || plainTag == gzTag || !strings.Contains(plain.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("plain ETag %q (gzip %q), Vary %q", plainTag, gzTag, plain.Header().Get("Vary"))
	}
	// "gzip;q=0" refuses it.
	refused := uiGet(t, h, "GET", "/_app/immutable/chunks/de.js", map[string]string{"Accept-Encoding": "gzip;q=0, identity"})
	if refused.Header().Get("Content-Encoding") != "" || refused.Header().Get("ETag") != plainTag {
		t.Fatalf("gzip;q=0: %q", refused.Header().Get("Content-Encoding"))
	}

	// Loaded again: 304 for either form, with Vary.
	again := uiGet(t, h, "GET", "/_app/immutable/chunks/de.js", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": gzTag})
	if again.Code != http.StatusNotModified || again.Body.Len() != 0 || !strings.Contains(again.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("gzip again: %d %d %q", again.Code, again.Body.Len(), again.Header().Get("Vary"))
	}
	again = uiGet(t, h, "GET", "/_app/immutable/chunks/de.js", map[string]string{"If-None-Match": plainTag})
	if again.Code != http.StatusNotModified {
		t.Fatalf("plain again: %d", again.Code)
	}
	// The plain ETag never matches the gzip form (other bytes).
	again = uiGet(t, h, "GET", "/_app/immutable/chunks/de.js", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": plainTag})
	if again.Code != 200 || again.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("plain tag for gzip: %d", again.Code)
	}

	// HEAD: the headers of the gzip form, no body.
	head := uiGet(t, h, "HEAD", "/_app/immutable/chunks/de.js", gz)
	if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("HEAD: %d %d", head.Code, head.Body.Len())
	}

	// A range of the gzip form names its own length.
	part := uiGet(t, h, "GET", "/_app/immutable/chunks/de.js", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-9"})
	if part.Code != http.StatusPartialContent || part.Body.Len() != 10 || part.Header().Get("Content-Length") != "10" {
		t.Fatalf("range: %d %d %q", part.Code, part.Body.Len(), part.Header().Get("Content-Length"))
	}

	// A small file and a picture stay plain; the picture has no Vary.
	small := uiGet(t, h, "GET", "/_app/immutable/small.js", gz)
	if small.Header().Get("Content-Encoding") != "" || small.Body.String() != "export {};\n" || small.Header().Get("ETag") == "" {
		t.Fatalf("small file: %q", small.Header().Get("Content-Encoding"))
	}
	png := uiGet(t, h, "GET", "/icons/app-180.png", gz)
	if png.Header().Get("Content-Encoding") != "" || png.Header().Get("Vary") != "" || png.Header().Get("ETag") == "" {
		t.Fatalf("picture: %q %q", png.Header().Get("Content-Encoding"), png.Header().Get("Vary"))
	}
	if png.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("cache of a picture: %q", png.Header().Get("Cache-Control"))
	}
	// A text without a type by extension is named by its content, not "gzip".
	md := uiGet(t, h, "GET", "/manual/docs/X.md", gz)
	if md.Header().Get("Content-Encoding") != "gzip" || !strings.HasPrefix(md.Header().Get("Content-Type"), "text/") {
		t.Fatalf("manual: %q %q", md.Header().Get("Content-Encoding"), md.Header().Get("Content-Type"))
	}
}

// 1.81: index.html (every page of the single-page app) and the pages titand
// puts together (Agent) go out compressed too, never cached, with the policy.
func TestUIGzipIndex(t *testing.T) {
	ui, _ := uiTestFS()
	h := uiHandler(ui)
	gz := map[string]string{"Accept-Encoding": "gzip"}
	for _, target := range []string{"/", "/storage", "/agent", "/notizen"} {
		w := uiGet(t, h, "GET", target, gz)
		if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("%s: %d %q", target, w.Code, w.Header().Get("Content-Encoding"))
		}
		if w.Header().Get("Cache-Control") != "no-cache" || w.Header().Get("Content-Security-Policy") == "" {
			t.Fatalf("%s: cache %q, policy %q", target, w.Header().Get("Cache-Control"), w.Header().Get("Content-Security-Policy"))
		}
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("%s: type %q", target, w.Header().Get("Content-Type"))
		}
		page := string(gunzip(t, w.Body.Bytes()))
		want := "/manifest.webmanifest"
		if target == "/agent" {
			want = "/agent.webmanifest"
		} else if target == "/notizen" {
			want = "/notizen.webmanifest"
		}
		if !strings.Contains(page, want) {
			t.Fatalf("%s: manifest %s missing", target, want)
		}
		again := uiGet(t, h, "GET", target, map[string]string{"Accept-Encoding": "gzip", "If-None-Match": w.Header().Get("ETag")})
		if again.Code != http.StatusNotModified {
			t.Fatalf("%s again: %d", target, again.Code)
		}
	}
	plain := uiGet(t, h, "GET", "/storage", nil)
	if plain.Code != 200 || plain.Header().Get("Content-Encoding") != "" || !strings.Contains(plain.Body.String(), "<!doctype html>") {
		t.Fatalf("plain index: %d %q", plain.Code, plain.Header().Get("Content-Encoding"))
	}
	// A chunk of an older build is still a 404, never the page.
	if w := uiGet(t, h, "GET", "/_app/immutable/chunks/old.js", gz); w.Code != http.StatusNotFound {
		t.Fatalf("old chunk: %d", w.Code)
	}
}

// 1.81: each file is read and compressed once, then kept.
func TestUIFilesCompressedOnce(t *testing.T) {
	ui, _ := uiTestFS()
	c := newUIFiles(ui)
	first := c.blob("_app/immutable/chunks/de.js")
	if first == nil || first.gz == nil || first.data != nil {
		t.Fatalf("blob: %+v", first)
	}
	if second := c.blob("_app/immutable/chunks/de.js"); second != first || &second.gz[0] != &first.gz[0] {
		t.Fatal("compressed again")
	}
	if c.blob("missing.js") != nil {
		t.Fatal("blob of a missing file")
	}
}
