package api

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
)

// Thinking level and window of each local model, for the whole NAS (1.54,
// PLAN §143, owner 29.11.2026: "Wie wäre es, wenn man das grundlegend in
// den Einstellungen einstellen kann? Mit dem Kontextfenster und Thinking
// Level."). Decisions of the round of questions: under Einstellungen ›
// Apps, KI und Smart Home › Agent, owners and administrators only, for
// every account and both Agents; thinking "mittel" by default where the
// model has levels; the window up to the model's limit with a suggestion
// and a warning after the free graphics memory.
//
// The file lives in /config (system/…): it changes only when an
// administrator saves, and titand keeps it in RAM.

const personalTuningFile = "system/personal-agent-tuning.json"

// personalTuningDefault is the level a model with levels thinks at when
// nobody chose one. Models that only switch thinking on or off stay off
// by default (as before 1.54: they think without end on a small NAS).
const personalTuningDefault = "medium"

type personalModelTune struct {
	// Think is "", "off", "on", "low", "medium" or "high" ("" default).
	Think string `json:"think,omitempty"`
	// Context is the window in tokens (0: personalContextMax or less).
	Context int `json:"context,omitempty"`
}

type personalTuningSettings struct {
	Models map[string]personalModelTune `json:"models,omitempty"`
	// CloudTools are the accounts allowed to answer with an external
	// provider and tools (1.77, personal_cloud.go).
	CloudTools []string `json:"cloudTools,omitempty"`
}

var personalTuningMu sync.Mutex

func (s *Server) personalTuningSettings() personalTuningSettings {
	personalTuningMu.Lock()
	defer personalTuningMu.Unlock()
	if s.personal.tuning != nil {
		return *s.personal.tuning
	}
	var v personalTuningSettings
	if err := s.opts.Store.ReadJSON(personalTuningFile, &v); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return v // unreadable: defaults, read again next time
	}
	s.personal.tuning = &v
	return v
}

// personalTuneFor is the choice for one model ("" and 0 where none).
func (s *Server) personalTuneFor(model string) personalModelTune {
	return s.personalTuningSettings().Models[model]
}

// personalThinkAt is the think value for a model at a chosen level: the
// level itself where the model has it, "" the default (medium where the
// model has levels, else off where it can switch off).
func personalThinkAt(th *agent.Thinking, level string) any {
	levels := agent.Levels(th)
	if len(levels) == 0 {
		return nil
	}
	if level == "" {
		if slices.Contains(levels, personalTuningDefault) {
			return personalTuningDefault
		}
		return personalThink(th)
	}
	if v := agent.ThinkValue(th, level); v != nil {
		return v
	}
	// A level the model does not have (another model was chosen since):
	// the default instead of Ollama's own, which may think without end.
	return personalThinkAt(th, "")
}

// personalTuning reads once per model (and again after an hour or a save)
// how large its window may be and how it thinks.
func (s *Server) personalTuning(ctx context.Context, client *agent.Ollama, model string) (int, any) {
	personalTuneMu.Lock()
	t, ok := personalTuneCache[model]
	personalTuneMu.Unlock()
	if ok && time.Since(t.at) < time.Hour {
		return t.context, t.think
	}
	info, err := client.Show(ctx, model)
	if err != nil {
		return 0, nil
	}
	tune := s.personalTuneFor(model)
	t = personalTuned{at: time.Now(), think: personalThinkAt(info.Thinking, tune.Think)}
	if info.ContextLength > 0 {
		t.context = min(info.ContextLength, personalContextMax)
		if tune.Context > 0 {
			t.context = min(info.ContextLength, tune.Context)
		}
	}
	personalTuneMu.Lock()
	personalTuneCache[model] = t
	personalTuneMu.Unlock()
	return t.context, t.think
}
