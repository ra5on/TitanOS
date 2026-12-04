package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/agent"
)

func TestPersonalModelHealthFixture(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	var chats atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"fixture:latest"}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities":["completion","tools"],"model_info":{"general.architecture":"llama","llama.context_length":16384}}`)
		case "/api/chat":
			chats.Add(1)
			var msg personalModelRequest
			if err := json.NewDecoder(r.Body).Decode(&msg); err != nil || len(msg.Tools) != 1 || len(msg.Messages) != 2 {
				t.Errorf("not a synthetic single-tool test: %v", err)
				http.Error(w, "bad fixture", 400)
				return
			}
			tool := msg.Tools[0].Function.Name
			replies := map[string]string{
				"fixture_reminder": personalCallReply("fixture_reminder", `{"time":"20:25"}`),
				"fixture_weather":  personalTextReply(`{"action":"fixture_weather","params":{"city":"Berlin"}}`),
				"fixture_schedule": personalCallReply("fixture_schedule", `{"time":"09:00"}`),
			}
			if reply := replies[tool]; reply != "" {
				fmt.Fprintln(w, reply)
			} else {
				t.Errorf("unexpected tool %q", tool)
				http.Error(w, "bad tool", 400)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fake.Close)
	ts.server.personal.localModel, _ = agent.NewOllama(fake.URL)
	got := personalHTTP[personalModelHealthStatus](t, ts, ts.client, "GET", "/model-health", nil)
	if got.State != "ready" || !got.ToolCapable || got.ContextLength != 16384 || got.SelfTest != nil || chats.Load() != 0 {
		t.Fatalf("unexpected metadata: %+v", got)
	}
	got = personalHTTP[personalModelHealthStatus](t, ts, ts.client, "POST", "/model-health/selftest", nil)
	if got.SelfTest == nil || got.SelfTest.Passed != 2 || got.SelfTest.Total != 3 || chats.Load() != 3 {
		t.Fatalf("unexpected test: %+v (%d calls)", got.SelfTest, chats.Load())
	}
	got = personalHTTP[personalModelHealthStatus](t, ts, ts.client, "GET", "/model-health", nil)
	if got.SelfTest == nil || got.SelfTest.Passed != 2 || chats.Load() != 3 {
		t.Fatalf("missing saved result or duplicate self-test: %+v", got)
	}
}

func TestPersonalModelHealthRejectsModelsWithoutTools(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"fixture:latest"}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities":["completion"],"model_info":{"general.architecture":"llama"}}`)
		default:
			t.Errorf("unexpected interaction %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fake.Close)
	ts.server.personal.localModel, _ = agent.NewOllama(fake.URL)
	got := personalHTTP[personalModelHealthStatus](t, ts, ts.client, "GET", "/model-health", nil)
	if got.State != "ready" || got.ToolCapable {
		t.Fatalf("unexpected metadata: %+v", got)
	}
	res, body := ts.request("POST", "/api/v1/personal-agent/model-health/selftest", nil)
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("status=%d body=%s", res.StatusCode, body)
	}
}
