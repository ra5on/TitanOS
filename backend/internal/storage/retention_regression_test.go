package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/retention"
	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

func TestAuditRetentionPreservesRecreatedManualSnapshot(t *testing.T) {
	m, _ := snapshotFilesFixture(t)
	m.runner = scheduleSnapshotRunner{m.runner.(*fakeRunner)}
	ctx := context.Background()
	if err := m.ScheduledSnapshot(ctx, "data", "audit", 1, 0, nil); err != nil {
		t.Fatal(err)
	}
	root, err := volumedata.Open(m.mountRoot, "data", "snapplans", m.Mounted())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var names []scheduledSnapshot
	if err := volumedata.ReadJSON(root, "audit.v2.json", &names, 128<<10); err != nil || len(names) != 1 {
		t.Fatal(names, err)
	}
	old := names[0].Name
	if err := m.SnapshotAction(ctx, "data", old, "delete", old); err != nil {
		t.Fatal(err)
	}
	if err := m.SnapshotAction(ctx, "data", old, "create", ""); err != nil {
		t.Fatal(err)
	}
	dir, _ := m.snapshotDir("data")
	marker := filepath.Join(dir, old, "MANUAL-COPY")
	if err := os.WriteFile(marker, []byte("must survive automatic retention"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.ScheduledSnapshot(ctx, "data", "audit", 1, 0, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("MANUAL replacement snapshot %s was deleted by automatic retention: %v", old, err)
	}
}

func TestScheduledSnapshotsKeptByDayWeekMonth(t *testing.T) {
	m, _ := snapshotFilesFixture(t)
	m.runner = scheduleSnapshotRunner{m.runner.(*fakeRunner)}
	ctx := context.Background()
	root, err := volumedata.Open(m.mountRoot, "data", "snapplans", m.Mounted())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	// Three older snapshots: two days ago twice, and five weeks ago.
	var copies []scheduledSnapshot
	for _, at := range []time.Time{time.Now().AddDate(0, 0, -2).Add(-time.Hour), time.Now().AddDate(0, 0, -2), time.Now().AddDate(0, 0, -35)} {
		name := "auto-plan-" + at.UTC().Format("20060102T150405") + "-000000000"
		if err := m.SnapshotAction(ctx, "data", name, "create", ""); err != nil {
			t.Fatal(err)
		}
		uuid, err := m.snapshotIdentity(ctx, "data", name)
		if err != nil {
			t.Fatal(err)
		}
		copies = append(copies, scheduledSnapshot{Name: name, UUID: uuid})
	}
	volumedata.WriteJSON(root, "plan.v2.json", copies)
	if err := m.ScheduledSnapshot(ctx, "data", "plan", 1, 0, &retention.Keep{Daily: 2}); err != nil {
		t.Fatal(err)
	}
	var left []scheduledSnapshot
	volumedata.ReadJSON(root, "plan.v2.json", &left, 128<<10)
	// Today's new one and the newest of two days ago stay.
	if len(left) != 2 || left[0].Name != copies[1].Name {
		t.Fatalf("left %v", left)
	}
	dir, _ := m.snapshotDir("data")
	for _, gone := range []string{copies[0].Name, copies[2].Name} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s not removed", gone)
		}
	}
}

// planInventory writes the inventory of a plan with n hourly snapshots whose
// folders are gone already, and locks them for lockDays from now.
func planInventory(t *testing.T, m *Manager, id string, n int, locked bool) []scheduledSnapshot {
	t.Helper()
	copies := make([]scheduledSnapshot, n)
	locks := map[string]time.Time{}
	for i := range copies {
		at := time.Now().UTC().Add(-time.Duration(n-i) * time.Hour)
		copies[i] = scheduledSnapshot{Name: "auto-" + id + "-" + at.Format("20060102T150405") + "-000000000", UUID: "12345678-1234-1234-1234-123456789012"}
		locks[copies[i].Name] = at.AddDate(5, 0, 0)
	}
	write := func(feature, name string, value any) {
		root, err := volumedata.Open(m.mountRoot, "data", feature, m.Mounted())
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		if err := volumedata.WriteJSON(root, name, value); err != nil {
			t.Fatal(err)
		}
	}
	write("snapplans", id+".v2.json", copies)
	if locked {
		write("snaplocks", "locks.json", locks)
	}
	return copies
}

func readPlan(t *testing.T, m *Manager, id string) []scheduledSnapshot {
	t.Helper()
	root, err := volumedata.Open(m.mountRoot, "data", "snapplans", m.Mounted())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var list []scheduledSnapshot
	if err := volumedata.ReadJSON(root, id+".v2.json", &list, 64<<20); err != nil {
		t.Fatal(err)
	}
	return list
}

// A plan has to get out of any number of snapshots by itself: what is
// expired goes before the limit is looked at.
func TestScheduleWithTooManyExpiredSnapshotsCatchesUp(t *testing.T) {
	for name, versions := range map[string]*retention.Keep{"count": nil, "last": {Last: 5}} {
		for _, n := range []int{1001, maxScheduled + 1} {
			m, _ := snapshotFilesFixture(t)
			m.runner = scheduleSnapshotRunner{m.runner.(*fakeRunner)}
			copies := planInventory(t, m, "hourly", n, false)
			if err := m.ScheduledSnapshot(context.Background(), "data", "hourly", 5, 0, versions); err != nil {
				t.Errorf("%s, %d snapshots: %v", name, n, err)
				continue
			}
			left := readPlan(t, m, "hourly")
			if len(left) != 5 || left[3] != copies[n-1] {
				t.Errorf("%s, %d snapshots: left %d", name, n, len(left))
			}
		}
	}
}

// Every hour, each locked for a year: the most a plan can be set to.
func TestScheduleMayLockAYearOfHourlySnapshots(t *testing.T) {
	m, _ := snapshotFilesFixture(t)
	m.runner = scheduleSnapshotRunner{m.runner.(*fakeRunner)}
	n := 365 * 24
	planInventory(t, m, "hourly", n, true)
	if err := m.ScheduledSnapshot(context.Background(), "data", "hourly", 1, 365, nil); err != nil {
		t.Fatal(err)
	}
	if left := readPlan(t, m, "hourly"); len(left) != n+1 {
		t.Errorf("left %d", len(left))
	}
}

// At the limit with nothing that may go: an error before a snapshot is
// made that nobody would remove, and nothing is deleted.
func TestScheduleAtItsLimitDeletesNothingLocked(t *testing.T) {
	m, _ := snapshotFilesFixture(t)
	m.runner = scheduleSnapshotRunner{m.runner.(*fakeRunner)}
	planInventory(t, m, "hourly", maxScheduled, true)
	before, _ := m.Snapshots("data")
	if err := m.ScheduledSnapshot(context.Background(), "data", "hourly", 1, 365, nil); err == nil {
		t.Error("no error at the limit")
	}
	if left := readPlan(t, m, "hourly"); len(left) != maxScheduled {
		t.Errorf("left %d", len(left))
	}
	if after, _ := m.Snapshots("data"); len(after) != len(before) {
		t.Errorf("%d snapshots, before %d", len(after), len(before))
	}
}
