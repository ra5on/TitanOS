package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// Home Assistant's questions go to Kyce (owner 07.12.2026): the Ollama
// facade of agent_assist.go stays as it is for Home Assistant, and passes
// the question on to the instance of the account the administrator chose
// (Settings › Kyce). titand reaches it in the instance's own network with
// the proxy's secret, as the app proxy does; the instance answers with the
// rights of its account.

// kyceAssistPath is the instance's route for a question of Home Assistant.
const kyceAssistPath = "/titan/v1/assist"

// kyceAssistClient asks instances; no proxy, no redirects.
var kyceAssistClient = &http.Client{
	Transport: &http.Transport{Proxy: nil},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// kyceAssist asks the chosen account's Kyce. ok is false when none is
// chosen; then the facade answers as before. A chosen Kyce that does not
// answer says so in words Home Assistant reads out.
func (s *Server) kyceAssist(ctx context.Context, question string) (string, bool) {
	account := s.kyceApp().Assist
	if account == "" || s.opts.KyceManage == nil {
		return "", false
	}
	u, ok := s.opts.Users.Get(account)
	if !ok || u.Disabled {
		return "Kyce für Home Assistant ist nicht erreichbar.", true
	}
	base, secret, ok := s.opts.KyceManage.Endpoint(account)
	if !ok {
		return "Kyce für Home Assistant läuft gerade nicht.", true
	}
	ctx, cancel := context.WithTimeout(ctx, assistWait)
	defer cancel()
	body, _ := json.Marshal(map[string]string{"text": question, "from": "homeassistant"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+kyceAssistPath, bytes.NewReader(body))
	if err != nil {
		return "Kyce für Home Assistant ist nicht erreichbar.", true
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+secret)
	res, err := kyceAssistClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "Kyce hat nicht rechtzeitig geantwortet.", true
		}
		return "Kyce für Home Assistant ist nicht erreichbar.", true
	}
	defer res.Body.Close()
	var out struct {
		Text string `json:"text"`
	}
	data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode != http.StatusOK || json.Unmarshal(data, &out) != nil || strings.TrimSpace(out.Text) == "" {
		return "Kyce hat keine Antwort gegeben.", true
	}
	return plainSpeech(out.Text), true
}
