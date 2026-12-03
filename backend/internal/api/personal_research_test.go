package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/agent"
)

// 1.76: web_research searches every sub-question, reads the best pages of
// each once and gives notes with their sources; failed pages are named.
func TestPersonalResearch(t *testing.T) {
	ts := personalFixture(t)
	pages := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/kaputt" {
			http.Error(w, "nein", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<html><head><title>Seite "+r.URL.Path+"</title></head><body><p>"+strings.Repeat("Wärmepumpe Strompreis 32 Cent je kWh im Vergleich. ", 20)+"</p></body></html>")
	}))
	defer pages.Close()
	ts.server.agentWebFactory = func() *agent.Web {
		w := agent.NewWeb()
		w.Check = func(a netip.Addr) bool { return a.IsLoopback() }
		w.Ports = append(w.Ports, pages.URL[strings.LastIndex(pages.URL, ":")+1:])
		return w
	}
	searched := map[string]bool{}
	var mu sync.Mutex
	ts.server.agentSearx = func(_ context.Context, _, query string) ([]agent.SearchResult, error) {
		mu.Lock()
		searched[query] = true
		mu.Unlock()
		switch query {
		case "Strompreis Wärmepumpe":
			return []agent.SearchResult{{Title: "A", URL: pages.URL + "/a"}, {Title: "B", URL: pages.URL + "/b"}, {Title: "C", URL: pages.URL + "/c"}}, nil
		default:
			return []agent.SearchResult{{Title: "A doppelt", URL: pages.URL + "/a"}, {Title: "Kaputt", URL: pages.URL + "/kaputt"}, {Title: "D", URL: pages.URL + "/d"}}, nil
		}
	}
	ts.server.personal.web = &personalWebSettings{Searx: "http://searx.test"}
	text, read, err := ts.server.personalResearch(t.Context(), "Lohnt sich eine Wärmepumpe?", []string{"Strompreis Wärmepumpe", "Wärmepumpe Kosten"})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Notes     []personalResearchNote `json:"notes"`
		PagesRead int                    `json:"pagesRead"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	if !searched["Strompreis Wärmepumpe"] || !searched["Wärmepumpe Kosten"] {
		t.Fatalf("searches: %v", searched)
	}
	// Two pages per sub-question; /a only once; /kaputt named as failed.
	urls := map[string]personalResearchNote{}
	for _, n := range out.Notes {
		urls[strings.TrimPrefix(n.URL, pages.URL)] = n
	}
	if len(out.Notes) != 4 || urls["/a"].URL == "" || urls["/kaputt"].Error == "" || urls["/c"].URL != "" {
		t.Fatalf("notes: %+v", out.Notes)
	}
	if read != 3 || out.PagesRead != 3 || !strings.Contains(urls["/b"].Excerpt, "32 Cent") || len(urls["/b"].Excerpt) > personalResearchExcerpt+8 {
		t.Fatalf("read %d, excerpt %q", read, urls["/b"].Excerpt)
	}
}
