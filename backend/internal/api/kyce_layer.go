package api

// The tool layer as Kyce uses it (docs/KYCE.md "Werkzeuge"): which tools
// of the layer Kyce and the PIM tools of MCP get at all, the share levels
// the administrator set, and when a change waits for the person. The
// built-in Kyce (kyce_*.go) and MCP (mcp_pim.go) apply the same rules.

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// kyceLayerTools are the tools of the layer Kyce gets: a new tool of the
// layer is decided here or in kyceLayerExcluded (TestKyceLayerToolsDecided),
// never part of Kyce by itself.
var kyceLayerTools = setOf(
	"docs_search", "docs_read",
	// The readers of the NAS's history (owners and administrators only).
	"activity_log", "monitoring_history", "capacity_forecast", "nvr_events",
	"files_list", "file_read", "files_search", "file_jobs", "my_shares", "search_all", "document_read",
	"folder_create", "file_rename", "file_delete", "file_write", "document_edit", "files_move", "files_organize", "file_copy",
	"mail_folders", "mail_list", "mail_search", "mail_read", "mail_digest", "mail_summarize",
	"mail_draft", "mail_send", "mail_move", "mail_delete",
	"calendar_list", "calendar_search", "calendar_free", "calendar_create", "calendar_update", "calendar_delete", "calendar_invite",
	"contacts_search", "contacts_duplicates", "contacts_create", "contacts_update", "contacts_delete",
	"tasks_list", "tasks_create", "tasks_update", "tasks_complete", "tasks_delete",
	"notes_search", "notes_read", "notes_create", "notes_update",
	"web_search", "web_read", "web_research", "weather", "football",
	"system_status", "notifications", "nas_info", "network_status", "hardware_status", "logs_search", "ups_status",
	"update_status", "storage_overview", "disk_tests", "shares_list", "backup_status", "backup_snapshots", "backup_files",
	"network_diagnostics", "firewall_status", "ping", "speedtest", "accounts_list", "plugins_list",
	"metrics_now", "metrics_history", "smart_history", "raid_status", "container_health",
	"docker_list", "container_logs", "docker_auto_updates", "vm_list", "lxc_list",
	"update_action", "power_action", "volume_action", "disk_test", "share_create",
	"container_action", "app_action", "apps_update_all", "docker_check_updates", "docker_auto_update",
	"vm_action", "lxc_action", "backup_action", "backup_check", "backup_restore_files", "backup_schedule", "stick_backup",
	"ha_diagnostics", "ha_capabilities", "ha_entities", "ha_state", "ha_history", "ha_call", "ha_undo",
)

// kyceLayerExcluded are tools of the layer Kyce never gets, and why.
var kyceLayerExcluded = map[string]string{
	// Routines and the monitoring rules of 1.83 belong to the old agent's
	// state; Kyce keeps its own routines.
	"schedule_create": "routines live in Kyce", "schedule_from_template": "routines live in Kyce",
	"schedule_list": "routines live in Kyce", "schedule_update": "routines live in Kyce",
	"schedule_delete": "routines live in Kyce", "schedule_run": "routines live in Kyce",
	"monitor_rule_list": "monitoring rules of the old agent", "monitor_rule_create": "monitoring rules of the old agent",
	"monitor_rule_update": "monitoring rules of the old agent", "monitor_rule_delete": "monitoring rules of the old agent",
}

func setOf(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// errKyceDenied is a call the rights of the account do not allow.
var errKyceDenied = errors.New("not allowed for this account")

func (s *Server) kyceSettings(u auth.User) pa.Settings {
	return pa.Settings{Shares: s.kyceSharesFor(u)}
}

// kyceShareGate applies the level of the share; card: the change always
// needs the person's approval (a share at "edit").
func (s *Server) kyceShareGate(u auth.User, tool string, args json.RawMessage) (card bool, err error) {
	_, card, err = s.personalShareGate(u, s.kyceSettings(u), tool, args)
	return card, err
}

type kyceCallKey struct{}

// kyceCtx marks a call of Kyce (search_all applies the ceilings of the
// administrator then) and hides the shares at "none" in listings and
// searches.
func (s *Server) kyceCtx(ctx context.Context, u auth.User) context.Context {
	return s.personalShareLock(context.WithValue(ctx, kyceCallKey{}, true), u, s.kyceSettings(u))
}

func kyceCall(ctx context.Context) bool { v, _ := ctx.Value(kyceCallKey{}).(bool); return v }

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// kyceToolAsks: the change of this tool waits for the person's approval.
func (s *Server) kyceToolAsks(u auth.User, tool string, planned personalPlanned) bool {
	t, ok := s.personalModelTool(u, tool)
	if !ok {
		return false
	}
	return s.kyceToolAsksFor(u, t, planned)
}

// kyceToolAsksFor is kyceToolAsks for a tool at hand (also one of Home
// Assistant's MCP server, which the layer does not list).
func (s *Server) kyceToolAsksFor(u auth.User, t *personalModelTool, planned personalPlanned) bool {
	// A mail to someone neither the sender of the answered mail nor in the
	// contacts always waits for the person (owner 07.12.2026), as a mail
	// the model was talked into writing would.
	if t.Name == "mail_send" && len(planned.Warn) > 0 {
		return true
	}
	// An invitation is a mail too: "ask" for sending mail asks for it.
	if t.Name == "calendar_invite" && s.kyceChoice(u, "mail", kyceActSend) == "ask" {
		return true
	}
	return s.kyceChoice(u, kyceAreaOfCap(t.Cap), kyceToolAction(t)) == "ask"
}
