package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// The owner's test of 30.11.2026 (PLAN §144): matchday 11 is over for
// Bayern, the next match is on matchday 12 at home against Paderborn – not
// the one of matchday 13 at Hoffenheim the model named.
func TestPersonalFootballNextMatch157(t *testing.T) {
	match := func(day int, at, home, away string, done bool) string {
		return `{"matchDateTimeUTC":"` + at + `","matchIsFinished":` + map[bool]string{true: "true", false: "false"}[done] +
			`,"leagueName":"1. Fußball-Bundesliga 2026/2027","group":{"groupName":"` +
			strconv.Itoa(day) + `. Spieltag","groupOrderID":` + strconv.Itoa(day) + `},"team1":{"teamName":"` + home + `","shortName":"` + home +
			`"},"team2":{"teamName":"` + away + `","shortName":"` + away + `"},"matchResults":[]}`
	}
	days := map[string]string{
		"/liga/getmatchdata/bl1":         `[` + match(11, "2026-11-28T14:30:00Z", "Hamburger SV", "FC Bayern München", true) + `]`,
		"/liga/getmatchdata/bl1/2026/11": `[` + match(11, "2026-11-28T14:30:00Z", "Hamburger SV", "FC Bayern München", true) + `]`,
		"/liga/getmatchdata/bl1/2026/12": `[` + match(12, "2026-12-04T19:30:00Z", "FC Bayern München", "SC Paderborn 07", false) + `]`,
		"/liga/getmatchdata/bl1/2026/13": `[` + match(13, "2026-12-13T16:30:00Z", "TSG Hoffenheim", "FC Bayern München", false) + `]`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := days[r.URL.Path]
		if !ok {
			body = `[]`
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	s := &Server{}
	personalFactsOn(s, srv)
	kick := time.Date(2026, 12, 4, 19, 30, 0, 0, time.UTC).In(s.personalZone())
	for _, day := range []int{0, 13} { // the model guessed matchday 13: still the right next match
		out, err := s.personalFootball(context.Background(), "bl1", "Bayern", day, 0, false)
		var got struct {
			Next map[string]any `json:"next_match"`
			Last map[string]any `json:"last_match"`
			Note string         `json:"note"`
		}
		if err != nil || json.Unmarshal([]byte(out), &got) != nil {
			t.Fatalf("day %d: %v %s", day, err, out)
		}
		if got.Next["opponent"] != "SC Paderborn 07" || got.Next["venue"] != "Heim" || got.Next["matchday"] != "12. Spieltag" ||
			got.Next["kickoff"] != kick.Format("15:04")+" Uhr" || got.Next["date"] != personalWeekday(kick, false)+", "+kick.Format("02.01.2006") {
			t.Fatalf("day %d next: %+v", day, got.Next)
		}
		if got.Last["opponent"] != "Hamburger SV" || got.Last["venue"] != "Auswärts" {
			t.Fatalf("day %d last: %+v", day, got.Last)
		}
		if !strings.Contains(got.Note, "next_match") {
			t.Fatalf("day %d note: %s", day, got.Note)
		}
	}
	// Away seen from the club, also in the list of a matchday.
	out, _ := s.personalFootball(context.Background(), "bl1", "Bayern", 13, 0, true)
	if !strings.Contains(out, `"opponent":"TSG Hoffenheim"`) || !strings.Contains(out, `"venue":"away"`) {
		t.Fatalf("matchday 13: %s", out)
	}
}

func TestPersonalTextCalls157(t *testing.T) {
	known := map[string]bool{"plan": true, "vm_list": true, "ping": true}
	// The owner's answer, word for word in its form.
	content := "functions: {\"name\":\"plan\",\"arguments\":{\"steps\":[\"VMs auflisten\",\"VMs pingen\"]}}\n" +
		"functions: {\"name\":\"vm_list\",\"arguments\":{}}\n" +
		"functions: {\"name\":\"ping\",\"arguments\":{\"host\":\"192.168.10.10\"}}\n\n" +
		"Deine VM\n\n| Name | Status |\n|---|---|\n| homeassistant | running |"
	calls, rest := personalTextCalls(content, known)
	if len(calls) != 3 || calls[2].Function.Name != "ping" || string(calls[2].Function.Arguments) != `{"host":"192.168.10.10"}` {
		t.Fatalf("calls %+v", calls)
	}
	if strings.Contains(rest, "functions") || !strings.HasPrefix(rest, "Deine VM") {
		t.Fatalf("rest %q", rest)
	}
	// Other forms; a JSON example in an answer about JSON stays.
	calls, rest = personalTextCalls("<tool_call>\n{\"name\": \"ping\", \"arguments\": \"{\\\"host\\\":\\\"a\\\"}\"}\n</tool_call>", known)
	if len(calls) != 1 || string(calls[0].Function.Arguments) != `{"host":"a"}` || rest != "" {
		t.Fatalf("tag: %+v %q", calls, rest)
	}
	calls, rest = personalTextCalls("So sieht es aus:\n{\"name\":\"Anna\",\"age\":3}", known)
	if len(calls) != 0 || !strings.Contains(rest, "Anna") {
		t.Fatalf("example: %+v %q", calls, rest)
	}
	// A "functions:" line of a tool this answer does not have: out of the text, not run.
	calls, rest = personalTextCalls("functions: {\"name\":\"shell\",\"arguments\":{}}\nFertig.", known)
	if len(calls) != 0 || rest != "Fertig." {
		t.Fatalf("unknown: %+v %q", calls, rest)
	}
}

// Through the loop: the call written as text is run, the answer that
// repeats it shows it no more, and Details has the time of each round.
func TestPersonalAgentTextCallLoop157(t *testing.T) {
	ts, _, model, f := personalNetFixture(t)
	model.add(personalTextReply("functions: {\"name\":\"ping\",\"arguments\":{\"host\":\"example.org\"}}"),
		personalTextReply("functions: {\"name\":\"ping\",\"arguments\":{\"host\":\"example.org\"}}\n\nexample.org ist erreichbar."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "tc-1", Tool: "chat.ask", Prompt: "Kannst du mal example.org anpingen?"})
	workOne(t, ts.server)
	if len(f.pinged) != 1 || f.pinged[0] != "example.org" {
		t.Fatalf("pinged %v", f.pinged)
	}
	got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	if got.Result == nil || got.Result.Text != "example.org ist erreichbar." {
		t.Fatalf("answer %+v", got.Result)
	}
	var d struct {
		Rounds []int          `json:"rounds"`
		Steps  []personalStep `json:"steps"`
	}
	if err := json.Unmarshal(got.Result.Data, &d); err != nil || len(d.Rounds) != 2 || len(d.Steps) != 1 {
		t.Fatalf("data: %v %s", err, got.Result.Data)
	}
}
