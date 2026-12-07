package api

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/files"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.91: one search over the person's own data. Files (names in every root
// the Agent may use, contents through the full-text index where it is on),
// mails, notes, events and contacts – each only with its own right. The
// sources run side by side under one time limit; what did not answer in
// time is named, never guessed.

const searchAllLimit = 25 * time.Second

func searchWords(q string) []string {
	stop := map[string]bool{"der": true, "die": true, "das": true, "von": true, "vom": true, "mit": true, "und": true, "oder": true,
		"den": true, "dem": true, "des": true, "ein": true, "eine": true, "einen": true, "meine": true, "mein": true, "meinen": true,
		"für": true, "fuer": true, "the": true, "and": true, "aus": true, "zum": true, "zur": true, "im": true, "in": true, "am": true}
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !(r == '-' || r == '_' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r > 127)
	}) {
		w = strings.Trim(w, ".-_")
		if utf8.RuneCountInString(w) >= 3 && !stop[w] && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

type searchHit struct {
	Source  string `json:"source"` // file
	Root    string `json:"root,omitempty"`
	Path    string `json:"path,omitempty"`
	Name    string `json:"name,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Changed string `json:"modified,omitempty"`
	Excerpt string `json:"excerpt,omitempty"`
	score   int
}

// searchFiles looks for the words in names (every root) and contents (where
// the index is on), and ranks by how many words a hit holds.
func (s *Server) searchFiles(ctx context.Context, u auth.User, v pa.Settings, words []string) ([]searchHit, []string) {
	env := s.toolEnv()
	area := s.filesArea()
	var mu sync.Mutex
	hits := map[string]*searchHit{}
	var notes []string
	blocked := s.personalShareBlocker(u, v)
	add := func(root files.Root, e files.FoundEntry, excerpt bool) {
		if e.Dir || hiddenPath(e.Path) || blocked(root.ID, e.Path) {
			return
		}
		key := root.ID + "\x00" + e.Path
		mu.Lock()
		defer mu.Unlock()
		h := hits[key]
		if h == nil {
			h = &searchHit{Source: "file", Root: root.ID, Path: e.Path, Name: path.Base(e.Path), Size: e.Size}
			if !e.Modified.IsZero() {
				h.Changed = e.Modified.Format("2006-01-02")
			}
			hits[key] = h
		}
		if excerpt && e.Excerpt != "" {
			h.Excerpt = personalLimitText(e.Excerpt, 240)
			h.score += 2
		}
	}
	// The longest words carry the most meaning; names are searched for them.
	byLength := slices.Clone(words)
	sort.SliceStable(byLength, func(i, j int) bool { return len(byLength[i]) > len(byLength[j]) })
	if len(byLength) > 3 {
		byLength = byLength[:3]
	}
	var wg sync.WaitGroup
	// At most four walks at a time: the disks stay usable for everyone else.
	slots := make(chan struct{}, 4)
	for _, root := range env.fileRoots(u) {
		if root.Kind == "stick" || root.Kind == "usb" || personalShareLevel(v, root.ID) == shareNone {
			continue
		}
		for _, w := range byLength {
			wg.Add(1)
			go func(root files.Root, w string) {
				defer wg.Done()
				slots <- struct{}{}
				defer func() { <-slots }()
				res, err := env.files.Search(ctx, root, files.SearchOptions{Query: w})
				if err != nil {
					return
				}
				for _, e := range res.Entries {
					add(root, e, false)
				}
			}(root, w)
		}
		wg.Add(1)
		go func(root files.Root) {
			defer wg.Done()
			res, err := area.contentSearch(ctx, root, files.SearchOptions{Query: strings.Join(words, " ")})
			if err != nil {
				return
			}
			for _, e := range res.Entries {
				add(root, e, true)
			}
		}(root)
	}
	wg.Wait()
	if ctx.Err() != nil {
		notes = append(notes, "Die Dateisuche wurde nach der Zeitgrenze abgebrochen; es kann weitere Treffer geben.")
	}
	out := make([]searchHit, 0, len(hits))
	for _, h := range hits {
		name := strings.ToLower(h.Path)
		for _, w := range words {
			if strings.Contains(name, w) {
				h.score += 3
			}
		}
		out = append(out, *h)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		return out[i].Changed > out[j].Changed
	})
	if len(out) > 20 {
		out = out[:20]
	}
	return out, notes
}

func (s *Server) personalSearchModelTools(u auth.User) []*personalModelTool {
	return []*personalModelTool{{
		Name: "search_all", Cap: "nas.files.read", Area: "files",
		Description: personalToolDE["search_all"],
		Params: schema(map[string]any{
			"query": map[string]any{"type": "string", "minLength": 2, "maxLength": 200, "description": "Stichwörter, gern mit Synonymen: Telekom Rechnung März"},
		}, "query"),
		read: s.personalSearchAll,
	}}
}

func (s *Server) personalSearchAll(ctx context.Context, u auth.User, args json.RawMessage) (string, error) {
	var in struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", err
	}
	words := searchWords(in.Query)
	if len(words) == 0 {
		return "", fmt.Errorf("give at least one word of three letters")
	}
	ctx, cancel := context.WithTimeout(ctx, searchAllLimit)
	defer cancel()
	v := s.personalSettingsOf(u)
	allowed := func(capID string) bool {
		c, err := s.personalEffective(u, capID)
		return err == nil && c.Effective != pa.Never
	}
	// A Kyce instance (1.92): the administrator's ceilings and share levels.
	if kyceInstanceCall(ctx) {
		v = s.kyceSettings(u)
		allowed = func(capID string) bool { return s.kyceAllows(u, capID, false) }
	}
	type part struct {
		title, text string
	}
	var mu sync.Mutex
	var parts []part
	var notes []string
	var wg sync.WaitGroup
	run := func(title, tool string, args any) {
		mt, ok := s.personalModelTool(u, tool)
		if !ok || mt.read == nil || !allowed(mt.Cap) {
			return
		}
		raw, _ := json.Marshal(args)
		wg.Add(1)
		go func() {
			defer wg.Done()
			text, err := mt.read(ctx, u, raw)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				notes = append(notes, title+": nicht durchsucht ("+personalLimitText(err.Error(), 160)+")")
				return
			}
			parts = append(parts, part{title, personalLimitText(text, 2500)})
		}()
	}
	q := strings.Join(words, " ")
	run("Mails", "mail_search", map[string]any{"query": q})
	run("Notizen", "notes_search", map[string]any{"query": q})
	run("Kontakte", "contacts_search", map[string]any{"query": q})
	now := time.Now().In(s.personalZone())
	run("Termine", "calendar_search", map[string]any{"query": words[0], "from": now.AddDate(-1, 0, 0).Format("2006-01-02"), "to": now.AddDate(0, 0, 30).Format("2006-01-02")})
	var found []searchHit
	if allowed("nas.files.read") {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hits, n := s.searchFiles(ctx, u, v, words)
			mu.Lock()
			found = hits
			notes = append(notes, n...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	order := map[string]int{"Mails": 0, "Notizen": 1, "Termine": 2, "Kontakte": 3}
	sort.SliceStable(parts, func(i, j int) bool { return order[parts[i].title] < order[parts[j].title] })
	var b strings.Builder
	fmt.Fprintf(&b, "Gesucht nach: %s\n", q)
	files, _ := json.Marshal(found)
	fmt.Fprintf(&b, "\n## Dateien (%d, beste zuerst; mit file_read oder document_read öffnen)\n%s\n", len(found), files)
	for _, p := range parts {
		fmt.Fprintf(&b, "\n## %s\n%s\n", p.title, p.text)
	}
	if len(notes) > 0 {
		b.WriteString("\n" + strings.Join(notes, "\n"))
	}
	return b.String(), nil
}
