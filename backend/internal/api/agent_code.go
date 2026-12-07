package api

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/ra5on/TitanOS/backend/internal/agent"
)

// code_run (PLAN 55 point 8, decision of the owner of 5.11.2026: the
// middle way): the agent runs a short Python or sh program in a sandbox
// container without network that sees only the account's own folder of
// the share KI-Agent as /work (docker/sandbox.go). Off by default, only
// with Docker switched on, and it asks before every run unless the tool or
// the area "code" is set to "Ohne Nachfrage" by name. Not a console: no
// terminal, nothing of the NAS outside the folder, nothing stays running.

const codeMax = 32 << 10

// codeMode: code_run asks unless it is allowed by name or by its area.
func (b *agentToolbox) codeMode(mode string) string {
	p := b.settings.Policy
	if p.Tools["code_run"] == agent.ModeAllow || (p.Tools["code_run"] == "" && p.Areas[agent.AreaCode] == agent.ModeAllow) {
		return mode
	}
	return agent.Stricter(mode, agent.ModeAsk)
}

type codeArgs struct {
	Language string `json:"language"`
	Code     string `json:"code"`
}

func parseCode(args json.RawMessage) (codeArgs, error) {
	var req codeArgs
	if err := json.Unmarshal(args, &req); err != nil {
		return req, errors.New("arguments: language and code")
	}
	if req.Language == "" {
		req.Language = "python"
	}
	if req.Language != "python" && req.Language != "sh" {
		return req, errors.New("language: python or sh")
	}
	if strings.TrimSpace(req.Code) == "" || len(req.Code) > codeMax {
		return req, errors.New("code: 1 to 32768 characters")
	}
	return req, nil
}

// codeSummary is the short form for notifications and the note in the
// chat: the start of the program. The approval card shows the whole
// program from the arguments (ChatView.svelte, preview), not this.
func codeSummary(args json.RawMessage) string {
	req, err := parseCode(args)
	if err != nil {
		return "code_run"
	}
	return "code_run (" + req.Language + "):\n" + clipRunes(req.Code, 1500)
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
