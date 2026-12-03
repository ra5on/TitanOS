package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.77: an account answers with its provider and the tools only after an
// administrator allowed it and the account switched it on.
func TestPersonalCloudTools(t *testing.T) {
	ts := personalFixture(t)
	var asked map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer sk-test" {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &asked)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hallo aus der Cloud.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	old := personalOpenAIBase
	personalOpenAIBase = srv.URL + "/v1"
	t.Cleanup(func() { personalOpenAIBase = old })

	model := func(body map[string]any) (int, map[string]any) {
		res, data := ts.request("PUT", "/api/v1/personal-agent/model", body)
		var out map[string]any
		json.Unmarshal(data, &out)
		return res.StatusCode, out
	}
	personalHTTP[map[string]any](t, ts, ts.client, "PUT", "/limits/alex", map[string]any{"rights": map[string]string{"chat.cloud": "ask"}})
	if code, _ := model(map[string]any{"cloud": "gpt-test", "key": "sk-test", "tools": true}); code != http.StatusForbidden {
		t.Fatalf("tools without the administrator: %d", code)
	}
	if res, body := ts.request("PUT", "/api/v1/personal-agent/cloud-tools", map[string]any{"accounts": []string{"niemand"}}); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown account: %d %s", res.StatusCode, body)
	}
	if res, body := ts.request("PUT", "/api/v1/personal-agent/cloud-tools", map[string]any{"accounts": []string{"alex"}}); res.StatusCode != http.StatusOK || !strings.Contains(string(body), "alex") {
		t.Fatalf("allow: %d %s", res.StatusCode, body)
	}
	code, out := model(map[string]any{"cloud": "gpt-test", "key": "sk-test", "tools": true})
	if code != http.StatusOK || out["tools"] != true || out["toolsAllowed"] != true || out["provider"] != "openai" {
		t.Fatalf("switch on: %d %v", code, out)
	}
	owner, _ := ts.users.Get("alex")
	ask := func(id string) pa.Request {
		req := pa.Request{Tool: "chat.ask", Prompt: "Hallo", RequestID: id}
		if err := ts.server.personalTxn(owner, true, func(a *personalAccount) error {
			j, err := ts.server.personalEnqueue(owner, a, req, []string{"chat.ask"}, false)
			req = j.Request
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return req
	}
	preview, err := ts.server.personalAgentAnswer(t.Context(), owner, ask("cloud-1"))
	if err != nil || preview.Text != "Hallo aus der Cloud." {
		t.Fatalf("answer: %v %+v", err, preview)
	}
	if asked["model"] != "gpt-test" || asked["tools"] == nil {
		t.Fatalf("the provider got no tools: %v", asked["tools"] != nil)
	}
	if !strings.Contains(string(preview.Data), "OpenAI") {
		t.Fatalf("details name no provider: %s", preview.Data)
	}
	// Taken back by the administrator: the local model again (none here).
	ts.request("PUT", "/api/v1/personal-agent/cloud-tools", map[string]any{"accounts": []string{}})
	asked = nil
	if _, err := ts.server.personalAgentAnswer(t.Context(), owner, ask("cloud-2")); err == nil || asked != nil {
		t.Fatalf("still the cloud after the administrator took it back: %v", err)
	}
	// An ordinary account cannot allow itself.
	ts.users.Create("gast", testPassword, auth.RoleUser)
	guest := ts.newClient()
	ts.do(guest, "POST", "/api/v1/login", credentials{Name: "gast", Password: testPassword})
	if res, _ := ts.do(guest, "PUT", "/api/v1/personal-agent/cloud-tools", map[string]any{"accounts": []string{"gast"}}); res.StatusCode != http.StatusForbidden {
		t.Fatalf("a user allowed itself: %d", res.StatusCode)
	}
}
