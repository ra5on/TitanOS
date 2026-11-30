package agent

import (
	"context"
	"encoding/base64"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// 1.61 (PLAN §147, owner: "Links, die dann ordentlich aufgearbeitet
// sind"): a link of a note shown as a card – title, site, description
// and its picture. The NAS fetches the page with the guarded client of
// the web tools (public internet only, also after redirects), never the
// reader's browser: a shared note makes no request in the reader's name.
// The picture comes back inline (data: URL), so the browser asks no
// other host either.

// Preview is what a card of a link shows.
type Preview struct {
	URL         string `json:"url"`
	Site        string `json:"site"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Image       string `json:"image,omitempty"`
}

const (
	maxPreviewPage  = 768 << 10
	maxPreviewImage = 320 << 10
)

var (
	metaRE      = regexp.MustCompile(`(?is)<meta\s+[^>]*>`)
	metaAttrRE  = regexp.MustCompile(`(?is)(property|name|content)\s*=\s*("([^"]*)"|'([^']*)')`)
	previewMIME = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true, "image/gif": true}
)

func metaTags(page string) map[string]string {
	out := map[string]string{}
	for _, tag := range metaRE.FindAllString(page, 200) {
		var key, content string
		for _, m := range metaAttrRE.FindAllStringSubmatch(tag, -1) {
			v := m[3]
			if v == "" {
				v = m[4]
			}
			switch strings.ToLower(m[1]) {
			case "property", "name":
				key = strings.ToLower(strings.TrimSpace(v))
			case "content":
				content = v
			}
		}
		if key != "" && content != "" {
			if _, seen := out[key]; !seen {
				out[key] = plain(html.UnescapeString(content))
			}
		}
	}
	return out
}

// Preview reads the head of a public page for its card.
func (w *Web) Preview(ctx context.Context, version, address string) (Preview, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return Preview{}, toolcatalog.Errorf("only http and https addresses without a login")
	}
	body, final, kind, err := w.get(ctx, version, u.String(), "text/html,*/*;q=0.1", maxPreviewPage)
	if err != nil {
		return Preview{}, err
	}
	p := Preview{URL: final.String(), Site: strings.TrimPrefix(final.Hostname(), "www.")}
	if !strings.Contains(kind, "html") {
		p.Title = p.Site
		return p, nil
	}
	page := string(body)
	if !utf8.ValidString(page) {
		page = fromWindows1252(body)
	}
	meta := metaTags(page)
	p.Title = firstOf(meta["og:title"], meta["twitter:title"])
	if p.Title == "" {
		if m := titleRE.FindStringSubmatch(page); m != nil {
			p.Title = plain(m[1])
		}
	}
	if p.Title == "" {
		p.Title = p.Site
	}
	if site := meta["og:site_name"]; site != "" {
		p.Site = site
	}
	p.Description = firstOf(meta["og:description"], meta["description"], meta["twitter:description"])
	p.Title, p.Description = clipRunes(p.Title, 200), clipRunes(p.Description, 400)
	if img := firstOf(meta["og:image"], meta["og:image:url"], meta["twitter:image"]); img != "" {
		if ref, err := final.Parse(img); err == nil && (ref.Scheme == "https" || ref.Scheme == "http") {
			if data, _, mime, err := w.get(ctx, version, ref.String(), "image/*", maxPreviewImage); err == nil {
				mime = strings.TrimSpace(strings.Split(mime, ";")[0])
				if sniffed := http.DetectContentType(data); previewMIME[sniffed] && (mime == "" || previewMIME[mime] || strings.HasPrefix(mime, "image/")) {
					p.Image = "data:" + sniffed + ";base64," + base64.StdEncoding.EncodeToString(data)
				}
			}
		}
	}
	return p, nil
}

// get fetches one address with the guarded client, at most limit bytes
// (more is an error for pictures, cut for pages).
func (w *Web) get(ctx context.Context, version, address, accept string, limit int64) ([]byte, *url.URL, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil, "", err
	}
	req.Header.Set("User-Agent", w.userAgent(version))
	req.Header.Set("Accept", accept)
	res, err := w.client.Do(req)
	if err != nil {
		if errors.Is(err, ErrBlockedAddress) {
			return nil, nil, "", toolcatalog.Errorf("this address is on the home network or otherwise not allowed")
		}
		return nil, nil, "", toolcatalog.Errorf("the page could not be loaded")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, nil, "", toolcatalog.Errorf("the page answered %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, nil, "", toolcatalog.Errorf("the page could not be loaded")
	}
	if int64(len(body)) > limit {
		if strings.HasPrefix(accept, "image") {
			return nil, nil, "", toolcatalog.Errorf("the picture is too large")
		}
		body = body[:limit]
	}
	return body, res.Request.URL, res.Header.Get("Content-Type"), nil
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
