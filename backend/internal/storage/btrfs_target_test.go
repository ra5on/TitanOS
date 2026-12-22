package storage

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const (
	// btrfs-progs 6.6.3 on a real volume whose replacement was cut off.
	replaceSuspended = "Started on 22.Dec 02:57:08, suspended on  1.Jan 00:00:00 at 29.3%, 0 write errs, 0 uncorr. read errs\n"
	showWithout2     = "\tTotal devices 2 FS bytes used 1\n\tdevid    1 size 100 used 1 path /dev/sda1\n\tdevid    2 size 0 used 0 path  MISSING\n"
)

// targetManager is a mirror whose replacement of disk 2 on sdb was cut off.
func targetManager(t *testing.T, good, target int) (*Manager, *layoutRunner, *time.Time, *[]string) {
	t.Helper()
	m, runner, now := profileManager(t)
	runner.mounted[m.MountPoint("tank")] = false
	runner.generations = map[string]int{"/dev/sda1": good, "/dev/sdb1": target}
	runner.sameID = map[string]int{"/dev/sdb1": -1}
	runner.scrub, runner.df = scrubStatus("", ""), dfMirror
	runner.replace, runner.btrfsShow = replaceSuspended, showWithout2
	m.probePoint = t.TempDir()
	m.readMagic = func(device string) (bool, error) { return !ran(runner, "wipefs --all --force "+device), nil }
	return m, runner, now, hearOutdated(m)
}

func ran(runner *layoutRunner, command string) bool {
	runner.mu.Lock()
	defer runner.mu.Unlock()
	return strings.Contains(strings.Join(runner.commands, "\n")+"\n"+strings.Join(runner.btrfs, "\n"), command)
}

// The kernel goes on with such a replacement and leaves what was copied
// before as it was: every VM disk on the new disk was old, without an error.
func TestTargetThatMissedWritesStartsAnew(t *testing.T) {
	m, runner, _, told := targetManager(t, 15, 14)
	runner.probe = "29.3% done, 0 write errs, 0 uncorr. read errs\n"
	m.OnReplaceFailed = func(_ string, err error) { t.Error(err) }
	m.mountAll(context.Background())
	if len(runner.wiped()) != 1 || !ran(runner, "wipefs --all --force /dev/sdb1") {
		t.Fatal(runner.wiped())
	}
	commands := strings.Join(runner.commands, "\n")
	probe := strings.Index(commands, "rescue=nologreplay /dev/sda1 ")
	if probe < 0 || probe > strings.Index(commands, "wipefs") || !ran(runner, "subvolid=5,degraded /dev/sda1 ") {
		t.Fatal(commands)
	}
	if !ran(runner, "replace cancel ") || !ran(runner, "replace start -B 2 /dev/sdb1 ") {
		t.Fatal("not started anew:", runner.btrfs)
	}
	if v := tankState(t, m); len(*told) != 0 || len(v.Returned) != 0 || v.Outdated || v.State != VolumeRebuilding {
		t.Fatalf("%v %+v", *told, v)
	}
}

func TestOnlyAStaleTargetIsTouched(t *testing.T) {
	for what, change := range map[string]func(*layoutRunner){
		"up to date":                  func(r *layoutRunner) { r.generations["/dev/sdb1"] = 15 },
		"between two superblocks":     func(r *layoutRunner) { r.generations["/dev/sdb1"] = 16 },
		"no replacement, disk is old": func(r *layoutRunner) { r.sameID = nil },
		"target gone":                 func(r *layoutRunner) { r.devices = r.devices[:1] },
	} {
		m, runner, now, told := targetManager(t, 15, 14)
		change(runner)
		m.mountAll(context.Background())
		*now = now.Add(btrfsGrace)
		m.mountAll(context.Background())
		if len(runner.wiped()) != 0 || ran(runner, "nologreplay") || ran(runner, "replace start") || !ran(runner, "UUID=fs ") {
			t.Fatal(what, runner.commands, runner.btrfs)
		}
		if got := strings.Join(*told, ","); (got == "tank found") != strings.HasPrefix(what, "no repl") {
			t.Fatal(what, got)
		}
	}
}

// In doubt nothing is cleared, and the kernel does not get the volume with
// the old copy either.
func TestUnclearTargetIsNotCleared(t *testing.T) {
	for what, change := range map[string]func(*Manager, *layoutRunner){
		"no replacement": func(_ *Manager, r *layoutRunner) { r.replace = "Never started\n" },
		"ended":          func(_ *Manager, r *layoutRunner) { r.replace = replaceCanceled },
		"still in use": func(_ *Manager, r *layoutRunner) {
			r.btrfsShow = showWithout2 + "\tdevid    0 size 100 used 1 path /dev/sdb1\n"
		},
		"two missing": func(_ *Manager, r *layoutRunner) {
			r.btrfsShow = showWithout2 + "\tdevid    3 size 0 used 0 path  MISSING\n"
		},
		"none missing": func(_ *Manager, r *layoutRunner) { r.btrfsShow = "\tdevid    1 size 100 used 1 path /dev/sda1\n" },
		"others do not mount": func(_ *Manager, r *layoutRunner) {
			r.probeFails = true
		},
		"unreadable member": func(_ *Manager, r *layoutRunner) { r.devices = append(r.devices, btrfsMember("sdc")) },
		"other file system": func(_ *Manager, r *layoutRunner) { r.fsid = "other" },
		"two targets": func(_ *Manager, r *layoutRunner) {
			r.devices = append(r.devices, btrfsMember("sdc"))
			r.generations["/dev/sdc1"], r.sameID["/dev/sdc1"] = 15, -1
		},
		"not gone after clearing": func(m *Manager, _ *layoutRunner) { m.readMagic = func(string) (bool, error) { return true, nil } },
	} {
		m, runner, now, told := targetManager(t, 15, 14)
		change(m, runner)
		for range 5 {
			m.mountAll(context.Background())
			*now = now.Add(btrfsGrace)
		}
		if n := len(runner.wiped()); (n > 0) != (what == "not gone after clearing") {
			t.Fatal(what, runner.wiped())
		}
		if ran(runner, "subvolid=5") || ran(runner, "replace start") || strings.Join(*told, ",") != "tank target" {
			t.Fatal(what, runner.commands, *told)
		}
		if err := m.mountWith(context.Background(), m.volumes[0], true); !errors.Is(err, ErrStaleTarget) {
			t.Fatal(what, err)
		}
		// Taken out, the others are used at once.
		runner.devices = runner.devices[:1]
		m.mountAll(context.Background())
		if !ran(runner, "subvolid=5,degraded UUID=fs ") {
			t.Fatal(what, "not mounted without the disk")
		}
	}
}
