package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Home Assistant's question goes to the Kyce the administrator chose, with
// the proxy's secret; without a choice the facade answers as before.
func TestKyceAssist(t *testing.T) {
	var got struct{ Text, From, Auth string }
	inst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != kyceAssistPath || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var in struct{ Text, From string }
		json.NewDecoder(r.Body).Decode(&in)
		got.Text, got.From, got.Auth = in.Text, in.From, r.Header.Get("Authorization")
		writeJSON(w, http.StatusOK, map[string]string{"text": "Das **Licht** ist an."})
	}))
	defer inst.Close()
	fake := &fakeKyce{installed: map[string]string{"alex": ""}, endpoint: inst.URL}
	ts := newTestServerWith(t, func(o *Options) { o.KyceManage = fake })
	ts.setup()
	s := ts.server
	if _, ok := s.kyceAssist(context.Background(), "Ist das Licht an?"); ok {
		t.Fatal("answered without a chosen account")
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/settings", map[string]any{"assist": "niemand"}); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown account: %d %s", res.StatusCode, b)
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/settings", map[string]any{"assist": "alex"}); res.StatusCode != 200 {
		t.Fatalf("choose: %d %s", res.StatusCode, b)
	}
	answer, ok := s.kyceAssist(context.Background(), "Ist das Licht an?")
	if !ok || answer != "Das Licht ist an." || got.Text != "Ist das Licht an?" || got.From != "homeassistant" || got.Auth != "Bearer proxy-secret" {
		t.Fatalf("answer %q %v, sent %+v", answer, ok, got)
	}
	// Choosing the models alone keeps the choice.
	if res, _ := ts.request("PUT", "/api/v1/kyce-app/settings", map[string]any{"models": s.kyceApp().Models}); res.StatusCode != 200 || s.kyceApp().Assist != "alex" {
		t.Fatalf("assist lost: %d %q", res.StatusCode, s.kyceApp().Assist)
	}
	// Stopped: said in words, not the old agent.
	fake.installed["alex"] = "person"
	if answer, ok := s.kyceAssist(context.Background(), "Ist das Licht an?"); !ok || answer != "Kyce für Home Assistant läuft gerade nicht." {
		t.Fatalf("stopped: %q %v", answer, ok)
	}
}
