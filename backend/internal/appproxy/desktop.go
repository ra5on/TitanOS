package appproxy

// Links out of Nod in a desktop window (1.98, owner 10.12.2026: "Links aus
// Nod müssen sich öffnen lassen"). A Nod in a window of TitanOS is a frame
// under its own name. Nod opens the sign-in of an app or a model provider
// (Composio, ChatGPT, OpenRouter) with window.location.assign when its
// desktop app is missing; in a frame that loads the provider's page into
// the frame, which the provider refuses (X-Frame-Options), and the sign-in
// never starts. The proxy therefore gives the pages of an account's name
// what Nod's desktop app gives it, window.nodDesktop.openExternal, which
// opens the page in a tab of the person's own browser; if the browser
// blocks that, the frame asks the window of TitanOS around it, which shows
// the address with a button (DirectView.svelte). Links that would take
// the frame itself to another site open in a tab as well. Nod then asks
// every few seconds whether the sign-in is done; providers that come back
// to the name (PersonalCallbackPaths) are let in without the pass.

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// PersonalDesktopPath is the script of the bridge on an account's name.
const PersonalDesktopPath = "/.titanos/desktop.js"

// personalDesktopScript is Nod's bridge with openExternal and the functions
// Nod calls unasked: Nod still sees a browser (no settings, no local
// runtime).
const personalDesktopScript = `(() => {
  if (window.nodDesktop) return;
  const framed = window.parent !== window;
  const open = (address) => {
    let u;
    try { u = new URL(String(address), location.href); } catch { return false; }
    if (u.protocol !== 'https:' && u.protocol !== 'http:') return false;
    const tab = window.open(u.href, '_blank');
    if (tab) { try { tab.opener = null; } catch {} return true; }
    if (framed) window.parent.postMessage({ titanos: 'open', url: u.href }, '*');
    else location.assign(u.href);
    return true;
  };
  // 1.99: Nod calls these without asking whether they exist
  // (src/web/lib/desktop.ts); without them its page stays empty. They do
  // nothing; getSettings stays missing, so Nod still sees a browser.
  const none = () => () => {};
  window.nodDesktop = {
    openExternal: async (address) => { open(address); },
    onPreferences: none,
    onOpenSettings: none,
    getPreferences: () => Promise.resolve(undefined),
    setTheme: () => Promise.resolve(undefined),
  };
  if (!framed) return;
  // A link that would take the frame to another site opens in a tab.
  document.addEventListener('click', (event) => {
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const a = event.target instanceof Element ? event.target.closest('a[href]') : null;
    if (!a || (a.target && a.target !== '_self') || a.hasAttribute('download')) return;
    let u;
    try { u = new URL(a.href, location.href); } catch { return; }
    if (u.origin === location.origin || (u.protocol !== 'https:' && u.protocol !== 'http:')) return;
    event.preventDefault();
    open(u.href);
  });
})();
`

// servePersonalDesktop answers the script of the bridge.
func servePersonalDesktop(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = io.WriteString(w, personalDesktopScript)
}

// injectPersonalDesktop puts the bridge's script into an HTML page, first
// thing in <head> (same origin: a policy with script-src 'self' takes it).
func injectPersonalDesktop(res *http.Response) error {
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") || res.Header.Get("Content-Encoding") != "" {
		return nil
	}
	page, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	res.Body.Close()
	if err != nil {
		return err
	}
	tag := []byte(`<script src="` + PersonalDesktopPath + `"></script>`)
	// After <head …>, else after the doctype (a script before it would put
	// the page into quirks mode), else first.
	at := 0
	start := bytes.ToLower(page[:min(len(page), 4096)])
	for _, mark := range [][]byte{[]byte("<head"), []byte("<!doctype")} {
		if i := bytes.Index(start, mark); i >= 0 {
			if j := bytes.IndexByte(page[i:], '>'); j >= 0 {
				at = i + j + 1
				break
			}
		}
	}
	page = append(page[:at:at], append(tag, page[at:]...)...)
	res.Body = io.NopCloser(bytes.NewReader(page))
	res.ContentLength = int64(len(page))
	res.Header.Set("Content-Length", strconv.Itoa(len(page)))
	return nil
}
