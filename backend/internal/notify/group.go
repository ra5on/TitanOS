package notify

import "strings"

// 1.79 (owner 03.12.2026: "in TitanOS hätte ich gerne Benachrichtigungen
// separat wählbar … dass wir da noch ein bisschen untergliedern, welche
// Benachrichtigung ich wirklich bekomme"): every message of the bell
// belongs to one group; a phone can switch single groups off.

// Groups of the messages, in the order the page lists them.
var Groups = []string{"backup", "disks", "apps", "power", "updates", "security", "usb", "other"}

// groupPrefixes give the group by the start of a kind; the first match
// counts, so longer starts stand before shorter ones of another group.
var groupPrefixes = []struct{ prefix, group string }{
	{"backup_", "backup"}, {"replication_", "backup"}, {"config_backup", "backup"}, {"snapshot_", "backup"}, {"restore_", "backup"},
	{"system_data_volume", "disks"}, {"volume_", "disks"}, {"disk_", "disks"}, {"raid_", "disks"}, {"smart_", "disks"}, {"stick_", "disks"}, {"storage_", "disks"}, {"btrfs_", "disks"}, {"cache_", "disks"},
	{"docker_", "apps"}, {"vm_", "apps"}, {"lxc_", "apps"}, {"app_", "apps"}, {"nvr_", "apps"}, {"script_", "apps"}, {"maintenance_", "apps"}, {"plugin_", "apps"}, {"nvidia_", "apps"}, {"speech_", "apps"}, {"nod_", "apps"},
	{"ups_", "power"}, {"power_", "power"}, {"temperature_", "power"}, {"heat_", "power"}, {"fan_", "power"}, {"memory_", "power"}, {"unclean_shutdown", "power"}, {"ha_power", "power"},
	{"update_", "updates"},
	{"firewall_", "security"}, {"certificate_", "security"}, {"letsencrypt_", "security"}, {"ddns_", "security"}, {"share_guard", "security"}, {"login_", "security"}, {"ssh_", "security"}, {"cluster_", "security"}, {"tailscale_", "security"}, {"netbird_", "security"}, {"wireguard_", "security"}, {"account_", "security"},
	{"usb_", "usb"},
}

// GroupOf is the group of a kind of message; "other" for every kind no
// group names.
func GroupOf(kind string) string {
	for _, p := range groupPrefixes {
		if strings.HasPrefix(kind, p.prefix) {
			return p.group
		}
	}
	return "other"
}
