package api

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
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

// personalStep is one step of an answer as the person sees it.
type personalStep struct {
	Tool   string `json:"tool"`
	Detail string `json:"detail,omitempty"`
	// Hits of a search; -1 not a search.
	Hits int `json:"hits"`
	// Error is why the step failed ("the page answered 403").
	Error string `json:"error,omitempty"`
	// Asked is a step that waits for the person's approval.
	Asked bool `json:"asked,omitempty"`
}

// personalStepOf words one call of the model from its result.
func personalStepOf(name string, args json.RawMessage, text string, stop bool) (personalStep, bool) {
	st := personalStep{Tool: name, Detail: personalActivityDetail(name, args), Hits: -1}
	if stop {
		st.Asked = true
		return st, false
	}
	var out struct {
		Error   string            `json:"error"`
		Results []json.RawMessage `json:"results"`
		Page    *struct {
			Text string `json:"text"`
		} `json:"page"`
	}
	_ = json.Unmarshal([]byte(text), &out)
	if out.Error != "" {
		st.Error = out.Error
		return st, false
	}
	if strings.HasPrefix(strings.TrimSpace(text), `{"error"`) {
		st.Error = "error"
		return st, false
	}
	ok := false
	switch name {
	case "web_search":
		st.Hits = len(out.Results)
	case "web_read":
		// An empty page (a script page, a block page) is no source.
		if out.Page == nil || len(strings.TrimSpace(out.Page.Text)) < 200 {
			st.Error = "empty page"
		} else {
			ok = true
		}
	}
	return st, ok
}

var (
	personalProofTime  = regexp.MustCompile(`\b([01]?\d|2[0-3])[:.]([0-5]\d)\b(\s*Uhr)?|\b([01]?\d|2[0-3])\s*Uhr\b`)
	personalProofDate  = regexp.MustCompile(`\b([0-3]?\d)\.\s?([01]?\d)\.(\d{2,4})?`)
	personalProofISO   = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})(?:T(\d{2}):(\d{2}))?`)
	personalProofValue = regexp.MustCompile(`(-?\d+(?:[.,]\d+)?)\s*(°\s?C|°|%|km/h|m/s|mm|€|EUR|Euro|Grad|Prozent)`)
	personalProofNum   = regexp.MustCompile(`-?\d+(?:[.,]\d+)?`)
)

type personalProofIndex struct {
	times map[int]bool // minutes of the day
	dates map[int]bool // month*100+day
	nums  []float64
}

func personalProofOf(corpus string) personalProofIndex {
	ix := personalProofIndex{times: map[int]bool{}, dates: map[int]bool{}}
	for _, m := range personalProofTime.FindAllStringSubmatch(corpus, -1) {
		if h, mm, ok := personalProofClock(m); ok {
			ix.times[h*60+mm] = true
		}
	}
	for _, m := range personalProofISO.FindAllStringSubmatch(corpus, -1) {
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		ix.dates[mo*100+d] = true
		if m[4] != "" {
			h, _ := strconv.Atoi(m[4])
			mm, _ := strconv.Atoi(m[5])
			ix.times[h*60+mm] = true
		}
	}
	for _, m := range personalProofDate.FindAllStringSubmatch(corpus, -1) {
		d, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		ix.dates[mo*100+d] = true
	}
	for _, n := range personalProofNum.FindAllString(corpus, -1) {
		if v, err := strconv.ParseFloat(strings.ReplaceAll(n, ",", "."), 64); err == nil {
			ix.nums = append(ix.nums, v)
		}
	}
	return ix
}

func personalProofClock(m []string) (int, int, bool) {
	if m[1] != "" {
		h, _ := strconv.Atoi(m[1])
		mm, _ := strconv.Atoi(m[2])
		return h, mm, true
	}
	if m[4] != "" {
		h, _ := strconv.Atoi(m[4])
		return h, 0, true
	}
	return 0, 0, false
}

// personalUnproven are the facts of an answer that stand nowhere in what
// it read (at most six, in the order of the answer). Values with a unit
// may differ by one (rounding); times and dates must match.
func personalUnproven(answer, corpus string) []string {
	ix := personalProofOf(corpus)
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if !slices.Contains(out, s) && len(out) < 6 {
			out = append(out, s)
		}
	}
	// Dates first: "29.11." must not be read as the time 29.11 below.
	dateSpans := personalProofDate.FindAllStringSubmatchIndex(answer, -1)
	inDate := func(at int) bool {
		for _, sp := range dateSpans {
			if at >= sp[0] && at < sp[1] {
				return true
			}
		}
		return false
	}
	for _, sp := range dateSpans {
		m := answer[sp[0]:sp[1]]
		parts := personalProofDate.FindStringSubmatch(m)
		d, _ := strconv.Atoi(parts[1])
		mo, _ := strconv.Atoi(parts[2])
		if d < 1 || d > 31 || mo < 1 || mo > 12 {
			continue
		}
		if !ix.dates[mo*100+d] {
			add(m)
		}
	}
	for _, sp := range personalProofTime.FindAllStringSubmatchIndex(answer, -1) {
		if inDate(sp[0]) {
			continue
		}
		m := personalProofTime.FindStringSubmatch(answer[sp[0]:sp[1]])
		h, mm, ok := personalProofClock(m)
		// A value with a unit ("2.3 °C") is no time.
		rest := strings.TrimLeftFunc(answer[sp[1]:], unicode.IsSpace)
		if !ok || personalProofValue.MatchString(answer[sp[0]:min(len(answer), sp[1]+8)]) && !strings.HasPrefix(rest, "Uhr") && m[3] == "" && m[4] == "" {
			continue
		}
		if !ix.times[h*60+mm] {
			add(answer[sp[0]:sp[1]])
		}
	}
	for _, m := range personalProofValue.FindAllStringSubmatch(answer, -1) {
		v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		if err != nil {
			continue
		}
		found := false
		for _, n := range ix.nums {
			if math.Abs(n-v) <= 1 {
				found = true
				break
			}
		}
		if !found {
			add(m[0])
		}
	}
	return out
}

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
