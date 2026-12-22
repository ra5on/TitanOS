package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The disk a replacement writes to has the ID 0 until it is complete. After
// a restart the kernel goes on where it had stopped, also if the volume was
// written to without that disk meanwhile: what was copied before stays old,
// and files without checksums (VM disks) are wrong on it for good although
// Btrfs reports no error (seen on a real volume, kernel 6.14). Such a copy
// holds nothing of its own, its source is only given up at the end: it is
// cleared before the mount and the replacement starts anew.

// btrfsTargetID is the device ID of the target of an unfinished replacement.
const btrfsTargetID = "0"

// targetRetry is how long a volume with an unclear target waits for the next
// look; without the disk it is mounted at once.
const targetRetry = time.Minute

// ErrStaleTarget: the new disk missed writes, but it is not certain that it
// can be cleared. The volume stays unmounted: the kernel would go on with it.
var ErrStaleTarget = errors.New("storage: the new disk of an unfinished replacement is out of date and could not be cleared")

var btrfsFSID = regexp.MustCompile(`(?m)^fsid\s+(\S+)\s*$`)

// btrfsSuper is a member and what its superblock says.
type btrfsSuper struct {
	part       blockDevice
	id, fsid   string
	generation uint64
}

// btrfsSupers reads the superblocks of the members that are there; complete
// is whether all could be read.
func (m *Manager) btrfsSupers(ctx context.Context, volume VolumeConfig, devices []blockDevice) (supers []btrfsSuper, complete bool) {
	complete = true
	for _, part := range btrfsParts(devices, volume.FilesystemUUID) {
		super, err := m.runner.Run(ctx, "", "btrfs", "inspect-internal", "dump-super", part.KName)
		generation, id := btrfsGeneration.FindStringSubmatch(super), btrfsDevID.FindStringSubmatch(super)
		if err != nil || generation == nil || id == nil {
			slog.Warn("generation of a Btrfs member not read", "name", volume.Name, "device", part.KName, "err", err)
			complete = false
			continue
		}
		n, _ := strconv.ParseUint(generation[1], 10, 64)
		s := btrfsSuper{part: part, id: id[1], generation: n}
		if fsid := btrfsFSID.FindStringSubmatch(super); fsid != nil {
			s.fsid = fsid[1]
		}
		supers = append(supers, s)
	}
	return supers, complete
}

// staleTarget is a target that was cleared: the replacement starts anew on
// part, for the missing device id. source is a member to mount by: right
// after, the UUID of the file system can still lead to the cleared disk.
type staleTarget struct {
	id     string
	part   blockDevice
	source string
	// before is the volume without the LUKS container of the new disk, with
	// the one that has it.
	before, with VolumeConfig
}

// clearStaleTarget clears, right before a mount, the target of an unfinished
// replacement that missed writes. Without one it changes nothing and returns
// nil. Called with actions held.
func (m *Manager) clearStaleTarget(ctx context.Context, volume VolumeConfig) (*staleTarget, error) {
	if volume.Filesystem != "btrfs" || btrfsLayouts[btrfsProfile(volume)].copies < 2 {
		return nil, nil
	}
	devices, err := m.blockDevices(ctx)
	if err != nil {
		return nil, err // unknown whether there is a target: the next round looks again
	}
	supers, complete := m.btrfsSupers(ctx, volume, devices)
	var targets, others []btrfsSuper
	newest := uint64(0)
	for _, s := range supers {
		if s.id == btrfsTargetID {
			targets = append(targets, s)
			continue
		}
		others = append(others, s)
		newest = max(newest, s.generation)
	}
	if len(targets) == 0 {
		return nil, nil
	}
	clear := complete && len(targets) == 1 && len(others) > 0
	if clear && targets[0].generation >= newest {
		return nil, nil // it was there all the time: the kernel goes on
	}
	if last, tried := m.targetTried[volume.Name]; tried && m.now().Sub(last) < targetRetry {
		return nil, ErrStaleTarget
	}
	target := targets[0]
	slog.Warn("the new disk of a Btrfs volume may have missed writes before it was complete", "name", volume.Name, "disk", diskLabel(devices, target.part), "generation", target.generation, "newest", newest)
	id, before := "", volume.clone()
	switch {
	case !clear:
		err = errors.New("not all members are clear")
	case !strings.EqualFold(target.fsid, volume.FilesystemUUID):
		err = errors.New("the superblock names another file system")
	default:
		id, err = m.withoutTarget(ctx, target, others)
	}
	if err == nil && volume.Encryption != nil {
		// Named in the configuration, but without Btrfs in it, the container
		// could be neither used nor added again if this ends in the middle.
		before.Encryption.UUIDs = slices.DeleteFunc(before.Encryption.UUIDs, func(uuid string) bool {
			return m.mapperPath(cryptName(volume, uuid)) == target.part.Name
		})
		if len(before.Encryption.UUIDs) != len(volume.Encryption.UUIDs)-1 {
			err = errors.New("the LUKS container of the new disk is not known")
		} else {
			err = m.updateVolume(volume.Name, func(v *VolumeConfig) { v.Encryption = before.clone().Encryption })
		}
	}
	if err == nil {
		err = m.clearMember(ctx, target.part)
	}
	if err != nil {
		return nil, m.targetUnclear(volume.Name, OutdatedTarget, err)
	}
	delete(m.targetTried, volume.Name)
	slog.Warn("the outdated copy on the new disk was cleared, its rebuild starts anew", "name", volume.Name, "disk", diskLabel(devices, target.part), "devid", id)
	return &staleTarget{id: id, part: target.part, source: others[0].part.KName, before: before, with: volume.clone()}, nil
}

// withoutTarget proves that a target can be done without: the other members
// alone mount and say that a replacement of exactly one missing device has
// not ended. It returns the ID of that device.
func (m *Manager) withoutTarget(ctx context.Context, target btrfsSuper, others []btrfsSuper) (string, error) {
	id, look, err := m.probeWithout(ctx, target, others)
	if err != nil {
		return "", err
	}
	// Mounted read-only the kernel leaves it at "29.3% done".
	if !btrfsSuspended.MatchString(look.status) && !btrfsPercent.MatchString(look.status) {
		return "", fmt.Errorf("no unfinished replacement: %s", strings.TrimSpace(look.status))
	}
	return id, nil
}

// probeWithout mounts the other members without one, read-only and without
// touching them, and returns which single device they miss and what they say.
func (m *Manager) probeWithout(ctx context.Context, without btrfsSuper, others []btrfsSuper) (id string, look btrfsLook, err error) {
	point := m.probePoint
	if point == "" {
		point = "/run/titanos/btrfs-probe"
	}
	if err := os.MkdirAll(point, 0o700); err != nil {
		return "", look, err
	}
	if m.readMounts()[point] { // titand ended in the middle
		if _, err := m.runner.Run(ctx, "", "umount", point); err != nil {
			return "", look, err
		}
	}
	// An error only says that the kernel did not know it yet; whether it is
	// left out is checked below.
	_, _ = m.runner.Run(ctx, "", "btrfs", "device", "scan", "--forget", without.part.KName)
	if _, err := m.runner.Run(ctx, "", "mount", "-t", "btrfs", "-o", "ro,noatime,degraded,rescue=nologreplay", others[0].part.KName, point); err != nil {
		return "", look, fmt.Errorf("the other disks do not mount without it: %w", err)
	}
	defer func() {
		if _, e := m.runner.Run(context.WithoutCancel(ctx), "", "umount", point); e != nil && err == nil {
			err = e
		}
	}()
	if look, err = m.lookAt(ctx, point); err != nil {
		return "", look, err
	}
	id, err = onlyMissing(look.show, others)
	return id, look, err
}

// onlyMissing returns the ID of the one device a file system misses, if all
// others and nothing else are in use.
func onlyMissing(show string, others []btrfsSuper) (id string, err error) {
	present := 0
	for _, match := range btrfsDeviceLine.FindAllStringSubmatch(show, -1) {
		path := strings.TrimSpace(match[3])
		switch {
		case strings.Contains(strings.ToLower(path), "missing"):
			if id != "" {
				return "", errors.New("more than one device is missing")
			}
			id = match[1]
		case slices.ContainsFunc(others, func(s btrfsSuper) bool {
			return s.id == match[1] && (s.part.KName == path || s.part.Name == path)
		}):
			present++
		default:
			return "", fmt.Errorf("%s is in use", path)
		}
	}
	if id == "" || id == btrfsTargetID || present != len(others) {
		return "", errors.New("the missing device could not be identified")
	}
	return id, nil
}

// clearMember removes the superblock of a member, so that neither the kernel
// nor a scan takes it for one again, and makes sure that it is gone.
func (m *Manager) clearMember(ctx context.Context, part blockDevice) error {
	if _, err := m.runner.Run(ctx, "", "wipefs", "--all", "--force", part.KName); err != nil {
		return err
	}
	// Out of the write cache of the disk too: what is saved next says it is gone.
	if _, err := m.runner.Run(ctx, "", "sync", part.KName); err != nil {
		return err
	}
	if there, err := m.btrfsMagic(part.KName); err != nil || there {
		return fmt.Errorf("superblock still on %s: %v", part.KName, err)
	}
	_, _ = m.runner.Run(ctx, "", "btrfs", "device", "scan", "--forget", part.KName) // unknown to the kernel: fine
	_, _ = m.runner.Run(ctx, "", "udevadm", "settle")                               // only waits; the volume is mounted by another member
	return nil
}

// btrfsMagic reports whether a device carries a Btrfs superblock.
func (m *Manager) btrfsMagic(device string) (bool, error) {
	if m.readMagic != nil {
		return m.readMagic(device)
	}
	file, err := os.Open(device)
	if err != nil {
		return false, err
	}
	defer file.Close()
	magic := make([]byte, 8)
	if _, err := file.ReadAt(magic, 0x10040); err != nil {
		return false, err
	}
	return string(magic) == "_BHRfS_M", nil
}

// targetUnclear keeps a volume unmounted and tells so once.
func (m *Manager) targetUnclear(name, what string, err error) error {
	_, told := m.targetTried[name]
	if m.targetTried == nil {
		m.targetTried = map[string]time.Time{}
	}
	m.targetTried[name] = m.now()
	slog.Error("Btrfs volume not mounted: a disk with an old copy was not cleared", "name", name, "err", err)
	if !told {
		m.tellOutdated(name, what)
	}
	return fmt.Errorf("%w: %v", ErrStaleTarget, err)
}

// restartReplace rebuilds the cleared disk anew, right after the mount.
func (m *Manager) restartReplace(ctx context.Context, target *staleTarget) {
	name := target.before.Name
	if target.id == "" {
		return
	}
	// The mount can have found another disk with this ID.
	show, err := m.runner.Run(ctx, "", "btrfs", "filesystem", "show", "--raw", m.MountPoint(name))
	if err == nil && !missingID(show, target.id) {
		err = fmt.Errorf("device %s is not missing", target.id)
	}
	if err != nil {
		m.replaceFailed(name, err)
		return
	}
	if target.with.Encryption != nil {
		if err := m.updateVolume(name, func(v *VolumeConfig) { v.Encryption = target.with.clone().Encryption }); err != nil {
			m.replaceFailed(name, err)
			return
		}
	}
	if err := m.startReplace(ctx, target.before, target.id, target.part.Name, m.MountPoint(name)); err != nil {
		m.forgetNewMember(ctx, target.before)
		m.replaceFailed(name, err)
		return
	}
	m.setBtrfsProgress(name, VolumeRebuilding)
}

// commitDegraded makes the disks in use newer than a missing one, right
// after a mount without it. The mount itself commits nothing, and VM disks
// are overwritten in place: after a crash before the first commit a disk
// that missed writes would look up to date (seen on a real volume).
func (m *Manager) commitDegraded(ctx context.Context, name string) {
	point := m.MountPoint(name)
	info, err := os.Stat(point)
	if err == nil {
		// Only a change opens a transaction; this one changes the ctime.
		err = os.Chtimes(point, time.Time{}, info.ModTime())
	}
	if err == nil {
		_, err = m.runner.Run(ctx, "", "btrfs", "filesystem", "sync", point)
	}
	if err != nil {
		slog.Error("nothing committed after mounting a Btrfs volume without a disk; after a crash that disk could count as up to date", "name", name, "err", err)
	}
}

func missingID(show, id string) bool {
	return slices.ContainsFunc(btrfsDeviceLine.FindAllStringSubmatch(show, -1), func(match []string) bool {
		return match[1] == id && strings.Contains(strings.ToLower(match[3]), "missing")
	})
}
