package storage

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

const showReplaced = "Label: 'tank'  uuid: fs\n\tTotal devices 2 FS bytes used 1\n\tdevid    1 size 100 used 1 path /dev/%1\n\tdevid    2 size 100 used 1 path /dev/%2\n"

func showOf(first, second string) string {
	return strings.NewReplacer("%1", first, "%2", second).Replace(showReplaced)
}

// comeBack mounts a mirror whose disk (1 or 2) missed writes and lets the
// check finish.
func comeBack(t *testing.T, m *Manager, runner *layoutRunner, now *time.Time, disk int) {
	t.Helper()
	ctx := context.Background()
	first, second := runner.devices[0].Children[0].KName, runner.devices[1].Children[0].KName
	runner.generations = map[string]int{first: 40, second: 40}
	runner.generations[[]string{first, second}[disk-1]] = 30
	runner.mounted[m.MountPoint("tank")] = false
	*now = now.Add(time.Hour)
	m.mountAll(ctx)
	m.refreshBtrfs(ctx)
	*now = now.Add(btrfsBusyInterval)
	runner.scrub = scrubStatus(now.Format(time.ANSIC), "finished")
	m.refreshBtrfs(ctx)
	if v := tankState(t, m); v.State != VolumeOK || v.Outdated {
		t.Fatalf("after the check: %+v", v)
	}
}

func reloaded(t *testing.T, m *Manager) *Manager {
	t.Helper()
	next := NewManager(config.Open(m.store.Dir()))
	next.runner, next.mounts, next.mountRoot, next.sysBtrfs, next.clock, next.sysBlock = m.runner, m.mounts, m.mountRoot, m.sysBtrfs, m.clock, m.sysBlock
	if err := next.Load(); err != nil {
		t.Fatal(err)
	}
	return next
}

// The check says nothing about VM disks: which disk came back stays known,
// also after a restart, until a person has looked at the VMs.
func TestReturnedDiskStaysKnownAfterTheCheck(t *testing.T) {
	m, runner, now, told := returned(t, 40, 30)
	comeBack(t, m, runner, now, 2)
	m = reloaded(t, m)
	told2 := hearOutdated(m)
	list := tankState(t, m).Returned
	if len(list) != 1 || list[0].ID != "2" || list[0].Model != "M" || list[0].Serial != "SDB" || list[0].Checked != nil || !m.MayHoldOldVMs("tank") {
		t.Fatalf("%+v", list)
	}
	if got := strings.Join(*told, ", "); got != "tank found, tank renewed" {
		t.Fatal(got)
	}
	if err := m.ConfirmReturned("tank", nil); !errors.Is(err, ErrReturnedChanged) {
		t.Fatal("confirmed unseen:", err)
	}
	if err := m.ConfirmReturned("tank", list); err != nil {
		t.Fatal(err)
	}
	m = reloaded(t, m)
	if list := tankState(t, m).Returned; len(list) != 1 || list[0].Checked == nil || m.MayHoldOldVMs("tank") {
		t.Fatalf("a confirmed disk is remembered, but holds nothing: %+v", list)
	}
	told2 = hearOutdated(m)
	// Now the other one: both hold parts of the newest state.
	comeBack(t, m, runner, now, 1)
	list = tankState(t, m).Returned
	if len(list) != 2 || list[1].ID != "1" || list[1].Checked != nil || !m.MayHoldOldVMs("tank") {
		t.Fatalf("%+v", list)
	}
	if got := strings.Join(*told2, ", "); got != "tank another, tank renewed" {
		t.Fatal(got)
	}
	// And the first one again: its confirmation is over.
	comeBack(t, m, runner, now, 2)
	if list = tankState(t, m).Returned; len(list) != 2 || list[1].ID != "2" || list[0].Checked != nil || list[1].Checked != nil {
		t.Fatalf("%+v", list)
	}
}

// rebuild puts a new disk in the place of member i.
func rebuild(m *Manager, runner *layoutRunner, now *time.Time, i int, name string) {
	runner.devices = slices.Clone(runner.devices)
	runner.devices[i] = btrfsMember(name)
	runner.btrfsShow = showOf(filepath.Base(runner.devices[0].Children[0].KName), filepath.Base(runner.devices[1].Children[0].KName))
	*now = now.Add(btrfsIdleInterval)
	m.refreshBtrfs(context.Background())
}

func TestRebuiltDiskIsForgotten(t *testing.T) {
	t.Run("the one that came back", func(t *testing.T) {
		m, runner, now, told := returned(t, 40, 30)
		comeBack(t, m, runner, now, 2)
		runner.btrfsShow = "\tTotal devices 2\n\tdevid    1 size 100 used 1 path /dev/sda1\n\t*** Some devices missing\n"
		*now = now.Add(btrfsIdleInterval)
		m.refreshBtrfs(context.Background())
		if !m.MayHoldOldVMs("tank") {
			t.Fatal("forgotten before the new disk was complete")
		}
		rebuild(m, runner, now, 1, "sdc")
		if m.MayHoldOldVMs("tank") || len(tankState(t, m).Returned) != 0 || (*told)[len(*told)-1] != "tank rebuilt" {
			t.Fatalf("%+v %v", tankState(t, m).Returned, *told)
		}
	})
	t.Run("the good one", func(t *testing.T) {
		m, runner, now, _ := returned(t, 40, 30)
		comeBack(t, m, runner, now, 2)
		rebuild(m, runner, now, 0, "sdc") // copied from the old one
		rebuild(m, runner, now, 1, "sdd")
		if !m.MayHoldOldVMs("tank") {
			t.Fatal("old copies were spread, but the note is gone")
		}
	})
	t.Run("one of two", func(t *testing.T) {
		m, runner, now, _ := returned(t, 40, 30)
		comeBack(t, m, runner, now, 2)
		comeBack(t, m, runner, now, 1)
		rebuild(m, runner, now, 1, "sdc")
		rebuild(m, runner, now, 0, "sdd")
		list := tankState(t, m).Returned
		if len(list) != 2 || !m.MayHoldOldVMs("tank") {
			t.Fatalf("%+v", list)
		}
		if err := m.ConfirmReturned("tank", list); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(btrfsIdleInterval)
		m.refreshBtrfs(context.Background())
		if list := tankState(t, m).Returned; len(list) != 0 {
			t.Fatalf("both rebuilt and checked: %+v", list)
		}
	})
}

func TestCheckedDiskTakenOutIsForgotten(t *testing.T) {
	m, runner, now, _ := returned(t, 40, 40)
	checked := *now
	m.volumes[0].Returned = []ReturnedDisk{{ID: "7", PartUUID: "gone", Checked: &checked}, {ID: "2", PartUUID: "part-sdb", Checked: &checked}}
	runner.mounted[m.MountPoint("tank")] = true
	m.refreshBtrfs(context.Background())
	if list := tankState(t, m).Returned; len(list) != 1 || list[0].ID != "2" {
		t.Fatalf("%+v", list)
	}
}

func TestPartUUIDBelowLUKS(t *testing.T) {
	part := btrfsMember("sdb").Children[0]
	part.Children = []blockDevice{{Name: "/dev/mapper/titanos-x", KName: "/dev/dm-3", Type: "crypt"}}
	devices := []blockDevice{btrfsMember("sda"), tdisk("sdb", "B", part)}
	for _, name := range []string{"/dev/mapper/titanos-x", "/dev/dm-3", "/dev/sdb1"} {
		if got := partUUIDOf(devices, name); got != "part-sdb" {
			t.Fatal(name, got)
		}
	}
	if got := partUUIDOf(devices, "/dev/sdx1"); got != "" {
		t.Fatal(got)
	}
}

// A new profile or fewer disks copy the data from any one disk.
func TestNoRelocationWithReturnedDisk(t *testing.T) {
	ctx := context.Background()
	m, runner := layoutManager(t, btrfsMember("sda"), btrfsMember("sdb"), btrfsMember("sdc"), tdisk("sdd", "D"))
	m.volumes[0].Devices, m.volumes[0].Returned = 3, []ReturnedDisk{{ID: "2"}}
	runner.usage = "Data,RAID1: Size:2000000000, Used:1000000000 (50.00%)\n"
	for what, err := range map[string]error{
		"remove":       m.RemoveBtrfsDisk(ctx, "tank", "sda"),
		"convert":      m.ConvertBtrfs(ctx, "tank", "raid1c3"),
		"add, convert": m.AddBtrfsDisk(ctx, "tank", "sdd", "raid1c3", idOf(m, "sdd"), true),
	} {
		if !errors.Is(err, ErrOutdatedCopies) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if len(runner.btrfs) != 0 {
		t.Fatal(runner.btrfs)
	}
	if err := m.AddBtrfsDisk(ctx, "tank", "sdd", "", idOf(m, "sdd"), true); err != nil {
		t.Fatal("same profile, nothing is copied:", err)
	}
}

func TestReturnedDiskIsSavedLater(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	m, runner, now, _ := returned(t, 40, 30)
	dir := filepath.Join(m.store.Dir(), filepath.Dir(configFile))
	os.MkdirAll(dir, 0o755)
	os.Chmod(dir, 0o555)
	defer os.Chmod(dir, 0o755)
	m.mountAll(context.Background())
	if !m.MayHoldOldVMs("tank") {
		t.Fatal("must hold even though the stick cannot be written")
	}
	os.Chmod(dir, 0o755)
	runner.scrub = scrubStatus("", "")
	*now = now.Add(btrfsIdleInterval)
	m.refreshBtrfs(context.Background())
	if !reloaded(t, m).MayHoldOldVMs("tank") {
		t.Fatal("not saved once the stick could be written")
	}
}

func TestVolumeWithoutReturnedDiskIsSavedAsBefore(t *testing.T) {
	data, err := json.Marshal(VolumeConfig{Name: "tank"})
	if err != nil || strings.Contains(string(data), "eturned") {
		t.Fatal(string(data), err)
	}
}
