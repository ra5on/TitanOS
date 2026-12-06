package api

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"html"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// cspMeta finds the policy SvelteKit writes into index.html (see
// web/vite.config.ts), with the hash of its own start script.
var cspMeta = regexp.MustCompile(`(?is)<meta\s[^>]*http-equiv=["']content-security-policy["'][^>]*>`)
var cspContent = regexp.MustCompile(`(?is)\scontent=(?:"([^"]*)"|'([^']*)')`)

// cspExtra are directives a meta tag cannot set: who may frame the UI and
// where forms may go.
const cspExtra = "frame-ancestors 'self'; form-action 'self'"

// contentSecurityPolicy is the policy of index.html as a header, so that it
// also holds for what the meta tag cannot cover. It is the same policy as
// in the page (web/vite.config.ts): default-src 'self', with data:/blob:
// where the UI needs them and https pictures for app icons.
func contentSecurityPolicy(ui fs.FS) string {
	data, err := fs.ReadFile(ui, "index.html")
	if err == nil {
		if tag := cspMeta.Find(data); tag != nil {
			if m := cspContent.FindSubmatch(tag); m != nil {
				policy := strings.TrimRight(strings.TrimSpace(html.UnescapeString(string(m[1])+string(m[2]))), ";")
				if policy != "" && !strings.ContainsAny(policy, "\r\n") {
					return policy + "; " + cspExtra
				}
			}
		}
	}
	// Without the tag (development builds) the hash of the start script is
	// unknown; leave scripts to the page.
	return "object-src 'none'; base-uri 'self'; " + cspExtra
}

// narrowFrames sets the frame-src of the header policy to the UI itself
// and the apps' names (direct windows, PLAN 75-14). The page's own policy
// allows any https frame, since the names are not known when it is built;
// both policies hold, so the header decides.
func narrowFrames(policy string, sources []string) string {
	directive := strings.Join(append([]string{"frame-src 'self'"}, sources...), " ")
	parts := strings.Split(policy, ";")
	for i, p := range parts {
		if f := strings.Fields(p); len(f) > 0 && strings.EqualFold(f[0], "frame-src") {
			parts[i] = " " + directive
			if i == 0 {
				parts[i] = directive
			}
			return strings.Join(parts, ";")
		}
	}
	return policy + "; " + directive
}

// uiHandler serves the web UI. The UI is a single-page app with client-side
// routing, so every path that is not a file gets index.html.
func uiHandler(ui fs.FS, frames ...func() []string) http.Handler {
	files := http.FileServerFS(ui)
	built := sync.OnceValue(func() string { return contentSecurityPolicy(ui) })
	csp := func() string {
		var sources []string
		for _, f := range frames {
			sources = append(sources, f()...)
		}
		return narrowFrames(built(), sources)
	}
	cache := newUIFiles(ui)
	agentIndex := sync.OnceValues(func() (*uiBlob, error) { return blobOf(agentIndexHTML(ui)) })
	notesIndex := sync.OnceValues(func() (*uiBlob, error) { return blobOf(homeAppHTML(ui, notesHomeApp)) })
	nodIndex := sync.OnceValues(func() (*uiBlob, error) { return blobOf(homeAppHTML(ui, nodHomeApp)) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == assistPrefix || strings.HasPrefix(r.URL.Path, assistPrefix+"/") {
			http.NotFound(w, r)
			return
		}
		// PLAN 70: the share target of the installed web app. The service
		// worker takes the shared files in the browser; a POST that reaches
		// the NAS (worker not active yet) is never read and goes to the page,
		// which then says that nothing arrived.
		if r.Method == http.MethodPost && r.URL.Path == "/share-target" {
			http.Redirect(w, r, "/share?missing=1", http.StatusSeeOther)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		// 1.39 (owner 28.11.2026: after an update Safari showed nothing until
		// its website data was cleared): a file of the build that this
		// version does not have is a 404, never index.html. A page of the
		// previous version asks for its own chunks after an update; with the
		// HTML as a 200 answer the service worker kept it under the chunk's
		// name and every later load failed with "MIME type text/html".
		if (name == "_app" || strings.HasPrefix(name, "_app/")) && !isFile(ui, name) {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		if name == "" || !isFile(ui, name) {
			// index.html references hashed files and must never be cached,
			// otherwise the browser keeps an old UI after an update.
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Content-Security-Policy", csp())
			if name == "agent" || strings.HasPrefix(name, "agent/") {
				if blob, err := agentIndex(); err == nil {
					blob.serve(w, r)
					return
				}
			}
			if name == "notizen" || strings.HasPrefix(name, "notizen/") {
				if blob, err := notesIndex(); err == nil {
					blob.serve(w, r)
					return
				}
			}
			// 1.80: the account's own Nod as a page of its own (owner: "wie
			// der Agent eine eigene /-Adresse"), also on the home screen.
			if name == "nod" || strings.HasPrefix(name, "nod/") {
				if blob, err := nodIndex(); err == nil {
					blob.serve(w, r)
					return
				}
			}
			if cache.serve(w, r, "index.html") {
				return
			}
			http.ServeFileFS(w, r, ui, "index.html")
			return
		}

		if strings.HasSuffix(name, ".webmanifest") {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		if strings.HasPrefix(name, "_app/immutable/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if cache.serve(w, r, name) {
			return
		}
		// FileServer redirects index.html to the directory. For the
		// embedded Kyce frame that would load the NAS shell recursively.
		if name == "kyce/index.html" {
			if data, err := fs.ReadFile(ui, name); err == nil {
				http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
				return
			}
		}
		files.ServeHTTP(w, r)
	})
}

// 1.81 (mobile review: every page loaded 1.6–1.9 MB of JavaScript, the
// German texts alone 677 KB, and titand sent all of it uncompressed): the
// files of the web UI go out gzip-compressed to a browser that accepts it,
// with an ETag of their content, so that a page loaded again (index.html,
// the service worker, the manifests have "no-cache") is a 304. Both are made
// once per file on its first request and kept in RAM; the build has no
// compressed copies, since titand itself lives in RAM. Brotli would need a
// library beyond the standard one.

// uiCompressible are the kinds of files that are text and worth compressing.
var uiCompressible = map[string]bool{
	".js": true, ".mjs": true, ".css": true, ".json": true, ".svg": true,
	".html": true, ".webmanifest": true, ".txt": true, ".md": true,
	".xml": true, ".map": true, ".wasm": true,
}

// uiMinGzip: smaller files gain less than the work and the extra header cost.
const uiMinGzip = 1024

// uiBlob is one file of the UI as it goes out: its ETag, its bytes (only
// kept for the pages put together in titand) and its gzip form (nil when
// not worth it).
type uiBlob struct {
	name  string
	etag  string
	ctype string
	data  []byte
	gz    []byte
	text  bool
}

// uiFiles keeps the uiBlob of each file of ui once it was asked for.
type uiFiles struct {
	ui    fs.FS
	mu    sync.Mutex
	files map[string]*uiFileEntry
}

type uiFileEntry struct {
	once sync.Once
	blob *uiBlob
}

func newUIFiles(ui fs.FS) *uiFiles {
	return &uiFiles{ui: ui, files: map[string]*uiFileEntry{}}
}

// blob reads name once: its hash and, for text, its gzip form. The bytes
// themselves stay in the embedded files.
func (c *uiFiles) blob(name string) *uiBlob {
	c.mu.Lock()
	e := c.files[name]
	if e == nil {
		e = &uiFileEntry{}
		c.files[name] = e
	}
	c.mu.Unlock()
	e.once.Do(func() {
		data, err := fs.ReadFile(c.ui, name)
		if err != nil {
			return
		}
		b := newUIBlob(name, data)
		b.data = nil
		e.blob = b
	})
	return e.blob
}

// serve answers r with the gzip form of the file name of the UI and reports
// true. Otherwise it only sets the ETag (and Vary for text) and reports
// false: the caller's file server then sends the plain file and answers
// If-None-Match with a 304 by that ETag.
func (c *uiFiles) serve(w http.ResponseWriter, r *http.Request, name string) bool {
	b := c.blob(name)
	if b == nil {
		return false
	}
	if b.gz != nil && acceptsGzip(r) {
		b.serveGzip(w, r)
		return true
	}
	if b.text {
		w.Header().Add("Vary", "Accept-Encoding")
	}
	w.Header().Set("ETag", `"`+b.etag+`"`)
	return false
}

func newUIBlob(name string, data []byte) *uiBlob {
	sum := sha256.Sum256(data)
	b := &uiBlob{
		name: name,
		etag: base64.RawURLEncoding.EncodeToString(sum[:18]),
		data: data,
		text: uiCompressible[strings.ToLower(path.Ext(name))],
	}
	// The type as the file server would name it: by the extension, else
	// by the content (which the gzip form would hide).
	if b.ctype = mime.TypeByExtension(path.Ext(name)); b.ctype == "" {
		b.ctype = http.DetectContentType(data)
	}
	if b.text && len(data) >= uiMinGzip {
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		_, _ = zw.Write(data)
		if zw.Close() == nil && buf.Len() < len(data)*9/10 {
			b.gz = buf.Bytes()
		}
	}
	return b
}

// blobOf is the uiBlob of a page put together in titand (index.html with
// the home-screen links of an app).
func blobOf(data []byte, err error) (*uiBlob, error) {
	if err != nil {
		return nil, err
	}
	return newUIBlob("index.html", data), nil
}

// serve answers r with a page put together in titand.
func (b *uiBlob) serve(w http.ResponseWriter, r *http.Request) {
	if b.gz != nil && acceptsGzip(r) {
		b.serveGzip(w, r)
		return
	}
	if b.text {
		w.Header().Add("Vary", "Accept-Encoding")
	}
	w.Header().Set("ETag", `"`+b.etag+`"`)
	http.ServeContent(w, r, b.name, time.Time{}, bytes.NewReader(b.data))
}

// serveGzip sends the gzip form. Its ETag differs from the plain one: the
// bytes differ, and a cache must not answer one with the other.
func (b *uiBlob) serveGzip(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Add("Vary", "Accept-Encoding")
	h.Set("ETag", `"`+b.etag+`-gz"`)
	h.Set("Content-Encoding", "gzip")
	// Never the type of the gzip bytes themselves.
	if h.Get("Content-Type") == "" {
		h.Set("Content-Type", b.ctype)
	}
	// ServeContent leaves out the length of an encoded body; a whole answer
	// has it (a 304 drops it again, a range names its own).
	if r.Header.Get("Range") == "" {
		h.Set("Content-Length", strconv.Itoa(len(b.gz)))
	}
	http.ServeContent(w, r, b.name, time.Time{}, bytes.NewReader(b.gz))
}

func isFile(fsys fs.FS, name string) bool {
	info, err := fs.Stat(fsys, name)
	return err == nil && !info.IsDir()
}

// agentIndexHTML is index.html for the KI-Agent's pages (PLAN 59): iOS
// takes the status bar of a home-screen app from the page as it loads, so
// the agent's picture behind the status bar has to be in the HTML, not only
// set by the page afterwards. Opened from a notification, the agent app
// otherwise starts with an opaque bar and its view slides down.
func agentIndexHTML(ui fs.FS) ([]byte, error) {
	data, err := homeAppHTML(ui, agentHomeApp)
	if err != nil {
		return nil, err
	}
	data = bytes.Replace(data, []byte(`name="apple-mobile-web-app-status-bar-style" content="black"`), []byte(`name="apple-mobile-web-app-status-bar-style" content="black-translucent"`), 1)
	data = bytes.Replace(data, []byte(`content="width=device-width, initial-scale=1"`), []byte(`content="width=device-width, initial-scale=1, viewport-fit=cover"`), 1)
	return data, nil
}

// homeApp is what iOS takes from the HTML when a page goes on the home
// screen: manifest, icon and name (1.78, owner 03.12.2026: TitanOS and the
// Agent showed letters instead of their signs). They have to be in the
// HTML the NAS sends; set only by the page afterwards, iOS did not see them.
type homeApp struct{ manifest, icon, title string }

var (
	agentHomeApp = homeApp{"/agent.webmanifest", "/icons/agent2-180.png", "TitanOS Agent"}
	notesHomeApp = homeApp{"/notizen.webmanifest", "/icons/notes-180.png", "Notizen"}
	nodHomeApp   = homeApp{"/nod.webmanifest", "/icons/nod-180.png", "Nod"}
)

// homeAppHTML is index.html with the home-screen links of app.
func homeAppHTML(ui fs.FS, app homeApp) ([]byte, error) {
	data, err := fs.ReadFile(ui, "index.html")
	if err != nil {
		return nil, err
	}
	data = bytes.Replace(data, []byte(`<link rel="manifest" href="/manifest.webmanifest"`), []byte(`<link rel="manifest" href="`+app.manifest+`"`), 1)
	data = bytes.Replace(data, []byte(`<link rel="apple-touch-icon" href="/icons/app-180.png"`), []byte(`<link rel="apple-touch-icon" href="`+app.icon+`"`), 1)
	data = bytes.Replace(data, []byte(`name="apple-mobile-web-app-title" content="TitanOS"`), []byte(`name="apple-mobile-web-app-title" content="`+app.title+`"`), 1)
	return data, nil
}
