package api

import (
	"context"
	"encoding/json"

	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// 1.76 (PLAN §150, AGENT-PERSOENLICH.md "noch nicht angebunden"): the
// personal Agent reads the activity log, the monitoring history, the
// forecast of the volumes and the events of the cameras – the readers of
// the archived KI-Agent (agent_insight.go), for owners and administrators
// as there, under the right "NAS: Zustand lesen".
func (s *Server) personalInsightModelTools(u auth.User) []*personalModelTool {
	box := &agentToolbox{s: s, user: u}
	var out []*personalModelTool
	for _, t := range box.insightTools() {
		var capID, area string
		switch t.name {
		case "activity_log", "monitoring_history":
			capID, area = "nas.system.read", "system"
		case "capacity_forecast":
			capID, area = "nas.storage.read", "storage"
		case "nvr_events":
			capID, area = "nas.system.read", "system"
		default:
			continue
		}
		lt := t
		out = append(out, &personalModelTool{Name: lt.name, Cap: capID, Area: area, Description: personalDescription(lt.name, lt.description), Params: lt.params,
			read: func(ctx context.Context, _ auth.User, args json.RawMessage) (string, error) {
				if len(args) == 0 || string(args) == "null" {
					args = json.RawMessage(`{}`)
				}
				res, err := lt.own(ctx, nil, args)
				if err != nil {
					return "", err
				}
				return res.Text, nil
			}})
	}
	return out
}
