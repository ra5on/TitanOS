package api

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/ra5on/TitanOS/backend/internal/agent"
)

// 1.57 (PLAN §144, owner: the answer showed "functions: {"name":"plan" …}"):
// some local models write their tool calls as text instead of through the
// interface, mostly at a high thinking level. Such calls are found, run
// like real ones when they are new, and never shown in the answer.

var (
	personalTextCallTag   = regexp.MustCompile(`(?s)<tool_call>\s*(.*?)\s*</tool_call>`)
	personalTextCallLine  = regexp.MustCompile(`(?m)^[ \t]*(?:functions?|tool_call|call)[ \t]*[:=]?[ \t]*(\{.*\})[ \t]*$`)
	personalTextCallBare  = regexp.MustCompile(`(?m)^[ \t]*(\{[ \t]*"name"[ \t]*:.*\})[ \t]*$`)
	personalTextCallFence = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{\\s*\"name\".*?\\})\\s*```")
	personalBlankLines    = regexp.MustCompile(`\n{3,}`)
)

// personalTextCall reads one call written as JSON: {"name":…,"arguments":…}
// (also "parameters", or a "function" object around both).
func personalTextCall(text string) (agent.ToolCall, bool) {
	var raw struct {
		Name       string          `json:"name"`
		Arguments  json.RawMessage `json:"arguments"`
		Parameters json.RawMessage `json:"parameters"`
		Function   *struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"function"`
	}
	var call agent.ToolCall
	dec := json.NewDecoder(strings.NewReader(text))
	if dec.Decode(&raw) != nil {
		return call, false
	}
	name, args := raw.Name, raw.Arguments
	if raw.Function != nil && name == "" {
		name, args = raw.Function.Name, raw.Function.Arguments
	}
	if len(args) == 0 {
		args = raw.Parameters
	}
	// Arguments as a JSON string ("{\"host\":…}") are taken apart once.
	if len(args) > 0 && args[0] == '"' {
		var inner string
		if json.Unmarshal(args, &inner) == nil {
			args = json.RawMessage(inner)
		}
	}
	if len(bytes.TrimSpace(args)) == 0 {
		args = json.RawMessage(`{}`)
	}
	if name == "" || !json.Valid(args) {
		return call, false
	}
	call.Function.Name, call.Function.Arguments = name, args
	return call, true
}

// personalTextCalls finds the calls a model wrote into its text. A call
// counts only for a tool of this answer (known); a "functions:" line or a
// <tool_call> block with another name is still taken out of the text.
// rest is the text without them.
func personalTextCalls(content string, known map[string]bool) (calls []agent.ToolCall, rest string) {
	rest = content
	take := func(re *regexp.Regexp, always bool) {
		rest = re.ReplaceAllStringFunc(rest, func(whole string) string {
			m := re.FindStringSubmatch(whole)
			call, ok := personalTextCall(m[1])
			if !ok {
				return whole
			}
			if known[call.Function.Name] {
				calls = append(calls, call)
				return ""
			}
			if always {
				return ""
			}
			return whole
		})
	}
	take(personalTextCallTag, true)
	take(personalTextCallLine, true)
	take(personalTextCallFence, false)
	take(personalTextCallBare, false)
	if len(calls) > 0 || rest != content {
		rest = strings.TrimSpace(personalBlankLines.ReplaceAllString(rest, "\n\n"))
	}
	return calls, rest
}

// personalCallKey is a call by name and arguments, for runs already made.
func personalCallKey(c agent.ToolCall) string {
	var v any
	args := []byte(c.Function.Arguments)
	if json.Unmarshal(args, &v) == nil {
		if b, err := json.Marshal(v); err == nil {
			args = b
		}
	}
	return c.Function.Name + " " + string(args)
}
