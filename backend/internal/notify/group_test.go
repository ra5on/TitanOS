package notify

import "testing"

func TestGroupOf(t *testing.T) {
	for kind, want := range map[string]string{
		"backup_failed": "backup", "replication_failed": "backup", "config_backup_failed": "backup",
		"volume_degraded": "disks", "disk_unhealthy": "disks", "stick_error": "disks", "system_data_volume_missing": "disks",
		"docker_update_failed": "apps", "vm_io_error": "apps", "nvr_camera_offline": "apps", "maintenance_failed": "apps",
		"ups_on_battery": "power", "temperature_critical": "power", "unclean_shutdown": "power", "fan_stopped": "power",
		"update_available": "updates", "firewall_blocked": "security", "certificate_expiring": "security",
		"usb_plugged": "usb", "test": "other", "personal_digest": "other",
	} {
		if got := GroupOf(kind); got != want {
			t.Errorf("%s: %s, want %s", kind, got, want)
		}
	}
	// Every kind with a text has a group the page knows.
	for _, lang := range texts {
		for kind := range lang {
			g := GroupOf(kind)
			known := false
			for _, x := range Groups {
				known = known || x == g
			}
			if !known {
				t.Fatalf("%s: unknown group %s", kind, g)
			}
		}
	}
}
