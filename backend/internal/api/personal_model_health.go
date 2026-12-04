package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

type personalModelFixtureResult struct {
	Passed       int       `json:"passed"`
	Total        int       `json:"total"`
	Milliseconds int64     `json:"milliseconds"`
	Finished     time.Time `json:"finished"`
}

type personalModelHealthStatus struct {
	personalLocalStatus
	ContextLength int  `json:"contextLength,omitempty"`
	ToolCapable   bool `json:"toolCapable"`
	// ToolsUnknown (1.83): Ollama listed no capabilities (older versions);
	// the self-test decides.
	ToolsUnknown bool                        `json:"toolsUnknown,omitempty"`
	SelfTest     *personalModelFixtureResult `json:"selfTest,omitempty"`
	// Weak: the self-test passed fewer than two of three; scheduled runs
	// wait for UnattendedConfirmed (the person's switch, per model).
	Weak                bool                 `json:"weak,omitempty"`
	UnattendedConfirmed bool                 `json:"unattendedConfirmed,omitempty"`
	Reliability         *personalModelCounts `json:"reliability,omitempty"`
}

type personalModelHealthCacheKey struct {
	client *agent.Ollama
	model  string
}
type personalModelHealthCache struct {
	checked time.Time
	info    agent.ModelInfo
	busy    bool
}

const personalModelHealthTTL = 10 * time.Minute

func (s *Server) personalModelMetadata(ctx context.Context, key personalModelHealthCacheKey) (agent.ModelInfo, error) {
	s.personal.modelHealthMu.Lock()
	cached := s.personal.modelHealth[key]
	s.personal.modelHealthMu.Unlock()
	if time.Since(cached.checked) < personalModelHealthTTL {
		return cached.info, nil
	}
	info, err := key.client.Show(ctx, key.model)
	if err != nil {
		return agent.ModelInfo{}, err
	}
	s.personal.modelHealthMu.Lock()
	defer s.personal.modelHealthMu.Unlock()
	if s.personal.modelHealth == nil {
		s.personal.modelHealth = map[personalModelHealthCacheKey]personalModelHealthCache{}
	}
	if len(s.personal.modelHealth) >= 64 {
		for k, v := range s.personal.modelHealth {
			if k != key && !v.busy && time.Since(v.checked) >= personalModelHealthTTL {
				delete(s.personal.modelHealth, k)
			}
		}
	}
	if _, exists := s.personal.modelHealth[key]; !exists && len(s.personal.modelHealth) >= 64 {
		return info, nil
	}
	cached = s.personal.modelHealth[key]
	cached.checked, cached.info = time.Now(), info
	s.personal.modelHealth[key] = cached
	return info, nil
}

func (s *Server) personalModelHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	u := currentUser(r)
	if !s.canUsePersonalLocal(u) {
		personalRespond(w, nil, errPersonalDenied)
		return
	}
	p, err := s.personalModel(u)
	if err != nil {
		personalRespond(w, nil, err)
		return
	}
	client := s.personal.localModel
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	available := resolvePersonalLocal(ctx, client, p.Local)
	status := personalModelHealthStatus{personalLocalStatus: available}
	if available.State != "ready" {
		if r.Method == http.MethodPost {
			writeError(w, http.StatusConflict, "personal_model_not_ready", "a local model is required")
			return
		}
		writeJSON(w, http.StatusOK, status)
		return
	}
	key := personalModelHealthCacheKey{client: client, model: available.Model}
	info, err := s.personalModelMetadata(ctx, key)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "personal_model_metadata_unavailable", "local model capabilities are unavailable")
		return
	}
	status.ContextLength = info.ContextLength
	known, capable := personalToolSupport(info)
	status.ToolCapable, status.ToolsUnknown = capable || !known, !known
	status.SelfTest = s.personalModelSelfTest(key.model)
	if r.Method == http.MethodPost {
		if !status.ToolCapable {
			writeError(w, http.StatusConflict, "personal_model_tools_unavailable", "this local model does not advertise tool support")
			return
		}
		s.personal.modelHealthMu.Lock()
		if s.personal.modelProbeRunning || time.Since(s.personal.modelProbeAt) < time.Minute {
			s.personal.modelHealthMu.Unlock()
			writeError(w, http.StatusTooManyRequests, "personal_model_test_busy", "retry the model self-test in a minute")
			return
		}
		s.personal.modelProbeRunning, s.personal.modelProbeAt = true, time.Now()
		s.personal.modelHealthMu.Unlock()
		testCtx, stop := context.WithTimeout(r.Context(), 2*time.Minute)
		// The chat's own window, thinking and keep-alive: a different
		// num_ctx would make Ollama load the model again (1.83).
		chat := agent.ChatRequest{Model: key.model, KeepAlive: personalKeepAlive}
		chat.Context, chat.Think = s.personalTuning(testCtx, client, key.model)
		chat.Options = personalSampling(key.model, chat.Think)
		result := personalRunModelFixture(testCtx, client, chat)
		stop()
		s.personal.modelHealthMu.Lock()
		s.personal.modelProbeRunning = false
		s.personal.modelHealthMu.Unlock()
		if r.Context().Err() == nil {
			if err := s.personalSaveSelfTest(key.model, result); err != nil {
				writeError(w, http.StatusServiceUnavailable, "agent_storage_unavailable", "agent_storage_unavailable")
				return
			}
			status.SelfTest = &result
		}
	}
	status.Weak = personalSelfTestWeak(status.SelfTest)
	if err := s.personalTxn(u, false, func(a *personalAccount) error {
		_, status.UnattendedConfirmed = a.WeakModelConfirmed[key.model]
		return nil
	}); err != nil {
		personalRespond(w, nil, err)
		return
	}
	status.Reliability = s.personalModelReliability(key.model, time.Now())
	if !s.canUsePersonalLocal(u) {
		personalRespond(w, nil, errPersonalDenied)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// personalModelUnattended is the person's switch under Einstellungen ›
// Modell: scheduled runs may use the current model although its self-test
// was weak (1.83, I.1). Stored per account and model.
func (s *Server) personalModelUnattended(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var in struct {
		Confirmed bool `json:"confirmed"`
	}
	if !s.canUsePersonalLocal(u) {
		personalRespond(w, nil, errPersonalDenied)
		return
	}
	if !readPersonalJSON(w, r, &in) {
		return
	}
	p, err := s.personalModel(u)
	if err != nil {
		personalRespond(w, nil, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	available := resolvePersonalLocal(ctx, s.personal.localModel, p.Local)
	if available.State != "ready" {
		writeError(w, http.StatusConflict, "personal_model_not_ready", "a local model is required")
		return
	}
	err = s.personalTxn(u, true, func(a *personalAccount) error {
		if !in.Confirmed {
			delete(a.WeakModelConfirmed, available.Model)
			return nil
		}
		if a.WeakModelConfirmed == nil {
			a.WeakModelConfirmed = map[string]time.Time{}
		}
		if len(a.WeakModelConfirmed) >= 32 {
			return errPersonalFull
		}
		a.WeakModelConfirmed[available.Model] = time.Now().UTC()
		return nil
	})
	personalRespond(w, map[string]bool{"unattendedConfirmed": in.Confirmed}, err)
}

// This probe never connects a real tool or uses account content. It checks
// what the model returned for three synthetic prompts, without applying it.
func personalRunModelFixture(ctx context.Context, client *agent.Ollama, chat agent.ChatRequest) personalModelFixtureResult {
	started := time.Now()
	tests := []struct{ name, description, arg, value, prompt string }{
		{"fixture_reminder", "Test-Erinnerung zu einer Uhrzeit.", "time", "20:25", "Erinnere mich im Test um 20:25 Uhr."},
		{"fixture_weather", "Test-Wetter für eine Stadt.", "city", "Berlin", "Wie ist das Test-Wetter in Berlin?"},
		{"fixture_schedule", "Test-Auftrag täglich zur Uhrzeit.", "time", "08:00", "Lege im Test täglich um 08:00 Uhr einen Auftrag an."},
	}
	passed := 0
	for _, tc := range tests {
		var tool agent.ToolSpec
		tool.Type = "function"
		tool.Function.Name = tc.name
		tool.Function.Description = tc.description
		tool.Function.Parameters = schema(map[string]any{tc.arg: map[string]any{"type": "string", "maxLength": 40}}, tc.arg)
		req := chat
		req.Tools = []agent.ToolSpec{tool}
		req.Messages = []agent.Message{{Role: "system", Content: "Dies ist ein isolierter Test. Antworte nur mit einem Aufruf des angebotenen Test-Werkzeugs."}, {Role: "user", Content: tc.prompt}}
		msg, _, err := client.Chat(ctx, req, nil)
		if err != nil {
			continue
		}
		calls := msg.ToolCalls
		if len(calls) == 0 {
			calls, _ = personalTextCalls(msg.Content, map[string]bool{tc.name: true})
		}
		if len(calls) != 1 || calls[0].Function.Name != tc.name {
			continue
		}
		args, ok := personalRepairArguments(calls[0].Function.Arguments)
		if !ok || toolcatalog.ValidateArguments(tool.Function.Parameters, args) != nil {
			continue
		}
		var values map[string]string
		if json.Unmarshal(args, &values) == nil && values[tc.arg] == tc.value {
			passed++
		}
	}
	return personalModelFixtureResult{Passed: passed, Total: len(tests), Milliseconds: time.Since(started).Milliseconds(), Finished: time.Now()}
}
