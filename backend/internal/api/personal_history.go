package api

import (
	"slices"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

type personalTurn struct{ Prompt, Answer string }

// History is always scoped to one canonical source set. An adapter must separately obtain
// permission to disclose history or memory to an external model.
func (s *Server) personalChatContext(u auth.User, r pa.Request) ([]personalTurn, []string, error) {
	var turns []personalTurn
	var memory []string
	if r.Tool != "chat.ask" {
		return nil, nil, errPersonalDenied
	}
	err := s.personalTxn(u, false, func(a *personalAccount) error {
		scope := personalDigest(r.Sources)
		current := slices.IndexFunc(a.Jobs, func(j pa.Job) bool { return j.Request.RequestID == r.RequestID && j.Request.ChatID == r.ChatID })
		if current < 0 {
			return errPersonalMissing
		}
		for i := current - 1; i >= 0 && len(turns) < 8; i-- {
			j := a.Jobs[i]
			plan := a.Plans[j.ID]
			if plan == nil || len(plan.Steps) == 0 || r.ChatID == "" || j.Request.ChatID != r.ChatID || j.Request.RequestID == r.RequestID || personalDigest(j.Request.Sources) != scope {
				continue
			}
			last := plan.Steps[len(plan.Steps)-1]
			switch {
			case last == "chat.ask" && (len(plan.Steps) == 1 && j.Request.Tool == "chat.ask" || j.Parent != "") && j.Status == "done" && j.Result != nil:
				turns = append(turns, personalTurn{Prompt: personalLimitText(j.Request.Prompt, 1024), Answer: personalLimitText(j.Result.Text, 2048)})
			case j.Parent != "" && last != "chat.ask":
				// 1.45: what became of a change the Agent proposed, so that
				// the next answer knows (no prompt: the person wrote none).
				what := j.Status
				if j.Result != nil {
					what += ": " + j.Result.Title
				}
				turns = append(turns, personalTurn{Answer: personalLimitText("[Agent-Vorschlag "+last+"] "+what, 512)})
			}
		}
		slices.Reverse(turns)
		available := 8192
		// 1.59: with their ids, so that memory_save can replace one.
		for _, e := range personalMemoryEntries(a) {
			v := e.ID + ": " + e.Text
			if len(v) > available {
				break
			}
			memory = append(memory, v)
			available -= len(v)
		}
		return nil
	})
	return turns, memory, err
}
