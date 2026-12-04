package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.83 AP A (rest) and AP I (rest): the text-call scanner, the correction
// rounds, the claims, the model health and the metrics. The models are
// fixtures; rights, broker and approvals are real.

// personalRawModel is a fake Ollama that keeps the raw requests and can
// answer a round with an HTTP error.
type personalRawModel struct {
	mu       sync.Mutex
	show     string
	replies  []personalRawReply
	requests []map[string]any
}

type personalRawReply struct {
	status int
	body   string
}

func personalRawModelServer(t *testing.T, ts *testServer, show string) *personalRawModel {
	return personalRawModelNamed(t, ts, show, "fixture:latest")
}

func personalRawModelNamed(t *testing.T, ts *testServer, show, name string) *personalRawModel {
	t.Helper()
	f := &personalRawModel{show: show}
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprintf(w, `{"models":[{"name":%q}]}`, name)
		case "/api/show":
			f.mu.Lock()
			show := f.show
			f.mu.Unlock()
			io.WriteString(w, show)
		case "/api/chat":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.mu.Lock()
			f.requests = append(f.requests, req)
			reply := personalRawReply{body: personalTextReply("Fertig.")}
			if len(f.replies) > 0 {
				reply, f.replies = f.replies[0], f.replies[1:]
			}
			f.mu.Unlock()
			if reply.status != 0 {
				http.Error(w, reply.body, reply.status)
				return
			}
			io.WriteString(w, reply.body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(h.Close)
	ts.server.personal.localModel, _ = agent.NewOllama(h.URL)
	return f
}

func (f *personalRawModel) add(replies ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range replies {
		f.replies = append(f.replies, personalRawReply{body: r})
	}
}

func (f *personalRawModel) fail(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies = append(f.replies, personalRawReply{status: status, body: "boom"})
}

func (f *personalRawModel) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

const personalShowTools = `{"capabilities":["completion","tools"],"model_info":{"general.architecture":"llama","llama.context_length":16384}}`

// A.3: a call inside a sentence is found by balanced brackets, only for an
// offered tool; data, examples, code and nested payloads stay as they are.
func TestPersonal183InlineCalls(t *testing.T) {
	known := map[string]bool{"tasks_create": true}
	ever := map[string]bool{"tasks_create": true, "mail_send": true}
	call := `{"name":"tasks_create","arguments":{"title":"Backups {jetzt}"}}`
	for name, tc := range map[string]struct {
		in, rest    string
		calls       int
		unavailable bool
	}{
		"mid sentence":       {"Ich trage es ein: " + call + " – fertig vorbereitet.", "Ich trage es ein:  – fertig vorbereitet.", 1, false},
		"two in one line":    {"Erst " + call + " dann " + strings.Replace(call, "Backups", "Pflanzen", 1) + ".", "Erst  dann .", 2, false},
		"multi-line inside":  {"Mache ich: {\n\"name\": \"tasks_create\",\n\"arguments\": {\"title\": \"X\"}\n} und weiter.", "Mache ich:  und weiter.", 1, false},
		"ordinary data":      {`Die Antwort war {"name":"Anna","age":3} laut Liste.`, "", 0, false},
		"unknown action":     {`Sag {"action":"kaufen","params":{}} bitte nicht.`, "", 0, false},
		"nested not called":  {`Ergebnis: {"result":` + call + `} gelesen.`, "", 0, false},
		"inline code":        {"So sieht das aus: `" + call + "` – nur zur Erklärung.", "", 0, false},
		"example words":      {"Zum Beispiel " + call + " wäre ein Aufruf.", "", 0, false},
		"quoted line":        {"> " + call, "", 0, false},
		"not offered":        {`Ich sende: {"name":"mail_send","arguments":{"to":["a@example.org"]}} sofort.`, "Ich sende:  sofort.", 0, true},
		"explain unknown":    {"So sieht ein Aufruf aus: `{\"action\":\"x\"}`", "", 0, false},
		"unbalanced in text": {"Kaputt: {\"name\":\"tasks_create\" und mehr", "", 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			scan := personalScanText(tc.in, known, ever)
			if len(scan.calls) != tc.calls {
				t.Fatalf("calls=%d want %d (%q)", len(scan.calls), tc.calls, scan.rest)
			}
			want := tc.rest
			if want == "" {
				want = tc.in
			}
			if scan.rest != want {
				t.Fatalf("rest=%q want %q", scan.rest, want)
			}
			if (len(scan.unavailable) > 0) != tc.unavailable {
				t.Fatalf("unavailable=%v", scan.unavailable)
			}
		})
	}
}

// The risk of the analysis: "zum Beispiel:" at the end of a sentence hid a
// real call after it. Only a line that starts as an example does.
func TestPersonal183ExampleLineIsNarrow(t *testing.T) {
	known := map[string]bool{"tasks_create": true}
	call := "```json\n{\"name\":\"tasks_create\",\"arguments\":{\"title\":\"X\"}}\n```"
	for in, want := range map[string]int{
		"Ich lege es jetzt an, zum Beispiel:\n" + call: 1,
		"Das ist ein gutes Beispiel\n" + call:          1,
		"Zum Beispiel:\n" + call:                       0,
		"Beispiel:\n" + call:                           0,
		"**Beispiel** für den Aufruf:\n" + call:        0,
		"So sieht ein Aufruf aus:\n" + call:            0,
	} {
		if calls, _ := personalTextCalls(in, known); len(calls) != want {
			t.Errorf("%q: %d calls, want %d", in, len(calls), want)
		}
	}
}

// A.4: argument keys and tool names a slip away from the schema.
func TestPersonal183AlignArguments(t *testing.T) {
	params := schema(map[string]any{
		"title":  map[string]any{"type": "string"},
		"due":    map[string]any{"type": "string"},
		"repeat": schema(map[string]any{"every": map[string]any{"type": "string"}, "times": map[string]any{"type": "array"}}),
	}, "title")
	for in, want := range map[string]string{
		`{"title":"X","dueDate":"2026-12-05"}`:                     `{"due":"2026-12-05","title":"X"}`,
		`{"Title":"X","due_date":"2026-12-05"}`:                    `{"due":"2026-12-05","title":"X"}`,
		`{"TITLE":"X","DueDate":"2026-12-05"}`:                     `{"due":"2026-12-05","title":"X"}`,
		`{"title":"X","due-time":"10:00"}`:                         `{"due":"10:00","title":"X"}`,
		`{"title":"X","repeat":{"Every":"day","times":["08:00"]}}`: `{"repeat":{"every":"day","times":["08:00"]},"title":"X"}`,
		// Never overwrite, never guess between two.
		`{"title":"X","due":"a","dueDate":"b"}`:      `{"title":"X","due":"a","dueDate":"b"}`,
		`{"title":"X","dueDate":"a","due_date":"b"}`: `{"title":"X","dueDate":"a","due_date":"b"}`,
		`{"title":"X","place":"Berlin"}`:             `{"title":"X","place":"Berlin"}`,
	} {
		got, _ := personalAlignArgs(json.RawMessage(in), params)
		if string(got) != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}
	known := map[string]bool{"tasks_create": true, "mail_list": true, "mail_lost": true, "ping": true}
	for name, want := range map[string]string{
		"tasks_creat":  "tasks_create",
		"TasksCreat":   "tasks_create",
		"tasks_creatx": "tasks_create",
		"mail_lst":     "", // two tools one letter away
		"pin":          "", // too short to forgive a slip
		"tasks_cr":     "",
	} {
		if got := personalCanonicalCallName(name, known); got != want {
			t.Errorf("%s → %q, want %q", name, got, want)
		}
	}
}

// I.4: JavaScript leftovers and arguments sent as a JSON string.
func TestPersonal183RepairValues(t *testing.T) {
	for in, want := range map[string]string{
		`{"a":NaN,"b":undefined,"c":Infinity,"d":-Infinity}`: `{"a":null,"b":null,"c":null,"d":null}`,
		`{"list":[1,NaN,undefined]}`:                         `{"list":[1,null,null]}`,
		`{"word":"NaN stays text","n":-1}`:                   `{"word":"NaN stays text","n":-1}`,
	} {
		got, ok := personalRepairJSON([]byte(in))
		if !ok || string(got) != want {
			t.Errorf("%s → %s %v, want %s", in, got, ok, want)
		}
	}
	if _, ok := personalRepairJSON([]byte(`{"a":NaNo}`)); ok {
		t.Error("a word that only starts with NaN was taken")
	}
	for in, want := range map[string]string{
		`"{\"host\":\"example.org\"}"`: `{"host":"example.org"}`,
		`"{host:'example.org',}"`:      `{"host":"example.org"}`,
		`""`:                           `{}`,
	} {
		got, ok := personalRepairArguments(json.RawMessage(in))
		if !ok || string(got) != want {
			t.Errorf("%s → %s %v, want %s", in, got, ok, want)
		}
	}
	if _, ok := personalRepairArguments(json.RawMessage(`"[1,2]"`)); ok {
		t.Error("a list is no arguments object")
	}
}

// A.7: the promise without a proposal is flagged at the place of the call,
// the same words with a proposal behind them are not.
func TestPersonal183ClaimAtCallSite(t *testing.T) {
	ts, _, model, _ := personalNetFixture(t)
	model.add(personalTextReply("Wird gleich eingetragen."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "claim-a", Tool: "chat.ask", Prompt: "Wie spät ist es in Tokio?"})
	workOne(t, ts.server)
	got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	if got.Result == nil || !strings.Contains(got.Result.Text, "Nicht ausgeführt") {
		t.Fatalf("promise without a change passed: %+v", got.Result)
	}
	model.add(personalCallReply("calendar_create", `{"title":"Zahnarzt","start":"2026-12-10T10:00","duration":30,"calendar":"Privat"}`),
		personalTextReply("Wird gleich eingetragen – bitte freigeben."))
	j = personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "claim-b", Tool: "chat.ask", Prompt: "Trag am 10. Dezember um 10 Uhr Zahnarzt ein"})
	workOne(t, ts.server)
	got = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	if got.Result == nil || strings.Contains(got.Result.Text, "Nicht ausgeführt") || strings.Contains(got.Result.Text, "Noch nicht ausgeführt") {
		t.Fatalf("a backed proposal was flagged: %+v", got.Result)
	}
	if !personalClaimsChange("Ich erinnere dich um 20:25.") || personalClaimsChange("Soll ich dich erinnern?") {
		t.Fatal("erinnere is not a claim")
	}
}

// A.8 (a): the hint names the concrete reason; the correction is logged.
func TestPersonal183CorrectionReason(t *testing.T) {
	ts, _, model, f := personalNetFixture(t)
	model.add(personalTextReply("```json\n{\"name\":\"ping\",\"arguments\":{\"host\":\"open\n```"),
		personalCallReply("ping", `{"host":"example.org"}`), personalTextReply("example.org ist erreichbar."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "reason183", Tool: "chat.ask", Prompt: "Bitte example.org anpingen."})
	workOne(t, ts.server)
	if len(f.pinged) != 1 {
		t.Fatalf("pings: %v", f.pinged)
	}
	model.mu.Lock()
	hint := model.requests[1].Messages[len(model.requests[1].Messages)-1].Content
	model.mu.Unlock()
	if !strings.Contains(hint, "Dein Aufruf war ungültig: JSON nicht lesbar") {
		t.Fatalf("hint without reason: %q", hint)
	}
	got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	var data struct {
		Corrections int            `json:"corrections"`
		Steps       []personalStep `json:"steps"`
	}
	if got.Result == nil || json.Unmarshal(got.Result.Data, &data) != nil || data.Corrections != 1 || len(data.Steps) == 0 || data.Steps[0].Tool != "correction" {
		t.Fatalf("correction not logged: %+v", got.Result)
	}
}

// A.8 (b): the intent of the request names the tool.
func TestPersonal183IntentTool(t *testing.T) {
	all := map[string]bool{"schedule_create": true, "tasks_create": true, "calendar_create": true}
	for prompt, want := range map[string]string{
		"erinnere mich um 20:25 an backups einrichten":             "schedule_create",
		"Kannst du mich morgen um 8 erinnern, den Müll rauszutun?": "schedule_create",
		"jeden Tag um 8 Uhr prüfst du meine Mails":                 "schedule_create",
		"remind me at 9 to call Anna":                              "schedule_create",
		"Trag am Freitag um 10 einen Termin Zahnarzt ein":          "calendar_create",
		"Lege eine Aufgabe Steuer an":                              "tasks_create",
		"erinnere mich an Milch":                                   "tasks_create",
	} {
		if !personalChangeIntent(prompt) {
			t.Errorf("%q: no change intent", prompt)
		}
		if got := personalIntentTool(prompt, all); got != want {
			t.Errorf("%q → %s, want %s", prompt, got, want)
		}
	}
	for _, question := range []string{"Wie wird das Wetter morgen?", "Wie viel Speicher ist frei?", "Was steht um 8 an?",
		"Was ist der Plan?", "Wie viele Mails kommen täglich?", "show my schedule"} {
		if personalChangeIntent(question) {
			t.Errorf("%q: a question is no change", question)
		}
	}
	if got := personalIntentTool("erinnere mich um 8", map[string]bool{"tasks_create": true}); got != "tasks_create" {
		t.Errorf("not offered schedule_create: %s", got)
	}
}

// A.8 (c), I.5: a call the schema refuses gets another round, with an
// example of the right call; the third wrong call of a tool is refused.
func TestPersonal183SchemaErrorAnotherRound(t *testing.T) {
	ts, _, model, _ := personalNetFixture(t)
	day := time.Now().In(ts.server.personalZone()).AddDate(0, 0, 2).Format(time.DateOnly)
	model.add(personalCallReply("schedule_create", `{"kind":"remind","title":"Backups","text":"Backups einrichten","when":"heute abend"}`),
		personalCallReply("schedule_create", `{"kind":"remind","title":"Backups","text":"Backups einrichten","when":"`+day+`T20:25"}`),
		personalTextReply("Wird gleich eingetragen."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "schema183", Tool: "chat.ask", Prompt: "Erinnere mich übermorgen um 20:25 an Backups einrichten."})
	workOne(t, ts.server)
	model.mu.Lock()
	result := model.requests[1].toolResult("schedule_create")
	model.mu.Unlock()
	if !strings.Contains(result, `"invalid":true`) || !strings.Contains(result, `"example":"{\"kind\":\"remind\"`) {
		t.Fatalf("no example in the refusal: %s", result)
	}
	if child := personalChild(t, ts, j.ID); child.Request.Tool != personalScheduleRemind {
		t.Fatalf("child %q", child.Request.Tool)
	}
}

// I.5: two wrong calls of a tool, then it is refused for the answer.
func TestPersonal183ToolRetriesBounded(t *testing.T) {
	ts, _, model, _ := personalNetFixture(t)
	model.add(personalCallReply("schedule_create", `{"kind":"remind"}`), personalCallReply("schedule_create", `{"kind":"remind","x":1}`),
		personalCallReply("schedule_create", `{"kind":"remind","y":2}`), personalTextReply("Ging nicht."))
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "schema183b", Tool: "chat.ask", Prompt: "Erinnere mich übermorgen um 20:25 an Backups."})
	workOne(t, ts.server)
	if last := model.last().toolResult("schedule_create"); !strings.Contains(last, "too often") {
		t.Fatalf("third wrong call not refused: %s", last)
	}
}

// A.8: correction rounds come on top of the 24 rounds.
func TestPersonal183CorrectionsDoNotCountAsRounds(t *testing.T) {
	ts, _, model, _ := personalNetFixture(t)
	invalid := personalTextReply("```json\n{\"name\":\"ping\",\"arguments\":{\"host\":\"open\n```")
	model.add(invalid, invalid)
	for i := 0; i < personalAgentRounds; i++ {
		model.add(personalCallReply("plan", fmt.Sprintf(`{"steps":["Schritt %d"]}`, i)))
	}
	model.add(personalTextReply("Fertig geplant."))
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "rounds183", Tool: "chat.ask", Prompt: "Plane etwas Großes."})
	workOne(t, ts.server)
	model.mu.Lock()
	defer model.mu.Unlock()
	// 2 corrections + 24 rounds with tools + 1 final round without.
	if n := len(model.requests); n != 2+personalAgentRounds+1 {
		t.Fatalf("requests=%d", n)
	}
	if len(model.requests[2+personalAgentRounds-1].Tools) == 0 || len(model.requests[2+personalAgentRounds].Tools) != 0 {
		t.Fatal("corrections were counted as rounds")
	}
}

// A.9: valid JSON of a known tool that was not offered never shows.
func TestPersonal183UnofferedCallHidden(t *testing.T) {
	ts, _, model, _ := personalNetFixture(t)
	raw := `{"name":"mail_send","arguments":{"to":["anna@example.org"],"subject":"Hallo","text":"Hi"}}`
	model.add(personalTextReply(raw), personalTextReply(raw), personalTextReply("Ich sende das jetzt: "+raw))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "unoffered183", Tool: "chat.ask", Prompt: "Wie geht es dir?"})
	workOne(t, ts.server)
	got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	if got.Result == nil || strings.Contains(got.Result.Text, "mail_send") || !strings.Contains(got.Result.Text, "Der Agent hat den Befehl nicht ausführen können.") {
		t.Fatalf("answer: %+v", got.Result)
	}
	model.mu.Lock()
	hint := model.requests[1].Messages[len(model.requests[1].Messages)-1].Content
	model.mu.Unlock()
	if !strings.Contains(hint, "mail_send ist in dieser Runde nicht angeboten") {
		t.Fatalf("hint: %q", hint)
	}
}

// I.8: a failed and an empty round are asked again once, at once.
func TestPersonal183ModelRoundRetried(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	model := personalRawModelServer(t, ts, personalShowTools)
	model.fail(http.StatusInternalServerError)
	model.add(personalTextReply("Hallo!"))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "retry183", Tool: "chat.ask", Prompt: "Sag hallo."})
	workOne(t, ts.server)
	if got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil); got.Status != "done" || got.Result == nil || got.Result.Text != "Hallo!" || model.count() != 2 {
		t.Fatalf("failed round not retried: %+v (%d)", got, model.count())
	}
	model.add(personalTextReply(""), personalTextReply("Jetzt."))
	j = personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "retry183b", Tool: "chat.ask", Prompt: "Sag jetzt."})
	workOne(t, ts.server)
	if got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil); got.Status != "done" || got.Result == nil || got.Result.Text != "Jetzt." {
		t.Fatalf("empty round not retried: %+v", got)
	}
	model.fail(http.StatusInternalServerError)
	model.fail(http.StatusInternalServerError)
	j = personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "retry183c", Tool: "chat.ask", Prompt: "Noch einmal."})
	workOne(t, ts.server)
	if got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil); got.Status != "failed" || got.Error != string(errModelFailed) {
		t.Fatalf("second failure: %+v", got)
	}
	// I.6: the failed answer counts too.
	if r := ts.server.personalModelReliability("fixture:latest", time.Now()); r == nil || r.Answers != 3 || r.Failed != 1 {
		t.Fatalf("failed answer not counted: %+v", r)
	}
}

// I.7: the retry after a format error thinks at "low", only where the
// model has levels.
func TestPersonal183RetryThink(t *testing.T) {
	levels := []string{"low", "medium", "high"}
	for _, tc := range []struct {
		think  any
		levels []string
		want   any
	}{
		{"medium", levels, "low"},
		{"high", levels, "low"},
		{"low", levels, "low"},
		{true, nil, true},
		{nil, nil, nil},
		{"medium", []string{"medium", "high"}, "medium"},
	} {
		if got := personalRetryThink(tc.think, tc.levels); got != tc.want {
			t.Errorf("%v %v → %v, want %v", tc.think, tc.levels, got, tc.want)
		}
	}
	ts, _ := personalAgentFixture(t)
	// Its own name: the tuning of a model is cached for an hour.
	model := personalRawModelNamed(t, ts, `{"capabilities":["completion","tools","thinking"],"thinking":{"values":["low","medium","high"]},"model_info":{"general.architecture":"gptoss"}}`, "think-fixture:latest")
	model.add(personalTextReply("```json\n{\"name\":\"ping\",\"arguments\":{\"host\":\"open\n```"), personalTextReply("Erledigt nicht."))
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "think183", Tool: "chat.ask", Prompt: "Bitte example.org anpingen."})
	workOne(t, ts.server)
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.requests) < 2 || model.requests[1]["think"] != "low" || model.requests[0]["think"] == "low" {
		t.Fatalf("think: %v / %v", model.requests[0]["think"], model.requests[len(model.requests)-1]["think"])
	}
}

// Fehler 6: after a change in the answer, an identical read runs again.
func TestPersonal183ReadAfterChangeIsFresh(t *testing.T) {
	ts, _, model, f := personalNetFixture(t)
	model.add(personalCallReply("ping", `{"host":"example.org"}`),
		personalCallReply("calendar_create", `{"title":"Zahnarzt","start":"2026-12-10T10:00","duration":30,"calendar":"Privat"}`),
		personalCallReply("ping", `{"host":"example.org"}`),
		personalCallReply("ping", `{"host":"example.org"}`),
		personalTextReply("Vorbereitet."))
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "fresh183", Tool: "chat.ask", Prompt: "Pinge example.org, trag Zahnarzt ein und pinge noch einmal."})
	workOne(t, ts.server)
	if len(f.pinged) != 2 {
		t.Fatalf("pings: %v (want one before and one after the change)", f.pinged)
	}
}

// I.2: what is always offered fits the window of a small model. Estimate:
// characters of the JSON of the tools plus the prompt, divided by 4 (a
// usual estimate for German and English with JSON; the real tokenizer is
// the model's).
func TestPersonal183CoreSchemaSize(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	u, _ := ts.server.opts.Users.Get("alex")
	caps := map[string]pa.Capability{}
	if err := ts.server.personalTxn(u, false, func(a *personalAccount) error {
		for _, c := range ts.server.personalCaps(u, a) {
			caps[c.ID] = c
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	offered := ts.server.personalOffered(u, caps)
	if offered["schedule_create"] == nil {
		t.Fatal("schedule_create not offered")
	}
	specs := append(personalAgentSpecs(offered, map[string]bool{}, personalAgentCore, true), personalMemorySpec(), personalNotifySpec())
	tools, _ := json.Marshal(specs)
	prompt := ts.server.personalAgentPrompt(u, caps, true, personalPromptExtra{offered: offered, sources: personalSourcesDefault})
	tokens := (len(tools) + len(prompt)) / 4
	t.Logf("core tools %d chars, prompt %d chars, about %d tokens", len(tools), len(prompt), tokens)
	if tokens > 9000 {
		t.Fatalf("core schemas and prompt about %d tokens, more than 9000", tokens)
	}
	desc := offered["schedule_create"].Description
	if n := len([]rune(desc)); n > 200 || strings.Count(desc, "Beispiel:") != 1 {
		t.Fatalf("schedule_create description %d characters: %s", n, desc)
	}
	// I.3: the block of examples, only with tools that are offered.
	// 1.83 (AP G): monitor_rule_create exists now and is offered to the
	// owner, so its example is there as well.
	if !strings.Contains(prompt, "So rufst du Werkzeuge auf") || !strings.Contains(prompt, `schedule_create {"kind":"remind"`) ||
		!strings.Contains(prompt, `monitor_rule_create {"title":"Volume voll","metric":"disk_used"`) {
		t.Fatalf("examples: %s", prompt)
	}
	if !strings.Contains(prompt, "Ohne Werkzeug-Aufruf kündigst du nie eine Änderung an") {
		t.Fatal("rule against announcing without a call missing")
	}
}

// I.1: a model without tools gets no scheduler tools; an Ollama that lists
// no capabilities is treated as before.
func TestPersonal183NoToolModelNoScheduler(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	model := personalRawModelServer(t, ts, `{"capabilities":["completion"],"model_info":{"general.architecture":"llama"}}`)
	model.add(personalTextReply("Ok."))
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "notools183", Tool: "chat.ask", Prompt: "Erinnere mich um 20:25 an Backups."})
	workOne(t, ts.server)
	offers := func(i int) string {
		model.mu.Lock()
		defer model.mu.Unlock()
		data, _ := json.Marshal(model.requests[i]["tools"])
		return string(data)
	}
	if strings.Contains(offers(0), `"name":"schedule_`) {
		t.Fatalf("scheduler offered to a model without tools: %s", offers(0))
	}
	ts2, _ := personalAgentFixture(t)
	old := personalRawModelServer(t, ts2, `{"model_info":{"general.architecture":"llama"}}`)
	old.add(personalTextReply("Ok."))
	personalHTTP[pa.Job](t, ts2, ts2.client, "POST", "/jobs", pa.Request{RequestID: "oldollama183", Tool: "chat.ask", Prompt: "Erinnere mich um 20:25 an Backups."})
	workOne(t, ts2.server)
	old.mu.Lock()
	data, _ := json.Marshal(old.requests[0]["tools"])
	old.mu.Unlock()
	if !strings.Contains(string(data), "schedule_create") {
		t.Fatal("an Ollama without the capabilities field lost the scheduler")
	}
	known, capable := personalToolSupport(agent.ModelInfo{Capabilities: []string{}})
	if known || capable {
		t.Fatal("empty capabilities taken as proof")
	}
}

// I.1: scheduled runs: old Ollama runs, a weak self-test pauses until the
// person confirms; the self-test is stored on the volume and uses the
// chat's own window.
func TestPersonal183UnattendedAndSelfTest(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	model := personalRawModelServer(t, ts, `{"model_info":{"general.architecture":"llama","llama.context_length":16384}}`)
	task := personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks", map[string]any{
		"title": "Hintergrund", "prompt": "Lokaler Test.", "repeat": map[string]any{"kind": "event"}, "on": []string{"backup"},
	})
	run := func() pa.RunRecord {
		personalHTTP[pa.Job](t, ts, ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
		workOne(t, ts.server)
		return personalHTTP[[]pa.RunRecord](t, ts, ts.client, "GET", "/tasks/"+task.ID+"/runs", nil)[0]
	}
	if got := run(); got.Status != "done" {
		t.Fatalf("old Ollama without capabilities paused: %+v", got)
	}
	// A weak self-test (1 of 3).
	model.mu.Lock()
	model.show = personalShowTools
	model.mu.Unlock()
	ts.server.personal.modelHealthMu.Lock()
	clear(ts.server.personal.modelHealth)
	ts.server.personal.modelHealthMu.Unlock()
	model.add(personalCallReply("fixture_reminder", `{"time":"20:25"}`), personalTextReply("nein"), personalTextReply("nein"))
	health := personalHTTP[personalModelHealthStatus](t, ts, ts.client, "POST", "/model-health/selftest", nil)
	if health.SelfTest == nil || health.SelfTest.Passed != 1 || !health.Weak || health.UnattendedConfirmed {
		t.Fatalf("self-test: %+v", health)
	}
	model.mu.Lock()
	chatCtx := model.requests[0]["options"]
	testCtx := model.requests[len(model.requests)-1]["options"]
	model.mu.Unlock()
	if fmt.Sprint(chatCtx) != fmt.Sprint(testCtx) {
		t.Fatalf("self-test loads another window: chat %v, test %v", chatCtx, testCtx)
	}
	// Stored on the volume: a fresh RAM finds it again.
	ts.server.personal.modelHealthMu.Lock()
	ts.server.personal.modelTests = nil
	ts.server.personal.modelHealthMu.Unlock()
	if got := ts.server.personalModelSelfTest("fixture:latest"); got == nil || got.Passed != 1 {
		t.Fatalf("self-test not stored: %+v", got)
	}
	if got := run(); got.Status != "failed" || got.Error != string(errModelUnconfirmed) {
		t.Fatalf("weak model ran unattended: %+v", got)
	}
	personalHTTP[map[string]bool](t, ts, ts.client, "PUT", "/model-health/unattended", map[string]bool{"confirmed": true})
	if got := run(); got.Status != "done" {
		t.Fatalf("confirmed model did not run: %+v", got)
	}
	if h := personalHTTP[personalModelHealthStatus](t, ts, ts.client, "GET", "/model-health", nil); !h.UnattendedConfirmed || !h.Weak {
		t.Fatalf("switch not shown: %+v", h)
	}
}

// I.6: counts per model in RAM, written once a day and on stop, shown for
// seven days.
func TestPersonal183ModelMetrics(t *testing.T) {
	ts, _, model, _ := personalNetFixture(t)
	model.add(personalTextReply(`{"name":"ping","arguments":{"host":"example.org"}}`), personalTextReply("Erreichbar."))
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "metrics183", Tool: "chat.ask", Prompt: "Pinge example.org."})
	workOne(t, ts.server)
	model.add(personalTextReply("Wird gleich eingetragen."), personalTextReply("Wird gleich eingetragen."), personalTextReply("Wird gleich eingetragen."))
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "metrics183b", Tool: "chat.ask", Prompt: "Lege eine Aufgabe Steuer an."})
	workOne(t, ts.server)
	h := personalHTTP[personalModelHealthStatus](t, ts, ts.client, "GET", "/model-health", nil)
	r := h.Reliability
	if r == nil || r.Answers != 2 || r.Text != 1 || r.NoTool != 1 || r.Corrections != 2 || r.Rounds < 4 {
		t.Fatalf("live counts: %+v", r)
	}
	// Nothing is written during the day.
	var stored personalModelMetricsStore
	if err := ts.server.personalReadVolumeJSON(personalModelMetricsFile, &stored); err != nil || len(stored.Models) != 0 {
		t.Fatalf("written early: %+v %v", stored, err)
	}
	if err := ts.server.personalModelMetricsFlush(time.Now(), true); err != nil {
		t.Fatal(err)
	}
	if err := ts.server.personalReadVolumeJSON(personalModelMetricsFile, &stored); err != nil || len(stored.Models["fixture:latest"]) != 1 {
		t.Fatalf("not written on stop: %+v %v", stored, err)
	}
	if again := personalHTTP[personalModelHealthStatus](t, ts, ts.client, "GET", "/model-health", nil).Reliability; again == nil || again.Answers != 2 {
		t.Fatalf("after the flush: %+v", again)
	}
	// A new day writes the old one by itself.
	ts.server.personalModelRecord("other:1b", &personalTurnState{rounds: []int{10}}, time.Now().AddDate(0, 0, -1))
	if err := ts.server.personalModelMetricsFlush(time.Now(), false); err != nil {
		t.Fatal(err)
	}
	if err := ts.server.personalReadVolumeJSON(personalModelMetricsFile, &stored); err != nil || len(stored.Models["other:1b"]) != 1 {
		t.Fatalf("yesterday not written: %+v %v", stored, err)
	}
}
