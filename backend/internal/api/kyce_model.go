package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
)

// Only the account's checked local weights. No caller-selected server,
// arbitrary options, tools, credential forwarding or cloud fallback.
func (s *Server) kyceModel(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if !s.canUsePersonalLocal(u) {
		personalRespond(w, nil, errPersonalDenied)
		return
	}
	err := s.personalTxn(u, false, func(a *personalAccount) error {
		if a.Settings.Paused || a.Settings.Kill != nil {
			return errPersonalDenied
		}
		return nil
	})
	if err != nil {
		personalRespond(w, nil, err)
		return
	}
	var input struct {
		Messages []agent.Message `json:"messages"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	if !readJSONBody(w, r, &input) {
		return
	}
	if len(input.Messages) == 0 || len(input.Messages) > 200 {
		personalRespond(w, nil, errPersonalDenied)
		return
	}
	profile, err := s.personalModel(u)
	if err != nil {
		personalRespond(w, nil, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	local := resolvePersonalLocal(ctx, s.personal.localModel, profile.Local)
	if local.State != "ready" {
		writeError(w, 503, "kyce_model_down", "Ollama unavailable")
		return
	}
	answer, _, err := s.personal.localModel.Chat(ctx, agent.ChatRequest{Model: local.Model, Messages: input.Messages}, nil)
	// 1.89: a reasoning model (gpt-oss) sometimes only thinks and writes no
	// answer; ask once more for the text instead of handing Kyce nothing.
	if err == nil && strings.TrimSpace(answer.Content) == "" {
		again := append(slices.Clone(input.Messages), agent.Message{Role: "user", Content: "Schreibe jetzt deine Antwort als Text. Brauchst du ein Werkzeug, schreibe den Aufruf."})
		answer, _, err = s.personal.localModel.Chat(ctx, agent.ChatRequest{Model: local.Model, Messages: again}, nil)
	}
	if err != nil {
		writeError(w, 503, "kyce_model_down", "Ollama unavailable")
		return
	}
	writeJSON(w, 200, map[string]string{"answer": answer.Content, "model": local.Model})
}
