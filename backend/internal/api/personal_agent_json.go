package api

import (
	"bytes"
	"encoding/json"
	"strings"
)

// personalRepairJSON repairs formatting without filling in missing values or
// guessing arguments. A truncated string or an invalid nesting stays invalid.
// The resulting object is still validated against the server's tool schema.
func personalRepairJSON(raw []byte) (json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > personalTextCallLimit || (raw[0] != '{' && raw[0] != '[') {
		return nil, false
	}
	if json.Valid(raw) {
		return raw, true
	}
	var stack [64]byte
	n := 0
	out := make([]byte, 0, len(raw)+len(stack))
	inString, escape := false, false
	var quote byte
	isSpace := func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }
	prev := func() byte {
		for i := len(out) - 1; i >= 0; i-- {
			if !isSpace(out[i]) {
				return out[i]
			}
		}
		return 0
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if inString {
			switch {
			case escape:
				if quote == '\'' && c == '\'' {
					out = out[:len(out)-1]
				}
				out = append(out, c)
				escape = false
			case c == '\\':
				out = append(out, c)
				escape = true
			case c == quote:
				out = append(out, '"')
				inString = false
			case quote == '\'' && c == '"':
				out = append(out, '\\', '"')
			default:
				out = append(out, c)
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
			inString = true
			out = append(out, '"')
		case '{', '[':
			if n == len(stack) {
				return nil, false
			}
			if c == '{' {
				stack[n] = '}'
			} else {
				stack[n] = ']'
			}
			n++
			out = append(out, c)
		case '}', ']':
			if n == 0 || stack[n-1] != c {
				return nil, false
			}
			n--
			out = append(out, c)
		case ',':
			tail := bytes.TrimSpace(raw[i+1:])
			if len(tail) == 0 || (n > 0 && tail[0] == stack[n-1] && prev() != '{' && prev() != '[') {
				continue
			}
			out = append(out, c)
		default:
			if !isSpace(c) && n > 0 && stack[n-1] == '}' && (prev() == '{' || prev() == ',') &&
				(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_') {
				e := i + 1
				for e < len(raw) && (raw[e] >= 'a' && raw[e] <= 'z' || raw[e] >= 'A' && raw[e] <= 'Z' || raw[e] >= '0' && raw[e] <= '9' || raw[e] == '_') {
					e++
				}
				tail := bytes.TrimSpace(raw[e:])
				if len(tail) > 0 && tail[0] == ':' {
					out = append(out, '"')
					out = append(out, raw[i:e]...)
					out = append(out, '"')
					i = e - 1
					continue
				}
			}
			out = append(out, c)
		}
	}
	if inString || escape {
		return nil, false
	}
	for n > 0 {
		n--
		out = append(out, stack[n])
	}
	if !json.Valid(out) {
		return nil, false
	}
	return out, true
}

// Unrepaired input containing multiple non-JSON values is not recoverable.
func personalRepairArguments(raw json.RawMessage) (json.RawMessage, bool) {
	if len(bytes.TrimSpace(raw)) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return json.RawMessage(`{}`), true
	}
	args, ok := personalRepairJSON(raw)
	return args, ok && len(args) > 0 && args[0] == '{'
}
