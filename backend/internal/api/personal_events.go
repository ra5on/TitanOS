package api

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/notify"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.76 (PLAN §150, "eigenständig arbeiten"): a scheduled task can start
// when the NAS reports something – a failed backup, a disk in trouble, a
// container that stopped – instead of at a time. The run is an ordinary
// chat.ask in the task's chat with the message added as its reason; rights
// and cards as always. Only owners and administrators, who see these
// messages in the bell anyway.

// personalEventGroups name the messages of each group (notify kinds).
var personalEventGroups = map[string][]string{
	"backup": {"backup_failed", "backup_incomplete", "backup_overdue", "backup_ha_overdue", "backup_check_failed", "backup_probe_failed",
		"replication_failed", "config_backup_failed", "config_backup_no_volume", "vm_backup_undo_failed", "snapshot_restore_failed"},
	"disks": {"volume_degraded", "volume_failed", "volume_missing", "volume_full", "volume_mismatch", "volume_locked", "volume_cache_missing",
		"disk_unhealthy", "disk_wear", "disk_test_failed", "disk_hot", "stick_error", "system_data_volume_missing", "volume_disk_remove_failed"},
	"apps": {"docker_update_failed", "docker_update_rolled_back", "vm_io_error", "vm_schedule_start_failed", "vm_schedule_stop_failed",
		"script_failed", "script_volume_missing", "maintenance_failed", "nvr_stopped", "nvr_camera_offline", "nvr_storage_cap"},
	"power": {"ups_on_battery", "ups_low_battery", "ups_shutdown", "ups_lost", "unclean_shutdown", "temperature_critical", "heat_shutdown",
		"fan_stopped", "memory_uncorrected"},
	"updates":  {"update_available", "update_installed", "update_failed", "update_rolled_back", "docker_auto_updated", "plugin_recommended"},
	"security": {"firewall_blocked", "firewall_failed", "share_guard_locked", "certificate_expiring", "letsencrypt_failed", "letsencrypt_expiring", "ddns_failed", "cluster_node_unreachable"},
	"usb":      {"usb_plugged"},
}

// personalEventGroupOf is the group of a message kind, "" for none.
func personalEventGroupOf(kind string) string {
	for g, kinds := range personalEventGroups {
		for _, k := range kinds {
			if k == kind {
				return g
			}
		}
	}
	return ""
}

// personalEventPause is the least time between two runs of one task by
// messages: a disk that reports every minute starts it once.
const personalEventPause = 15 * time.Minute

// personalOnEvent is the observer of the NAS's messages.
func (s *Server) personalOnEvent(m notify.Message) {
	// 1.83 (AP G.3): a rule about the same thing does not alarm twice (RAM).
	s.personalMonitorNoteNAS(m)
	group := personalEventGroupOf(m.Kind)
	if group == "" || s.opts.Users == nil {
		return
	}
	// 1.83 (AP K.2 (a)): the message is data between markers (its text may
	// name a device or a file chosen by others).
	reason := "Anlass – Meldung des NAS (" + m.Time.Format("02.01.2006 15:04") + "):\n" +
		personalDataFrame(personalDataMarker(), personalLimitText(strings.TrimSpace(m.Title+": "+m.Text), 600))
	for _, u := range s.opts.Users.List() {
		if u.Disabled || !u.Role.CanAdminister() {
			continue
		}
		// Read first: an account without such a task writes nothing (a
		// message must not wake the data volume for nothing).
		wanted := false
		if err := s.personalTxn(u, false, func(a *personalAccount) error {
			for _, t := range a.Tasks {
				wanted = wanted || !t.Paused && t.Repeat.Kind == "event" && containsString(t.On, group)
			}
			return nil
		}); err != nil || !wanted {
			continue
		}
		err := s.personalTxn(u, true, func(a *personalAccount) error {
			if a.Settings.Paused {
				return nil
			}
			now := time.Now()
			for i := range a.Tasks {
				t := &a.Tasks[i]
				if t.Paused || t.Repeat.Kind != "event" || !containsString(t.On, group) || now.Sub(t.LastEvent) < personalEventPause {
					continue
				}
				mark := "event:" + strconv.FormatInt(now.UnixNano(), 36)
				_, err := s.personalTaskEnqueue(u, a, t, mark, time.Time{}, reason)
				switch {
				case errors.Is(err, errPersonalConflict), errors.Is(err, errPersonalFull):
					// 1.83 (Fehler 2, 3): skipped and logged, no run.
					if errors.Is(err, errPersonalFull) {
						a.recordTaskRun(pa.RunRecord{ID: personalRunID(t.ID, mark), TaskID: t.ID, Trigger: "event", Attempt: 1,
							Queued: now.UTC(), Ended: now.UTC(), Status: "skipped", Error: "limit_reached"})
					}
					continue
				case err != nil:
					// 1.83 (AP D.4): no silent pause; a failed run with its
					// reason, reported, counting towards the pause.
					why := "task_failed"
					if errors.Is(err, errPersonalDenied) {
						why = "permission_never" // the Agent may not answer any more
					}
					a.recordTaskRun(pa.RunRecord{ID: personalRunID(t.ID, mark), TaskID: t.ID, Trigger: "event", Attempt: 1, Mark: mark,
						Queued: now.UTC(), Ended: now.UTC(), Status: "failed", Error: why})
					t.LastEvent = now.UTC()
					continue
				}
				t.LastEvent, t.Last, t.Runs = now.UTC(), now.UTC(), t.Runs+1
			}
			return nil
		})
		if err != nil {
			slog.Warn("agent task by message", "user", u.Name, "kind", m.Kind, "error", err)
			continue
		}
		// The worker asks for this account's jobs again at once.
		s.personal.mu.Lock()
		delete(s.personal.known, personalKey(u))
		s.personal.mu.Unlock()
	}
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
