package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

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
