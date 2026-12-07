package api

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"

	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

//go:embed kyce-catalog.json
var kyceCatalogJSON []byte

type kyceCapability struct{ Platform, ID, Title, Description, Example string }

var kyceCatalog = func() []kyceCapability {
	var rows []kyceCapability
	if err := json.Unmarshal(kyceCatalogJSON, &rows); err != nil {
		panic(err)
	}
	return rows
}()

func kyceGuides(query, platform string) string {
	var result []string
	words := strings.Fields(strings.ToLower(query))
	for _, r := range kyceCatalog {
		if r.Platform != platform {
			continue
		}
		title := strings.ToLower(r.ID + " " + r.Title)
		for _, w := range words {
			if len(w) >= 4 && strings.Contains(title, w) {
				result = append(result, r.Platform+" · "+r.Title+" · "+personalLimitText(r.Description, 300)+" "+r.Example)
				break
			}
		}
		if len(result) == 3 {
			break
		}
	}
	return strings.Join(result, "\n")
}

// A person can explicitly attach an authorized NAS read to a question
// for the handset model. ASK uses the original NAS workflow instead.
func (s *Server) kyceSource(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tool string          `json:"tool"`
		Args json.RawMessage `json:"args"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	switch in.Tool {
	// 1.89: the phone may use TitanOS's web search (own SearXNG or DuckDuckGo) and page reader
	// as its search service; the same "Internet" permission of the account applies.
	// 1.91: the search over all own data and reading the documents it finds, and the newest mails
	// of T-Mail ("Habe ich neue E-Mails?" without a mailbox on the phone).
	case "calendar_search", "contacts_search", "notes_search", "mail_search", "files_search", "web_search", "web_read",
		"search_all", "files_list", "file_read", "document_read", "mail_list":
	default:
		personalRespond(w, nil, errPersonalDenied)
		return
	}
	u := currentUser(r)
	tool, ok := s.personalModelTool(u, in.Tool)
	if !ok || tool.Change || tool.read == nil {
		personalRespond(w, nil, errPersonalDenied)
		return
	}
	err := s.personalTxn(u, false, func(a *personalAccount) error {
		if a.Settings.Paused || a.Settings.Kill != nil {
			return errPersonalDenied
		}
		for _, c := range s.personalCaps(u, a) {
			if c.ID == tool.Cap && c.Effective == pa.Auto {
				return nil
			}
		}
		return errPersonalDenied
	})
	if err != nil {
		personalRespond(w, nil, err)
		return
	}
	// 1.91: the levels of the file roots hold for the phone as well.
	if _, _, err := s.personalShareGate(u, s.personalSettingsOf(u), in.Tool, in.Args); err != nil {
		// Kyce names the share and offers "Was darf Kyce auf TitanOS?".
		writeError(w, http.StatusForbidden, "agent_share", err.Error())
		return
	}
	text, err := tool.read(r.Context(), u, in.Args)
	personalRespond(w, map[string]string{"text": personalLimitText(text, 12000)}, err)
}
