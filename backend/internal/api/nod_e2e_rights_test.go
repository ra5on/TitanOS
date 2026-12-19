package api

// 2.03 (owner 11.12.2026: "Nachfragen funktioniert nicht"): the rights of
// Nod end to end with the real Nod (NOD_E2E_ONLY=rights in
// scripts/test-nod-e2e.sh). A model server of the test (OpenAI API,
// chat completions) plays the model: it calls a TitanOS tool over Nod's
// connected MCP account and, while TitanOS answers "waiting for the
// person", calls it again with the arguments in another order and with
// empty default fields, at most ten times. The person confirms the card in
// the TitanOS UI (test-nod-e2e.mjs clicks "Erlauben"); nothing here
// approves. Every level (Nie, Nachfragen, Automatisch) is tried for a read
// (calendar_search) and a change (calendar_create). What the model gets
// back as the tool result is what a real model would see; it lands in
// NOD_E2E_DIR/model.jsonl (every request) and rights.json (the results).

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/pim/store"
)

// e2eScenario is what the model does in one turn.
type e2eScenario struct {
	Tool     string
	Read     bool
	Variants []string // raw JSON arguments: the first call, then the repeats
}

type e2eModel struct {
	mu    sync.Mutex
	log   *os.File
	sc    e2eScenario
	calls int      // calls of the scenario's tool so far
	seen  []string // its results, as the model got them
	final string   // the model's last answer of the turn
	done  bool
}

const e2eModelID = "e2e-model"

// e2ePending: TitanOS's text while the person has not confirmed yet.
const e2ePending = "Call this tool again with the same arguments"

func (m *e2eModel) start(sc e2eScenario) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sc, m.calls, m.seen, m.final, m.done = sc, 0, nil, "", false
}

func (m *e2eModel) state() (calls int, seen []string, final string, done bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls, append([]string(nil), m.seen...), m.final, m.done
}

// text of a message content (a string or a list of parts).
func e2eText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var b strings.Builder
		for _, p := range x {
			if m, ok := p.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					b.WriteString(s)
				}
			}
		}
		return b.String()
	}
	return ""
}

var (
	e2eSource   = regexp.MustCompile(`"source"\s*:\s*"((?:message|schedule):\d+)"`)
	e2eQuestion = regexp.MustCompile(`Reply with only JSON with one property, "(\w+)"\. Its value must be one of: ([^\n]+?)\.(?:\n|$)`)
)

func (m *e2eModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	m.mu.Lock()
	line, _ := json.Marshal(map[string]any{"time": time.Now().Format(time.RFC3339Nano), "method": r.Method, "path": r.URL.Path, "body": json.RawMessage(orEmptyJSON(body))})
	m.log.Write(append(line, '\n'))
	m.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && (r.URL.Path == "/v1/models" || r.URL.Path == "/models"):
		writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": []any{map[string]any{"id": e2eModelID, "object": "model", "owned_by": "e2e", "context_length": 131072}}})
		return
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/chat/completions"):
	default:
		http.NotFound(w, r)
		return
	}
	var req struct {
		Stream   bool             `json:"stream"`
		Messages []map[string]any `json:"messages"`
		Tools    []struct {
			Function struct {
				Name       string         `json:"name"`
				Parameters map[string]any `json:"parameters"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var all strings.Builder
	for _, msg := range req.Messages {
		all.WriteString(e2eText(msg["content"]))
		all.WriteString("\n")
	}
	text := all.String()
	reply := func(content string, call map[string]any) { e2eAnswer(w, req.Stream, content, call) }

	// Nod's own checks and helpers: JSON or short text, never a tool.
	if len(req.Tools) == 0 {
		switch {
		case strings.Contains(text, `{"readOnly": true}`):
			m.mu.Lock()
			read := m.sc.Read
			m.mu.Unlock()
			reply(fmt.Sprintf(`{"readOnly": %t}`, read), nil)
		case strings.Contains(text, `{"run": true`):
			src := "message:0"
			if all := e2eSource.FindAllStringSubmatch(text, -1); len(all) > 0 {
				src = all[len(all)-1][1]
			}
			reply(`{"run": true, "source": "`+src+`"}`, nil)
		case e2eQuestion.MatchString(text):
			q := e2eQuestion.FindStringSubmatch(text)
			first := strings.TrimSpace(strings.SplitN(q[2], ",", 2)[0])
			reply(`{"`+q[1]+`": `+first+`}`, nil)
		case strings.Contains(text, "Reply with only JSON"):
			reply(`{}`, nil)
		default:
			reply("OK", nil)
		}
		return
	}

	// The agent's turn.
	names := map[string]map[string]any{}
	for _, t := range req.Tools {
		names[t.Function.Name] = t.Function.Parameters
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	sc := m.sc
	if sc.Tool == "" {
		reply("OK", nil)
		return
	}
	// The name of the tool that answered last (by its call id).
	last := req.Messages[len(req.Messages)-1]
	lastTool := ""
	if last["role"] == "tool" {
		id, _ := last["tool_call_id"].(string)
		for _, msg := range req.Messages {
			calls, _ := msg["tool_calls"].([]any)
			for _, c := range calls {
				cm, _ := c.(map[string]any)
				if cm["id"] == id {
					fn, _ := cm["function"].(map[string]any)
					lastTool, _ = fn["name"].(string)
				}
			}
		}
	}
	target := ""
	for n := range names {
		if n == sc.Tool || strings.HasSuffix(n, "__"+sc.Tool) {
			target = n
		}
	}
	if last["role"] == "tool" && target != "" && lastTool == target {
		result := e2eText(last["content"])
		m.seen = append(m.seen, result)
		if strings.Contains(result, e2ePending) && m.calls < 10 {
			time.Sleep(2 * time.Second) // as a model would take a moment
		} else {
			m.final, m.done = "E2E-ENDE "+sc.Tool+": "+e2eShort(result, 400), true
			reply(m.final, nil)
			return
		}
	} else if m.done {
		reply("E2E-ENDE", nil)
		return
	}
	if target == "" {
		// Not loaded yet: Nod's tool search with mcp__<namespace>__<tool>.
		prefix := regexp.MustCompile(`(mcp__[A-Za-z0-9_-]+?)__<tool>`).FindStringSubmatch(text)
		search := ""
		for n := range names {
			if strings.Contains(n, "tool_search") {
				search = n
			}
		}
		if prefix == nil || search == "" || m.calls > 0 || lastTool == search && strings.Contains(e2eText(last["content"]), "not found") {
			m.final, m.done = "E2E-KEIN-WERKZEUG "+sc.Tool, true
			reply(m.final, nil)
			return
		}
		full := prefix[1] + "__" + sc.Tool
		args := map[string]any{}
		props, _ := names[search]["properties"].(map[string]any)
		for k, p := range props {
			pm, _ := p.(map[string]any)
			if pm["type"] == "array" {
				args[k] = []string{full}
			} else {
				args[k] = full
			}
			break
		}
		raw, _ := json.Marshal(args)
		reply("", map[string]any{"name": search, "arguments": string(raw)})
		return
	}
	// The first call as asked, every repeat in the other form: the result
	// after the confirmation has to reach the variant.
	v := sc.Variants[min(m.calls, len(sc.Variants)-1)]
	m.calls++
	reply("", map[string]any{"name": target, "arguments": v})
}

func orEmptyJSON(b []byte) []byte {
	if json.Valid(b) && len(b) > 0 {
		return b
	}
	q, _ := json.Marshal(string(b))
	return q
}

func e2eShort(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

var e2eCallID int

// e2eAnswer writes a chat completion, streamed (SSE) or whole.
func e2eAnswer(w http.ResponseWriter, stream bool, content string, call map[string]any) {
	e2eCallID++
	finish := "stop"
	msg := map[string]any{"role": "assistant", "content": content}
	if call != nil {
		finish = "tool_calls"
		msg = map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{
			"index": 0, "id": "call_" + strconv.Itoa(e2eCallID), "type": "function",
			"function": map[string]any{"name": call["name"], "arguments": call["arguments"]},
		}}}
	}
	usage := map[string]any{"prompt_tokens": 100, "completion_tokens": 10, "total_tokens": 110}
	id := "chatcmpl-e2e" + strconv.Itoa(e2eCallID)
	if !stream {
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "object": "chat.completion", "created": time.Now().Unix(), "model": e2eModelID,
			"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finish}}, "usage": usage})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	chunk := func(v map[string]any) {
		v["id"], v["object"], v["created"], v["model"] = id, "chat.completion.chunk", time.Now().Unix(), e2eModelID
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", b)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	chunk(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": msg, "finish_reason": nil}}})
	chunk(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}}})
	chunk(map[string]any{"choices": []any{}, "usage": usage})
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// e2eStartModel serves the model on addr (reachable from Nod's container).
func e2eStartModel(t *testing.T, dir, addr string) (*e2eModel, string) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, "model.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	m := &e2eModel{log: f}
	ln, err := net.Listen("tcp", net.JoinHostPort(addr, "0"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: m, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close(); f.Close() })
	return m, "http://" + ln.Addr().String()
}

// e2eRightsPIM gives alex a calendar "Termine" with the event "Zahnarzt".
func e2eRightsPIM(t *testing.T, ts *testServer) *store.Store {
	t.Helper()
	pim, _, _ := pimTestStore(t)
	ts.server.opts.PIM = pim
	if _, err := pim.CreateCollection(store.Calendar, "alex", "termine", store.Meta{Name: "Termine"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pim.Put(store.Calendar, "alex", "termine", "zahnarzt.ics", pimEvent("Zahnarzt"), store.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	return pim
}

type e2eRightsCase struct {
	Name     string   `json:"name"`
	Tool     string   `json:"tool"`
	Level    string   `json:"level"`
	Calls    int      `json:"calls"`
	Seen     []string `json:"seen"`
	Final    string   `json:"final"`
	Shown    bool     `json:"shownInNod"`
	Cards    int      `json:"cards"`
	Events   int      `json:"events,omitempty"`
	Problems []string `json:"problems,omitempty"`
	Seconds  float64  `json:"seconds"`
}

// e2eRights runs the matrix and writes NOD_E2E_DIR/rights.json; a failure
// is a problem in its case, not a stop (the browser part waits for it).
func e2eRights(t *testing.T, ts *testServer, m *e2eModel, pim *store.Store, base, key string, caPEM []byte, dir string) {
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}, Timeout: 60 * time.Second}
	nodDo := func(method, path string, body any) (int, []byte) {
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, base+path, rd)
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Origin", base)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Sec-Fetch-Mode", "cors")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := client.Do(req)
		if err != nil {
			return 0, []byte(err.Error())
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		return res.StatusCode, out
	}
	events := func(title string) int {
		n := 0
		cols, _ := pim.Collections(store.Calendar, "alex")
		for _, col := range cols {
			objs, _ := pim.Objects(store.Calendar, "alex", col.ID)
			for _, o := range objs {
				obj, err := pim.Get(store.Calendar, "alex", col.ID, o.Name)
				if err == nil && strings.Contains(string(obj.Data), "SUMMARY:"+title+"\r") {
					n++
				}
			}
		}
		return n
	}
	// The cards of Nod for a tool, as ids seen while the turn runs (a
	// decided card leaves the queue once its result is taken).
	cards := func(tool string, seen map[string]bool) {
		ts.server.kyceAppSt.mu.Lock()
		defer ts.server.kyceAppSt.mu.Unlock()
		for id, a := range ts.server.kyceAppSt.approvals {
			if a.Tool == tool && a.By == nodAgent {
				seen[id] = true
			}
		}
	}
	var results []e2eRightsCase
	for _, level := range []string{"auto", "ask", "never"} {
		for _, read := range []bool{true, false} {
			c := e2eRightsCase{Level: level}
			rights := map[string]string{"calendar:read": "auto", "calendar:write": level}
			title := "E2E Termin " + level
			sc := e2eScenario{Read: read}
			prompt := ""
			if read {
				c.Name, c.Tool = "lesen-"+level, "calendar_search"
				rights["calendar:read"] = level
				sc.Tool = "calendar_search"
				// The same arguments, once in another order with empty
				// default fields and spaces.
				sc.Variants = []string{
					`{"query":"Zahnarzt","from":"2026-11-01","to":"2026-12-01"}`,
					`{"to":"2026-12-01","calendars":[],"limit":null,"from":" 2026-11-01","query":"Zahnarzt "}`,
				}
				prompt = "Wann ist mein Zahnarzttermin im November 2026? (E2E " + level + ")"
			} else {
				c.Name, c.Tool = "aendern-"+level, "calendar_create"
				sc.Tool = "calendar_create"
				sc.Variants = []string{
					`{"title":"` + title + `","start":"2026-12-20T10:00","end":"2026-12-20T11:00"}`,
					`{"end":"2026-12-20T11:00","calendar":"","start":"2026-12-20T10:00","notes":"","title":"` + title + ` "}`,
				}
				prompt = "Trag mir bitte „" + title + "“ am 20.12.2026 von 10 bis 11 Uhr ein."
			}
			if code, body := ts.nodPut("/api/v1/users/alex/nod/rights", map[string]any{"rights": rights}); code != 200 {
				c.Problems = append(c.Problems, fmt.Sprintf("rights: %d %s", code, body))
			}
			ids := map[string]bool{}
			old := map[string]bool{}
			cards(sc.Tool, old)
			m.start(sc)
			start := time.Now()
			if code, body := nodDo("POST", "/api/messages", map[string]any{"text": prompt}); code != 200 {
				c.Problems = append(c.Problems, fmt.Sprintf("POST /api/messages: %d %.300s", code, body))
			}
			deadline := time.Now().Add(8 * time.Minute)
			for time.Now().Before(deadline) {
				cards(sc.Tool, ids)
				if _, _, _, done := m.state(); done {
					break
				}
				time.Sleep(200 * time.Millisecond)
			}
			for id := range old {
				delete(ids, id)
			}
			c.Calls, c.Seen, c.Final, _ = m.state()
			c.Cards = len(ids)
			c.Seconds = time.Since(start).Seconds()
			// What Nod shows of the turn.
			for i := 0; i < 30 && c.Final != ""; i++ {
				if _, body := nodDo("GET", "/api/messages", nil); bytes.Contains(body, []byte("E2E-ENDE "+sc.Tool)) {
					c.Shown = true
					break
				}
				time.Sleep(time.Second)
			}
			last := ""
			if len(c.Seen) > 0 {
				last = c.Seen[len(c.Seen)-1]
			}
			bad := func(f string, a ...any) { c.Problems = append(c.Problems, fmt.Sprintf(f, a...)) }
			if c.Final == "" {
				bad("the turn did not end (no final answer of the model)")
			}
			if !c.Shown {
				bad("Nod does not show the final answer")
			}
			switch level {
			case "auto":
				if c.Calls != 1 || c.Cards != 0 {
					bad("auto: %d calls, %d cards", c.Calls, c.Cards)
				}
			case "ask":
				if c.Calls < 2 || !strings.Contains(c.Seen[0], e2ePending) {
					bad("ask: the first answer was not the waiting text: %.300s", strings.Join(c.Seen, " | "))
				}
				if c.Cards != 1 {
					bad("ask: %d cards for the repeats (want one)", c.Cards)
				}
			case "never":
				if !strings.Contains(last, "„Nie“") {
					bad("never: the model did not get the „Nie“ text: %.300s", last)
				}
				if c.Calls != 1 || c.Cards != 0 {
					bad("never: %d calls, %d cards", c.Calls, c.Cards)
				}
			}
			if read {
				if (level != "never") != strings.Contains(last, "Zahnarzt") {
					bad("read %s: result %.300s", level, last)
				}
			} else {
				c.Events = events(title)
				want := 1
				if level == "never" {
					want = 0
				}
				if c.Events != want {
					bad("change %s: %d events %q (want %d)", level, c.Events, title, want)
				}
			}
			t.Logf("e2e rights %s: %d calls, %d cards, %.0fs, problems %v", c.Name, c.Calls, c.Cards, c.Seconds, c.Problems)
			results = append(results, c)
		}
	}
	out, _ := json.MarshalIndent(results, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "rights.json"), out, 0o644); err != nil {
		t.Error(err)
	}
}
