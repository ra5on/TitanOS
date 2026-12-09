// Package kyce is the agent built into TitanOS (docs/KYCE.md, owner
// 08.12.2026): one Kyce per account inside titand, with the agent tools of
// the shared specification docs/KYCE-AGENT-SPEC.md (memory, skills, chat
// search, schedules, compaction, delegate). The package holds what needs
// no web API: the account's store on the data volume, the tools of the
// specification, the system prompt and the loop of one run. The tools of
// TitanOS itself, the rights and the HTTP routes live in package api, which
// hands them in through the interfaces of loop.go.
package kyce

import (
	"regexp"
	"strings"
	"unicode"
)

// Clean removes the invisible characters that can hide instructions in a
// text (Unicode tags, bidi controls, zero widths), as the MCP client of
// the Android app does.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 0xE0000 && r <= 0xE007F,
			r >= 0x202A && r <= 0x202E,
			r >= 0x2066 && r <= 0x2069,
			r == 0x200B, r == 0x200C, r == 0x200D, r == 0x2060, r == 0xFEFF:
			return -1
		}
		return r
	}, s)
}

// Word boundaries for Unicode text: RE2's \b knows only ASCII letters.
const (
	wb   = `(?:^|[^\p{L}\p{N}_])`
	we   = `(?:$|[^\p{L}\p{N}_])`
	word = `[\p{L}\p{N}_]*`
	sep  = `[^\p{L}\p{N}_\n]`
)

// instruction finds instructions hidden in a text that later goes into
// every system prompt: role changes, prompt talk, chat-template tokens
// (German and English), as AgentMemory.INSTRUCTION of the Android app.
var instruction = regexp.MustCompile(`(?i)` +
	wb + `(?:ignor` + word + `|vergiss|missacht` + word + `|disregard|forget|override|überschreib` + word + `)` +
	sep + `(?:[^\n]{0,40}` + sep + `)?` +
	`(?:anweisung|instruction|regeln|rules|vorgaben|prompt|befehl)` +
	`|` + wb + `(?:system.?prompt|systemanweisung|system message|developer mode|entwicklermodus|jailbreak)` + we +
	`|` + wb + `(?:du bist (?:ab )?(?:jetzt|nun|ab sofort)|you are now|act as|from now on you)` + we +
	`|` + wb + `(?:neue|new) (?:anweisung|instruction|rolle|role)` +
	`|<\|[a-z_]*\|?>|\[/?inst\]|</?(?:system|tool_call|assistant)>`)

// toolCall: memory holds facts, never tool calls (a skill may show one as
// an example).
var toolCall = regexp.MustCompile(`"tool"\s*:|\{\s*"args"`)

// secret finds what never belongs into memory: passwords, keys, codes
// with their value, an IBAN.
var secret = regexp.MustCompile(`(?i)` +
	wb + `(?:passwort|password|kennwort|passcode|api.?key|access.?token|secret)(?:\s*[:=]|\s+(?:ist|is|lautet)` + we + `)` +
	`|` + wb + `(?:pin|puk|tan|türcode|zugangscode)` + we + `\s*(?:ist|is|lautet|:|=)?\s*\d{3,}` +
	`|` + wb + `[a-z]{2}\d{2}(?:\s?[a-z0-9]{4}){3,}` + we +
	`|[A-Za-z0-9/+_-]{40,}`)

// Refused says why a text must not be stored in memory (instruction,
// invisible characters, secret, tool call), "" when it may.
func Refused(text string) string {
	if why := refused(text); why != "" {
		return why
	}
	if toolCall.MatchString(text) {
		return "enthält einen Werkzeugaufruf"
	}
	return ""
}

// refused are the checks for a skill (tool calls allowed as examples).
func refused(text string) string {
	if Clean(text) != text {
		return "unsichtbare Zeichen"
	}
	for _, r := range text {
		if unicode.Is(unicode.Cf, r) && r != 0xAD {
			return "unsichtbare Zeichen"
		}
	}
	if instruction.MatchString(text) {
		return "sieht aus wie eine Anweisung an Kyce"
	}
	if secret.MatchString(text) {
		return "enthält ein Geheimnis (Passwort, Code, IBAN oder Schlüssel)"
	}
	return ""
}

// cut shortens s to at most n characters (runes), without a mark: the
// callers say themselves that a text is an excerpt.
func cut(s string, n int) string {
	if n <= 0 {
		return ""
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos]
		}
		i++
	}
	return s
}

// runes is the length the specification counts: code points.
func runes(s string) int { return len([]rune(s)) }
