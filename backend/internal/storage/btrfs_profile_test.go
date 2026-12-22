package storage

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// `btrfs filesystem df` as seen in a VM (kernel 6.14, btrfs-progs 6.6): a
// mirror right after btrfs replace. What was written while a disk was
// missing and even the system chunk lie on one disk only.
const dfAfterReplace = `Data, single: total=624.00MiB, used=0.00B
Data, RAID1: total=1.00GiB, used=800.00MiB
System, single: total=32.00MiB, used=16.00KiB
System, RAID1: total=8.00MiB, used=0.00B
Metadata, single: total=256.00MiB, used=0.00B
Metadata, RAID1: total=256.00MiB, used=10.38MiB
GlobalReserve, single: total=5.50MiB, used=0.00B
WARNING: Multiple block group profiles detected, see 'man btrfs(5)'
WARNING:    Data: single, raid1
WARNING:    Metadata: single, raid1
WARNING:    System: single, raid1
`

const dfMirror = `Data, RAID1: total=2.00GiB, used=800.00MiB
System, RAID1: total=8.00MiB, used=16.00KiB
Metadata, RAID1: total=512.00MiB, used=10.38MiB
GlobalReserve, single: total=5.50MiB, used=0.00B
`

const showComplete = "\tTotal devices 2\n\tdevid    1 size 100 used 1 path /dev/sda1\n\tdevid    2 size 100 used 1 path /dev/sdb1\n"

func TestBtrfsOtherChunks(t *testing.T) {
	for _, c := range []struct {
		df, profile         string
		other, fewer, known bool
	}{
		{dfAfterReplace, "raid1", true, true, true},
		{dfMirror, "raid1", false, false, true}, // GlobalReserve is always single
		{"Data, RAID1C3: total=1\nMetadata, RAID1: total=1\nSystem, RAID1C3: total=1\n", "raid1c3", true, true, true},
		{"Data, RAID1C3: total=1\nMetadata, RAID1: total=1\nSystem, RAID1: total=1\n", "raid1", true, false, true}, // more copies than asked for
		{"Data, RAID1: total=1\nMetadata, RAID1: total=1\nSystem, single: total=1\n", "raid1", true, true, true},   // only the chunk tree
		{"Data, single: total=1\nMetadata, single: total=1\n", "single", true, false, true},
		{"", "raid1", false, false, false},
	} {
		other, fewer, known := btrfsOtherChunks(c.df, btrfsLayouts[c.profile])
		if other != c.other || fewer != c.fewer || known != c.known {
			t.Errorf("%s %q: other %v fewer %v known %v", c.profile, c.df, other, fewer, known)
		}
	}
}

// profileManager is a complete mounted mirror with a clock.
func profileManager(t *testing.T) (*Manager, *layoutRunner, *time.Time) {
	t.Helper()
	m, runner := layoutManager(t, btrfsMember("sda"), btrfsMember("sdb"))
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	m.clock = func() time.Time { return now }
	m.sysBtrfs = t.TempDir()
	runner.btrfsShow, runner.balance = showComplete, "No balance found on '/mnt/tank'\n"
	return m, runner, &now
}

func (r *layoutRunner) balances() (n int) {
	for _, c := range r.btrfs {
		if strings.HasPrefix(c, "balance start") {
			n++
		}
	}
	return n
}

func tankState(t *testing.T, m *Manager) Volume {
	t.Helper()
	status, err := m.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return status.Volumes[0]
}

// After a replace the second copies are made again – also when titand was
// restarted in between and only finds the finished replace.
func TestBtrfsMirrorsAgainAfterReplace(t *testing.T) {
	m, runner, now := profileManager(t)
	ctx := context.Background()
	runner.df = dfAfterReplace
	m.refreshBtrfs(ctx)
	want := "balance start --bg -dconvert=raid1,soft -mconvert=raid1,soft " + m.MountPoint("tank")
	if got := strings.Join(runner.btrfs, "\n"); !strings.Contains(got, want) {
		t.Fatalf("no balance:\n%s", got)
	}
	if !m.Reshaping() || tankState(t, m).State != VolumeReshaping {
		t.Fatalf("state during the balance: %+v", tankState(t, m))
	}
	runner.balance = "Balance on '/mnt/tank' is running\n0 out of about 3 chunks balanced (1 considered), 100% left\n"
	*now = now.Add(btrfsBusyInterval)
	m.refreshBtrfs(ctx)
	if state := tankState(t, m); state.State != VolumeReshaping {
		t.Fatalf("state during the balance: %+v", state)
	}
	runner.balance, runner.df = "No balance found on '/mnt/tank'\n", dfMirror
	*now = now.Add(btrfsBusyInterval)
	m.refreshBtrfs(ctx)
	if state := tankState(t, m); state.State != VolumeOK || state.Unmirrored {
		t.Fatalf("after the balance: %+v", state)
	}
	if runner.balances() != 1 {
		t.Fatalf("%d balances", runner.balances())
	}
	// All is well: the chunks are not asked for again.
	asked := runner.dfs
	for range 20 {
		*now = now.Add(btrfsIdleInterval)
		m.refreshBtrfs(ctx)
	}
	if runner.dfs != asked || runner.balances() != 1 {
		t.Fatalf("quiet volume: %d more questions, %d balances", runner.dfs-asked, runner.balances())
	}
}

// A balance that cannot finish (no space) is not started over and over,
// and the volume does not pass for sound meanwhile.
func TestBtrfsWithoutSecondCopyIsNotOK(t *testing.T) {
	m, runner, now := profileManager(t)
	ctx := context.Background()
	runner.df = dfAfterReplace
	for range 10 { // --bg says nothing about how the balance ends
		m.refreshBtrfs(ctx)
		*now = now.Add(btrfsIdleInterval)
	}
	if runner.balances() != 1 {
		t.Fatalf("%d balances in five minutes", runner.balances())
	}
	if state := tankState(t, m); state.State != VolumeDegraded || !state.Unmirrored {
		t.Fatalf("state: %+v", state)
	}
	// An answer that says nothing changes nothing.
	runner.df = ""
	*now = now.Add(btrfsIdleInterval)
	m.refreshBtrfs(ctx)
	if state := tankState(t, m); state.State != VolumeDegraded {
		t.Fatalf("no answer taken for a sound volume: %+v", state)
	}
	// By hand at any time: the same profile again.
	runner.df = dfAfterReplace
	if err := m.ConvertBtrfs(ctx, "tank", "raid1"); err != nil {
		t.Fatal(err)
	}
	if runner.balances() != 2 {
		t.Fatal("converting to the same profile did nothing although chunks lack a copy")
	}
	m.refreshBtrfs(ctx)
	*now = now.Add(btrfsRestoreRetry)
	m.refreshBtrfs(ctx)
	if runner.balances() != 3 {
		t.Fatalf("not tried again later: %d balances", runner.balances())
	}
}

func TestConvertBtrfsToTheSameProfileOfASoundVolume(t *testing.T) {
	m, runner, _ := profileManager(t)
	runner.df = dfMirror
	if err := m.ConvertBtrfs(context.Background(), "tank", "raid1"); err != nil {
		t.Fatal(err)
	}
	if runner.balances() != 0 {
		t.Fatal(runner.btrfs)
	}
}

func TestBtrfsBalanceWaitsForEveryDisk(t *testing.T) {
	m, runner, now := profileManager(t)
	ctx := context.Background()
	runner.df = dfAfterReplace
	look := func(why string) {
		t.Helper()
		m.refreshBtrfs(ctx)
		*now = now.Add(btrfsIdleInterval)
		if runner.balances() != 0 {
			t.Fatalf("%s: balance started", why)
		}
		if state := tankState(t, m); state.State != VolumeDegraded || state.Unmirrored {
			t.Fatalf("%s: %+v", why, state)
		}
	}
	runner.btrfsShow = "\tTotal devices 2\n\tdevid    1 size 100 used 1 path /dev/sda1\n\tdevid    2 size 0 used 0 path  MISSING\n"
	look("a disk is missing")
	// The disk is back, but the volume was mounted without it: the kernel
	// lists it again and does not write to it until the next mount.
	runner.btrfsShow = showComplete
	flag := func(id, name, value string) {
		writeSys(t, filepath.Join(m.sysBtrfs, "fs/devinfo", id, name), value+"\n")
	}
	flag("1", "writeable", "1")
	flag("2", "writeable", "0")
	look("the disk is back but not in use")
	flag("2", "writeable", "1")
	m.refreshBtrfs(ctx)
	if runner.balances() != 1 {
		t.Fatal("no balance once every disk is in use")
	}
}

// Volumes without a second copy by choice are left alone.
func TestSingleBtrfsIsNotConverted(t *testing.T) {
	m, runner, _ := profileManager(t)
	m.volumes[0].Profile, m.volumes[0].Level, m.volumes[0].Devices = "single", "single", 2
	runner.df = "Data, single: total=1\nSystem, single: total=1\nMetadata, single: total=1\n"
	m.refreshBtrfs(context.Background())
	if state := tankState(t, m); runner.balances() != 0 || state.State != VolumeOK {
		t.Fatalf("%v %+v", runner.btrfs, state)
	}
}

func TestBtrfsDataUsedAddsUpProfiles(t *testing.T) {
	usage := "Overall:\n    Used:\t\t\t9\n\nData,single: Size:654311424, Used:100 (0.00%)\n   /dev/vda\t 654311424\n\nData,RAID1: Size:1073741824, Used:838860800 (78.12%)\n"
	if got := btrfsDataUsed(usage); got != 838860900 {
		t.Fatal(got)
	}
}
