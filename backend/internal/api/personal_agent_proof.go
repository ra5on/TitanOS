package api

import (
	"regexp"
	"strings"
)

// Checks of an answer (1.54, PLAN §142, owner 29.11.2026: "Das ist die
// Quelle https://www.kicker.de/bundesliga/spieltag" – the page said
// 19.30 Uhr, the Agent 18 Uhr):
//
//   - the steps of the answer, for "Details": each search with its words
//     and hits, each page with its result or the reason it failed;
//   - the Belegprüfung: times, dates and values with a unit in the answer
//     that stand in nothing the answer read get a note under it;
//   - snippets: of a long page only the parts that match the question, so
//     that two or more pages fit into the window of a small model.

var (
	personalProofTime  = regexp.MustCompile(`\b([01]?\d|2[0-3])[:.]([0-5]\d)\b(\s*Uhr)?|\b([01]?\d|2[0-3])\s*Uhr\b`)
	personalProofValue = regexp.MustCompile(`(-?\d+(?:[.,]\d+)?)\s*(°\s?C|°|%|km/h|m/s|mm|€|EUR|Euro|Grad|Prozent)`)
)

var personalSnippetWord = regexp.MustCompile(`[\p{L}\p{N}]{4,}`)

// personalStopWords are words too common to pick a part of a page.
var personalStopWords = map[string]bool{
	"heute": false, "welche": true, "welcher": true, "welches": true, "wann": true, "wird": true, "sind": true,
	"habe": true, "haben": true, "kannst": true, "bitte": true, "mir": true, "mich": true, "eine": true, "einen": true,
	"einem": true, "einer": true, "dass": true, "nicht": true, "noch": true, "auch": true, "what": true, "when": true,
	"which": true, "will": true, "does": true, "with": true, "from": true, "this": true, "that": true, "about": true,
}

// personalSnippets keeps of a long page the parts that name words of the
// question, times or numbers, with the line before and after, up to
// limit bytes. Nothing matches: the beginning of the page.
func personalSnippets(text, question string, limit int) string {
	if len(text) <= limit {
		return text
	}
	var words []string
	for _, w := range personalSnippetWord.FindAllString(strings.ToLower(question), -1) {
		if !personalStopWords[w] {
			words = append(words, w)
		}
	}
	lines := strings.Split(text, "\n")
	if len(lines) < 8 {
		// One long line: sentences instead.
		lines = strings.SplitAfter(text, ". ")
	}
	keep := make([]bool, len(lines))
	score := func(l string) int {
		low := strings.ToLower(l)
		n := 0
		for _, w := range words {
			if strings.Contains(low, w) {
				n += 2
			}
		}
		if personalProofTime.MatchString(l) || personalProofValue.MatchString(l) {
			n++
		}
		return n
	}
	any := false
	for i, l := range lines {
		if score(l) >= 2 {
			any = true
			for j := max(0, i-1); j <= min(len(lines)-1, i+1); j++ {
				keep[j] = true
			}
		}
	}
	if !any {
		return personalClip(text, limit)
	}
	var b strings.Builder
	gap := false
	for i, l := range lines {
		if !keep[i] {
			gap = true
			continue
		}
		if gap && b.Len() > 0 {
			b.WriteString("\n[…]\n")
		}
		gap = false
		if b.Len()+len(l) > limit {
			break
		}
		b.WriteString(strings.TrimRight(l, "\n"))
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}
