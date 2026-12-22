package vm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

// oldDisksFixture is a manager whose volume "fast" has VM disks that can be
// out of date.
func oldDisksFixture(t *testing.T) (*Manager, *fakeRunner, *[]string) {
	t.Helper()
	m, runner := newTestManager(t)
	m.OldDisks = func(volume string) bool { return volume == "fast" }
	told := &[]string{}
	m.Notify = func(severity, kind, subject string) { *told = append(*told, kind+" "+subject) }
	return m, runner, told
}

func (m *Manager) put(t *testing.T, vm VM) {
	t.Helper()
	vm.UUID = newUUID()
	if vm.Volume == "" {
		vm.Volume = "data"
	}
	vm.Template, vm.MemoryMiB, vm.VCPUs = "linux", 512, 1
	if err := m.store.WriteJSON(configDir+"/"+vm.Name+".json", vm); err != nil {
		t.Fatal(err)
	}
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.vms[vm.Name] = vm
	m.mu.Unlock()
}

var oldMounted = []string{"data", "fast"}

func TestOldDisksAreNotAutostarted(t *testing.T) {
	m, runner, told := oldDisksFixture(t)
	ctx := context.Background()
	image := filepath.Join(m.mountRoot, "fast", "images", "own.qcow2")
	os.MkdirAll(filepath.Dir(image), 0o755)
	os.WriteFile(image, []byte("x"), 0o600)
	m.put(t, VM{Name: "home", Autostart: true, Volume: "fast"})
	m.put(t, VM{Name: "disk", Autostart: true, Disks: []Disk{{File: "d.qcow2", Volume: "fast"}}})
	m.put(t, VM{Name: "path", Autostart: true, Disks: []Disk{{Path: image, Format: "qcow2"}}})
	m.put(t, VM{Name: "ordered", DisplayName: "In order", Autostart: true, Volume: "fast"})
	m.put(t, VM{Name: "fine", Autostart: true})
	m.Ordered = func(name string) bool { return name == "ordered" }
	m.autostart(ctx, oldMounted)
	if err := m.StartOrdered(ctx, "ordered", oldMounted); !errors.Is(err, ErrOldDisks) {
		t.Fatal(err)
	}
	for _, status := range m.List(oldMounted) {
		if fine := status.Name == "fine"; (m.pid(status.Name) != 0) != fine || status.OldDisks == fine {
			t.Errorf("%s: running %v, old %v", status.Name, m.pid(status.Name) != 0, status.OldDisks)
		}
	}
	// One message for all, once.
	m.tellNotStarted()
	m.autostart(ctx, oldMounted)
	m.tellNotStarted()
	if got := strings.Join(*told, "; "); got != "vm_old_disks In order, disk, home, path" {
		t.Fatal(got)
	}
	// By hand: refused until the warning was confirmed, without a message.
	if err := m.Start(ByPerson(ctx, false), "home", oldMounted); !errors.Is(err, ErrOldDisks) || m.pid("home") != 0 {
		t.Fatal(err)
	}
	if err := m.Start(ByPerson(ctx, true), "home", oldMounted); err != nil || m.pid("home") == 0 {
		t.Fatal(err, runner.commands)
	}
	// One that runs already is not reported as held back.
	if err := m.Start(ctx, "home", oldMounted); !errors.Is(err, ErrRunning) {
		t.Fatal(err)
	}
	m.tellNotStarted()
	if len(*told) != 1 {
		t.Fatal(*told)
	}
	// Once somebody has looked after the VMs, nothing starts out of the blue.
	m.OldDisks = func(string) bool { return false }
	m.autostart(ctx, oldMounted)
	if m.pid("disk") != 0 {
		t.Fatal("started in the middle of the day")
	}
}

func TestOldDisksAreNotStartedBySchedule(t *testing.T) {
	loc := berlin(t)
	m, _, told := oldDisksFixture(t)
	at := func(h, min int) time.Time { return time.Date(2026, 11, 2, h, min, 5, 0, loc) }
	events := scheduledVM(t, m, oldMounted, at(6, 50))
	notify := m.Notify
	m.Notify = func(severity, kind, subject string) {
		*told = append(*told, kind+" "+subject)
		notify(severity, kind, subject)
	}
	m.tick(t, oldMounted, at(7, 0))
	m.tick(t, oldMounted, at(7, 5))
	m.tellNotStarted()
	if _, act := events.last(); m.pid("office") != 0 || act != "vm_schedule_start:office:failed" || strings.Join(*told, "; ") != "vm_old_disks Office" {
		t.Fatalf("%q %v", act, *told)
	}
}

// What a backup that was cut off left in an overlay belongs into the image,
// but writing it there by itself is as wrong as starting the VM.
func TestOverlayIsNotCommittedIntoOldDisksByItself(t *testing.T) {
	ctx := context.Background()
	m, r, vm := diskFixture(t)
	b, err := m.BeginDiskBackup(ctx, "ha", DiskBackupOptions{Snapshot: true})
	if err != nil {
		t.Fatal(err)
	}
	abandon(m, b)
	os.Remove(filepath.Join(m.pidDir, "ha.pid"))
	r.overlay = map[string]string{}
	m.kvm = m.mountRoot
	m.OldDisks = func(volume string) bool { return volume == "fast" }
	for range 2 {
		if err := m.RecoverDiskBackups(ctx, false); !errors.Is(err, ErrOldDisks) {
			t.Fatal(err)
		}
	}
	if _, err := m.diskOperation(ctx, "ha"); !errors.Is(err, ErrOldDisks) {
		t.Fatal(err)
	}
	if _, err := os.Stat(record(m, vm)); err != nil || r.ran("qemu-img commit") != 0 {
		t.Fatal(err, r.lines)
	}
	_ = m.Start(ByPerson(ctx, true), "ha", oldMounted)
	if r.ran("qemu-img commit") != 2 {
		t.Fatal(r.lines)
	}
}

func TestSnapshotsWithOldDisks(t *testing.T) {
	ctx := context.Background()
	m, v := snapshotFixture(t)
	disks := func(string) bool { return true }
	m.OldDisks = disks
	now := time.Date(2026, 10, 16, 3, 0, 0, 0, time.UTC)
	if err := m.SetSnapshotSchedule(v.Name, SnapshotSchedule{Enabled: true, Time: "03:00", Days: []int{5}, Keep: 1}); err != nil {
		t.Fatal(err)
	}
	m.runSnapshotSchedules(ctx, v.volumes(), now)
	if status, err := m.SnapshotStatus(v.Name, v.volumes()); err != nil || len(status.Snapshots) != 0 || m.Busy() {
		t.Fatalf("%+v %v", status, err)
	}
	// Restoring one with RAM is a start.
	m.OldDisks = nil
	s := captureForTest(t, m, v, "before")
	m.OldDisks = disks
	s.Memory = true
	if err := config.Open(filepath.Join(m.snapshotRoot(v), s.ID)).WriteJSON("snapshot.json", s); err != nil {
		t.Fatal(err)
	}
	if err := m.RestoreSnapshot(ctx, v.Name, s.ID, v.Name, true, v.volumes()); !errors.Is(err, ErrOldDisks) {
		t.Fatal(err)
	}
	if err := m.RestoreSnapshot(ByPerson(ctx, true), v.Name, s.ID, v.Name, true, v.volumes()); errors.Is(err, ErrOldDisks) {
		t.Fatal(err)
	}
}

// A backup that stops the VM would have to start it again.
func TestBackupDoesNotStopWhatItMayNotStart(t *testing.T) {
	m, _, _ := oldDisksFixture(t)
	m.put(t, VM{Name: "home", Volume: "fast", Disks: []Disk{{File: "d.qcow2", Format: "qcow2", Volume: "fast"}}})
	for _, running := range []bool{false, true} {
		if running {
			if err := m.Start(ByPerson(context.Background(), true), "home", oldMounted); err != nil {
				t.Fatal(err)
			}
		}
		l, err := m.BackupLease("home", oldMounted)
		if err != nil {
			t.Fatal(err)
		}
		if err := l.CheckRestart(context.Background()); errors.Is(err, ErrOldDisks) != running {
			t.Fatalf("running %v: %v", running, err)
		}
		l.Close()
	}
}
