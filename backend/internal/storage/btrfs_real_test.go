package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
	"github.com/ra5on/TitanOS/backend/internal/run"
)

// A real mirror that loses a disk, is written to, and gets a new disk or the
// old one back. Formats the disks it is given, so only in a disposable VM
// started with titanos.btrfs-test=1 on the kernel command line:
// TITANOS_TEST_BTRFS_DISKS names three empty disks of about 3 GiB.
func TestBtrfsMirrorsAgainOnRealBtrfs(t *testing.T) {
	t.Run("new disk", func(t *testing.T) { realMirror(t, true) })
	t.Run("same disk", func(t *testing.T) { realMirror(t, false) })
}

// loopRunner runs everything for real but shows the loop devices as disks,
// each with one partition; lsblk does not count them as such.
type loopRunner struct {
	run.Runner
	uuid *string
}

func (r loopRunner) Run(ctx context.Context, stdin, name string, args ...string) (string, error) {
	if name != "lsblk" {
		return r.Runner.Run(ctx, stdin, name, args...)
	}
	var devices []blockDevice
	for _, loop := range []string{"/dev/loop0", "/dev/loop1"} {
		devices = append(devices, tdisk(filepath.Base(loop), loop, blockDevice{Name: loop, KName: loop, Type: "part", FSType: "btrfs", UUID: *r.uuid}))
	}
	out, err := json.Marshal(map[string]any{"blockdevices": devices})
	return string(out), err
}

func realMirror(t *testing.T, replace bool) {
	cmdline, _ := os.ReadFile("/proc/cmdline")
	disks := strings.Fields(os.Getenv("TITANOS_TEST_BTRFS_DISKS"))
	if len(disks) != 3 || !strings.Contains(" "+strings.TrimSpace(string(cmdline))+" ", " titanos.btrfs-test=1 ") {
		t.Skip("requires a disposable VM")
	}
	ctx := context.Background()
	sh := func(command string, args ...string) string {
		t.Helper()
		out, err := exec.Command(command, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", command, args, err, out)
		}
		return string(out)
	}
	m := NewManager(config.Open(t.TempDir()))
	m.mountRoot = t.TempDir()
	var uuid string
	m.runner = loopRunner{m.runner, &uuid}
	point := m.MountPoint("tank")
	os.MkdirAll(point, 0o755)
	// A loop device on each disk stands for its cable.
	loops := []string{"/dev/loop0", "/dev/loop1", "/dev/loop2"}
	plug := func(i int) { t.Helper(); sh("losetup", loops[i], disks[i]) }
	unplug := func(i int) {
		t.Helper()
		sh("losetup", "-d", loops[i])
		sh("btrfs", "device", "scan", "--forget")
	}
	sums := map[string][32]byte{}
	df := func() string { t.Helper(); return sh("btrfs", "filesystem", "df", point) }
	mixed := func() bool {
		_, fewer, known := btrfsOtherChunks(df(), btrfsLayouts["raid1"])
		return fewer && known
	}
	// write makes files of 50 MiB, until some lie in a chunk without a
	// second copy when single is set (the mirrored chunks fill up first).
	write := func(name string, single bool) {
		t.Helper()
		data := make([]byte, 50<<20)
		for i := range 30 {
			rand.Read(data)
			file := name + strconv.Itoa(i)
			if err := os.WriteFile(filepath.Join(point, file), data, 0o600); err != nil {
				t.Fatal(err)
			}
			sums[file] = sha256.Sum256(data)
			sh("sync")
			if !single || strings.Contains(df(), "Data, single") {
				return
			}
		}
		t.Fatalf("no data without a second copy:\n%s", df())
	}
	// look refreshes until the volume is quiet; it returns the states seen.
	look := func() (seen []string) {
		t.Helper()
		for range 240 {
			m.refreshBtrfs(ctx)
			state := m.btrfsState("tank")
			if len(seen) == 0 || seen[len(seen)-1] != state.State {
				seen = append(seen, state.State)
			}
			if state.State == "" {
				return seen
			}
			time.Sleep(250 * time.Millisecond)
			m.btrfsProbed = time.Time{}
		}
		t.Fatalf("never quiet: %v", seen)
		return nil
	}
	restored := func(how string) {
		t.Helper()
		if !mixed() {
			t.Fatalf("%s: nothing to restore, the test shows nothing\n%s", how, df())
		}
		t.Logf("%s, before:\n%s", how, df())
		m.btrfsProbed = time.Time{}
		seen := look()
		state := m.btrfsState("tank")
		t.Logf("%s, states %q, after:\n%s", how, seen, df())
		if mixed() || state.Mixed || state.Missing != 0 {
			t.Fatalf("%s: %+v", how, state)
		}
		for name, want := range sums {
			if data, err := os.ReadFile(filepath.Join(point, name)); err != nil || sha256.Sum256(data) != want {
				t.Fatalf("%s: %s differs: %v", how, name, err)
			}
		}
	}
	scrubbed := func() string { t.Helper(); return m.btrfsState("tank").scrubbed }
	volume := func() VolumeConfig { v, _ := m.find("tank"); return v }

	t.Cleanup(func() {
		exec.Command("umount", point).Run()
		for _, loop := range loops {
			exec.Command("losetup", "-d", loop).Run()
		}
		exec.Command("btrfs", "device", "scan", "--forget").Run()
	})
	plug(0)
	plug(1)
	sh("mkfs.btrfs", "-q", "-f", "-d", "raid1", "-m", "raid1", loops[0], loops[1])
	uuid = strings.TrimSpace(strings.Split(strings.SplitN(sh("btrfs", "filesystem", "show", loops[0]), "uuid: ", 2)[1], "\n")[0])
	m.volumes = []VolumeConfig{{Name: "tank", Level: "raid1", Profile: "raid1", Devices: 2, Filesystem: "btrfs", FilesystemUUID: uuid}}
	sh("mount", loops[0], point)
	write("before", false)
	sh("umount", point)

	// A disk fails, the NAS goes on with the other one.
	unplug(1)
	sh("mount", "-o", "degraded", loops[0], point)
	write("degraded", true)
	look()
	if state := m.btrfsState("tank"); state.Missing != 1 {
		t.Fatalf("degraded: %+v", state)
	}
	if replace {
		plug(2)
		sh("btrfs", "replace", "start", "-B", "-f", "2", loops[2], point)
		restored("after replace")
		if scrubbed() != "" || len(volume().Outdated) != 0 {
			t.Fatal("checked although no disk had old copies")
		}
		return
	}
	// The disk is back while the volume is mounted without it: listed, but
	// not in use.
	plug(1)
	sh("btrfs", "device", "scan", loops[1])
	m.btrfsProbed = time.Time{}
	look()
	t.Logf("disk back, still mounted without it:\n%s", sh("btrfs", "filesystem", "show", point))
	if state := m.btrfsState("tank"); state.Missing != 1 || state.State != "" {
		t.Fatalf("disk that is back but not in use: %+v", state)
	}
	// After the next mount it is used again.
	sh("umount", point)
	var told []bool
	m.OnOutdated = func(_ string, renewed bool) { told = append(told, renewed) }
	remount := func() {
		t.Helper()
		m.noteOutdated(ctx, volume())
		sh("mount", loops[0], point)
		m.btrfsProbed = time.Time{}
	}
	remount()
	if got := volume().Outdated; len(got) != 1 || got[0] != "2" {
		t.Fatalf("disk with old copies not noticed: %v", got)
	}
	restored("after the old disk came back")
	// The balance has ended; the check follows by itself. It may be over
	// before it is seen running, so wait for what it leaves.
	for range 240 {
		if len(volume().Outdated) == 0 {
			break
		}
		time.Sleep(250 * time.Millisecond)
		m.btrfsProbed = time.Time{}
		m.refreshBtrfs(ctx)
	}
	if len(volume().Outdated) != 0 || len(told) != 2 || told[0] || !told[1] || m.btrfsState("tank").Errors != 0 {
		t.Fatalf("after the check: %v %v %+v", volume().Outdated, told, m.btrfsState("tank"))
	}
	t.Logf("first check: %s", sh("btrfs", "scrub", "status", point))
	// Nothing old is left: every copy is right, a second check finds nothing.
	if out := sh("btrfs", "scrub", "start", "-B", point); !strings.Contains(out, "no errors found") {
		t.Fatalf("second check: %s", out)
	}
	// A normal restart, and a disk that is away while nothing is mounted.
	sh("umount", point)
	unplug(1)
	plug(1)
	sh("btrfs", "device", "scan", loops[1])
	remount()
	look()
	if len(volume().Outdated) != 0 || len(told) != 2 {
		t.Fatalf("checked without need: %v %v", volume().Outdated, told)
	}
}
