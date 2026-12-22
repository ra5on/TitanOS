package storage

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/run"
)

// What btrfs-progs 6.6.3 says on a real volume without unallocated space.
var noSpace = &run.CommandError{Command: "btrfs replace start", Err: errors.New("exit status 1"),
	Output: `ERROR: ioctl(DEV_REPLACE_START) failed on "/mnt/tank": No space left on device`}

const replaceCanceled = "Started on 22.Dec 02:05:16, canceled on 22.Dec 02:05:16 at 0.0%, 0 write errs, 0 uncorr. read errs\n"

func missingDisk(t *testing.T) (*Manager, *layoutRunner, *time.Time, chan error) {
	t.Helper()
	m, runner, now := profileManager(t)
	runner.devices = []blockDevice{btrfsMember("sda"), tdisk("sdc", "C")}
	runner.btrfsShow = "\tTotal devices 2\n\tdevid    1 size 8589934592 used 1 path /dev/sda1\n\t*** Some devices missing\n"
	runner.scrub, runner.df = scrubStatus("", ""), dfMirror
	runner.replaceEnds = make(chan error, 1)
	m.volumes[0].Returned = []ReturnedDisk{{ID: "2", PartUUID: "part-sdb", Others: []string{"part-sda"}}}
	failed := make(chan error, 5)
	m.OnReplaceFailed = func(volume string, err error) { failed <- err }
	return m, runner, now, failed
}

func TestReplaceFailsAtOnce(t *testing.T) {
	m, runner, _, failed := missingDisk(t)
	runner.replaceEnds <- noSpace
	if err := m.AddDisk(context.Background(), "tank", "sdc", true, idOf(m, "sdc")); !errors.Is(err, ErrReplaceNoSpace) {
		t.Fatal(err)
	}
	if len(failed) != 0 || !m.MayHoldOldVMs("tank") || m.btrfsState("tank").State != "" {
		t.Fatal("told twice, or taken for rebuilt")
	}
	runner.replaceEnds <- errors.New("input/output error")
	if err := m.AddDisk(context.Background(), "tank", "sdc", true, idOf(m, "sdc")); err == nil || errors.Is(err, ErrReplaceNoSpace) {
		t.Fatal(err)
	}
}

func TestReplaceFailsLater(t *testing.T) {
	defer func(d time.Duration) { replaceStartWait = d }(replaceStartWait)
	replaceStartWait = time.Millisecond
	m, runner, now, failed := missingDisk(t)
	ctx := context.Background()
	if err := m.AddDisk(ctx, "tank", "sdc", true, idOf(m, "sdc")); err != nil {
		t.Fatal(err)
	}
	if v := tankState(t, m); v.State != VolumeRebuilding {
		t.Fatal(v.State)
	}
	runner.replace = replaceCanceled
	*now = now.Add(btrfsBusyInterval)
	m.refreshBtrfs(ctx) // sees the end before btrfs has told why
	runner.replaceEnds <- noSpace
	select {
	case err := <-failed:
		if !errors.Is(err, ErrReplaceNoSpace) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nobody was told")
	}
	for range 3 {
		*now = now.Add(btrfsIdleInterval)
		m.refreshBtrfs(ctx)
	}
	if v := tankState(t, m); len(failed) != 0 || v.State != VolumeDegraded || len(v.Returned) != 1 {
		t.Fatalf("%d %+v", len(failed), v)
	}
}

// The kernel goes on with a replacement after a restart by itself.
func TestResumedReplaceFails(t *testing.T) {
	m, runner, now, failed := missingDisk(t)
	ctx := context.Background()
	runner.replace = replaceCanceled // an old one says nothing
	m.refreshBtrfs(ctx)
	if len(failed) != 0 {
		t.Fatal("an old failure was told")
	}
	for _, status := range []string{"12.3% done, 0 write errs, 0 uncorr. read errs\n", replaceCanceled, replaceCanceled} {
		runner.replace = status
		*now = now.Add(btrfsIdleInterval)
		m.refreshBtrfs(ctx)
	}
	if len(failed) != 1 {
		t.Fatal(len(failed))
	}
}

// Hours later the partition of the new disk can have another disk's name:
// only the configuration goes back, nothing is erased.
func TestLateFailureOnlyForgetsTheNewMember(t *testing.T) {
	m, tree, runner := encryptedBtrfs(t, true)
	before, _ := m.find("pool")
	if err := m.updateVolume("pool", func(v *VolumeConfig) {
		v.Encryption.UUIDs = append(v.Encryption.UUIDs, "luks-new")
	}); err != nil {
		t.Fatal(err)
	}
	tree.commands, runner.crypt = nil, nil
	m.forgetNewMember(context.Background(), before)
	if cfg, _ := m.find("pool"); !slices.Equal(cfg.Encryption.UUIDs, before.Encryption.UUIDs) {
		t.Fatal(cfg.Encryption.UUIDs)
	}
	if all := strings.Join(tree.commands, "\n") + runner.commands(); strings.Contains(all, "erase") || strings.Contains(all, "wipefs") {
		t.Fatal(all)
	}
}
