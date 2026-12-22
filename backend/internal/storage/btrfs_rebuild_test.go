package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const gib = 1 << 30

// rebuildNAS plays a mirror with a returned disk 2 on sdb. Its file system
// follows what is done to it, also over a crash.
type rebuildNAS struct {
	*layoutRunner
	guard   sync.Mutex
	cleared bool // sdb1 has no superblock
	dirty   bool // cleared, but still in the write cache
	size    uint64
	used    uint64 // of the other disks
	stats   map[string]string
	// crash ends titand at this command (counted down), before or after it.
	crash int
	after bool
	log   []string
}

type crashed struct{}

func (r *rebuildNAS) has(command string) bool { return r.count(command) > 0 }

func (r *rebuildNAS) lines() []string {
	r.guard.Lock()
	defer r.guard.Unlock()
	return slices.Clone(r.log)
}

// rebuilding waits for the replacement, which starts beside the caller.
func (r *rebuildNAS) rebuilding() int {
	for range 200 {
		if r.has("replace start -B 2 /dev/sdb1 ") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	return r.count("replace start -B 2 /dev/sdb1 ")
}

func (r *rebuildNAS) count(command string) (n int) {
	for _, line := range r.lines() {
		if strings.Contains(line, command) {
			n++
		}
	}
	return n
}

func (r *rebuildNAS) show() string {
	text := fmt.Sprintf("\tTotal devices %d FS bytes used 1\n", len(r.devices))
	for i, d := range r.devices {
		part := d.Children[0]
		probe := r.mounted["probe"] || r.cleared
		if part.KName == "/dev/sdb1" && probe {
			text += "\tdevid    2 size 0 used 0 path  MISSING\n"
			continue
		}
		text += fmt.Sprintf("\tdevid    %d size %d used %d path %s\n", i+1, r.size, r.used, part.KName)
	}
	return text
}

func (r *rebuildNAS) Run(ctx context.Context, stdin, name string, args ...string) (string, error) {
	command := name + " " + strings.Join(args, " ")
	replacing := strings.HasPrefix(command, "btrfs replace start") // beside the caller
	r.guard.Lock()
	r.log = append(r.log, command)
	r.guard.Unlock()
	if !replacing {
		if r.crash--; r.crash == 0 && !r.after {
			panic(crashed{})
		}
	}
	out, err := r.answer(ctx, stdin, command, name, args)
	if !replacing && r.crash == 0 && r.after {
		panic(crashed{})
	}
	return out, err
}

func (r *rebuildNAS) answer(ctx context.Context, stdin, command, name string, args []string) (string, error) {
	last := args[len(args)-1]
	switch {
	case strings.HasPrefix(command, "btrfs filesystem show"):
		return r.show(), nil
	case strings.HasPrefix(command, "btrfs device stats"):
		text := ""
		for _, d := range r.devices {
			for _, kind := range []string{"write_io_errs", "read_io_errs", "flush_io_errs", "corruption_errs", "generation_errs"} {
				value := r.stats[d.Children[0].KName+" "+kind]
				if value == "" {
					value = "0"
				}
				text += fmt.Sprintf("[%s].%s    %s\n", d.Children[0].KName, kind, value)
			}
		}
		return text, nil
	case command == "wipefs --all --force /dev/sdb1":
		r.cleared, r.dirty = true, true
		r.devices[1].Children[0].FSType, r.devices[1].Children[0].UUID = "", ""
		delete(r.generations, "/dev/sdb1")
	case command == "sync /dev/sdb1":
		r.dirty = false
	case name == "umount":
		r.mounted[last], r.mounted["probe"] = false, false
	case name == "mount" && strings.Contains(command, "nologreplay"):
		r.mounted["probe"] = !r.probeFails
	}
	return r.layoutRunner.Run(ctx, stdin, name, args...)
}

// powerCut is what is left of the NAS after it lost its power.
func (r *rebuildNAS) powerCut() {
	r.guard.Lock()
	r.log = nil
	r.guard.Unlock()
	r.crash = 0
	for point := range r.mounted {
		r.mounted[point] = false
	}
	if r.dirty {
		r.cleared, r.dirty = false, false
		r.devices[1].Children[0].FSType, r.devices[1].Children[0].UUID = "btrfs", "fs"
		r.generations["/dev/sdb1"] = 40
	}
}

func scrubOf(at time.Time, bad map[string]string, ids ...string) string {
	text := "UUID:             fs\n"
	for _, id := range ids {
		text += fmt.Sprintf("Scrub device /dev/x (id %s) history\nScrub started:    %s\nStatus:           finished\nDuration:         0:00:01\n", id, at.In(time.Local).Format(time.ANSIC))
		for _, kind := range []string{"read_errors", "csum_errors", "verify_errors", "super_errors", "uncorrectable_errors", "corrected_errors"} {
			value := bad[id+" "+kind]
			if value == "" {
				value = "0"
			}
			text += "\t" + kind + ": " + value + "\n"
		}
	}
	return text
}

func rebuildManager(t *testing.T) (*Manager, *rebuildNAS, *time.Time, *[]string) {
	t.Helper()
	old := replaceStartWait
	replaceStartWait = 20 * time.Millisecond
	t.Cleanup(func() { replaceStartWait = old })
	m, layout, now, _ := returned(t, 40, 30)
	comeBack(t, m, layout, now, 2)
	*now = now.Add(time.Hour)
	r := &rebuildNAS{layoutRunner: layout, size: 100 * gib, used: 50 * gib, stats: map[string]string{}}
	layout.generations = map[string]int{"/dev/sda1": 40, "/dev/sdb1": 40}
	layout.replace, layout.replaceEnds = "Never started\n", make(chan error)
	// It had to correct something on the disk that came back.
	layout.scrub = scrubOf(*now, map[string]string{"2 csum_errors": "7", "2 corrected_errors": "7"}, "1", "2")
	*now = now.Add(time.Hour)
	m = r.start(t, m)
	return m, r, now, hearOutdated(m)
}

// start is titand after a start of the NAS.
func (r *rebuildNAS) start(t *testing.T, before *Manager) *Manager {
	t.Helper()
	m := reloaded(t, before)
	m.runner = r
	m.probePoint = t.TempDir()
	m.readMagic = func(string) (bool, error) { return !r.cleared, nil }
	return m
}

func (r *rebuildNAS) boot(t *testing.T, before *Manager) (*Manager, *[]string) {
	t.Helper()
	r.powerCut()
	m := r.start(t, before)
	told := hearOutdated(m)
	m.mountAll(context.Background())
	return m, told
}

func order(t *testing.T, m *Manager) error {
	t.Helper()
	v, _ := m.find("tank")
	return m.AskRebuild(context.Background(), "tank", v.Returned[0])
}

func TestReturnedDiskIsRebuiltAtTheNextStart(t *testing.T) {
	m, r, now, _ := rebuildManager(t)
	if err := order(t, m); err != nil {
		t.Fatal(err)
	}
	if v := tankState(t, m); v.Rebuild == nil || v.Rebuild.State != RebuildAsked || v.Rebuild.Serial != "SDB" || v.Rebuild.PartUUID != "" || !m.RebuildAsked("tank") {
		t.Fatalf("%+v", v.Rebuild)
	}
	// titand alone restarts: nothing happens to a mounted volume.
	m = r.start(t, m)
	m.mountAll(context.Background())
	*now = now.Add(btrfsIdleInterval)
	m.refreshBtrfs(context.Background())
	if r.has("wipefs") || !m.RebuildAsked("tank") {
		t.Fatal(r.lines())
	}
	if err := m.RemoveBtrfsDisk(context.Background(), "tank", "sdb"); err == nil {
		t.Fatal("changed while a rebuild waits")
	}

	m, told := r.boot(t, m)
	r.rebuilding()
	log := strings.Join(r.lines(), "\n")
	at := func(s string) int { return strings.Index(log, s) }
	probe, wipe, mount := at("nologreplay /dev/sda1 "), at("wipefs --all --force /dev/sdb1"), at("subvolid=5,degraded /dev/sda1 ")
	if probe < 0 || wipe < probe || mount < wipe || at("replace start -B 2 /dev/sdb1 ") < mount || strings.Count(log, "wipefs") != 1 {
		t.Fatal(log)
	}
	if v, _ := m.find("tank"); v.Rebuild.State != RebuildErased || m.RebuildAsked("tank") || !m.MayHoldOldVMs("tank") || len(*told) != 0 {
		t.Fatalf("%+v %v", v, *told)
	}
	if err := m.CancelRebuild(context.Background(), "tank"); !errors.Is(err, ErrRebuildStarted) {
		t.Fatal(err)
	}

	// Done: the same partition holds the ID again. Each case starts from the
	// same state, whichever came before.
	const (
		clean  = "Started on 22.Dec 02:57:08, finished on 22.Dec 02:58:08, 0 write errs, 0 uncorr. read errs\n"
		faulty = "Started on 22.Dec 02:57:08, finished on 22.Dec 02:58:08, 0 write errs, 3 uncorr. read errs\n"
	)
	for _, status := range []string{faulty, clean, faulty} {
		want := OutdatedRebuildErrors
		if status == clean {
			want = OutdatedRebuilt
		}
		done := r.start(t, m)
		told := hearOutdated(done)
		r.cleared, r.replace = false, status
		r.devices[1].Children[0].FSType, r.devices[1].Children[0].UUID = "btrfs", "fs"
		done.refreshBtrfs(context.Background())
		v, _ := done.find("tank")
		if v.Rebuild != nil || strings.Join(*told, ",") != "tank "+want || (len(v.Returned) == 0) != (want == OutdatedRebuilt) {
			t.Fatalf("%s: %+v %v", want, v, *told)
		}
		if err := done.updateVolume("tank", func(v *VolumeConfig) { *v = m.configured()[0] }); err != nil {
			t.Fatal(err)
		}
	}
}

// Whatever does not fit when it is ordered or right before clearing, nothing
// is cleared and the volume is used as before.
func TestRebuildIsRefused(t *testing.T) {
	type change func(*Manager, *rebuildNAS)
	config := func(f func(*VolumeConfig)) change {
		return func(m *Manager, _ *rebuildNAS) {
			if err := m.updateVolume("tank", f); err != nil {
				panic(err)
			}
		}
	}
	for what, c := range map[string]struct {
		change change
		err    error
		asking bool // only checked when it is ordered
	}{
		"encrypted": {config(func(v *VolumeConfig) { v.Encryption = &EncryptionConfig{} }), ErrRebuildEncrypted, true},
		"second disk came back": {config(func(v *VolumeConfig) {
			v.Returned = append(v.Returned, ReturnedDisk{ID: "1", Checked: &v.Returned[0].Found})
		}), ErrRebuildTwoDisks, false},
		"old copies":     {config(func(v *VolumeConfig) { v.Outdated = []string{"1"} }), nil, false},
		"other serial":   {func(_ *Manager, r *rebuildNAS) { r.devices[1].Serial = "OTHER" }, ErrRebuildDisk, false},
		"no serial":      {func(_ *Manager, r *rebuildNAS) { r.devices[1].Serial = "" }, ErrRebuildDisk, false},
		"other model":    {func(_ *Manager, r *rebuildNAS) { r.devices[1].Model = "OTHER" }, ErrRebuildDisk, false},
		"same serial":    {func(_ *Manager, r *rebuildNAS) { r.devices[0].Serial = "SDB" }, ErrRebuildDisk, false},
		"same partition": {func(_ *Manager, r *rebuildNAS) { r.devices[0].Children[0].PartUUID = "part-sdb" }, ErrRebuildDisk, false},
		"disks swapped": {func(_ *Manager, r *rebuildNAS) {
			r.sameID = map[string]int{"/dev/sda1": 2, "/dev/sdb1": 1}
		}, ErrRebuildDisk, false},
		"copy of the disk": {func(_ *Manager, r *rebuildNAS) {
			r.devices = append(r.devices, btrfsMember("sdc"))
			r.generations["/dev/sdc1"], r.sameID = 40, map[string]int{"/dev/sdc1": 2}
		}, ErrRebuildDisk, false},
		"unreadable":     {func(_ *Manager, r *rebuildNAS) { delete(r.generations, "/dev/sda1") }, ErrRebuildDisk, false},
		"other fs":       {func(_ *Manager, r *rebuildNAS) { r.fsid = "other" }, ErrRebuildDisk, false},
		"errors counted": {func(_ *Manager, r *rebuildNAS) { r.stats["/dev/sda1 corruption_errs"] = "1" }, ErrRebuildNotProven, false},
		"copies missing": {func(_ *Manager, r *rebuildNAS) { r.df += "Data, single: total=1.00GiB, used=1.00MiB\n" }, nil, false},
		"df empty":       {func(_ *Manager, r *rebuildNAS) { r.df = "" }, nil, false},
		"no space":       {func(_ *Manager, r *rebuildNAS) { r.used = r.size - rebuildSpace(r.size) + 1 }, ErrRebuildNoSpace, false},
		"not checked":    {func(_ *Manager, r *rebuildNAS) { r.scrub = scrubStatus("", "") }, ErrRebuildCheck, true},
		"checked before": {func(_ *Manager, r *rebuildNAS) {
			r.scrub = scrubOf(time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC), nil, "1", "2")
		}, ErrRebuildCheck, true},
		"check found errors": {func(_ *Manager, r *rebuildNAS) {
			r.scrub = strings.Replace(r.scrub, "csum_errors: 0", "csum_errors: 1", 1)
		}, ErrRebuildCheck, true},
		"not repaired": {func(_ *Manager, r *rebuildNAS) {
			r.scrub = r.scrub[:strings.LastIndex(r.scrub, "uncorrectable")] + "uncorrectable_errors: 2\n"
		}, ErrRebuildCheck, true},
		"check of one disk":   {func(_ *Manager, r *rebuildNAS) { r.scrub = r.scrub[:strings.LastIndex(r.scrub, "Scrub device")] }, ErrRebuildCheck, true},
		"others do not mount": {func(_ *Manager, r *rebuildNAS) { r.probeFails = true }, nil, false},
		"behind the others":   {func(_ *Manager, r *rebuildNAS) { r.generations["/dev/sdb1"] = 41 }, nil, false},
	} {
		t.Run(what, func(t *testing.T) {
			later := slices.Contains([]string{"others do not mount", "behind the others"}, what) // shows only at the start
			if !later {
				m, r, _, _ := rebuildManager(t)
				c.change(m, r)
				if err := order(t, m); err == nil || c.err != nil && !errors.Is(err, c.err) {
					t.Fatal("ordered:", err)
				}
				if v, _ := m.find("tank"); v.Rebuild != nil {
					t.Fatal("saved all the same")
				}
			}
			if c.asking {
				return
			}
			m, r, _, _ := rebuildManager(t)
			if err := order(t, m); err != nil {
				t.Fatal(err)
			}
			c.change(m, r)
			m, told := r.boot(t, m)
			if v, _ := m.find("tank"); v.Rebuild != nil || len(r.wiped()) != 0 || !strings.Contains(strings.Join(*told, ","), "tank "+OutdatedNotRebuilt) {
				t.Fatalf("%+v %v %v", v.Rebuild, r.wiped(), *told)
			}
			if !r.has("subvolid=5 UUID=fs ") {
				t.Fatal("not used as before:", r.lines())
			}
		})
	}
}

func TestRebuildOnlyOfTheDiskShown(t *testing.T) {
	m, _, _, _ := rebuildManager(t)
	v, _ := m.find("tank")
	seen := v.Returned[0]
	seen.Found = seen.Found.Add(-time.Hour)
	if err := m.AskRebuild(context.Background(), "tank", seen); !errors.Is(err, ErrReturnedChanged) {
		t.Fatal(err)
	}
}

func TestRebuildCanBeTakenBackAndExpires(t *testing.T) {
	for _, late := range []time.Duration{0, rebuildExpires + time.Minute, -2 * time.Hour} {
		m, r, now, _ := rebuildManager(t)
		if err := order(t, m); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(late)
		if late == 0 {
			if err := m.CancelRebuild(context.Background(), "tank"); err != nil {
				t.Fatal(err)
			}
		}
		m, told := r.boot(t, m)
		if m.RebuildAsked("tank") || len(r.wiped()) != 0 || (len(*told) == 0) != (late == 0) || !r.has("subvolid=5 UUID=fs ") {
			t.Fatal(late, r.lines(), *told)
		}
	}
}

// An order that cannot be saved is refused, and nothing is cleared when the
// next step cannot be saved.
func TestRebuildNeedsItsStateSaved(t *testing.T) {
	m, r, _, _ := rebuildManager(t)
	if err := order(t, m); err != nil {
		t.Fatal(err)
	}
	r.powerCut()
	m = r.start(t, m)
	dir := m.store.Dir() + "/storage"
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if os.WriteFile(dir+"/probe", nil, 0o600) == nil {
		t.Skip("root writes everywhere")
	}
	m.mountAll(context.Background())
	if len(r.wiped()) != 0 || !r.has("subvolid=5 UUID=fs ") {
		t.Fatal(r.lines())
	}
}

// The power fails before or after each single command. From the moment the
// disk is about to be cleared the volume is never used with the old copy, and
// the rebuild starts by itself with the next start.
func TestRebuildSurvivesACrashAnywhere(t *testing.T) {
	steps := 0
	for _, after := range []bool{false, true} {
		for n := 1; ; n++ {
			m, r, _, _ := rebuildManager(t)
			if err := order(t, m); err != nil {
				t.Fatal(err)
			}
			r.powerCut()
			m = r.start(t, m)
			r.crash, r.after = n, after
			ended := func() (ended bool) {
				defer func() {
					if e := recover(); e != nil {
						if _, ok := e.(crashed); !ok {
							panic(e)
						}
						ended = true
					}
				}()
				m.mountAll(context.Background())
				return false
			}()
			if !ended {
				break
			}
			steps++
			at := last(r.lines())
			check := func() {
				gone := false
				for _, line := range r.lines() {
					gone = gone || strings.HasPrefix(line, "wipefs")
					if strings.HasPrefix(line, "mount ") && !strings.Contains(line, "nologreplay") && !r.cleared {
						t.Fatalf("crash at %q (after %v): mounted with the old copy\n%s", at, after, strings.Join(r.lines(), "\n"))
					}
				}
			}
			check()
			m, told := r.boot(t, m)
			check()
			if r.rebuilding() != 1 || len(*told) != 0 || !r.cleared {
				t.Fatalf("crash at %q (after %v): %v\n%s", at, after, *told, strings.Join(r.lines(), "\n"))
			}
			if v, _ := m.find("tank"); v.Rebuild == nil || v.Rebuild.State != RebuildErased {
				t.Fatalf("crash at %q: %+v", at, v.Rebuild)
			}
		}
	}
	if steps < 40 {
		t.Fatal("too few steps:", steps)
	}
}

// about returns a NAS that lost its power right after it had saved that the
// disk is about to be cleared.
func about(t *testing.T) (*Manager, *rebuildNAS) {
	t.Helper()
	m, r, _, _ := rebuildManager(t)
	if err := order(t, m); err != nil {
		t.Fatal(err)
	}
	if err := m.updateVolume("tank", func(v *VolumeConfig) { v.Rebuild.State = RebuildErasing }); err != nil {
		t.Fatal(err)
	}
	return m, r
}

func TestDiskAboutToBeClearedIsNeverUsed(t *testing.T) {
	m, r := about(t)
	r.stats["/dev/sda1 read_io_errs"] = "1" // no longer safe to clear
	m, told := r.boot(t, m)
	m.mountAll(context.Background())
	if len(r.wiped()) != 0 || r.has("subvolid=5") || strings.Join(*told, ",") != "tank "+OutdatedRebuildStuck {
		t.Fatal(r.lines(), *told)
	}
	// A person decides: use it as before.
	if err := m.CancelRebuild(context.Background(), "tank"); err != nil {
		t.Fatal(err)
	}
	m.mountAll(context.Background())
	if len(r.wiped()) != 0 || !r.has("subvolid=5 UUID=fs ") {
		t.Fatal(r.lines())
	}

	// Unplugged, the others are used.
	m, r = about(t)
	r.devices = r.devices[:1]
	m, _ = r.boot(t, m)
	v, _ := m.find("tank")
	if err := m.mountWith(context.Background(), v, true); err != nil || !r.has("subvolid=5,degraded ") {
		t.Fatal(err, r.lines())
	}
	// With another disk in its place that says it is the same member.
	m, r = about(t)
	r.devices[1].Serial = "OTHER"
	_, told = r.boot(t, m)
	if len(r.wiped()) != 0 || r.has("subvolid=5") || strings.Join(*told, ",") != "tank "+OutdatedRebuildStuck {
		t.Fatal(r.lines(), *told)
	}
}

// Whatever is wrong with the others, a disk about to be cleared is not mounted
// in their place.
func TestDiskAboutToBeClearedIsNotUsedAlone(t *testing.T) {
	for what, change := range map[string]func(*rebuildNAS){
		"other disk gone":       func(r *rebuildNAS) { r.devices[0].Children = nil },
		"other disk unreadable": func(r *rebuildNAS) { delete(r.generations, "/dev/sda1") },
		"a second disk with the ID": func(r *rebuildNAS) {
			r.devices = append(r.devices, btrfsMember("sdc"))
			r.generations["/dev/sdc1"], r.sameID = 40, map[string]int{"/dev/sdc1": 2}
		},
	} {
		t.Run(what, func(t *testing.T) {
			m, r := about(t)
			change(r)
			now := m.now()
			m.clock = func() time.Time { return now }
			r.powerCut()
			m = r.start(t, m)
			told := hearOutdated(m)
			for range 3 {
				m.mountAll(context.Background())
				now = now.Add(btrfsGrace)
			}
			v, _ := m.find("tank")
			if err := m.mountWith(context.Background(), v, true); !errors.Is(err, ErrStaleTarget) {
				t.Error(err)
			}
			if len(r.wiped()) != 0 || r.has("subvolid=5") || strings.Join(*told, ",") != "tank "+OutdatedRebuildStuck {
				t.Fatal(r.lines(), *told)
			}
		})
	}
}

// The check that runs by itself when a disk comes back begins in the same
// second.
func TestCheckRightAfterTheReturnCounts(t *testing.T) {
	m, r, _, _ := rebuildManager(t)
	v, _ := m.find("tank")
	r.scrub = scrubOf(v.Returned[0].Found, nil, "1", "2")
	if err := order(t, m); err != nil {
		t.Fatal(err)
	}
}

// The cleared disk is only used while it still is empty and the same.
func TestClearedDiskIsKnownAgain(t *testing.T) {
	for what, change := range map[string]func(*rebuildNAS){
		"other serial":   func(r *rebuildNAS) { r.devices[1].Serial = "OTHER" },
		"used elsewhere": func(r *rebuildNAS) { r.devices[1].Children[0].FSType = "ext4" },
		"gone":           func(r *rebuildNAS) { r.devices = r.devices[:1] },
	} {
		m, r := about(t)
		m, _ = r.boot(t, m)
		change(r)
		m, _ = r.boot(t, m)
		v, _ := m.find("tank")
		if err := m.mountWith(context.Background(), v, true); err != nil {
			t.Fatal(what, err)
		}
		if r.has("replace start") || r.has("wipefs") || !r.has("subvolid=5,degraded ") {
			t.Fatal(what, r.lines())
		}
	}
}

func last(lines []string) string { return lines[len(lines)-1] }
