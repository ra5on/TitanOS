package storage

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

func scrubStatus(started, status string) string {
	if started == "" {
		return "UUID:             fs\n\tno stats available\n\tuncorrectable_errors: 0\n"
	}
	return "UUID:             fs\nScrub started:    " + started + "\nStatus:           " + status + "\nDuration:         0:00:01\n\tuncorrectable_errors: 0\n"
}

// returned is a mirror that is about to be mounted; the second disk last
// saw generation old, the first one new. told collects OnOutdated.
func returned(t *testing.T, newest, old int) (m *Manager, runner *layoutRunner, now *time.Time, told *[]string) {
	t.Helper()
	m, runner, now = profileManager(t)
	runner.df, runner.scrub = dfMirror, scrubStatus("", "")
	runner.generations = map[string]int{"/dev/sda1": newest, "/dev/sdb1": old}
	told = hearOutdated(m)
	runner.mounted[m.MountPoint("tank")] = false
	return m, runner, now, told
}

func hearOutdated(m *Manager) *[]string {
	told := &[]string{}
	m.OnOutdated = func(volume string, renewed bool) {
		word := "back"
		if renewed {
			word = "renewed"
		}
		*told = append(*told, volume+" "+word)
	}
	return told
}

func (r *layoutRunner) scrubs() (n int) {
	for _, c := range r.btrfs {
		if strings.HasPrefix(c, "scrub start") {
			n++
		}
	}
	return n
}

func TestReturnedDiskIsCheckedOnce(t *testing.T) {
	m, runner, now, told := returned(t, 40, 30)
	ctx := context.Background()
	look := func(want string, scrubs int) {
		t.Helper()
		*now = now.Add(btrfsIdleInterval)
		m.refreshBtrfs(ctx)
		if v := tankState(t, m); v.State != want || v.Outdated != (want != VolumeOK) {
			t.Fatalf("state %s, outdated %v; want %s", v.State, v.Outdated, want)
		}
		if runner.scrubs() != scrubs {
			t.Fatalf("%d checks, want %d", runner.scrubs(), scrubs)
		}
	}
	runner.scrub = scrubStatus("Mon Dec 21 01:00:00 2026", "finished") // one from before
	m.mountAll(ctx)
	if v := tankState(t, m); v.State != VolumeDegraded || !v.Outdated || v.Unmirrored {
		t.Fatalf("right after mounting: %+v", v)
	}
	look(VolumeChecking, 1)
	// The status of the old one says nothing about the new one.
	look(VolumeDegraded, 1)
	runner.scrub = scrubStatus("Tue Dec 22 12:00:30 2026", "running")
	look(VolumeChecking, 1)
	runner.scrub = scrubStatus("Tue Dec 22 12:00:30 2026", "finished")
	*now = now.Add(btrfsBusyInterval)
	m.refreshBtrfs(ctx)
	look(VolumeOK, 1)
	// The next start: all disks have the same generation.
	runner.generations["/dev/sdb1"], runner.generations["/dev/sda1"] = 50, 50
	runner.mounted[m.MountPoint("tank")] = false
	m.mountAll(ctx)
	look(VolumeOK, 1)
	if got := strings.Join(*told, ", "); got != "tank back, tank renewed" {
		t.Fatal(got)
	}
}

// Written to with a disk missing: first the balance, then the check.
func TestReturnedDiskIsCheckedAfterTheBalance(t *testing.T) {
	m, runner, now, _ := returned(t, 40, 30)
	ctx := context.Background()
	runner.df = dfAfterReplace
	m.mountAll(ctx)
	m.refreshBtrfs(ctx)
	runner.balance = "Balance on '/mnt/tank' is running\n0 out of about 3 chunks balanced (1 considered), 100% left\n"
	*now = now.Add(btrfsBusyInterval)
	m.refreshBtrfs(ctx)
	if v := tankState(t, m); runner.balances() != 1 || runner.scrubs() != 0 || v.State != VolumeReshaping || !v.Outdated {
		t.Fatalf("%v %+v", runner.btrfs, v)
	}
	runner.balance, runner.df = "No balance found on '/mnt/tank'\n", dfMirror
	*now = now.Add(btrfsBusyInterval)
	m.refreshBtrfs(ctx)
	if runner.balances() != 1 || runner.scrubs() != 1 || tankState(t, m).State != VolumeChecking {
		t.Fatal(runner.btrfs)
	}
}

// Without room for the balance the outdated copies are renewed all the same.
func TestReturnedDiskIsCheckedWhenTheBalanceFails(t *testing.T) {
	m, runner, now, _ := returned(t, 40, 30)
	ctx := context.Background()
	runner.df = dfAfterReplace
	m.mountAll(ctx)
	for range 3 {
		m.refreshBtrfs(ctx)
		*now = now.Add(btrfsIdleInterval)
	}
	if runner.balances() != 1 || runner.scrubs() != 1 {
		t.Fatal(runner.btrfs)
	}
}

func TestNoCheckWithoutOutdatedCopies(t *testing.T) {
	ctx := context.Background()
	t.Run("restart, or away while not mounted", func(t *testing.T) {
		m, runner, now, told := returned(t, 40, 40)
		for range 3 {
			runner.mounted[m.MountPoint("tank")] = false
			m.mountAll(ctx)
			m.refreshBtrfs(ctx)
			*now = now.Add(btrfsIdleInterval)
		}
		if v := tankState(t, m); runner.scrubs() != 0 || v.State != VolumeOK || len(*told) != 0 {
			t.Fatalf("%v %+v %v", runner.btrfs, v, *told)
		}
	})
	t.Run("superblocks not readable", func(t *testing.T) {
		m, runner, _, _ := returned(t, 40, 30)
		runner.generations = nil
		m.mountAll(ctx)
		m.refreshBtrfs(ctx)
		if v := tankState(t, m); runner.scrubs() != 0 || v.State != VolumeOK || !v.Mounted {
			t.Fatalf("%v %+v", runner.btrfs, v)
		}
	})
	t.Run("back but not in use", func(t *testing.T) {
		m, runner, now, _ := returned(t, 40, 30)
		m.mountAll(ctx)
		runner.btrfsShow = "\tTotal devices 2\n\tdevid    1 size 100 used 1 path /dev/sda1\n\tdevid    2 size 0 used 0 path /dev/sdc1 MISSING\n"
		// Not even a check that has finished meanwhile counts.
		runner.scrub = scrubStatus("Tue Dec 22 12:00:30 2026", "finished")
		for range 3 {
			m.refreshBtrfs(ctx)
			*now = now.Add(btrfsIdleInterval)
		}
		cfg, _ := m.find("tank")
		if v := tankState(t, m); runner.scrubs() != 0 || v.State != VolumeDegraded || v.Outdated || len(cfg.Outdated) != 1 {
			t.Fatalf("%v %+v", runner.btrfs, v)
		}
	})
}

// A mount that fails and is tried again tells of the disk once.
func TestOutdatedDiskIsToldOnce(t *testing.T) {
	m, runner, now, told := returned(t, 40, 30)
	runner.mountFails = true
	for range 4 {
		m.mountAll(context.Background())
		*now = now.Add(btrfsGrace)
	}
	cfg, _ := m.find("tank")
	if len(*told) != 1 || !slices.Equal(cfg.Outdated, []string{"2"}) {
		t.Fatalf("%v %v", *told, cfg.Outdated)
	}
}

func TestStoppedCheckOfOutdatedCopies(t *testing.T) {
	m, runner, now, _ := returned(t, 40, 30)
	ctx := context.Background()
	m.mountAll(ctx)
	m.refreshBtrfs(ctx)
	runner.scrub = scrubStatus("Tue Dec 22 12:00:30 2026", "aborted")
	for range 10 {
		*now = now.Add(btrfsIdleInterval)
		m.refreshBtrfs(ctx)
	}
	if v := tankState(t, m); runner.scrubs() != 1 || v.State != VolumeDegraded || !v.Outdated {
		t.Fatalf("stopped by hand: %v %+v", runner.btrfs, v)
	}
	*now = now.Add(btrfsRestoreRetry)
	m.refreshBtrfs(ctx)
	if runner.scrubs() != 2 {
		t.Fatal("not tried again a day later")
	}
	// After a restart of titand (which ends the check) at once, and with
	// the volume still mounted.
	*now = now.Add(btrfsBusyInterval)
	next := NewManager(config.Open(m.store.Dir()))
	next.runner, next.mounts, next.mountRoot, next.sysBtrfs, next.clock, next.sysBlock = m.runner, m.mounts, m.mountRoot, m.sysBtrfs, m.clock, m.sysBlock
	if err := next.Load(); err != nil {
		t.Fatal(err)
	}
	if v := tankState(t, next); v.State != VolumeDegraded || !v.Outdated {
		t.Fatalf("after a restart of titand: %+v", v)
	}
	// One that runs already, started by hand, will do.
	runner.scrub = scrubStatus("Wed Dec 23 13:00:00 2026", "running")
	next.refreshBtrfs(ctx)
	if runner.scrubs() != 2 {
		t.Fatal("a second check next to a running one")
	}
	runner.scrub = scrubStatus("Wed Dec 23 13:00:00 2026", "finished")
	*now = now.Add(btrfsBusyInterval)
	next.refreshBtrfs(ctx)
	if v := tankState(t, next); v.State != VolumeOK || v.Outdated {
		t.Fatalf("after the check: %+v", v)
	}
}
