package nod

// The model check of the enable dialog (1.98, docs/NOD.md "Modell"): Nod
// needs a model that calls tools and at least NeedContext tokens of
// context. For an Ollama server titand asks it itself – never the browser,
// which may not reach the home network's server or would need CORS –
// /api/show for the model's abilities and its longest context, /api/ps
// for the context it is loaded with now. What Ollama serves over its
// OpenAI interface is the server's setting (OLLAMA_CONTEXT_LENGTH) unless
// the model's own parameters set num_ctx; when neither tells, the dialog
// shows the hint to set it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// NeedContext is the context Nod needs, in tokens.
const NeedContext = 64000

// ModelCheck is the answer of a model server about one model.
type ModelCheck struct {
	// Reached: the server answered; Ollama: it is an Ollama server (else
	// an OpenAI-compatible one, whose abilities titand cannot ask).
	Reached bool `json:"reached"`
	Ollama  bool `json:"ollama"`
	// Found: the model is on the server.
	Found bool   `json:"found"`
	Model string `json:"model"`
	// Tools: the model calls tools (nil: unknown).
	Tools *bool `json:"tools,omitempty"`
	// ContextMax is the longest context of the model, ContextSet the one
	// its parameters set (num_ctx), ContextLoaded the one it runs with now.
	ContextMax    int `json:"contextMax,omitempty"`
	ContextSet    int `json:"contextSet,omitempty"`
	ContextLoaded int `json:"contextLoaded,omitempty"`
	// Enough: the context Nod gets reaches NeedContext (nil: unknown).
	Enough *bool  `json:"enough,omitempty"`
	Need   int    `json:"need"`
	Error  string `json:"error,omitempty"`
}

// ErrModelURL: the address is not a plain http(s) address.
var ErrModelURL = errors.New("nod: invalid address of the model server")

// OllamaBase turns the address of the dialog (with or without /v1) into
// the root of the server.
func OllamaBase(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", ErrModelURL
	}
	path := strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), "/v1")
	return u.Scheme + "://" + u.Host + strings.TrimSuffix(path, "/"), nil
}

func boolp(b bool) *bool { return &b }

// CheckModel asks an Ollama server about a model.
func CheckModel(ctx context.Context, client *http.Client, base, model string) ModelCheck {
	out := ModelCheck{Model: model, Need: NeedContext}
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	call := func(method, path string, body any, into any) (int, error) {
		var r io.Reader
		if body != nil {
			data, _ := json.Marshal(body)
			r = bytes.NewReader(data)
		}
		req, err := http.NewRequestWithContext(ctx, method, base+path, r)
		if err != nil {
			return 0, err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		defer res.Body.Close()
		data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if err != nil {
			return res.StatusCode, err
		}
		if res.StatusCode == http.StatusOK && into != nil {
			if err := json.Unmarshal(data, into); err != nil {
				return res.StatusCode, err
			}
		}
		return res.StatusCode, nil
	}
	// The version tells an Ollama server apart from any other.
	var version struct {
		Version string `json:"version"`
	}
	code, err := call(http.MethodGet, "/api/version", nil, &version)
	if err != nil && code == 0 {
		out.Error = err.Error()
		return out
	}
	out.Reached = true
	if code != http.StatusOK || err != nil || version.Version == "" {
		return out
	}
	out.Ollama = true
	var show struct {
		Capabilities []string       `json:"capabilities"`
		ModelInfo    map[string]any `json:"model_info"`
		Parameters   string         `json:"parameters"`
	}
	code, err = call(http.MethodPost, "/api/show", map[string]string{"model": model}, &show)
	switch {
	case code == http.StatusNotFound:
		return out
	case err != nil || code != http.StatusOK:
		out.Error = fmt.Sprintf("/api/show: %d %v", code, err)
		return out
	}
	out.Found = true
	if show.Capabilities != nil {
		tools := false
		for _, c := range show.Capabilities {
			tools = tools || c == "tools"
		}
		out.Tools = boolp(tools)
	}
	for key, v := range show.ModelInfo {
		if strings.HasSuffix(key, ".context_length") {
			if n, ok := v.(float64); ok {
				out.ContextMax = int(n)
			}
		}
	}
	for line := range strings.SplitSeq(show.Parameters, "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "num_ctx" {
			out.ContextSet, _ = strconv.Atoi(f[1])
		}
	}
	var ps struct {
		Models []struct {
			Name          string `json:"name"`
			Model         string `json:"model"`
			ContextLength int    `json:"context_length"`
		} `json:"models"`
	}
	if code, err := call(http.MethodGet, "/api/ps", nil, &ps); err == nil && code == http.StatusOK {
		for _, m := range ps.Models {
			if m.Name == model || m.Model == model || strings.TrimSuffix(m.Name, ":latest") == model {
				out.ContextLoaded = m.ContextLength
			}
		}
	}
	switch {
	case out.ContextMax > 0 && out.ContextMax < NeedContext:
		out.Enough = boolp(false)
	case out.ContextSet > 0:
		out.Enough = boolp(out.ContextSet >= NeedContext)
	case out.ContextLoaded > 0:
		out.Enough = boolp(out.ContextLoaded >= NeedContext)
	}
	return out
}
