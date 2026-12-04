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
	// A line that presents the next block as an example: it starts with
	// the word ("Beispiel:", "Zum Beispiel:", "So sieht ein Aufruf aus:").
	// 1.83: "…, zum Beispiel:" at the end of a sentence no longer hides a
	// real call after it.
	personalTextExample = regexp.MustCompile(`(?i)^\s*[#>*_\s-]*(?:(?:zum|als|ein|for|an|as)\s+)?(?:beispiel|example|muster|sample|illustration)e?s?\b[^.?!]{0,80}:|^\s*[#>*_\s-]*so\s+sieht\b[^.?!]{0,80}\baus\b`)
	personalBlankLines  = regexp.MustCompile(`\n{3,}`)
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
	// Arguments as a JSON string ("{\"host\":…}") are taken apart once
	// and repaired like the rest (1.83, I.4).
	args, ok := personalRepairArguments(args)
	if name == "" || !ok {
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

// personalEditOne reports whether a and b differ in at most one inserted,
// removed or replaced letter.
func personalEditOne(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	if len(a) == len(b) {
		return i == len(a) || a[i+1:] == b[i+1:]
	}
	return a[i:] == b[i+1:]
}

// personalFuzzyCallMin is the shortest spelling a slip of one letter is
// forgiven in: "tasks_creat" is tasks_create, "pin" is never ping.
const personalFuzzyCallMin = 6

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
	if resolved != "" || len(spelling) < personalFuzzyCallMin {
		return resolved
	}
	// 1.83 (A.4): one letter off, and only when exactly one tool is that
	// close. Unknown names are never guessed beyond that.
	for candidate, enabled := range known {
		if enabled && personalEditOne(personalCallSpelling(candidate), spelling) {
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
	scan := personalScanText(content, known, nil)
	return scan.calls, scan.rest
}

// personalTextScan is what an answer's text held besides prose (1.83).
type personalTextScan struct {
	calls []agent.ToolCall
	rest  string
	// malformed: a tool-shaped block that could not be read; reason says
	// why, for the correction round (A.8 (a)).
	malformed bool
	reason    string
	// unavailable are tools TitanOS knows that were not offered in this
	// round; their calls were removed from the text (A.9), never run.
	unavailable []string
	// repaired counts calls read only after repairing JSON or a name.
	repaired int
}

// personalInlineExample is prose right before an object in the same line
// that presents it as an example ("z. B. {…}", "so sieht das aus: {…}").
var personalInlineExample = regexp.MustCompile(`(?i)(?:beispiel|example|z\.\s?b\.|e\.\s?g\.|so sieht\b.*|etwa so|sample|muster)\W*$`)

// personalScanText finds calls written as text. Only tools offered in this
// round (known) are admitted; a call of a tool in everKnown that was not
// offered is removed from the text and reported, never run.
func personalScanText(content string, known, everKnown map[string]bool) personalTextScan {
	var scan personalTextScan
	if len(content) > personalTextCallLimit {
		scan.rest = content
		return scan
	}
	const (
		addNone = iota
		addCall
		addUnavailable
	)
	add := func(raw string, harmonyTool string) int {
		valid := json.Valid([]byte(raw))
		found := personalCallWrappers([]byte(raw), 0)
		if harmonyTool != "" {
			var c agent.ToolCall
			args, ok := personalRepairArguments(json.RawMessage(raw))
			if !ok {
				return addNone
			}
			c.Function.Name, c.Function.Arguments = harmonyTool, args
			found = []agent.ToolCall{c}
		}
		if len(found) == 0 || len(scan.calls)+len(found) > 16 {
			return addNone
		}
		repaired := !valid
		var missing []string
		for i := range found {
			name := personalCanonicalCallName(found[i].Function.Name, known)
			if name == "" {
				other := personalCanonicalCallName(found[i].Function.Name, everKnown)
				if other == "" {
					return addNone
				}
				missing = append(missing, other)
				continue
			}
			repaired = repaired || name != found[i].Function.Name
			found[i].Function.Name = name
		}
		if len(missing) > 0 {
			scan.unavailable = append(scan.unavailable, missing...)
			return addUnavailable
		}
		if repaired {
			scan.repaired += len(found)
		}
		scan.calls = append(scan.calls, found...)
		return addCall
	}
	bad := func(raw string) bool {
		if personalLooksLikeBadCall(raw, known) {
			scan.malformed = true
			if scan.reason == "" {
				scan.reason = "JSON nicht lesbar (abgeschnitten, Klammern oder Anführungszeichen fehlerhaft) / JSON could not be read"
			}
			return true
		}
		if personalLooksLikeBadCall(raw, everKnown) {
			scan.unavailable = append(scan.unavailable, personalBadCallName(raw, everKnown))
			return true
		}
		return false
	}
	// inline reads one line of prose from start to lineEnd (1.83, A.3):
	// a call may also stand inside a sentence. An object or array that is
	// no call is kept whole – nothing nested in it is ever run – as is
	// everything in `code` and after words that present an example.
	inline := func(start, lineEnd int) (string, int) {
		var out strings.Builder
		ticks := false
		for i := start; i < lineEnd; {
			c := content[i]
			if c == '`' {
				ticks = !ticks
			}
			if ticks || (c != '{' && c != '[') {
				out.WriteByte(c)
				i++
				continue
			}
			end := personalJSONEnd(content[i:])
			if end == 0 {
				out.WriteByte(c)
				i++
				continue
			}
			raw := content[i : i+end]
			removed := false
			if !personalInlineExample.MatchString(content[start:i]) {
				removed = add(raw, "") != addNone || bad(raw)
			}
			if !removed {
				out.WriteString(raw)
			}
			i += end
			if i > lineEnd {
				// The object ran over several lines: the line goes on after it.
				if nl := strings.IndexByte(content[i:], '\n'); nl >= 0 {
					lineEnd = i + nl
				} else {
					lineEnd = len(content)
				}
			}
		}
		return out.String(), lineEnd
	}
	var answer strings.Builder
	example := false
	for pos := 0; pos < len(content); {
		line, _, _ := strings.Cut(content[pos:], "\n")
		trimmed := strings.TrimLeft(line, " \t")
		start := pos + len(line) - len(trimmed)
		left := content[start:]
		advance := len(line) + 1
		prose := false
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
					if add(raw, "") != addNone || bad(raw) {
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
					raw := left[found[2]:found[3]]
					if add(raw, "") == addNone && !bad(raw) {
						scan.malformed = true
						if scan.reason == "" {
							scan.reason = "der Inhalt von <tool_call> ist kein Aufruf eines angebotenen Werkzeugs / not a call of an offered tool"
						}
					}
					pos = start + found[1]
					continue
				}
				advance = start - pos + found[1]
			} else {
				advance = len(content) - pos
			}
		case !example && trimmed != "" && !strings.HasPrefix(trimmed, ">"):
			prose = true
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
					if add(raw[:end], harmony) != addNone || bad(raw[:end]) {
						pos += advance
						continue
					}
					if prefix > 0 {
						scan.malformed = true
						if scan.reason == "" {
							scan.reason = "der Aufruf nennt kein angebotenes Werkzeug oder seine Argumente sind kein JSON-Objekt / no offered tool or no JSON object"
						}
						pos += advance
						continue
					}
					advance = len(line) + 1
				}
			}
		}
		if prose {
			text, lineEnd := inline(pos, pos+len(line))
			answer.WriteString(text)
			if lineEnd < len(content) {
				answer.WriteByte('\n')
			}
			advance = lineEnd + 1 - pos
		} else {
			answer.WriteString(content[pos:min(pos+advance, len(content))])
		}
		if strings.TrimSpace(line) != "" {
			example = personalTextExample.MatchString(line)
		}
		pos += advance
	}
	scan.rest = answer.String()
	if scan.rest != content {
		scan.rest = strings.TrimSpace(personalBlankLines.ReplaceAllString(scan.rest, "\n\n"))
	}
	return scan
}

var personalBadCallKey = regexp.MustCompile(`(?i)["']?(?:name|action|tool|tool_name|function|fn)["']?\s*:\s*["']([a-z0-9_.-]+)(?:\(\))?["']`)

// A malformed, tool-shaped code block is not user-facing output. Do not
// erase ordinary JSON or explanatory code that never named an offered tool.
func personalLooksLikeBadCall(raw string, known map[string]bool) bool {
	return personalBadCallName(raw, known) != ""
}

func personalBadCallName(raw string, known map[string]bool) string {
	if len(known) == 0 || !strings.HasPrefix(raw, "{") && !strings.HasPrefix(raw, "[") {
		return ""
	}
	if json.Valid([]byte(raw)) {
		return ""
	}
	match := personalBadCallKey.FindStringSubmatch(raw)
	if len(match) == 0 {
		return ""
	}
	return personalCanonicalCallName(match[1], known)
}

// personalArgSuffixes are endings a model adds to a key of the schema
// ("dueDate" for due, "start_time" for start).
var personalArgSuffixes = []string{"datetime", "date", "time", "at"}

func personalArgSpelling(key string) string {
	return strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(key))
}

// personalAlignArgs renames argument keys the schema does not know to the
// one key they plainly mean: other case, "-"/"_", camelCase, a suffix such
// as "date" (1.83, A.4). Only an unambiguous match is renamed, an existing
// key is never overwritten; everything else stays for the schema check.
func personalAlignArgs(args json.RawMessage, params map[string]any) (json.RawMessage, bool) {
	props, _ := params["properties"].(map[string]any)
	if len(props) == 0 {
		return args, false
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(args, &obj) != nil || obj == nil {
		return args, false
	}
	target := map[string]string{}
	claims := map[string]int{}
	for key := range obj {
		if _, ok := props[key]; ok {
			continue
		}
		if t := personalArgTarget(key, props); t != "" {
			if _, taken := obj[t]; !taken {
				target[key] = t
				claims[t]++
			}
		}
	}
	changed := false
	out := make(map[string]json.RawMessage, len(obj))
	for key, value := range obj {
		name := key
		if t, ok := target[key]; ok && claims[t] == 1 {
			name, changed = t, true
		}
		if sub, ok := props[name].(map[string]any); ok && sub["type"] == "object" {
			if aligned, ok := personalAlignArgs(value, sub); ok {
				value, changed = aligned, true
			}
		}
		out[name] = value
	}
	if !changed {
		return args, false
	}
	data, err := json.Marshal(out)
	if err != nil {
		return args, false
	}
	return data, true
}

func personalArgTarget(key string, props map[string]any) string {
	spelling := personalArgSpelling(key)
	match := func(want string) string {
		found := ""
		for p := range props {
			if personalArgSpelling(p) == want {
				if found != "" {
					return "-"
				}
				found = p
			}
		}
		return found
	}
	if found := match(spelling); found != "" {
		if found == "-" {
			return ""
		}
		return found
	}
	for _, suffix := range personalArgSuffixes {
		if stem, ok := strings.CutSuffix(spelling, suffix); ok && len(stem) >= 2 {
			if found := match(stem); found != "" && found != "-" {
				return found
			}
		}
	}
	return ""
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
