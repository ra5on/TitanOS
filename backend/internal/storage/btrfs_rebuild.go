package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Rebuilding a returned disk (ReturnedDisk) in place: Btrfs cannot replace a
// disk by itself, and a disk in use cannot be cleared. So an administrator
// orders it, and it happens at the next start, right before the mount: the
// disk is cleared, the volume mounted without it, and it is rebuilt from the
// others. Until then the order can be taken back. Everything is checked when
// it is ordered and again right before clearing; in doubt nothing is cleared.
//
// From RebuildErasing on, the old copy is never used again: the volume is
// only mounted once its superblock is gone.

// The states of a rebuild, saved before each step.
const (
	RebuildAsked   = "asked"   // nothing has happened, can be taken back
	RebuildErasing = "erasing" // about to be cleared
	RebuildErased  = "erased"  // cleared; the rebuild runs or starts again with the next mount
)

// rebuildExpires is how long an order waits for the next start. After that
// what the person was shown is too old to erase a disk for it.
const rebuildExpires = 24 * time.Hour

// DiskRebuild is an ordered rebuild. The disk is known by its partition, its
// ID in the volume, model and serial number, never by its device name.
type DiskRebuild struct {
	ID       string    `json:"id"`
	State    string    `json:"state"`
	Asked    time.Time `json:"asked"`
	Model    string    `json:"model"`
	Serial   string    `json:"serial"`
	PartUUID string    `json:"partUUID,omitempty"`
}

var (
	ErrRebuildEncrypted = errors.New("storage: a returned disk of an encrypted volume cannot be rebuilt in place yet; replace it by an empty one")
	ErrRebuildTwoDisks  = errors.New("storage: more than one disk came back with old data; each may hold a part of the newest state")
	ErrRebuildDisk      = errors.New("storage: the disk could not be identified beyond doubt")
	ErrRebuildNotReady  = errors.New("storage: the volume must be mounted with all its disks and nothing may run on it")
	ErrRebuildCheck     = errors.New("storage: no complete check without errors since the disk came back; check the volume first")
	ErrRebuildNotProven = errors.New("storage: the other disks had errors, it is not certain that they hold everything")
	ErrRebuildNoSpace   = errors.New("storage: the other disks have too little unallocated space to rebuild the disk")
	ErrRebuildStarted   = errors.New("storage: the disk is already cleared, its rebuild cannot be taken back")
)

func holdsOldCopies(v VolumeConfig) bool {
	return len(v.Outdated) > 0 || openReturned(v) || v.Rebuild != nil
}

// RebuildAsked reports whether a rebuild waits for the next start. No VM may
// write to the volume then: of each small write the rest of the block can
// come from the old copy and would be spread to the disks that stay.
func (m *Manager) RebuildAsked(name string) bool {
	volume, ok := m.find(name)
	return ok && volume.Rebuild != nil && volume.Rebuild.State == RebuildAsked
}

// AskRebuild orders the rebuild of the returned disk a person was shown (ID
// and Found). That the VMs on the volume are off is up to the caller.
func (m *Manager) AskRebuild(ctx context.Context, name string, seen ReturnedDisk) error {
	m.actions.Lock()
	defer m.actions.Unlock()
	if m.ReadOnly {
		return ErrReadOnly
	}
	volume, ok := m.find(name)
	if !ok {
		return ErrNotFound
	}
	if volume.Rebuild != nil && volume.Rebuild.State != RebuildAsked {
		return ErrRebuildStarted
	}
	disk, err := rebuildable(volume)
	if err != nil {
		return err
	}
	if disk.ID != seen.ID || !disk.Found.Equal(seen.Found) {
		return ErrReturnedChanged
	}
	point := m.MountPoint(name)
	if !m.readMounts()[point] || m.GrowthPending() || m.Reshaping() {
		return ErrRebuildNotReady
	}
	m.btrfsProbed = time.Time{}
	m.refreshBtrfsHeld(ctx)
	state := m.btrfsState(name)
	if volume, _ = m.find(name); state.State != "" || state.Missing > 0 || state.Mixed || !state.profiled || len(volume.Outdated) > 0 {
		return ErrRebuildNotReady
	}
	order := DiskRebuild{ID: disk.ID, State: RebuildAsked, Asked: m.now().UTC().Truncate(time.Second), Model: disk.Model, Serial: disk.Serial, PartUUID: disk.PartUUID}
	target, others, err := m.rebuildDisk(ctx, volume, order)
	if err != nil {
		return err
	}
	look, err := m.lookAt(ctx, point)
	if err != nil {
		return err
	}
	if err := look.othersComplete(volume, others); err != nil {
		return err
	}
	scrub, err := m.runner.Run(ctx, "", "btrfs", "scrub", "status", "-d", "-R", point)
	if err != nil {
		return err
	}
	if !cleanScrub(scrub, disk.Found, m.now(), append(slices.Clone(others), target)) {
		return ErrRebuildCheck
	}
	slog.Warn("rebuild of a returned disk ordered for the next start", "name", name, "devid", disk.ID, "model", disk.Model, "serial", disk.Serial)
	return m.updateVolume(name, func(v *VolumeConfig) { v.Rebuild = &order })
}

// CancelRebuild takes back an order while the disk still is as it was.
func (m *Manager) CancelRebuild(ctx context.Context, name string) error {
	m.actions.Lock()
	defer m.actions.Unlock()
	if m.ReadOnly {
		return ErrReadOnly
	}
	volume, ok := m.find(name)
	if !ok {
		return ErrNotFound
	}
	if volume.Rebuild == nil {
		return nil
	}
	if volume.Rebuild.State != RebuildAsked {
		part, err := m.orderedPart(ctx, *volume.Rebuild)
		if err != nil || volume.Rebuild.State != RebuildErasing {
			return ErrRebuildStarted
		}
		if there, err := m.btrfsMagic(part.KName); err != nil || !there {
			return ErrRebuildStarted
		}
	}
	return m.updateVolume(name, func(v *VolumeConfig) { v.Rebuild = nil })
}

// rebuildable returns the only disk that ever came back to a volume.
func rebuildable(volume VolumeConfig) (ReturnedDisk, error) {
	switch {
	case volume.Filesystem != "btrfs" || btrfsLayouts[btrfsProfile(volume)].copies < 2:
		return ReturnedDisk{}, ErrNotPossible
	case volume.Encryption != nil:
		return ReturnedDisk{}, ErrRebuildEncrypted
	case len(volume.Returned) == 0:
		return ReturnedDisk{}, ErrReturnedChanged
	case len(volume.Returned) > 1: // also confirmed ones: the old copies are still on them
		return ReturnedDisk{}, ErrRebuildTwoDisks
	}
	return volume.Returned[0], nil
}

// orderedPart finds the partition of the ordered disk: exactly one with its
// PARTUUID, on the disk with its model and serial number.
func (m *Manager) orderedPart(ctx context.Context, order DiskRebuild) (blockDevice, error) {
	devices, err := m.blockDevices(ctx)
	if err != nil {
		return blockDevice{}, err
	}
	var parts []blockDevice
	serials := 0
	for _, disk := range devices {
		if !isDisk(disk) {
			continue
		}
		if strings.TrimSpace(disk.Serial) == order.Serial {
			serials++
		}
		disk.walk(func(node blockDevice) {
			if node.Type == "part" && node.PartUUID == order.PartUUID {
				parts = append(parts, node)
			}
		})
	}
	if order.PartUUID == "" || order.Serial == "" || len(parts) != 1 || serials != 1 {
		return blockDevice{}, ErrRebuildDisk
	}
	if model, serial := diskNames(devices, parts[0]); model != order.Model || serial != order.Serial || len(parts[0].Children) > 0 {
		return blockDevice{}, ErrRebuildDisk
	}
	return parts[0], nil
}

// rebuildDisk finds the ordered disk and the other members by what their
// superblocks say. All must be there.
func (m *Manager) rebuildDisk(ctx context.Context, volume VolumeConfig, order DiskRebuild) (target btrfsSuper, others []btrfsSuper, err error) {
	part, err := m.orderedPart(ctx, order)
	if err != nil {
		return target, nil, err
	}
	devices, err := m.blockDevices(ctx)
	if err != nil {
		return target, nil, err
	}
	supers, complete := m.btrfsSupers(ctx, volume, devices)
	ids := map[string]bool{}
	for _, s := range supers {
		ids[s.id] = true
		if !strings.EqualFold(s.fsid, volume.FilesystemUUID) {
			complete = false
		}
		if s.part.KName == part.KName {
			target = s
		} else {
			others = append(others, s)
		}
	}
	if !complete || len(supers) != btrfsDiskCount(volume) || len(ids) != len(supers) || ids[btrfsTargetID] || target.id != order.ID || target.id == "" {
		return target, nil, ErrRebuildDisk
	}
	return target, others, nil
}

// btrfsLook is what a mounted file system says about itself.
type btrfsLook struct{ show, status, stats, df string }

func (m *Manager) lookAt(ctx context.Context, point string) (look btrfsLook, err error) {
	for _, ask := range []struct {
		into *string
		args []string
	}{
		{&look.show, []string{"filesystem", "show", "--raw", point}},
		{&look.status, []string{"replace", "status", "-1", point}},
		{&look.stats, []string{"device", "stats", point}},
		{&look.df, []string{"filesystem", "df", point}},
	} {
		if *ask.into, err = m.runner.Run(ctx, "", "btrfs", ask.args...); err != nil {
			return look, err
		}
	}
	return look, nil
}

var btrfsStat = regexp.MustCompile(`(?m)^\s*\[(.+)\]\.(\w+)\s+(\d+)\s*$`)

// othersComplete reports whether the members that stay are known to hold
// everything: they never had an error, each chunk has all its copies, and
// they have room for what a replacement needs.
func (l btrfsLook) othersComplete(volume VolumeConfig, others []btrfsSuper) error {
	if _, fewer, known := btrfsOtherChunks(l.df, btrfsLayouts[btrfsProfile(volume)]); !known || fewer {
		return ErrRebuildNotProven
	}
	stats := btrfsStat.FindAllStringSubmatch(l.stats, -1)
	devices := btrfsUsed.FindAllStringSubmatch(l.show, -1)
	for _, s := range others {
		mine := func(path string) bool { return path == s.part.KName || path == s.part.Name }
		counters := 0
		for _, stat := range stats {
			if !mine(stat[1]) {
				continue
			}
			counters++
			if stat[3] != "0" {
				return fmt.Errorf("%w: %s", ErrRebuildNotProven, strings.TrimSpace(stat[0]))
			}
		}
		if counters < 5 { // write, read, flush, corruption, generation
			return ErrRebuildNotProven
		}
		i := slices.IndexFunc(devices, func(d []string) bool { return d[1] == s.id && mine(strings.TrimSpace(d[4])) })
		if i < 0 {
			return ErrRebuildNotProven
		}
		size, _ := strconv.ParseUint(devices[i][2], 10, 64)
		used, _ := strconv.ParseUint(devices[i][3], 10, 64)
		if size < used || size-used < rebuildSpace(size) {
			return ErrRebuildNoSpace
		}
	}
	return nil
}

var btrfsUsed = regexp.MustCompile(`(?m)^\s*devid\s+(\d+)\s+size\s+(\d+)\s+used\s+(\d+)\s+path\s+(.+)$`)

// rebuildSpace is the unallocated space each disk that stays must have. A
// replacement makes new chunks for data, metadata and system, each of at
// most 1 GiB or a tenth of the disk; one more as a margin.
func rebuildSpace(size uint64) uint64 { return 3*min(1<<30, size/10) + 64*mebibyte }

var (
	scrubDevice = regexp.MustCompile(`(?m)^\s*Scrub device (\S+) \(id (\d+)\)`)
	scrubCount  = regexp.MustCompile(`(?m)^\s*(\w+_errors):\s*(\d+)\s*$`)
)

// scrubRecent covers the monthly check; what broke since shows in the error
// counters.
const scrubRecent = 35 * 24 * time.Hour

// cleanScrub reports whether the last check (`btrfs scrub status -d -R`)
// began after the disk had come back, has read every member to its end and
// left nothing wrong. On the disk that is to be rebuilt it may have
// corrected something, on the others there must have been nothing to correct.
// The returned disk is the last of members.
func cleanScrub(status string, found, now time.Time, members []btrfsSuper) bool {
	at := scrubDevice.FindAllStringSubmatchIndex(status, -1)
	for i, s := range members {
		ok := false
		for j, match := range at {
			if status[match[4]:match[5]] != s.id {
				continue
			}
			end := len(status)
			if j+1 < len(at) {
				end = at[j+1][0]
			}
			text := status[match[0]:end]
			start := btrfsScrubStart.FindStringSubmatch(text)
			counts := scrubCount.FindAllStringSubmatch(text, -1)
			if start == nil || !btrfsFinished.MatchString(text) || len(counts) < 5 {
				return false
			}
			began, err := time.ParseInLocation(time.ANSIC, start[1], time.Local)
			if err != nil || began.Before(found) || now.Sub(began) > scrubRecent {
				return false
			}
			for _, count := range counts {
				if count[2] != "0" && (i < len(members)-1 || count[1] == "uncorrectable_errors") {
					return false
				}
			}
			ok = true
		}
		if !ok {
			return false
		}
	}
	return true
}

// prepareRebuild clears an ordered disk right before a mount, or finds out
// how far that had come. It returns the disk if its rebuild is to be started
// after the mount. An error keeps the volume unmounted. Called with actions
// held.
func (m *Manager) prepareRebuild(ctx context.Context, volume VolumeConfig) (*staleTarget, error) {
	if current, ok := m.find(volume.Name); ok {
		volume = current
	}
	if volume.Rebuild == nil {
		return nil, nil
	}
	order := *volume.Rebuild
	checked := order.State == RebuildAsked
	if checked {
		if err := m.beginRebuild(ctx, volume, order); err != nil {
			slog.Error("returned disk not cleared, the volume is mounted as before", "name", volume.Name, "devid", order.ID, "err", err)
			m.dropRebuild(volume.Name)
			return nil, nil
		}
		order.State = RebuildErasing
	}
	part, err := m.orderedPart(ctx, order)
	if err != nil {
		if errors.Is(err, ErrRebuildDisk) {
			return nil, m.withoutOrdered(ctx, volume, order)
		}
		return nil, err
	}
	devices, err := m.blockDevices(ctx)
	if err != nil {
		return nil, err
	}
	var others []btrfsSuper
	supers, _ := m.btrfsSupers(ctx, volume, devices)
	for _, s := range supers {
		if s.part.KName != part.KName {
			others = append(others, s)
		}
	}
	there, err := m.btrfsMagic(part.KName)
	if err != nil {
		return nil, m.targetUnclear(volume.Name, OutdatedRebuildStuck, err)
	}
	if len(others) == 0 || slices.ContainsFunc(others, func(s btrfsSuper) bool { return s.id == order.ID }) {
		if there && order.State == RebuildErasing {
			// Alone or beside another with its ID it would be mounted.
			return nil, m.targetUnclear(volume.Name, OutdatedRebuildStuck, ErrRebuildDisk)
		}
		return nil, nil // nothing to mount yet, or another disk took its place
	}
	if there && order.State == RebuildErased {
		return nil, nil // the rebuild had begun: see clearStaleTarget
	}
	if !there && part.FSType != "" {
		slog.Warn("a cleared disk is used for something else, its rebuild is not started", "name", volume.Name, "content", part.FSType)
		return nil, nil
	}
	if order.State == RebuildErasing {
		if there {
			if last, tried := m.targetTried[volume.Name]; tried && m.now().Sub(last) < targetRetry {
				return nil, ErrStaleTarget
			}
			// The start before ended here: is everything still as it was?
			if !checked {
				err = m.mayErase(ctx, volume, order)
			}
			if err == nil {
				err = m.clearMember(ctx, part)
			}
			if err != nil {
				return nil, m.targetUnclear(volume.Name, OutdatedRebuildStuck, err)
			}
			slog.Warn("returned disk cleared, its rebuild starts", "name", volume.Name, "disk", diskLabel(devices, part), "devid", order.ID)
		}
		delete(m.targetTried, volume.Name)
		order.State = RebuildErased
		if err := m.updateVolume(volume.Name, func(v *VolumeConfig) { v.Rebuild = &order }); err != nil {
			// Not started now: at the next start its state would be unclear.
			slog.Error("state of a rebuild not saved, it starts with the next start of the NAS", "name", volume.Name, "err", err)
			return &staleTarget{part: part, source: others[0].part.KName, before: volume.clone(), with: volume.clone()}, nil
		}
	}
	return &staleTarget{id: order.ID, part: part, source: others[0].part.KName, before: volume.clone(), with: volume.clone()}, nil
}

// beginRebuild checks an order and saves that the disk is about to be
// cleared. Without an error it is cleared next.
func (m *Manager) beginRebuild(ctx context.Context, volume VolumeConfig, order DiskRebuild) error {
	if age := m.now().Sub(order.Asked); age > rebuildExpires || age < -time.Hour {
		return errors.New("the order is too old")
	}
	if err := m.mayErase(ctx, volume, order); err != nil {
		return err
	}
	order.State = RebuildErasing
	return m.updateVolume(volume.Name, func(v *VolumeConfig) { v.Rebuild = &order })
}

// mayErase checks right before clearing that it is the ordered disk and that
// the others hold everything: they are in step, mount without it, read-only
// and untouched, and have all copies, no errors and enough space.
func (m *Manager) mayErase(ctx context.Context, volume VolumeConfig, order DiskRebuild) error {
	disk, err := rebuildable(volume)
	if err != nil {
		return err
	}
	if disk.ID != order.ID || disk.PartUUID != order.PartUUID || len(volume.Outdated) > 0 {
		return ErrReturnedChanged
	}
	target, others, err := m.rebuildDisk(ctx, volume, order)
	if err != nil {
		return err
	}
	for _, s := range others {
		if s.generation != others[0].generation || s.generation < target.generation {
			return ErrRebuildNotProven
		}
	}
	id, look, err := m.probeWithout(ctx, target, others)
	if err == nil && id != order.ID {
		err = ErrRebuildDisk
	}
	if err == nil && (btrfsSuspended.MatchString(look.status) || btrfsPercent.MatchString(look.status)) {
		err = ErrRebuildNotReady
	}
	if err == nil {
		err = look.othersComplete(volume, others)
	}
	if err != nil {
		// The probe made the kernel forget it.
		_, _ = m.runner.Run(ctx, "", "btrfs", "device", "scan", target.part.KName)
	}
	return err
}

// withoutOrdered handles an ordered disk that is not there, or not beyond
// doubt. If it was about to be cleared, no disk with its ID may be used.
func (m *Manager) withoutOrdered(ctx context.Context, volume VolumeConfig, order DiskRebuild) error {
	if order.State != RebuildErasing {
		return nil
	}
	devices, err := m.blockDevices(ctx)
	if err != nil {
		return err
	}
	supers, complete := m.btrfsSupers(ctx, volume, devices)
	if !complete || slices.ContainsFunc(supers, func(s btrfsSuper) bool { return s.id == order.ID }) {
		return m.targetUnclear(volume.Name, OutdatedRebuildStuck, ErrRebuildDisk)
	}
	return nil
}

// dropRebuild ends an order that was not carried out and tells so.
func (m *Manager) dropRebuild(name string) {
	m.saveOutdated(name, func(v *VolumeConfig) { v.Rebuild = nil })
	m.tellOutdated(name, OutdatedNotRebuilt)
}

// rebuildReady reports whether an ordered disk is cleared and only waits to
// be rebuilt, with all others there: no need to wait for more.
func (m *Manager) rebuildReady(ctx context.Context, volume VolumeConfig, parts int) bool {
	if volume.Rebuild == nil || volume.Rebuild.State == RebuildAsked || parts != btrfsDiskCount(volume)-1 {
		return false
	}
	part, err := m.orderedPart(ctx, *volume.Rebuild)
	return err == nil && part.FSType == ""
}

// endRebuild ends a rebuild once the volume is complete and idle again. show
// and status are of `btrfs filesystem show` and `btrfs replace status`. The
// superblock of the old copy was cleared, so a member with its ID is the
// rebuilt one. Called with actions held.
func (m *Manager) endRebuild(ctx context.Context, volume VolumeConfig, show, status string) VolumeConfig {
	order := volume.Rebuild
	if order == nil {
		return volume
	}
	if order.State == RebuildAsked {
		if m.now().Sub(order.Asked) > rebuildExpires {
			m.dropRebuild(volume.Name)
			volume.Rebuild = nil
		}
		return volume
	}
	devices, err := m.blockDevices(ctx)
	if err != nil {
		return volume
	}
	now := ""
	for _, match := range btrfsDeviceLine.FindAllStringSubmatch(show, -1) {
		if match[1] == order.ID {
			now = partUUIDOf(devices, strings.TrimSpace(match[3]))
		}
	}
	if now == "" {
		return volume
	}
	volume.Rebuild = nil
	if now != order.PartUUID { // another disk took its place (forgetRebuilt)
		m.saveOutdated(volume.Name, func(v *VolumeConfig) { v.Rebuild = nil })
		return volume
	}
	what := OutdatedRebuildErrors
	if replaceClean.MatchString(status) {
		what = OutdatedRebuilt
		volume.Returned = slices.DeleteFunc(volume.Returned, func(d ReturnedDisk) bool { return d.ID == order.ID && d.PartUUID == order.PartUUID })
	}
	slog.Info("rebuild of a returned disk has ended", "name", volume.Name, "devid", order.ID, "serial", order.Serial, "status", strings.TrimSpace(status))
	m.saveOutdated(volume.Name, func(v *VolumeConfig) { v.Rebuild, v.Returned = nil, volume.Returned })
	m.tellOutdated(volume.Name, what)
	return volume
}

var replaceClean = regexp.MustCompile(`(?m)^Started on .*, finished on .*, 0 write errs, 0 uncorr\. read errs`)
