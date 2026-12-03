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

const personalTextCallLimit = 32 << 10

var (
	personalTextCallTag     = regexp.MustCompile(`(?s)<tool_call>\s*(.*?)\s*</tool_call>`)
	personalTextCallLine    = regexp.MustCompile(`(?m)^[ \t]*(?:functions?|tool_call|call)[ \t]*[:=]?[ \t]*`)
	personalTextCallHarmony = regexp.MustCompile(`(?m)^(?:<\|channel\|>)?commentary[ \t]+to=functions\.([A-Za-z0-9_.-]+)[ \t]*(?:<\|constrain\|>)?(?:json)?[ \t]*(?:<\|message\|>)?[ \t]*`)
	personalTextExample     = regexp.MustCompile(`(?i)(?:^\s*(?:beispiel|example|muster|sample)\b[^.?!]*:|(?:beispiel|example|so sieht .* aus|muster|illustration|sample)\W*$)`)
	personalBlankLines      = regexp.MustCompile(`\n{3,}`)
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

// personalCallWrappers handles only structurally recognized envelopes. It
// never digs into tool arguments or a result looking for executable calls.
func personalCallWrappers(raw []byte, depth int) []agent.ToolCall {
	if depth > 3 || len(raw) > personalTextCallLimit {
		return nil
	}
	raw = bytes.TrimSpace(raw)
	repaired, ok := personalRepairJSON(raw)
	if !ok {
		return nil
	}
	raw = repaired
	if raw[0] == '[' {
		var elements []json.RawMessage
		if json.Unmarshal(raw, &elements) != nil || len(elements) > 16 {
			return nil
		}
		var calls []agent.ToolCall
		for _, element := range elements {
			parsed := personalCallWrappers(element, depth+1)
			if len(parsed) == 0 || len(calls)+len(parsed) > 16 {
				return nil
			}
			calls = append(calls, parsed...)
		}
		return calls
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil {
		return nil
	}
	for _, key := range []string{"tool_calls", "function_call"} {
		if len(envelope) == 1 && len(envelope[key]) > 0 {
			return personalCallWrappers(envelope[key], depth+1)
		}
	}
	if call, ok := personalTextCall(string(raw)); ok {
		return []agent.ToolCall{call}
	}
	return nil
}

func personalCallSpelling(name string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), "()")
	return strings.NewReplacer("_", "", ".", "", "-", "").Replace(strings.ToLower(name))
}

func personalCanonicalCallName(name string, known map[string]bool) string {
	if known[name] {
		return name
	}
	spelling := personalCallSpelling(name)
	if spelling == "" {
		return ""
	}
	resolved := ""
	for candidate, enabled := range known {
		if enabled && personalCallSpelling(candidate) == spelling {
			if resolved != "" {
				return ""
			}
			resolved = candidate
		}
	}
	return resolved
}

// personalJSONEnd returns the end of one balanced object or array. It does
// not search inside prose, quoted data, or nested payloads for more calls.
func personalJSONEnd(s string) int {
	if len(s) == 0 || (s[0] != '{' && s[0] != '[') {
		return 0
	}
	var stack [64]byte
	var depth int
	var quoted, escaped bool
	for i := 0; i < len(s) && i < personalTextCallLimit; i++ {
		c := s[i]
		if quoted {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		switch c {
		case '"':
			quoted = true
		case '{', '[':
			if depth == len(stack) {
				return 0
			}
			stack[depth] = c
			depth++
		case '}', ']':
			if depth == 0 || (c == '}' && stack[depth-1] != '{') || (c == ']' && stack[depth-1] != '[') {
				return 0
			}
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return 0
}

func personalTextCalls(content string, known map[string]bool) ([]agent.ToolCall, string) {
	calls, rest, _ := personalScanTextCalls(content, known)
	return calls, rest
}

func personalScanTextCalls(content string, known map[string]bool) (calls []agent.ToolCall, rest string, malformed bool) {
	if len(content) > personalTextCallLimit {
		return nil, content, false
	}
	add := func(raw string, harmonyTool string) bool {
		found := personalCallWrappers([]byte(raw), 0)
		if harmonyTool != "" {
			var c agent.ToolCall
			args := []byte(raw)
			if !json.Valid(args) || len(args) == 0 || args[0] != '{' {
				return false
			}
			c.Function.Name, c.Function.Arguments = harmonyTool, args
			found = []agent.ToolCall{c}
		}
		if len(found) == 0 || len(calls)+len(found) > 16 {
			return false
		}
		for i := range found {
			name := personalCanonicalCallName(found[i].Function.Name, known)
			if name == "" {
				return false
			}
			found[i].Function.Name = name
		}
		calls = append(calls, found...)
		return true
	}
	var answer strings.Builder
	example := false
	for pos := 0; pos < len(content); {
		line, _, _ := strings.Cut(content[pos:], "\n")
		trimmed := strings.TrimLeft(line, " \t")
		start := pos + len(line) - len(trimmed)
		left := content[start:]
		advance := len(line) + 1
		switch {
		case strings.HasPrefix(trimmed, "```"):
			if end := strings.Index(left[len(trimmed):], "\n```"); end >= 0 {
				end += len(trimmed)
				closing, _, _ := strings.Cut(left[end+1:], "\n")
				advance = start - pos + end + 1 + len(closing) + 1
				kind := strings.TrimSpace(trimmed[3:])
				valid := !example && (kind == "" || kind == "json") && strings.TrimSpace(closing) == "```"
				if valid {
					raw := strings.TrimSpace(left[len(trimmed):end])
					if add(raw, "") {
						pos += advance
						continue
					}
					if personalLooksLikeBadCall(raw, known) {
						malformed = true
						pos += advance
						continue
					}
				}
			} else {
				advance = len(content) - pos
			}
		case strings.HasPrefix(trimmed, "<tool_call>"):
			if found := personalTextCallTag.FindStringSubmatchIndex(left); len(found) > 0 && found[0] == 0 {
				if !example {
					if !add(left[found[2]:found[3]], "") {
						malformed = true
					}
					pos = start + found[1]
					continue
				}
				advance = start - pos + found[1]
			} else {
				advance = len(content) - pos
			}
		case !example && trimmed != "":
			var prefix int
			var harmony string
			if match := personalTextCallHarmony.FindStringSubmatchIndex(trimmed); len(match) > 0 && match[0] == 0 {
				prefix, harmony = match[1], left[match[2]:match[3]]
			} else if match := personalTextCallLine.FindStringIndex(trimmed); len(match) > 0 && match[0] == 0 {
				prefix = match[1]
			}
			raw := strings.TrimLeft(left[prefix:], " \t\n\r")
			if end := personalJSONEnd(raw); end > 0 {
				tail, _, _ := strings.Cut(raw[end:], "\n")
				if strings.TrimSpace(tail) == "" || (harmony != "" && strings.TrimSpace(tail) == "<|call|>") {
					advance = len(content) - pos - len(raw) + end + len(tail) + 1
					if add(raw[:end], harmony) {
						pos += advance
						continue
					}
					if prefix > 0 || personalLooksLikeBadCall(raw[:end], known) {
						malformed = true
						pos += advance
						continue
					}
				}
			}
		}
		answer.WriteString(content[pos:min(pos+advance, len(content))])
		if strings.TrimSpace(line) != "" {
			example = personalTextExample.MatchString(line)
		}
		pos += advance
	}
	rest = answer.String()
	if rest != content {
		rest = strings.TrimSpace(personalBlankLines.ReplaceAllString(rest, "\n\n"))
	}
	return calls, rest, malformed
}

var personalBadCallKey = regexp.MustCompile(`(?i)["']?(?:name|action|tool|tool_name|function|fn)["']?\s*:\s*["']([a-z0-9_.-]+)(?:\(\))?["']`)

// A malformed, tool-shaped code block is not user-facing output. Do not
// erase ordinary JSON or explanatory code that never named an offered tool.
func personalLooksLikeBadCall(raw string, known map[string]bool) bool {
	if !strings.HasPrefix(raw, "{") && !strings.HasPrefix(raw, "[") {
		return false
	}
	if json.Valid([]byte(raw)) {
		return false
	}
	match := personalBadCallKey.FindStringSubmatch(raw)
	return len(match) > 0 && personalCanonicalCallName(match[1], known) != ""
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
