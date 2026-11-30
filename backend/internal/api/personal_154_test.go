package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
)

// 1.54 (PLAN §142/§143): better answers. The services and the model are
// fixtures; the loop, the rights and the checks are real.

func TestPersonalUnproven154(t *testing.T) {
	kicker := `{"page":{"text":"Sa., 29.11.2026 Bayer 04 Leverkusen – VfB Stuttgart 19:30 Uhr"}}`
	cases := []struct {
		answer, corpus string
		want           []string
	}{
		// The owner's case: the page said 19:30, the Agent 18 Uhr.
		{"Das Spiel beginnt um 18 Uhr.", kicker, []string{"18 Uhr"}},
		{"Anstoß ist um 19.30 Uhr am 29.11.", kicker, nil},
		{"Anstoß 19:30, Sonntag 30.11.", kicker, []string{"30.11."}},
		// Values with a unit: within one of a read value.
		{"Jetzt 2,3 °C, Regen zu 78 %.", `{"temperature_c":2.3,"rain_probability_percent":78}`, nil},
		{"Morgen 12 °C.", `{"max_c":5.4}`, []string{"12 °C"}},
		{"Kostet 19.99 €.", `"price": "19,99"`, nil},
		// ISO times and dates of tool results count.
		{"Termin am 01.12. um 10:00.", `{"start":"2026-12-01T10:00"}`, nil},
	}
	for _, c := range cases {
		got := personalUnproven(c.answer, c.corpus)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%q: got %q, want %q", c.answer, got, c.want)
		}
	}
}

func TestPersonalSnippets154(t *testing.T) {
	var b strings.Builder
	for i := range 400 {
		b.WriteString("Werbung und Navigation ohne Bezug Zeile " + strings.Repeat("x", i%7) + "\n")
		if i == 250 {
			b.WriteString("Leverkusen gegen Stuttgart, Anstoß 19:30 Uhr\n")
		}
	}
	out := personalSnippets(b.String(), "Wann spielt Leverkusen heute?", 2000)
	if !strings.Contains(out, "Anstoß 19:30 Uhr") || len(out) > 2000 {
		t.Fatalf("snippet: %d %q", len(out), out)
	}
	if short := "kurz"; personalSnippets(short, "x", 100) != short {
		t.Fatal("a short page changed")
	}
}

func TestPersonalThinkAt154(t *testing.T) {
	levels := &agent.Thinking{Values: []any{"low", "medium", "high"}}
	bools := &agent.Thinking{Values: []any{true, false}}
	if personalThinkAt(levels, "") != "medium" || personalThinkAt(levels, "high") != "high" || personalThinkAt(levels, "on") != "medium" {
		t.Fatal("levels")
	}
	if personalThinkAt(bools, "") != false || personalThinkAt(bools, "on") != true {
		t.Fatal("on/off")
	}
	if personalThinkAt(nil, "high") != nil {
		t.Fatal("a model that does not think")
	}
	if got := personalSuggestContext(16<<30, 13<<30, 100_000, 131072); got != 8192 {
		t.Fatalf("suggest %d", got)
	}
	if personalSuggestContext(0, 1, 1, 4096) != 0 {
		t.Fatal("no card, no suggestion")
	}
}

// personalFactsStub answers like Zippopotam, Open-Meteo and OpenLigaDB.
func personalFactsStub(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/zip/de/56170":
			_, _ = w.Write([]byte(`{"country":"Germany","places":[{"place name":"Bendorf","latitude":"50.4333","longitude":"7.5667","state":"Rheinland-Pfalz"}]}`))
		case strings.HasPrefix(r.URL.Path, "/zip/"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{}`))
		case r.URL.Path == "/geo":
			_, _ = w.Write([]byte(`{"results":[{"name":"Bendorf","latitude":54.08,"longitude":9.38,"admin1":"Schleswig-Holstein","population":506},{"name":"Bendorf","latitude":50.42,"longitude":7.57,"admin1":"Rheinland-Pfalz","population":17000}]}`))
		case r.URL.Path == "/forecast":
			if r.URL.Query().Get("latitude") != "50.4333" && r.URL.Query().Get("latitude") != "50.4200" {
				t.Errorf("forecast for %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"timezone":"Europe/Berlin","current":{"time":"2026-11-29T23:00","temperature_2m":2.3,"weather_code":3},"hourly":{"time":["2026-11-30T00:00","2026-11-30T03:00"],"temperature_2m":[2,1],"precipitation_probability":[20,10],"weather_code":[3,3]},"daily":{"time":["2026-11-29","2026-11-30"],"weather_code":[55,3],"temperature_2m_max":[3.1,5.4],"temperature_2m_min":[0.4,1.3],"precipitation_sum":[2.6,0],"precipitation_probability_max":[78,23],"wind_speed_10m_max":[8,6],"sunrise":["2026-11-29T08:05","2026-11-30T08:06"],"sunset":["2026-11-29T16:30","2026-11-30T16:29"]}}`))
		case r.URL.Path == "/liga/getmatchdata/bl1":
			_, _ = w.Write([]byte(`[{"matchDateTimeUTC":"2026-11-29T18:30:00Z","matchIsFinished":false,"leagueName":"1. Fußball-Bundesliga 2026/2027","group":{"groupName":"12. Spieltag","groupOrderID":12},"team1":{"teamName":"Bayer 04 Leverkusen","shortName":"Leverkusen"},"team2":{"teamName":"VfB Stuttgart","shortName":"Stuttgart"},"matchResults":[]}]`))
		case strings.HasPrefix(r.URL.Path, "/liga/getmatchdata/bl1/2026/"):
			_, _ = w.Write([]byte(`[]`))
		default:
			t.Errorf("unexpected %s", r.URL)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func personalFactsOn(s *Server, srv *httptest.Server) {
	s.personal.facts = &personalFactsBase{Zip: srv.URL + "/zip", Geo: srv.URL + "/geo", Forecast: srv.URL + "/forecast", Liga: srv.URL + "/liga"}
}

func TestPersonalWeatherFootball154(t *testing.T) {
	srv := personalFactsStub(t)
	s := &Server{}
	personalFactsOn(s, srv)
	ctx := context.Background()
	out, err := s.personalWeather(ctx, "56170", "", 3, false)
	if err != nil || !strings.Contains(out, `"place":"56170 Bendorf (Rheinland-Pfalz)"`) || !strings.Contains(out, "Zippopotam") {
		t.Fatalf("postcode: %v %s", err, out)
	}
	if _, err := s.personalWeather(ctx, "", "", 3, false); err == nil || !strings.Contains(err.Error(), "never assume") {
		t.Fatalf("no place: %v", err)
	}
	if _, err := s.personalWeather(ctx, "99999", "", 3, false); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("unknown postcode: %v", err)
	}
	// A name: the largest place, the others named.
	out, err = s.personalWeather(ctx, "Bendorf", "", 3, false)
	if err != nil || !strings.Contains(out, `"place":"Bendorf (Rheinland-Pfalz)"`) || !strings.Contains(out, "Schleswig-Holstein") {
		t.Fatalf("name: %v %s", err, out)
	}
	// Kick-off in the zone of the NAS, never UTC.
	// (No change of time.Local: tests run in parallel with the race detector.)
	kick := time.Date(2026, 11, 29, 18, 30, 0, 0, time.UTC).In(s.personalZone())
	out, err = s.personalFootball(ctx, "bl1", "leverkusen", 0, 0, false)
	if err != nil || !strings.Contains(out, `"kickoff":"`+kick.Format("15:04")+` Uhr"`) || !strings.Contains(out, `"date":"`+personalWeekday(kick, false)+", "+kick.Format("02.01.2006")+`"`) {
		t.Fatalf("football: %v %s", err, out)
	}
	if out, _ = s.personalFootball(ctx, "bl1", "Bremen", 0, 0, false); !strings.Contains(out, "erfinde keines") {
		t.Fatalf("no match: %s", out)
	}
}

// The owner's two questions through the loop: weather comes with the
// question (no tools_load), the answer carries its steps, and a time that
// stands in no result gets the note.
func TestPersonalAgentWeatherAndProof154(t *testing.T) {
	ts, _, model, _ := personalNetFixture(t)
	srv := personalFactsStub(t)
	personalFactsOn(ts.server, srv)
	model.add(personalCallReply("weather", `{"place":"56170"}`), personalTextReply("In 56170 Bendorf sind es 2,3 °C, morgen bis 5,4 °C."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "w-1", Tool: "chat.ask", Prompt: "Wie wird das Wetter in 56170?"})
	workOne(t, ts.server)
	first := model.requests[0]
	if !first.offers("weather") || first.offers("calendar_create") {
		t.Fatalf("the Ablauf did not bring its tools: %+v", first.Tools)
	}
	if !strings.Contains(first.Messages[0].Content, "Ablauf für diese Frage") || !strings.Contains(first.Messages[0].Content, "nie einen Ort annehmen") {
		t.Fatal("no Ablauf in the prompt")
	}
	answer := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	var d struct {
		Steps    []personalStep `json:"steps"`
		Unproven []string       `json:"unproven"`
	}
	if err := json.Unmarshal(answer.Result.Data, &d); err != nil || len(d.Steps) != 1 || d.Steps[0].Tool != "weather" || d.Steps[0].Detail != "56170" || len(d.Unproven) != 0 {
		t.Fatalf("steps: %v %+v %s", err, d, answer.Result.Text)
	}
	// Football: the model names a time the service did not give.
	model.add(personalCallReply("football", `{"team":"Leverkusen"}`), personalTextReply("Leverkusen spielt heute um 18 Uhr."))
	k := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "f-1", Tool: "chat.ask", Prompt: "Welches Bundesliga-Spiel läuft heute?"})
	workOne(t, ts.server)
	got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+k.ID, nil)
	if !strings.Contains(got.Result.Text, "Nicht belegt: 18 Uhr") {
		t.Fatalf("no note: %s", got.Result.Text)
	}
}

// A search answered from fewer pages than needed reads on (twice at most).
func TestPersonalAgentSourcesNudge154(t *testing.T) {
	ts, _, model, _ := personalNetFixture(t)
	ts.server.personal.web = &personalWebSettings{Searx: "http://searx.test"}
	ts.server.agentSearx = func(context.Context, string, string) ([]agent.SearchResult, error) {
		return []agent.SearchResult{{Title: "a", URL: "http://127.0.0.1/a", Snippet: "a"}}, nil
	}
	model.add(personalCallReply("web_search", `{"query":"Nachrichten heute"}`), personalTextReply("Erste Antwort."),
		personalCallReply("web_read", `{"url":"http://127.0.0.1/a"}`), personalTextReply("Zweite Antwort."), personalTextReply("Dritte Antwort."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "n-1", Tool: "chat.ask", Prompt: "Was gibt es für Nachrichten heute?"})
	workOne(t, ts.server)
	nudges := 0
	for _, m := range model.last().Messages {
		if m.Role == "user" && strings.Contains(m.Content, "Prüfung: Du hast erst 0 Seite(n)") {
			nudges++
		}
	}
	answer := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	if nudges != 2 || !strings.HasPrefix(answer.Result.Text, "Dritte Antwort.") {
		t.Fatalf("nudges %d, answer %q", nudges, answer.Result.Text)
	}
	var d struct {
		Steps []personalStep `json:"steps"`
	}
	_ = json.Unmarshal(answer.Result.Data, &d)
	if len(d.Steps) != 2 || d.Steps[0].Hits != 1 || d.Steps[1].Error == "" {
		t.Fatalf("steps %+v", d.Steps)
	}
}

func TestPersonalTuningPage154(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	if code := personalStatus(t, ts, ts.client, "PUT", "/tuning", map[string]any{"model": "gpt-oss:20b", "think": "weird"}); code != http.StatusBadRequest {
		t.Fatalf("bad level: %d", code)
	}
	if code := personalStatus(t, ts, ts.client, "PUT", "/tuning", map[string]any{"model": "gpt-oss:20b", "think": "high", "context": 32768}); code != http.StatusOK {
		t.Fatalf("save: %d", code)
	}
	if got := ts.server.personalTuneFor("gpt-oss:20b"); got.Think != "high" || got.Context != 32768 {
		t.Fatalf("stored %+v", got)
	}
	// Back to "Ab Werk" removes the entry.
	personalStatus(t, ts, ts.client, "PUT", "/tuning", map[string]any{"model": "gpt-oss:20b"})
	if _, ok := ts.server.personalTuningSettings().Models["gpt-oss:20b"]; ok {
		t.Fatal("default kept an entry")
	}
}

func personalStatus(t *testing.T, ts *testServer, client *http.Client, method, path string, in any) int {
	t.Helper()
	resp, _ := ts.do(client, method, personalBase+path, in)
	return resp.StatusCode
}

// The routines take whole words: an example, a monitor or an upgrade
// bring no weather or football (second look 1.54).
func TestPersonalRoutineWords154(t *testing.T) {
	for _, q := range []string{"Gib mir zum Beispiel drei Ideen", "Starte die Windows-VM", "Gibt es ein Upgrade?", "Der Monitor flackert", "Ergebnis der Sicherung", "Leg eine Freigabe an", "Erinnere mich heute an Milch"} {
		for _, r := range personalRoutinesFor(q, nil) {
			if r.ID == "weather" || r.ID == "football" || r.ID == "research" || r.ID == "calendar" {
				t.Errorf("%q brought %s", q, r.ID)
			}
		}
	}
	for q, want := range map[string]string{"Wie wird das Wetter in 56170?": "weather", "Wie viel Grad hat es?": "weather", "Wann spielt Bremen?": "football",
		"Welches Bundesliga-Spiel läuft heute?": "football", "Was gibt es für Nachrichten?": "research", "Ping 1.1.1.1": "ping", "Was steht im Kalender?": "calendar"} {
		got := personalRoutinesFor(q, nil)
		if len(got) == 0 || got[0].ID != want {
			t.Errorf("%q: %v, want %s", q, got, want)
		}
	}
	if len(personalRoutinesFor("Wetter morgen", map[string]bool{"weather": true})) != 0 {
		t.Error("a routine switched off came along")
	}
}

// A right answer about a calendar is not marked: the time of the result
// (in the zone of the NAS) and the date of a proposed entry count.
func TestPersonalProofCalendar154(t *testing.T) {
	ts, pim, model, _ := personalNetFixture(t)
	if _, err := pim.Put(pimstore.Calendar, "alex", "privat", "a.ics", pimEvent("Auto"), pimstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	local := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC).In(pim.Zone()).Format("15:04")
	model.add(personalCallReply("calendar_search", `{"from":"2026-11-10","to":"2026-11-11"}`),
		personalTextReply("Am 10.11. um "+local+" Uhr steht „Auto“ im Kalender."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "cal-1", Tool: "chat.ask", Prompt: "Wann ist der Termin Auto?"})
	workOne(t, ts.server)
	if got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil); strings.Contains(got.Result.Text, "Nicht belegt") {
		t.Fatalf("a right time was marked: %s\nresult: %s", got.Result.Text, model.last().toolResult("calendar_search"))
	}
	model.add(personalCallReply("calendar_create", `{"title":"Zahnarzt","start":"2026-11-30T10:00","end":"2026-11-30T11:00"}`),
		personalTextReply("Vorbereitet: Zahnarzt am 30.11. um 10:00 – bitte freigeben."))
	k := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "cal-2", Tool: "chat.ask", Prompt: "Trag mir morgen einen Zahnarzt ein"})
	workOne(t, ts.server)
	if got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+k.ID, nil); strings.Contains(got.Result.Text, "Nicht belegt") {
		t.Fatalf("the proposed entry was marked: %s", got.Result.Text)
	}
}

func TestPersonalFactsFreeAfterCalendar154(t *testing.T) {
	st := &personalTurnState{read: "private", words: "Was steht heute an? Und wie wird das Wetter in 56170?"}
	if !personalWebFree(st, "weather", json.RawMessage(`{"place":"56170"}`)) {
		t.Fatal("a postcode the person wrote asks")
	}
	if personalWebFree(st, "weather", json.RawMessage(`{"place":"Geheimtermin"}`)) {
		t.Fatal("a place the model put together runs free after the calendar")
	}
	st.profile = &pa.Profile{Team: "Werder Bremen"}
	if !personalWebFree(st, "football", json.RawMessage(`{"team":"Werder Bremen"}`)) {
		t.Fatal("the club of the profile asks")
	}
}
