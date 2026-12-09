package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/kyce"
)

// Home Assistant's questions go to Kyce (owner 07.12.2026). Home Assistant
// talks through its built-in Ollama integration, so no integration of our
// own is needed: TitanOS answers the few Ollama routes it uses under
// /agent-ollama and passes the question on to the built-in Kyce of the
// account the administrator chose (Settings › Kyce › Home Assistant). Home
// Assistant shows who it is with the key made there (Authorization:
// Bearer); Kyce answers with the rights of that account.
//
// The integration checks certificates, and TitanOS's own one is self
// signed: /agent-ollama is therefore also answered on the plain HTTP port
// (cmd/titand), and over HTTPS under a name with a valid certificate.

const (
	assistPrefix = "/agent-ollama"
	assistModel  = "kyce:latest"
	assistWait   = 45 * time.Second
	// maxAssistQuestion bounds what Home Assistant may ask at once.
	maxAssistQuestion = 8 << 10
)

// AssistPath reports whether a request path belongs to Assist; titand
// answers those on the plain HTTP port instead of redirecting to HTTPS.
func AssistPath(path string) bool { return strings.HasPrefix(path, assistPrefix+"/") }

func newAssistKey() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// handleKyceOllama answers the Ollama routes of Home Assistant's integration.
func (s *Server) handleKyceOllama(w http.ResponseWriter, r *http.Request) {
	v := s.kyceApp()
	got, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if v.Assist == "" || v.AssistKey == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got)), []byte(v.AssistKey)) != 1 {
		// The integration reads 401 as "the key is wrong".
		writeError(w, http.StatusUnauthorized, "assist_not_allowed", "Assist is off, or the key of TitanOS is missing or wrong")
		return
	}
	// This address is Home Assistant: the speech services let it in with
	// "only Home Assistant" (speech/manager.go).
	if s.opts.Speech != nil {
		s.opts.Speech.KnownHomeAssistant(net.ParseIP(remoteIP(r)))
	}
	switch strings.TrimPrefix(r.URL.Path, assistPrefix) {
	case "/api/version":
		writeJSON(w, http.StatusOK, map[string]string{"version": "0.40.0"})
	case "/api/tags":
		writeJSON(w, http.StatusOK, map[string]any{"models": []map[string]any{{
			"name": assistModel, "model": assistModel, "size": 0, "modified_at": time.Now().UTC().Format(time.RFC3339),
			"details": map[string]any{"family": "kyce", "format": "agent"},
		}}})
	case "/api/show":
		writeJSON(w, http.StatusOK, map[string]any{"capabilities": []string{"completion"}, "details": map[string]any{"family": "kyce"}, "model_info": map[string]any{}})
	case "/api/pull":
		writeJSON(w, http.StatusOK, map[string]string{"status": "success"})
	case "/api/chat":
		s.kyceAssistChat(w, r)
	default:
		writeError(w, http.StatusNotFound, "not_found", "not found")
	}
}

func (s *Server) kyceAssistChat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
		Stream *bool `json:"stream"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	question := ""
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "user" {
			question = strings.TrimSpace(req.Messages[i].Content)
			break
		}
	}
	answer := "Ich habe keine Frage verstanden."
	if question != "" && len(question) <= maxAssistQuestion {
		answer, _ = s.kyceAssist(r.Context(), question)
		if answer == "" {
			answer = "Kyce ist für Home Assistant nicht eingerichtet."
		}
	}
	stream := req.Stream == nil || *req.Stream
	now := time.Now().UTC().Format(time.RFC3339Nano)
	msg := map[string]any{"role": "assistant", "content": answer}
	if !stream {
		writeJSON(w, http.StatusOK, map[string]any{"model": assistModel, "created_at": now, "message": msg, "done": true, "done_reason": "stop"})
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	enc := json.NewEncoder(w)
	_ = enc.Encode(map[string]any{"model": assistModel, "created_at": now, "message": msg, "done": false})
	_ = enc.Encode(map[string]any{"model": assistModel, "created_at": now, "message": map[string]any{"role": "assistant", "content": ""}, "done": true, "done_reason": "stop"})
}

// kyceAssist asks the built-in Kyce of the chosen account (as that
// account, with its rights). ok is false when none is chosen. The run is a
// fresh one without history in the account's chat "Home Assistant"; what
// needs the person's approval is refused at once (nobody can approve by
// voice). A Kyce that cannot answer says so in words Home Assistant reads
// out.
func (s *Server) kyceAssist(ctx context.Context, question string) (string, bool) {
	account := s.kyceApp().Assist
	if account == "" {
		return "", false
	}
	u, ok := s.opts.Users.Get(account)
	if !ok || u.Disabled {
		return "Kyce für Home Assistant ist nicht erreichbar.", true
	}
	if s.kyceOff(u) {
		return "Kyce ist für dieses Konto ausgeschaltet.", true
	}
	if s.kyceStopped(u) {
		return "Kyce ist gerade angehalten.", true
	}
	store := s.kyceStore(u)
	chat := ""
	if list, err := store.Chats(); err == nil {
		for _, c := range list {
			if c.Kind == kyce.KindAssist {
				chat = c.ID
				break
			}
		}
	}
	started, err := s.kyceStart(kyceTask{u: u, chat: chat, kind: kyce.KindAssist, prompt: question, title: "Home Assistant"})
	switch {
	case errors.Is(err, errKyceBusy), errors.Is(err, errKyceTooMany):
		return "Kyce ist gerade beschäftigt. Frag gleich noch einmal.", true
	case errors.Is(err, errKyceNoModel):
		return "Für Kyce ist kein Sprachmodell gewählt.", true
	case err != nil:
		return "Kyce für Home Assistant ist nicht erreichbar.", true
	}
	wait := time.NewTimer(assistWait)
	defer wait.Stop()
	select {
	case <-started.done:
	case <-wait.C:
		s.kyceStopRuns(func(r *kyceRunState) bool { return r.id == started.Run })
		<-started.done
		return "Kyce hat nicht rechtzeitig geantwortet.", true
	case <-ctx.Done():
		s.kyceStopRuns(func(r *kyceRunState) bool { return r.id == started.Run })
		return "Kyce hat nicht rechtzeitig geantwortet.", true
	}
	c, err := store.Chat(started.Chat)
	if err != nil {
		return "Kyce hat keine Antwort gegeben.", true
	}
	for _, m := range c.Messages {
		if m.ID == started.Message {
			if m.Status == "failed" && m.Error != "" {
				// The cause in words, without the technical detail.
				cause, _, _ := strings.Cut(m.Error, " Technisch:")
				return cause, true
			}
			if m.Status != "done" || strings.TrimSpace(m.Content) == "" {
				break
			}
			return plainSpeech(m.Content), true
		}
	}
	return "Kyce hat keine Antwort gegeben.", true
}

// plainSpeech removes Markdown so a voice reads the text well.
func plainSpeech(s string) string {
	r := strings.NewReplacer("**", "", "__", "", "`", "", "### ", "", "## ", "", "# ", "")
	s = r.Replace(s)
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.Trim(line, "-|: ") == "" {
			continue
		}
		if strings.HasPrefix(line, "|") {
			// A table row is read as a list: "a, b."
			var cells []string
			for _, c := range strings.Split(line, "|") {
				if c = strings.TrimSpace(c); c != "" {
					cells = append(cells, c)
				}
			}
			out = append(out, strings.Join(cells, ", ")+".")
			continue
		}
		out = append(out, strings.TrimSpace(strings.TrimLeft(line, "-*")))
	}
	return strings.Join(out, " ")
}
