package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// scripted answers /api/chat from a function of the request, so a test can
// fail rounds or answer by what it was asked.
type scripted struct {
	mu   sync.Mutex
	got  []map[string]any
	next func(n int, body map[string]any) (status int, messages []string)
}

func (s *scripted) serve(t *testing.T) *Ollama {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		s.got = append(s.got, body)
		n := len(s.got) - 1
		s.mu.Unlock()
		status, msgs := s.next(n, body)
		if status != http.StatusOK {
			// An error text can come as the only message.
			text := http.StatusText(status)
			if len(msgs) == 1 {
				text = msgs[0]
			}
			b, _ := json.Marshal(map[string]string{"error": text})
			w.WriteHeader(status)
			w.Write(b)
			return
		}
		for _, m := range msgs {
			w.Write([]byte(`{"message":` + m + `,"done":false}` + "\n"))
		}
		w.Write([]byte(`{"message":{"role":"assistant","content":""},"done":true,"prompt_eval_count":100,"eval_count":5}` + "\n"))
	}))
	t.Cleanup(srv.Close)
	o, err := NewOllama(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func answer(text string) string {
	b, _ := json.Marshal(map[string]string{"role": "assistant", "content": text})
	return string(b)
}

func systemOf(body map[string]any) string {
	msgs := body["messages"].([]any)
	return msgs[0].(map[string]any)["content"].(string)
}

func toolNames(body map[string]any) []string {
	var out []string
	list, _ := body["tools"].([]any)
	for _, t := range list {
		out = append(out, t.(map[string]any)["function"].(map[string]any)["name"].(string))
	}
	return out
}

// kindTools: many tools in areas; "make" changes, "see" reads.
type kindTools struct {
	mu  sync.Mutex
	ran []string
}

func (k *kindTools) Specs(*Chat) []ToolSpec {
	var out []ToolSpec
	add := func(name, area, kind string) {
		var s ToolSpec
		s.Type = "function"
		s.Function.Name = name
		s.Area, s.Kind = area, kind
		out = append(out, s)
	}
	add("see", "files", KindRead)
	add("make", "files", KindChange)
	for i := 0; i < 40; i++ {
		add(fmt.Sprintf("docker_%d", i), "docker", KindRead)
	}
	return out
}

func (k *kindTools) Prepare(_ context.Context, _ *Chat, name string, args json.RawMessage) (Prepared, error) {
	switch {
	case name == "see":
		return Prepared{Tool: name, Args: args, Mode: ModeAllow, Kind: KindRead, Area: "files"}, nil
	case name == "make":
		return Prepared{Tool: name, Args: args, Mode: ModeAllow, Kind: KindChange, Area: "files"}, nil
	case strings.HasPrefix(name, "docker_"):
		return Prepared{Tool: name, Args: args, Mode: ModeAllow, Kind: KindRead, Area: "docker"}, nil
	}
	return Prepared{}, errors.New("unknown tool " + name)
}

func (k *kindTools) Execute(_ context.Context, _ *Chat, p Prepared) (Outcome, error) {
	k.mu.Lock()
	k.ran = append(k.ran, p.Tool)
	k.mu.Unlock()
	return Outcome{Text: "ok " + p.Tool}, nil
}

// An Ollama that streams without end is cut off instead of filling the
// memory of titand.
func TestChatAnswerIsBounded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		line := []byte(`{"message":{"role":"assistant","content":"` + strings.Repeat("x", 64<<10) + `"},"done":false}` + "\n")
		for i := 0; i < (MaxAnswerBytes>>16)+4; i++ {
			if _, err := w.Write(line); err != nil {
				return
			}
		}
		w.Write([]byte(`{"message":{"role":"assistant","content":""},"done":true}` + "\n"))
	}))
	defer srv.Close()
	o, err := NewOllama(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := o.Chat(context.Background(), ChatRequest{Model: "m"}, nil); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("err = %v", err)
	}
	calls := []string{}
	for i := 0; i < MaxToolCalls+1; i++ {
		calls = append(calls, `{"function":{"name":"look","arguments":{}}}`)
	}
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"message":{"role":"assistant","content":"","tool_calls":[` + strings.Join(calls, ",") + `]},"done":true}` + "\n"))
	}))
	defer srv2.Close()
	o2, _ := NewOllama(srv2.URL)
	if _, _, err := o2.Chat(context.Background(), ChatRequest{Model: "m"}, nil); err == nil {
		t.Fatal("too many tool calls accepted")
	}
}

// bigTools answers every call with a long text.
type bigTools struct {
	kindTools
	text string
}

func (b *bigTools) Execute(_ context.Context, _ *Chat, p Prepared) (Outcome, error) {
	return Outcome{Text: b.text}, nil
}
