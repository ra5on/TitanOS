package api

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// Reading a page tells its address to whoever runs the site. Text from
// outside (a mail, a web page) could make the model put what it read in the
// account's files or mails into an address and "read" it. So after foreign
// content web_read opens without asking only what cannot carry such data:
// addresses the person or a search gave, and the front page of a site.

// kyceLinkTools are the tools whose results are addresses of the search.
var kyceLinkTools = setOf("web_search", "web_research")

var kyceLinkRE = regexp.MustCompile("(?i)https?://[^\\s<>\"'`\\\\]+")

// kyceLink is an address in one spelling, without its fragment (never
// sent); "" for none.
func kyceLink(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return ""
	}
	u.Host = strings.ToLower(u.Host)
	u.Fragment, u.RawFragment = "", ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String()
}

// kyceUnescape undoes how encoding/json writes an address in a result.
var kyceUnescape = strings.NewReplacer(`\u0026`, "&", `\u003d`, "=", `\/`, "/")

// kyceFrontPage: the address names a site and nothing else. A name of more
// than a domain (www. aside) could carry data to the domain's name server.
func kyceFrontPage(link string) bool {
	u, err := url.Parse(link)
	if err != nil || u.User != nil || u.Port() != "" || u.Path != "/" || u.RawQuery != "" || u.ForceQuery {
		return false
	}
	host := strings.TrimPrefix(u.Host, "www.")
	site, err := publicsuffix.EffectiveTLDPlusOne(host)
	return err == nil && site == host
}

// knowLinks remembers the addresses in text for the run.
func (b *kyceBox) knowLinks(text string) {
	b.rs.mu.Lock()
	defer b.rs.mu.Unlock()
	if b.rs.links == nil {
		b.rs.links = map[string]bool{}
	}
	for _, raw := range kyceLinkRE.FindAllString(kyceUnescape.Replace(text), -1) {
		// As written, and without what may end the sentence around it.
		for {
			if l := kyceLink(raw); l != "" {
				b.rs.links[l] = true
			}
			if !strings.ContainsAny(raw[len(raw)-1:], ".,;:!?)]}*_") {
				break
			}
			raw = raw[:len(raw)-1]
		}
	}
}

// builtLink is the address web_read is asked for when the model may have
// built it from what it read; "" when it may be opened.
func (b *kyceBox) builtLink(tool string, args json.RawMessage) string {
	if tool != "web_read" || !b.tainted() {
		return ""
	}
	var in struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(args, &in) != nil {
		return ""
	}
	link := kyceLink(kyceUnescape.Replace(in.URL))
	if link == "" {
		return strings.TrimSpace(in.URL)
	}
	b.rs.mu.Lock()
	known := b.rs.links[link]
	b.rs.mu.Unlock()
	if known || kyceFrontPage(link) {
		return ""
	}
	return link
}
