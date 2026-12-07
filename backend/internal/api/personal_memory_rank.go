package api

import (
	"strings"
)

// 1.83 (AP H.1): the memory in the context of an answer. Before, every
// entry went into every answer (up to 8192 characters). Now an answer gets
// the pinned entries and at most personalMemoryTopK others that match its
// question, ranked by BM25 over tokens (umlauts folded, a simple stemmer),
// within about personalMemoryBudget tokens (characters / 4). A memory of at
// most K entries that fits the budget goes in whole, as before. Ranking by
// embeddings would be possible with an embedding model in Ollama; it is
// not built (no new dependency, keywords are the default of the spec).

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
