package nod

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakeOllama answers like Ollama 0.13 for gpt-oss:20b.
func fakeOllama(t *testing.T, tools bool, numCtx, loaded int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version":"0.13.0"}`)
		case "/api/show":
			var in struct{ Model string }
			json.NewDecoder(r.Body).Decode(&in)
			if in.Model != "gpt-oss:20b" {
				http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
				return
			}
			caps := []string{"completion"}
			if tools {
				caps = append(caps, "tools", "thinking")
			}
			params := "temperature 1"
			if numCtx > 0 {
				params += "\nnum_ctx " + itoa(numCtx)
			}
			json.NewEncoder(w).Encode(map[string]any{"capabilities": caps, "parameters": params,
				"model_info": map[string]any{"gptoss.context_length": 131072, "general.architecture": "gptoss"}})
		case "/api/ps":
			models := []map[string]any{}
			if loaded > 0 {
				models = append(models, map[string]any{"name": "gpt-oss:20b", "model": "gpt-oss:20b", "context_length": loaded})
			}
			json.NewEncoder(w).Encode(map[string]any{"models": models})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}


func TestCheckModel(t *testing.T) {
	ctx := t.Context()
	srv := fakeOllama(t, true, 0, 0)
	base, err := OllamaBase(srv.URL + "/v1/")
	if err != nil || base != srv.URL {
		t.Fatalf("base %q %v", base, err)
	}
	c := CheckModel(ctx, nil, base, "gpt-oss:20b")
	if !c.Reached || !c.Ollama || !c.Found || c.Tools == nil || !*c.Tools || c.ContextMax != 131072 || c.Enough != nil {
		t.Errorf("unknown served context: %+v", c)
	}
	if c := CheckModel(ctx, nil, base, "llama3:8b"); !c.Ollama || c.Found {
		t.Errorf("missing model: %+v", c)
	}
	if c := CheckModel(ctx, nil, fakeOllama(t, true, 0, 8192).URL, "gpt-oss:20b"); c.Enough == nil || *c.Enough || c.ContextLoaded != 8192 {
		t.Errorf("loaded with 8192: %+v", c)
	}
	if c := CheckModel(ctx, nil, fakeOllama(t, true, 0, 65536).URL, "gpt-oss:20b"); c.Enough == nil || !*c.Enough {
		t.Errorf("loaded with 65536: %+v", c)
	}
	if c := CheckModel(ctx, nil, fakeOllama(t, false, 65536, 0).URL, "gpt-oss:20b"); c.Tools == nil || *c.Tools || c.Enough == nil || !*c.Enough {
		t.Errorf("no tools, num_ctx: %+v", c)
	}
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	if c := CheckModel(ctx, nil, other.URL, "gpt-oss:20b"); !c.Reached || c.Ollama {
		t.Errorf("OpenAI-compatible server: %+v", c)
	}
	if c := CheckModel(ctx, nil, "http://127.0.0.1:1", "gpt-oss:20b"); c.Reached || c.Error == "" {
		t.Errorf("nobody: %+v", c)
	}
	for _, bad := range []string{"ftp://x", "http://u:p@x", "javascript:alert(1)", "http://x/?a=1", ""} {
		if _, err := OllamaBase(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
