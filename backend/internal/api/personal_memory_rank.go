package api

import (
	"math"
	"slices"
	"strings"
	"unicode"

	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.83 (AP H.1): the memory in the context of an answer. Before, every
// entry went into every answer (up to 8192 characters). Now an answer gets
// the pinned entries and at most personalMemoryTopK others that match its
// question, ranked by BM25 over tokens (umlauts folded, a simple stemmer),
// within about personalMemoryBudget tokens (characters / 4). A memory of at
// most K entries that fits the budget goes in whole, as before. Ranking by
// embeddings would be possible with an embedding model in Ollama; it is
// not built (no new dependency, keywords are the default of the spec).

const (
	personalMemoryTopK = 12
	// personalMemoryBudget is the memory's share of the context in
	// characters: about 2000 tokens at 4 characters per token.
	personalMemoryBudget = 2000 * 4
)

// personalMemoryStop are words too common to rank by (German and English).
var personalMemoryStop = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`der die das den dem des ein eine einer einen einem eines und oder aber
		ist sind war waren bin bist hat habe haben hatte wird werden wurde ich du er sie es wir ihr mein meine
		meiner meinen meinem dein deine sein seine ihre unser mir mich dir dich uns euch mit von vom zu zum zur
		im in an am auf aus bei fuer ueber unter nach vor wie was wer wo wann warum welche welcher welches
		nicht kein keine noch schon auch nur so ja nein bitte mal denn dann wenn dass als um bis
		the a an and or but is are was were be been i you he she it we they my your his her our their me
		him us them of to in on at for with from by as that this what who where when why how not no yes
		please do does did have has had can could will would`) {
		personalMemoryStop[w] = true
	}
}

// personalMemorySuffixes are cut from a word, longest first, while at least
// three letters remain: "Backups" and "Backup", "Sicherungen" and
// "Sicherung" meet.
var personalMemorySuffixes = []string{"ungen", "heiten", "keiten", "ung", "heit", "keit", "lich", "isch", "ing", "ern", "en", "er", "es", "em", "ed", "e", "n", "s"}

// personalMemoryStem folds umlauts and cuts one common ending.
func personalMemoryStem(w string) string {
	w = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(strings.ToLower(w))
	if len(w) <= 4 || strings.IndexFunc(w, unicode.IsDigit) >= 0 {
		return w
	}
	// Two cuts at most: "Routers" and "Router" meet at "rout".
	for range 2 {
		cut := false
		for _, suf := range personalMemorySuffixes {
			if strings.HasSuffix(w, suf) && len(w)-len(suf) >= 3 {
				w, cut = w[:len(w)-len(suf)], true
				break
			}
		}
		if !cut {
			break
		}
	}
	return w
}

// personalMemoryTokens are the stems of a text without stop words; digits
// stay (an IP 192.168.10.10 gives 192, 168, 10).
func personalMemoryTokens(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		w = strings.ToLower(w)
		if personalMemoryStop[strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(w)] {
			continue
		}
		if len([]rune(w)) < 2 && strings.IndexFunc(w, unicode.IsDigit) < 0 {
			continue
		}
		out = append(out, personalMemoryStem(w))
	}
	return out
}

// personalMemoryScores are the BM25 scores (k1 1.2, b 0.75) of the
// entries for the query; 0 is no match.
func personalMemoryScores(entries []pa.MemoryEntry, query string) []float64 {
	scores := make([]float64, len(entries))
	terms := personalMemoryTokens(query)
	if len(terms) == 0 || len(entries) == 0 {
		return scores
	}
	slices.Sort(terms)
	terms = slices.Compact(terms)
	docs := make([]map[string]int, len(entries))
	lengths := make([]int, len(entries))
	total := 0
	df := map[string]int{}
	for i, e := range entries {
		docs[i] = map[string]int{}
		for _, tok := range personalMemoryTokens(e.Text) {
			docs[i][tok]++
			lengths[i]++
		}
		total += lengths[i]
		for tok := range docs[i] {
			df[tok]++
		}
	}
	n := float64(len(entries))
	avg := math.Max(float64(total)/n, 1)
	const k1, b = 1.2, 0.75
	for i := range entries {
		for _, term := range terms {
			tf := float64(docs[i][term])
			if tf == 0 {
				continue
			}
			idf := math.Log(1 + (n-float64(df[term])+0.5)/(float64(df[term])+0.5))
			scores[i] += idf * tf * (k1 + 1) / (tf + k1*(1-b+b*float64(lengths[i])/avg))
		}
	}
	return scores
}

// personalMemoryLine is an entry as the model sees it: with its id, so
// that memory_save can replace it.
func personalMemoryLine(e pa.MemoryEntry) string { return e.ID + ": " + e.Text }

// personalMemorySelect is the memory of one answer: the pinned entries,
// then the K best matches of the query, all within the budget. A memory
// of at most K entries within the budget goes in whole, in its order.
func personalMemorySelect(entries []pa.MemoryEntry, query string, k, budget int) []string {
	total := 0
	for _, e := range entries {
		total += len(personalMemoryLine(e))
	}
	var out []string
	add := func(e pa.MemoryEntry) bool {
		line := personalMemoryLine(e)
		if len(line) > budget {
			return false
		}
		out = append(out, line)
		budget -= len(line)
		return true
	}
	if len(entries) <= k && total <= budget {
		for _, e := range entries {
			add(e)
		}
		return out
	}
	for _, e := range entries {
		if e.Pinned {
			add(e)
		}
	}
	scores := personalMemoryScores(entries, query)
	order := make([]int, 0, len(entries))
	for i, e := range entries {
		if !e.Pinned && scores[i] > 0 {
			order = append(order, i)
		}
	}
	// Best first; equal scores keep the newer entry (later in the list).
	slices.SortStableFunc(order, func(a, b int) int {
		switch {
		case scores[a] > scores[b]:
			return -1
		case scores[a] < scores[b]:
			return 1
		}
		return b - a
	})
	taken := 0
	for _, i := range order {
		if taken >= k {
			break
		}
		if add(entries[i]) {
			taken++
		}
	}
	return out
}

// personalMemorySourceOf is where an entry came from; an entry of a version
// before 1.83 has no Source and counts as who wrote it.
func personalMemorySourceOf(e pa.MemoryEntry) string {
	switch {
	case e.Source != "":
		return e.Source
	case e.From == "agent":
		return "agent"
	}
	return "you"
}
