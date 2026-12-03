package api

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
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

// personalContextChoices are the windows the page offers (up to the
// model's own limit).
var personalContextChoices = []int{4096, 8192, 16384, 32768, 65536, 131072}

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

func personalTuneForget() {
	personalTuneMu.Lock()
	personalTuneCache = map[string]personalTuned{}
	personalTuneMu.Unlock()
}

// personalTuningModel is one model on the page.
type personalTuningModel struct {
	Name string `json:"name"`
	// Levels the model thinks at ("off", "on", "low" …); none: it does not.
	Levels     []string `json:"levels"`
	Default    string   `json:"default"` // the level of "Ab Werk"
	Think      string   `json:"think"`
	MaxContext int      `json:"maxContext"`
	Context    int      `json:"context"`
	// DefaultContext is the window without a choice.
	DefaultContext int   `json:"defaultContext"`
	Choices        []int `json:"choices"`
	// Suggest is the largest window that fits the free graphics memory
	// with the weights (an estimate; 0 without a graphics card or data).
	Suggest int `json:"suggest,omitempty"`
	// Need estimates the graphics memory for weights and the chosen window.
	Size       int64 `json:"size,omitempty"`
	KVPerToken int64 `json:"kvPerToken,omitempty"`
}

type personalTuningGPU struct {
	Name  string `json:"name"`
	Total int64  `json:"total"`
	// Free is what other programs leave: the memory the Agent's models
	// take now counts as free, since they are the ones being sized.
	Free int64 `json:"free"`
}

// personalTuningGPUNow is the first graphics card with memory figures.
func (s *Server) personalTuningGPUNow(ctx context.Context) *personalTuningGPU {
	if s.opts.Accelerators == nil {
		return nil
	}
	var loaded int64
	if s.personal.localModel != nil {
		c, cancel := context.WithTimeout(ctx, 4*time.Second)
		if running, err := s.personal.localModel.Running(c); err == nil {
			for _, r := range running {
				loaded += r.VRAM
			}
		}
		cancel()
	}
	for _, acc := range s.opts.Accelerators.Snapshot() {
		if acc.MemoryTotalBytes == nil || *acc.MemoryTotalBytes <= 0 {
			continue
		}
		total := int64(*acc.MemoryTotalBytes)
		g := personalTuningGPU{Name: acc.Name, Total: total, Free: total}
		if acc.MemoryUsedBytes != nil {
			g.Free = total - max(0, int64(*acc.MemoryUsedBytes)-loaded)
		}
		return &g
	}
	return nil
}

// personalSuggestContext is the largest offered window whose cache fits
// beside the weights into the free memory (with a tenth kept free).
func personalSuggestContext(free, size, perToken int64, limit int) int {
	if free <= 0 || perToken <= 0 || size <= 0 {
		return 0
	}
	best := 0
	for _, c := range personalContextChoices {
		if c > limit {
			break
		}
		if size+int64(c)*perToken <= free*9/10 {
			best = c
		}
	}
	return best
}

func (s *Server) personalTuningPage(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		var in struct {
			Model   string `json:"model"`
			Think   string `json:"think"`
			Context int    `json:"context"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		valid := personalModelName.MatchString(in.Model) && in.Context >= 0 && in.Context <= 1<<20 &&
			(in.Context == 0 || slices.Contains(personalContextChoices, in.Context))
		switch in.Think {
		case "", "off", "on", "low", "medium", "high":
		default:
			valid = false
		}
		if !valid {
			writeError(w, http.StatusBadRequest, "personal_agent_tuning_invalid", "unknown model, level or window")
			return
		}
		personalTuningMu.Lock()
		cur := s.personal.tuning
		personalTuningMu.Unlock()
		if cur == nil {
			v := s.personalTuningSettings()
			cur = &v
		}
		next := personalTuningSettings{Models: map[string]personalModelTune{}, CloudTools: cur.CloudTools}
		for k, v := range cur.Models {
			next.Models[k] = v
		}
		if in.Think == "" && in.Context == 0 {
			delete(next.Models, in.Model)
		} else {
			next.Models[in.Model] = personalModelTune{Think: in.Think, Context: in.Context}
		}
		if err := s.opts.Store.WriteJSON(personalTuningFile, next); err != nil {
			writeError(w, http.StatusServiceUnavailable, "personal_agent_tuning_unavailable", "the setting could not be saved")
			return
		}
		personalTuningMu.Lock()
		s.personal.tuning = &next
		personalTuningMu.Unlock()
		personalTuneForget()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	out := map[string]any{"models": []personalTuningModel{}, "choices": personalContextChoices}
	gpu := s.personalTuningGPUNow(ctx)
	if gpu != nil {
		out["gpu"] = gpu
	}
	client := s.personal.localModel
	if client == nil {
		out["offline"] = true
		writeJSON(w, http.StatusOK, out)
		return
	}
	installed, err := client.InstalledModels(ctx)
	if err != nil {
		out["offline"] = true
		writeJSON(w, http.StatusOK, out)
		return
	}
	settings := s.personalTuningSettings()
	models := []personalTuningModel{}
	for _, m := range installed {
		if m.Name == "" || !m.Tools() {
			continue
		}
		info, err := client.Show(ctx, m.Name)
		if err != nil {
			continue
		}
		tune := settings.Models[m.Name]
		levels := agent.Levels(info.Thinking)
		if levels == nil {
			levels = []string{}
		}
		e := personalTuningModel{Name: m.Name, Levels: levels, Think: tune.Think, MaxContext: info.ContextLength,
			Context: tune.Context, Size: m.Size, KVPerToken: info.KVBytesPerToken(), Choices: []int{}}
		switch v := personalThinkAt(info.Thinking, "").(type) {
		case string:
			e.Default = v
		case bool:
			e.Default = map[bool]string{true: "on", false: "off"}[v]
		}
		e.DefaultContext = personalContextMax
		if info.ContextLength > 0 {
			e.DefaultContext = min(info.ContextLength, personalContextMax)
		}
		for _, c := range personalContextChoices {
			if info.ContextLength == 0 || c <= info.ContextLength {
				e.Choices = append(e.Choices, c)
			}
		}
		if gpu != nil {
			e.Suggest = personalSuggestContext(gpu.Free, m.Size, e.KVPerToken, max(info.ContextLength, 0))
		}
		models = append(models, e)
	}
	out["models"] = models
	writeJSON(w, http.StatusOK, out)
}
