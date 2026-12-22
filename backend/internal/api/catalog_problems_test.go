package api

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/backup"
	"github.com/ra5on/TitanOS/backend/internal/ddns"
	"github.com/ra5on/TitanOS/backend/internal/diagnose"
	"github.com/ra5on/TitanOS/backend/internal/docker"
	"github.com/ra5on/TitanOS/backend/internal/firewall"
	"github.com/ra5on/TitanOS/backend/internal/letsencrypt"
	"github.com/ra5on/TitanOS/backend/internal/maintenance"
	"github.com/ra5on/TitanOS/backend/internal/network"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	"github.com/ra5on/TitanOS/backend/internal/replication"
	"github.com/ra5on/TitanOS/backend/internal/shares"
	"github.com/ra5on/TitanOS/backend/internal/storage"
	"github.com/ra5on/TitanOS/backend/internal/system"
	"github.com/ra5on/TitanOS/backend/internal/tlscert"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
	"github.com/ra5on/TitanOS/backend/internal/update"
	"github.com/ra5on/TitanOS/backend/internal/ups"
	"github.com/ra5on/TitanOS/backend/internal/vm"
)

var problemNow = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) *time.Time { t := problemNow.Add(-d); return &t }

func testClean() func(string) string { return problemText(diagnose.NewRedactor("", nil).Text) }

func anyScope(string) bool { return true }

func find(t *testing.T, look func(f *problemFindings)) *problemFindings {
	t.Helper()
	f := &problemFindings{clean: testClean()}
	look(f)
	return f
}

func healthyVolume(change func(v *storage.Volume)) storage.Volume {
	v := storage.Volume{Name: "tank", Level: "raid1", Filesystem: "btrfs", State: storage.VolumeOK, Mounted: true, SizeBytes: 100, UsedBytes: 50, RaidDisks: 2,
		Members: []storage.Member{{Disk: "sda"}, {Disk: "sdb"}}}
	if change != nil {
		change(&v)
	}
	return v
}

func healthyDisk(change func(d *storage.Disk)) storage.Disk {
	d := storage.Disk{Name: "sda", Model: "Disk X", Role: storage.RoleMember, Volume: "tank", Smart: &storage.Smart{Healthy: true, TemperatureC: 35}}
	if change != nil {
		change(&d)
	}
	return d
}

func upkeep(change func(p *maintenance.Status)) maintenance.Status {
	p := maintenance.Status{Settings: maintenance.Settings{Enabled: true}, Available: true, Jobs: []maintenance.View{
		{Job: maintenance.Job{Name: "Scrub", Kind: "raid-check", Target: "tank", Enabled: true}, State: maintenance.State{LastOK: ago(time.Hour), LastAttempt: ago(time.Hour)}},
		{Job: maintenance.Job{Name: "SMART", Kind: "smart-short", Target: "S1", Enabled: true}, State: maintenance.State{LastOK: ago(time.Hour), LastAttempt: ago(time.Hour)}},
	}}
	if change != nil {
		change(&p)
	}
	return p
}

func backupView(change func(v *backup.View)) []backup.View {
	v := backup.View{StateKnown: true, Job: backup.Job{ID: "daily", Enabled: true}, State: backup.State{LastRun: ago(time.Hour), LastOK: ago(time.Hour)}}
	if change != nil {
		change(&v)
	}
	return []backup.View{v}
}

func engine(containers ...docker.Container) docker.Status {
	return docker.Status{Settings: docker.Settings{Enabled: true, Volume: "tank"}, Running: true, Containers: containers}
}

// Every kind of problem appears with its object, and nothing else does.
func TestProblemsEveryKindAppears(t *testing.T) {
	volume := func(change func(v *storage.Volume)) func(f *problemFindings) {
		return func(f *problemFindings) { judgeVolumes(f, []storage.Volume{healthyVolume(change)}, false) }
	}
	disk := func(change func(d *storage.Disk)) func(f *problemFindings) {
		return func(f *problemFindings) { judgeDisks(f, []storage.Disk{healthyDisk(change)}) }
	}
	checks := func(late bool, change func(p *maintenance.Status)) func(f *problemFindings) {
		return func(f *problemFindings) {
			judgeVolumeChecks(f, []storage.Volume{healthyVolume(nil)}, upkeep(change), func(maintenance.View) bool { return late })
		}
	}
	saved := func(late bool, change func(v *backup.View)) func(f *problemFindings) {
		return func(f *problemFindings) {
			judgeBackups(f, backupView(change), func(backup.View) bool { return late })
		}
	}
	sent := func(state replication.State) func(f *problemFindings) {
		return func(f *problemFindings) {
			judgeReplication(f, []replication.JobView{{Job: replication.Job{Name: "away", Enabled: true, EveryHours: 24}, State: state}}, problemNow)
		}
	}
	apps := func(status docker.Status) func(f *problemFindings) {
		return func(f *problemFindings) { judgeDocker(f, status, false, problemNow) }
	}
	guest := func(change func(v *vm.Status)) func(f *problemFindings) {
		v := vm.Status{VM: vm.VM{Name: "win"}, State: "stopped", Available: true}
		change(&v)
		return func(f *problemFindings) { judgeVMs(f, []vm.Status{v}) }
	}
	updates := func(change func(s *update.Status)) func(f *problemFindings) {
		s := update.Status{Version: "2.6.0", LastCheck: ago(time.Hour)}
		change(&s)
		return func(f *problemFindings) { judgeUpdate(f, s) }
	}
	share := func(change func(s *shareState)) func(f *problemFindings) {
		s := shareState{loaded: true, shares: []shares.Share{{Name: "media", Volume: "tank"}}, mounted: []string{"tank"}}
		change(&s)
		return func(f *problemFindings) { judgeShares(f, s, false) }
	}
	names := func(s ddns.Status) func(f *problemFindings) {
		s.LastCheck = ago(time.Hour)
		return func(f *problemFindings) { judgeDDNS(f, s) }
	}
	cert := func(own *tlscert.Info, acme *letsencrypt.Status) func(f *problemFindings) {
		return func(f *problemFindings) { judgeCertificates(f, own, acme, problemNow) }
	}
	supply := func(s ups.Status) func(f *problemFindings) {
		s.Mode, s.Model = "local", "UPS 700"
		return func(f *problemFindings) { judgeUPS(f, "local", s) }
	}
	nas := system.Info{Image: &system.Image{}, Stick: system.Stick{Present: true}}
	cases := []struct {
		kind, object string
		since        *time.Time
		look         func(f *problemFindings)
	}{
		{"volume_failed", "tank", nil, volume(func(v *storage.Volume) { v.State, v.Mounted = storage.VolumeFailed, false })},
		{"volume_missing", "tank", nil, volume(func(v *storage.Volume) { v.State, v.Mounted = storage.VolumeMissing, false })},
		{"volume_not_mounted", "tank", nil, volume(func(v *storage.Volume) { v.Mounted = false })},
		{"volume_degraded", "tank", nil, volume(func(v *storage.Volume) { v.State, v.Members = storage.VolumeDegraded, v.Members[:1] })},
		{"volume_unmirrored", "tank", nil, volume(func(v *storage.Volume) { v.State, v.Unmirrored = storage.VolumeDegraded, true })},
		{"volume_outdated", "tank", nil, volume(func(v *storage.Volume) { v.State, v.Outdated = storage.VolumeDegraded, true })},
		{"volume_old_copies", "tank", ago(time.Hour), volume(func(v *storage.Volume) {
			v.Returned = []storage.ReturnedDisk{{Model: "Disk X", Found: *ago(time.Hour)}, {Model: "Disk Y", Found: *ago(time.Hour), Checked: ago(0)}}
		})},
		{"volume_rebuild_order", "tank", ago(time.Hour), volume(func(v *storage.Volume) {
			v.Rebuild = &storage.DiskRebuild{State: storage.RebuildAsked, Asked: *ago(time.Hour)}
		})},
		{"volume_rebuilding", "tank", nil, volume(func(v *storage.Volume) { v.State, v.Sync = storage.VolumeRebuilding, &storage.Sync{Percent: 42} })},
		{"volume_syncing", "tank", nil, volume(func(v *storage.Volume) { v.State = storage.VolumeSyncing })},
		{"volume_changing", "tank", nil, volume(func(v *storage.Volume) { v.State = storage.VolumeReshaping })},
		{"volume_locked", "tank", nil, volume(func(v *storage.Volume) {
			v.Mounted, v.State, v.Encryption = false, storage.VolumeMissing, &storage.EncryptionView{Locked: true}
		})},
		{"volume_cache_missing", "tank", nil, volume(func(v *storage.Volume) { v.Cache = &storage.CacheView{Missing: true} })},
		{"volume_mismatches", "tank", nil, volume(func(v *storage.Volume) { v.Mismatches = 3 })},
		{"volume_full", "tank", nil, volume(func(v *storage.Volume) { v.UsedBytes = notify.FullPercent })},
		{"volume_check_failed", "tank", ago(time.Hour), checks(false, func(p *maintenance.Status) { p.Jobs[0].State.Error = "check found 3 mismatching blocks" })},
		{"volume_check_overdue", "tank", ago(time.Hour), checks(true, nil)},
		{"maintenance_failed", "SMART", ago(time.Hour), func(f *problemFindings) {
			judgeMaintenance(f, upkeep(func(p *maintenance.Status) { p.Jobs[1].State.Blocked = true }))
		}},
		{"disk_failing", "sda Disk X", nil, disk(func(d *storage.Disk) { d.Smart.Healthy = false })},
		{"disk_faulty", "sda Disk X", nil, disk(func(d *storage.Disk) { d.MemberState = storage.MemberFaulty })},
		{"disk_wear", "sda Disk X", nil, disk(func(d *storage.Disk) { d.SmartWarnings = []string{storage.SmartWarnPending} })},
		{"disk_hot", "sda Disk X", nil, disk(func(d *storage.Disk) { d.Smart.TemperatureC = notify.HotCelsius })},
		{"stick_missing", "", nil, func(f *problemFindings) { judgeStick(f, system.Info{Image: &system.Image{}}, time.Time{}) }},
		{"stick_errors", "", ago(time.Hour), func(f *problemFindings) { judgeStick(f, nas, *ago(time.Hour)) }},
		{"backup_none", "", nil, func(f *problemFindings) { judgeBackups(f, nil, nil) }},
		{"backup_overdue", "daily", ago(time.Hour), saved(true, nil)},
		{"backup_failed", "daily", ago(2 * time.Hour), saved(false, func(v *backup.View) { v.State.LastError, v.State.FailingSince = "no route to host", ago(2*time.Hour) })},
		{"backup_incomplete", "daily", ago(time.Hour), saved(false, func(v *backup.View) { v.State.Warning = "3 files" })},
		{"backup_check_failed", "daily", ago(time.Hour), saved(false, func(v *backup.View) { v.State.CheckError, v.State.LastCheck = "pack damaged", ago(time.Hour) })},
		{"backup_probe_failed", "daily", ago(time.Hour), saved(false, func(v *backup.View) { v.State.Probe = &backup.ProbeResult{At: *ago(time.Hour), Error: "hash"} })},
		{"stick_backup_failed", "", nil, func(f *problemFindings) { judgeStickBackup(f, true, true, *ago(time.Hour), "no space left") }},
		{"replication_failed", "away", ago(time.Hour), sent(replication.State{LastRun: ago(time.Hour), LastError: "refused"})},
		{"replication_overdue", "away", ago(49 * time.Hour), sent(replication.State{LastOK: ago(49 * time.Hour)})},
		{"docker_not_running", "", nil, apps(docker.Status{Settings: docker.Settings{Enabled: true, Volume: "tank"}})},
		{"container_restarting", "web", nil, apps(engine(docker.Container{Name: "web", State: "restarting"}))},
		{"container_restarting", "web", ago(time.Minute), apps(engine(docker.Container{Name: "web", State: "running", RestartCount: 5, Since: *ago(time.Minute)}))},
		{"container_unhealthy", "web", nil, apps(engine(docker.Container{Name: "web", State: "running", StatusText: "Up 2 hours (unhealthy)"}))},
		{"container_failed", "web", ago(time.Hour), apps(engine(docker.Container{Name: "web", State: "exited", StatusText: "Exited (1) an hour ago", Since: *ago(time.Hour)}))},
		{"app_setup_failed", "immich", nil, apps(docker.Status{Settings: docker.Settings{Enabled: true}, Running: true, Jobs: map[string]docker.Job{"immich": {State: "failed", Code: "timeout"}, "ok": {State: "done"}}})},
		{"vm_io_error", "win", nil, guest(func(v *vm.Status) { v.IOError = true })},
		{"vm_backup_held", "win", nil, guest(func(v *vm.Status) { v.BackupHeld = true })},
		{"vm_old_disks", "win", nil, guest(func(v *vm.Status) { v.OldDisks = true })},
		{"vm_volume_unavailable", "win", nil, guest(func(v *vm.Status) { v.Available = false })},
		{"vm_job_failed", "win", nil, guest(func(v *vm.Status) { v.Job = &vm.Job{State: "failed", Text: "no space"} })},
		{"update_failed", "", nil, updates(func(s *update.Status) { s.Progress = update.Progress{Phase: "failed", Error: "signature"} })},
		{"update_did_not_start", "2.07", nil, updates(func(s *update.Status) { s.FailedVersion = "2.7.0" })},
		{"update_restart_pending", "2.07", ago(time.Hour), updates(func(s *update.Status) {
			s.Pending = &update.Pending{Kind: "update", Version: "2.7.0", Since: *ago(time.Hour)}
		})},
		{"update_unconfirmed", "2.06", nil, updates(func(s *update.Status) { s.Unconfirmed = true })},
		{"update_check_failed", "", ago(time.Hour), updates(func(s *update.Status) { s.CheckError = "timeout" })},
		{"update_available", "2.07", nil, updates(func(s *update.Status) { s.Available = &update.Manifest{Version: "2.7.0"} })},
		{"update_no_kernel", "2.07", nil, updates(func(s *update.Status) { s.KernelMissing = "2.7.0" })},
		{"shares_not_loaded", "", nil, share(func(s *shareState) { s.loaded = false })},
		{"shares_not_applied", "", ago(time.Hour), share(func(s *shareState) { s.problem, s.since = "smbd failed", *ago(time.Hour) })},
		{"share_volume_unavailable", "media", nil, share(func(s *shareState) { s.mounted = nil })},
		{"share_guard_locked", "media", ago(time.Hour), share(func(s *shareState) { s.shares[0].GuardLocked = &shares.GuardLock{At: *ago(time.Hour)} })},
		{"share_account_skipped", "gast", nil, share(func(s *shareState) { s.skipped = []string{"gast"} })},
		{"network_not_applied", "", nil, func(f *problemFindings) { judgeNetwork(f, network.Status{NotApplied: "bond0"}) }},
		{"network_unconfirmed", "", nil, func(f *problemFindings) {
			judgeNetwork(f, network.Status{Pending: &network.Config{}, PendingSeconds: 50})
		}},
		{"firewall_not_applied", "", nil, func(f *problemFindings) { judgeFirewall(f, firewall.Status{Error: "nft"}) }},
		{"firewall_unconfirmed", "", nil, func(f *problemFindings) { judgeFirewall(f, firewall.Status{Pending: &firewall.Config{}}) }},
		{"ddns_failed", "nas.example.org", nil, names(ddns.Status{Settings: ddns.Settings{Enabled: true, Hostnames: []string{"nas.example.org"}}, LastError: "denied"})},
		{"ddns_heartbeat_failed", "", nil, names(ddns.Status{Settings: ddns.Settings{Heartbeat: ddns.Heartbeat{Enabled: true}}, Heartbeat: ddns.HeartbeatStatus{LastError: "denied"}})},
		{"certificate_expired", "own certificate", ago(time.Hour), cert(&tlscert.Info{NotAfter: *ago(time.Hour)}, nil)},
		{"certificate_expiring", "Let's Encrypt", nil, cert(nil, &letsencrypt.Status{Settings: letsencrypt.Settings{Enabled: true}, Certificate: &tlscert.Info{NotAfter: problemNow.Add(13 * 24 * time.Hour)}})},
		{"certificate_renew_failed", "Let's Encrypt", ago(time.Hour), cert(nil, &letsencrypt.Status{Settings: letsencrypt.Settings{Enabled: true}, LastError: "dns", LastAttempt: ago(time.Hour)})},
		{"ups_not_connected", "UPS 700", nil, supply(ups.Status{})},
		{"ups_on_battery", "UPS 700", ago(time.Minute), supply(ups.Status{Connected: true, OnBattery: true, Since: ago(time.Minute)})},
		{"ups_battery_low", "UPS 700", ago(time.Minute), supply(ups.Status{Connected: true, OnBattery: true, LowBattery: true, Since: ago(time.Minute)})},
		{"clock_not_synchronized", "", nil, func(f *problemFindings) { judgeClock(f, false, nil, false) }},
		{"reported_in_notifications", "CPU fan", ago(time.Hour), func(f *problemFindings) {
			judgeMessages(f, []notify.Message{{Kind: "fan_stopped", Subject: "CPU fan", Severity: notify.Error, Time: *ago(time.Hour)}}, anyScope, problemNow)
		}},
	}
	seen := map[string]bool{}
	for _, c := range cases {
		seen[c.kind] = true
		f := find(t, c.look)
		if len(f.problems) != 1 {
			t.Errorf("%s: %+v", c.kind, f.problems)
			continue
		}
		p := f.problems[0]
		if p.Kind != c.kind || p.Object != c.object || p.Meaning == "" || p.Severity == "" {
			t.Errorf("%s: %+v", c.kind, p)
		}
		if (p.Since == nil) != (c.since == nil) || p.Since != nil && !p.Since.Equal(*c.since) {
			t.Errorf("%s: since %v, want %v", c.kind, p.Since, c.since)
		}
	}
	for kind := range problemKinds {
		if !seen[kind] {
			t.Errorf("%s is never tested", kind)
		}
	}
}

func TestProblemsHealthy(t *testing.T) {
	f := find(t, func(f *problemFindings) {
		judgeVolumes(f, []storage.Volume{healthyVolume(nil), healthyVolume(func(v *storage.Volume) { v.State = storage.VolumeChecking })}, false)
		judgeDisks(f, []storage.Disk{healthyDisk(nil), {Name: "sdz", Role: storage.RoleStick}, {Name: "sdy", UnavailableReason: "vm"}})
		judgeVolumeChecks(f, []storage.Volume{healthyVolume(nil)}, upkeep(nil), func(maintenance.View) bool { return false })
		judgeMaintenance(f, upkeep(nil))
		judgeStick(f, system.Info{Image: &system.Image{}, Stick: system.Stick{Present: true}}, time.Time{})
		judgeStickBackup(f, true, true, *ago(time.Hour), "")
		judgeBackups(f, backupView(nil), func(backup.View) bool { return false })
		judgeBackups(f, backupView(func(v *backup.View) { v.State.LastError = "cancelled" }), func(backup.View) bool { return false })
		judgeReplication(f, []replication.JobView{{Job: replication.Job{Enabled: true, EveryHours: 24}, State: replication.State{LastOK: ago(time.Hour)}}}, problemNow)
		judgeDocker(f, engine(
			docker.Container{Name: "a", State: "running", StatusText: "Up 2 hours (healthy)", RestartCount: 9, Since: *ago(2 * time.Hour)},
			docker.Container{Name: "b", State: "exited", StatusText: "Exited (137) 2 hours ago"},
			docker.Container{Name: "c", State: "exited", StatusText: "Exited (0) 2 hours ago"}), false, problemNow)
		judgeVMs(f, []vm.Status{{Available: true}})
		judgeUpdate(f, update.Status{LastCheck: ago(time.Hour)})
		judgeShares(f, shareState{loaded: true, shares: []shares.Share{{Name: "media", Volume: "tank"}}, mounted: []string{"tank"}}, false)
		judgeNetwork(f, network.Status{})
		judgeFirewall(f, firewall.Status{Config: firewall.Config{Enabled: true}})
		judgeDDNS(f, ddns.Status{Settings: ddns.Settings{Enabled: true}, LastCheck: ago(time.Hour)})
		judgeCertificates(f, &tlscert.Info{NotAfter: problemNow.AddDate(1, 0, 0)}, &letsencrypt.Status{}, problemNow)
		judgeUPS(f, "local", ups.Status{Mode: "local", Connected: true})
		judgeClock(f, true, nil, false)
		judgeMessages(f, []notify.Message{
			{Kind: "docker_auto_updated", Subject: "immich", Time: *ago(time.Hour)},
			{Kind: "docker_update_failed", Subject: "immich", Severity: notify.Error, Time: *ago(2 * time.Hour)},
			{Kind: "fan_stopped", Subject: "x", Severity: notify.Error, Time: *ago(8 * 24 * time.Hour)},
			{Kind: "mail_new", Subject: "private", Severity: notify.Warning, Time: *ago(time.Hour)},
		}, anyScope, problemNow)
	})
	if len(f.problems)+len(f.unchecked)+len(f.unused) != 0 {
		t.Errorf("problems %+v\nunchecked %+v\nunused %+v", f.problems, f.unchecked, f.unused)
	}
}

// Whatever is not known is named as not checked, never left out.
func TestProblemsUnknownIsNotOK(t *testing.T) {
	never := func(backup.View) bool { return false }
	for name, look := range map[string]func(f *problemFindings){
		"volume while starting": func(f *problemFindings) {
			judgeVolumes(f, []storage.Volume{{Name: "tank", State: storage.VolumeMissing}}, true)
		},
		"volume state": func(f *problemFindings) {
			judgeVolumes(f, []storage.Volume{{Name: "tank", State: "?", Mounted: true}}, false)
		},
		"disk without SMART": func(f *problemFindings) { judgeDisks(f, []storage.Disk{{Name: "sda"}}) },
		"no disk":            func(f *problemFindings) { judgeDisks(f, nil) },
		"no check planned": func(f *problemFindings) {
			judgeVolumeChecks(f, []storage.Volume{healthyVolume(nil)}, maintenance.Status{}, nil)
		},
		"check results missing": func(f *problemFindings) {
			judgeVolumeChecks(f, []storage.Volume{healthyVolume(nil)}, upkeep(func(p *maintenance.Status) { p.Available = false }), nil)
		},
		"check never ran": func(f *problemFindings) {
			judgeVolumeChecks(f, []storage.Volume{healthyVolume(nil)}, upkeep(func(p *maintenance.Status) { p.Jobs[0].State = maintenance.State{} }), func(maintenance.View) bool { return false })
		},
		"maintenance results": func(f *problemFindings) {
			judgeMaintenance(f, upkeep(func(p *maintenance.Status) { p.Available = false }))
		},
		"maintenance never ran": func(f *problemFindings) {
			judgeMaintenance(f, upkeep(func(p *maintenance.Status) { p.Jobs[1].State = maintenance.State{} }))
		},
		"not on a stick":        func(f *problemFindings) { judgeStick(f, system.Info{}, time.Time{}) },
		"stick backup settings": func(f *problemFindings) { judgeStickBackup(f, false, false, time.Time{}, "") },
		"stick backup never":    func(f *problemFindings) { judgeStickBackup(f, true, true, time.Time{}, "") },
		"backup state unknown": func(f *problemFindings) {
			judgeBackups(f, backupView(func(v *backup.View) { v.StateKnown = false }), never)
		},
		"backup never finished": func(f *problemFindings) {
			judgeBackups(f, backupView(func(v *backup.View) { v.State = backup.State{} }), never)
		},
		"replication after start": func(f *problemFindings) {
			judgeReplication(f, []replication.JobView{{Job: replication.Job{Enabled: true}}}, problemNow)
		},
		"docker while starting": func(f *problemFindings) {
			judgeDocker(f, docker.Status{Settings: docker.Settings{Enabled: true}}, true, problemNow)
		},
		"update never looked": func(f *problemFindings) { judgeUpdate(f, update.Status{}) },
		"share while starting": func(f *problemFindings) {
			judgeShares(f, shareState{loaded: true, shares: []shares.Share{{Name: "media"}}}, true)
		},
		"ddns never looked": func(f *problemFindings) { judgeDDNS(f, ddns.Status{Settings: ddns.Settings{Enabled: true}}) },
		"heartbeat never sent": func(f *problemFindings) {
			judgeDDNS(f, ddns.Status{Settings: ddns.Settings{Heartbeat: ddns.Heartbeat{Enabled: true}}})
		},
		"no certificate yet": func(f *problemFindings) {
			judgeCertificates(f, nil, &letsencrypt.Status{Settings: letsencrypt.Settings{Enabled: true}}, problemNow)
		},
		"ups not asked":        func(f *problemFindings) { judgeUPS(f, "network", ups.Status{Mode: "off"}) },
		"clock error":          func(f *problemFindings) { judgeClock(f, false, errors.New("denied"), false) },
		"clock while starting": func(f *problemFindings) { judgeClock(f, false, nil, true) },
	} {
		if f := find(t, look); len(f.unchecked) == 0 || len(f.problems) != 0 {
			t.Errorf("%s: unchecked %+v, problems %+v", name, f.unchecked, f.problems)
		}
	}
	// A stopped engine is a problem; its containers are unknown.
	f := find(t, func(f *problemFindings) {
		judgeDocker(f, docker.Status{Settings: docker.Settings{Enabled: true}}, false, problemNow)
	})
	if len(f.unchecked) != 1 || f.unchecked[0].Check != "containers" {
		t.Errorf("engine off: %+v", f.unchecked)
	}
}

// One check that hangs, one that panics and one the token may not see hold
// nobody up and never count as in order.
func TestProblemsHangingCheck(t *testing.T) {
	release := make(chan struct{})
	ended := make(chan struct{}, problemRuns)
	checks := []problemCheck{
		{names: []string{"slow", "slow2"}, look: func(ctx context.Context, f *problemFindings) {
			<-release // ignores ctx, as a hanging mount does
			f.problem("slow", "volume_full", "late", nil, "")
			ended <- struct{}{}
		}},
		{names: []string{"broken"}, look: func(context.Context, *problemFindings) { panic("boom") }},
		{names: []string{"secret"}, scope: "docker:read", look: func(context.Context, *problemFindings) { t.Error("ran without the scope") }},
		{names: []string{"fine"}, look: func(context.Context, *problemFindings) {}},
		{names: []string{"bad"}, look: func(_ context.Context, f *problemFindings) { f.problem("bad", "volume_full", "tank", nil, "") }},
	}
	slots := &problemSlots{}
	none := func(string) bool { return false }
	for i := range problemRuns + 1 {
		start := time.Now()
		r := runProblemChecks(t.Context(), checks, slots, 50*time.Millisecond, testClean(), none)
		if time.Since(start) > 2*time.Second {
			t.Fatal("the hanging check held the call up")
		}
		reasons := map[string]string{}
		for _, item := range r.NotChecked {
			reasons[item.Check] = item.Reason
		}
		want := "no answer in time"
		if i == problemRuns {
			want = "earlier runs of this check still hang"
		}
		if reasons["slow"] != want || reasons["slow2"] != want || !strings.Contains(reasons["broken"], "internal error") || !strings.Contains(reasons["secret"], "docker:read") {
			t.Errorf("run %d: %v", i, reasons)
		}
		if !slices.Equal(r.OK, []string{"fine"}) || len(r.Problems) != 1 || r.Problems[0].Check != "bad" {
			t.Errorf("run %d: ok %v, problems %+v", i, r.OK, r.Problems)
		}
	}
	close(release)
	for range problemRuns {
		<-ended
	}
}

func TestProblemsSortedAndCapped(t *testing.T) {
	r := runProblemChecks(t.Context(), []problemCheck{{names: []string{"x"}, look: func(_ context.Context, f *problemFindings) {
		for range problemMax {
			f.problem("x", "update_available", "", nil, "")
		}
		f.problem("x", "volume_failed", "tank", nil, "")
	}}}, &problemSlots{}, time.Second, testClean(), anyScope)
	if len(r.Problems) != problemMax || r.Omitted != 1 || r.Problems[0].Kind != "volume_failed" || !strings.HasPrefix(r.Summary, "1 errors, 0 warnings, 100 notes") {
		t.Errorf("%d problems, %d omitted, first %+v, %s", len(r.Problems), r.Omitted, r.Problems[0], r.Summary)
	}
}

func TestProblemTextHasNoSecrets(t *testing.T) {
	clean := testClean()
	for _, text := range []string{
		`Get "https://user:SECRET@dyn.example.org/update?key=SECRET&host=nas": timeout`,
		"https://dyn.example.org/SECRET/update refused",
		"key=SECRET refused", "password: SECRET", "Authorization: Bearer SECRETSECRET", "api_token=SECRET",
		"rest:https://u:SECRET@backup.example.org/repo locked",
		strings.Repeat("ü", 235) + " password=SECRET",
	} {
		got := clean(text)
		if strings.Contains(got, "SECRET") {
			t.Errorf("%q -> %q", text, got)
		}
		if len([]rune(got)) > 242 || !strings.Contains(strings.ToValidUTF8(got, "?"), got) {
			t.Errorf("not cut cleanly: %q", got)
		}
	}
	if got := clean("https://dyn.example.org/x?y=1: timeout\n\x1b[31mred"); !strings.HasPrefix(got, "https://dyn.example.org") || strings.ContainsAny(got, "\n\x1b") {
		t.Errorf("host or control characters: %q", got)
	}
	// The output of a failed app setup can hold its settings.
	f := find(t, func(f *problemFindings) {
		judgeDocker(f, docker.Status{Settings: docker.Settings{Enabled: true}, Running: true, Jobs: map[string]docker.Job{"x": {State: "failed", Output: "SECRET"}}}, false, problemNow)
	})
	if data, _ := json.Marshal(f.problems); strings.Contains(string(data), "SECRET") {
		t.Errorf("output of the job: %s", data)
	}
}

// Every tool named exists as a reading tool over MCP, and every section of
// the manual can be read with docs_read.
func TestProblemPointersExist(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	tools := map[string]bool{}
	for _, tool := range ts.server.mcpAvailable(mustUser(t, ts, "alex"), auth.TokenScopes) {
		tools[tool.Name] = tool.ReadOnly
	}
	manual := toolcatalog.NewManual(os.DirFS("../../.."))
	for kind, k := range problemKinds {
		if !tools[k.tool] {
			t.Errorf("%s: no reading tool %q", kind, k.tool)
		}
		if k.file == "" {
			continue
		}
		if _, ok := manual.Read(k.file, k.heading); !ok {
			t.Errorf("%s: no section %q in %s", kind, k.heading, k.file)
		}
	}
}

func TestProblemsOverMCP(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	ts.withShare()
	ts.mcpOn()
	ts.server.opts.Notify.Notify(notify.Warning, "script_failed", "nightly")
	ts.server.opts.Notify.Notify(notify.Error, "docker_update_failed", "immich")

	call := func(token string) (problemReport, string) {
		t.Helper()
		text, isErr, _ := ts.mcpCall(token, "system_problems", map[string]any{})
		var r problemReport
		if err := json.Unmarshal([]byte(text), &r); isErr || err != nil {
			t.Fatalf("%v %s", err, text)
		}
		return r, text
	}
	r, text := call(ts.mcpToken("alex", "mcp", "system:read"))
	// The managers of the test server are switched off: that must read as
	// not checked, and only Docker, VMs and shares hang on more scopes.
	reasons := map[string]string{}
	for _, item := range r.NotChecked {
		reasons[item.Check] = item.Reason
	}
	for _, name := range []string{"docker", "containers", "apps", "vms", "shares"} {
		if !strings.Contains(reasons[name], "lacks the scope") {
			t.Errorf("%s without its scope: %q", name, reasons[name])
		}
	}
	for _, name := range []string{"update", "backups", "replication", "volume_checks", "boot_stick", "certificates", "firewall"} {
		if reasons[name] == "" || slices.Contains(r.OK, name) {
			t.Errorf("%s: %q, ok %v", name, reasons[name], r.OK)
		}
	}
	if !strings.Contains(text, "nightly") || strings.Contains(text, "immich") {
		t.Errorf("notifications by scope: %s", text)
	}
	if _, text := call(ts.mcpToken("alex", "mcp", "system:read", "docker:read", "vms:read", "files:read")); !strings.Contains(text, "immich") || strings.Contains(text, "lacks the scope") {
		t.Errorf("with all scopes: %s", text)
	}

	// Neither a token without system:read nor a plain user gets it.
	files := ts.mcpToken("alex", "mcp", "files:read")
	if slices.Contains(mcpToolNames(t, ts.mcp(files, "2025-06-18", rpc(1, "tools/list", nil))), "system_problems") {
		t.Error("offered without system:read")
	}
	for _, tool := range ts.server.catalogTools(auth.User{Name: "ben", Role: auth.RoleUser}) {
		if tool.Name == "system_problems" {
			t.Error("offered to a plain user")
		}
	}
	for _, tool := range ts.server.catalogTools(mustUser(t, ts, "alex")) {
		if tool.Name == "system_problems" && (!tool.Untrusted || tool.Read == nil || mcpToolScope(tool) != "system:read") {
			t.Errorf("registration: %+v", tool)
		}
	}
}

// The checks themselves leave /config alone.
func TestProblemsWriteNothing(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	ts.withShare()
	user := mustUser(t, ts, "alex")
	writes := ts.store.Writes()
	if _, err := ts.server.toolProblems(user)(t.Context(), json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	if n := ts.store.Writes() - writes; n != 0 {
		t.Errorf("%d writes to /config", n)
	}
}
