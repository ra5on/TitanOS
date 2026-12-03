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
	personalTextCallBare  = regexp.MustCompile(`(?m)^[ \t]*(\{[ \t]*"(?:name|action|tool|tool_name|function|fn)"[ \t]*:.*\})[ \t]*$`)
	personalTextCallFence = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")
	personalBlankLines    = regexp.MustCompile(`\n{3,}`)
)

// personalTextCall reads one call written as JSON: {"name":…,"arguments":…}
// (also "parameters", or a "function" object around both).
func personalTextCall(text string) (agent.ToolCall, bool) {
	var raw map[string]json.RawMessage
	var call agent.ToolCall
	if json.Unmarshal([]byte(text), &raw) != nil || len(raw) == 0 {
		return call, false
	}
	name, key := personalTextName(raw)
	args := personalTextArgs(raw)
	if name == "" && len(raw["function"]) != 0 {
		var fn map[string]json.RawMessage
		if json.Unmarshal(raw["function"], &fn) == nil {
			name, key = personalTextName(fn)
			args = personalTextArgs(fn)
		}
	}
	// These keys also occur in ordinary data. A tool payload is required;
	// the catalog still checks permission and validates the specific schema.
	if (key == "action" || key == "tool") && len(args) == 0 {
		return call, false
	}
	// Arguments as a JSON string ("{\"host\":…}") are taken apart once.
	if len(args) > 0 && args[0] == '"' {
		var inner string
		if json.Unmarshal(args, &inner) == nil {
			args = json.RawMessage(inner)
		}
	}
	args = bytes.TrimSpace(args)
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	if name == "" || args[0] != '{' || !json.Valid(args) {
		return call, false
	}
	call.Function.Name, call.Function.Arguments = name, args
	return call, true
}

func personalTextName(fields map[string]json.RawMessage) (string, string) {
	for _, key := range []string{"name", "action", "tool", "tool_name", "function", "fn"} {
		var name string
		if json.Unmarshal(fields[key], &name) == nil && name != "" {
			return name, key
		}
	}
	return "", ""
}

func personalTextArgs(fields map[string]json.RawMessage) json.RawMessage {
	for _, key := range []string{"arguments", "params", "parameters", "args", "input", "payload"} {
		if args, ok := fields[key]; ok {
			return bytes.TrimSpace(args)
		}
	}
	return nil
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
