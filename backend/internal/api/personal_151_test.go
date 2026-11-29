package api

import (
	"context"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
)

// PLAN 138-3 (owner 29.11.2026: "ich habe dem KI-Agent Freigabe erteilt,
// dass er selbstständig … Kalendereinträge erstellen darf. Problem ist, er
// fragt mich trotzdem jedes Mal"): the model read the calendar list before
// the event, and every change after any read waited for a card. Own data
// no longer counts; foreign content follows change.free.
func TestPersonalAgentAutoAfterOwnData151(t *testing.T) {
	cases := []struct {
		name, first, args string
		share             bool   // another account shares a calendar with alex
		free              string // the right change.free
		wantDone          bool
		wantNote          string
	}{
		{"direct", "", "", false, "", true, "Runs right after"},
		{"after calendar list", "calendar_list", `{}`, false, "", true, "Runs right after"},
		{"after calendar search", "calendar_search", `{"from":"2026-12-01","to":"2026-12-02"}`, false, "", true, "Runs right after"},
		{"after a shared calendar", "calendar_search", `{"from":"2026-12-01","to":"2026-12-02"}`, true, "", false, "Not done yet"},
		{"after the web", "web_search", `{"query":"Fußball heute"}`, false, "", false, "Not done yet"},
		{"after the web, change.free auto", "web_search", `{"query":"Fußball heute"}`, false, "auto", true, "Runs right after"},
		{"after the web, change.free never", "web_search", `{"query":"Fußball heute"}`, false, "never", false, "makes no changes"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ts, pim := personalAgentFixture(t)
			model := personalModelServer(t, ts)
			rights := map[string]string{"calendar.create": "auto"}
			if c.free != "" {
				rights["change.free"] = c.free
			}
			personalHTTP[map[string]any](t, ts, ts.client, "PUT", "/limits/alex", map[string]any{"rights": rights})
			personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"rights": rights})
			if c.share {
				if _, err := ts.users.Create("bea", testPassword, "user"); err != nil {
					t.Fatal(err)
				}
				if _, err := pim.CreateCollection(pimstore.Calendar, "bea", "verein", pimstore.Meta{Name: "Verein"}); err != nil {
					t.Fatal(err)
				}
				if _, err := pim.SetShares(pimstore.Calendar, "bea", "verein", []pimstore.GrantSpec{{Account: "alex"}}); err != nil {
					t.Fatal(err)
				}
			}
			if c.first == "web_search" {
				ts.server.personal.web = &personalWebSettings{Searx: "http://searx.test"}
				ts.server.agentSearx = func(context.Context, string, string) ([]agent.SearchResult, error) {
					return []agent.SearchResult{{Title: "Spiel", URL: "https://example.org/a", Snippet: "heute 18 Uhr"}}, nil
				}
			}
			if c.first != "" {
				model.add(personalCallReply(c.first, c.args))
			}
			model.add(personalCallReply("calendar_create", `{"title":"Fußball","start":"2026-12-01T18:00","calendar":"Privat"}`), personalTextReply("ok"))
			j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "r151", Tool: "chat.ask", Prompt: "erstelle einen kalendereintrag für heute 18 mit dem title fußball"})
			workOne(t, ts.server)
			if prompt := model.requests[0].Messages[0].Content; strings.Contains(prompt, "Sag danach „vorbereitet – bitte freigeben“, nie") {
				t.Fatal("the prompt still tells the model to ask for approval")
			}
			res := model.last().toolResult("calendar_create")
			if !strings.Contains(res, c.wantNote) {
				t.Fatalf("tool result %s, want %q", res, c.wantNote)
			}
			if c.free == "never" {
				return
			}
			child := personalChild(t, ts, j.ID)
			workOne(t, ts.server)
			child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
			list, _ := pim.Objects(pimstore.Calendar, "alex", "privat")
			if done := child.Status == "done" && len(list) == 1; done != c.wantDone {
				t.Fatalf("status %s/%s, %d events; want done=%v", child.Status, child.Phase, len(list), c.wantDone)
			}
			if !c.wantDone && (child.Status != "waiting" || child.Phase != "approval") {
				t.Fatalf("no card: %s/%s", child.Status, child.Phase)
			}
		})
	}
}
