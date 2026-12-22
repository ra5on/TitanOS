package storage

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// btrfsLayout is a profile TitanOS offers for Btrfs volumes: how many disks
// it needs at least, the mkfs/balance profiles for data and metadata, and
// how many copies of each block there are (how many disks may fail is one
// less).
type btrfsLayout struct {
	minDisks   int
	data, meta string
	copies     int
}

var btrfsLayouts = map[string]btrfsLayout{
	// One disk or several added up, without redundancy. Metadata is kept
	// twice on each disk, so a bad sector does not take the tree with it.
	"single":  {minDisks: 1, data: "single", meta: "dup", copies: 1},
	"raid1":   {minDisks: 2, data: "raid1", meta: "raid1", copies: 2},
	"raid1c3": {minDisks: 3, data: "raid1c3", meta: "raid1c3", copies: 3},
}

// btrfsProfile is the profile of a configured Btrfs volume.
func btrfsProfile(v VolumeConfig) string {
	if _, ok := btrfsLayouts[v.Profile]; ok {
		return v.Profile
	}
	return "raid1"
}

// btrfsDevices is the number of disks a configured Btrfs volume should have.
func btrfsDiskCount(v VolumeConfig) int {
	if v.Devices > 0 {
		return v.Devices
	}
	if btrfsProfile(v) == "single" {
		return 1
	}
	return 2
}

// btrfsUsable estimates the space a profile gives on partitions of these
// sizes: Btrfs places each copy on a different disk.
func btrfsUsable(profile string, sizes []uint64) uint64 {
	if len(sizes) == 0 {
		return 0
	}
	sorted := slices.Sorted(slices.Values(sizes))
	var sum uint64
	for _, size := range sorted {
		sum += size
	}
	copies := uint64(btrfsLayouts[profile].copies)
	if copies <= 1 {
		return sum
	}
	// Every copy of a block lies on a different disk: the largest disks
	// can only be filled as far as the others hold the other copies.
	// With the k largest disks each holding one copy of everything, the
	// rest must hold the other copies: the smallest of (sum − largest k) /
	// (copies − k) for k = 0 … copies−1. For 10+5+5+5 with three copies
	// that is 7.5, not 25/3.
	usable := sum / copies
	rest := sum
	for k := uint64(1); k < copies && int(k) <= len(sorted); k++ {
		rest -= sorted[len(sorted)-int(k)]
		usable = min(usable, rest/(copies-k))
	}
	return usable
}

var (
	btrfsBalanceRunning = regexp.MustCompile(`(?i)balance on '.*' is (running|paused)`)
	btrfsBalanceLeft    = regexp.MustCompile(`(\d+)% left`)
)

// parseBtrfsBalance reads `btrfs balance status`: whether a balance is
// running or paused, and how far it got.
func parseBtrfsBalance(output string) (running bool, percent float64) {
	match := btrfsBalanceRunning.FindStringSubmatch(output)
	if match == nil {
		return false, 0
	}
	if left := btrfsBalanceLeft.FindStringSubmatch(output); left != nil {
		n, _ := strconv.ParseFloat(left[1], 64)
		percent = max(0, 100-n)
	}
	return true, percent
}

// btrfsCopies is how many disks hold each block of a chunk, by the names of
// `btrfs filesystem df`. Any other profile counts as one.
var btrfsCopies = map[string]int{"single": 1, "dup": 1, "raid1": 2, "raid10": 2, "raid1c3": 3, "raid1c4": 4}

// btrfsOtherChunks compares the chunks `btrfs filesystem df` lists with a
// layout: whether some have another profile, and whether some of those have
// fewer copies. known is false when the output names no chunks at all.
//
// With too few disks for its profile, Btrfs writes to new chunks without a
// second copy ("single"), and btrfs replace leaves them as they are; it even
// makes some itself, up to the system chunk, without which nothing can be
// read. Only a balance turns them into the profile of the volume.
func btrfsOtherChunks(df string, layout btrfsLayout) (other, fewer, known bool) {
	for line := range strings.SplitSeq(df, "\n") {
		kind, rest, _ := strings.Cut(strings.TrimSpace(line), ", ")
		profile, _, ok := strings.Cut(rest, ":")
		want := layout.meta
		switch kind {
		case "Data":
			want = layout.data
		case "Metadata", "System":
		default: // GlobalReserve is always "single" and no chunk
			continue
		}
		if !ok {
			continue
		}
		known = true
		if profile = strings.ToLower(profile); profile != want {
			other = true
			fewer = fewer || max(btrfsCopies[profile], 1) < layout.copies
		}
	}
	return other, fewer, known
}

// btrfsRestoreRetry is how long refreshBtrfs waits after a balance started
// here before it starts another one to restore the copies. How a balance
// ends is not told (--bg); one that ran out of space would otherwise begin
// again and again.
const btrfsRestoreRetry = 24 * time.Hour

// restoreBtrfsCopies starts a balance for a volume that has all its disks
// but chunks with fewer copies than its profile. Called with actions held.
func (m *Manager) restoreBtrfsCopies(ctx context.Context, volume VolumeConfig) {
	if m.GrowthPending() || m.Reshaping() {
		return
	}
	m.mu.RLock()
	last, tried := m.btrfsBalanced[volume.Name]
	m.mu.RUnlock()
	if tried && m.now().Sub(last) < btrfsRestoreRetry {
		return
	}
	slog.Info("Btrfs volume holds data without all its copies, restoring them", "name", volume.Name, "profile", btrfsProfile(volume))
	if err := m.startBalance(ctx, volume.Name, btrfsProfile(volume)); err != nil {
		slog.Warn("copies of a Btrfs volume not restored", "name", volume.Name, "err", err)
	}
}

// Reshaping reports whether a Btrfs volume is balanced or loses a disk. Like
// a growing RAID it keeps app updates and other storage changes waiting.
func (m *Manager) Reshaping() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.btrfsRemoving) > 0 {
		return true
	}
	for _, state := range m.btrfsProgress {
		if state.State == VolumeReshaping {
			return true
		}
	}
	return false
}

// balanceArgs converts the whole volume to a profile. "soft" skips chunks
// that already have it, so a resumed or repeated conversion is cheap.
func balanceArgs(profile, point string) []string {
	layout := btrfsLayouts[profile]
	return []string{"balance", "start", "--bg", "-dconvert=" + layout.data + ",soft", "-mconvert=" + layout.meta + ",soft", point}
}

// AddBtrfsDisk adds a disk to a healthy Btrfs volume and converts it to the
// given profile (the current one when empty). The balance runs in the
// kernel and survives a restart: Btrfs resumes it when the volume is
// mounted again. The configuration names the new layout as soon as the
// disk is part of the file system.
func (m *Manager) AddBtrfsDisk(ctx context.Context, name, diskName, profile, identity string, erase bool) error {
	return m.AddBtrfsDiskWithPassword(ctx, name, diskName, profile, identity, erase, nil)
}

// AddBtrfsDiskWithPassword is AddBtrfsDisk for an encrypted volume as well:
// the new member gets a LUKS container with password, which must open the
// volume.
func (m *Manager) AddBtrfsDiskWithPassword(ctx context.Context, name, diskName, profile, identity string, erase bool, password []byte) error {
	m.actions.Lock()
	defer m.actions.Unlock()
	if m.ReadOnly {
		return ErrReadOnly
	}
	if m.GrowthPending() {
		return ErrBusy
	}
	volume, ok := m.find(name)
	if !ok || volume.Filesystem != "btrfs" {
		return ErrNotFound
	}
	if !erase {
		return ErrNotConfirmed
	}
	return m.addBtrfsDisk(ctx, volume, diskName, profile, identity, password)
}

// addBtrfsDisk is AddBtrfsDisk with the storage actions held.
func (m *Manager) addBtrfsDisk(ctx context.Context, volume VolumeConfig, diskName, profile, identity string, password []byte) error {
	name := volume.Name
	if m.Reshaping() {
		return ErrBusy
	}
	if profile == "" {
		profile = btrfsProfile(volume)
	}
	layout, ok := btrfsLayouts[profile]
	if !ok {
		return ErrInvalidLevel
	}
	if profile != btrfsProfile(volume) && (len(volume.Outdated) > 0 || openReturned(volume)) {
		return ErrOutdatedCopies // see RemoveBtrfsDisk
	}
	devices, err := m.blockDevices(ctx)
	if err != nil {
		return err
	}
	point := m.MountPoint(volume.Name)
	parts := btrfsParts(devices, volume.FilesystemUUID)
	if !m.readMounts()[point] || len(parts) < btrfsDiskCount(volume) || m.btrfsState(volume.Name).Missing > 0 {
		return fmt.Errorf("%w: the volume must be complete and mounted; a missing disk is replaced instead", ErrNotPossible)
	}
	if len(parts)+1 < layout.minDisks {
		return ErrTooFewDisks
	}
	disk, err := m.usable(m.status(ctx, devices, m.arrays(ctx)), diskName)
	if err != nil {
		return err
	}
	if err := checkIdentity(devices, diskName, identity); err != nil {
		return err
	}
	if err := m.checkNewMemberPassword(ctx, volume, password); err != nil {
		return err
	}
	devices, err = m.releaseOldArrays(ctx, devices, []string{diskName})
	if err != nil {
		return err
	}
	if err := checkIdentity(devices, diskName, identity); err != nil {
		return err
	}
	slog.Info("adding disk to Btrfs volume", "name", name, "disk", diskName, "profile", profile)
	device, _ := findDevice(devices, diskName)
	part, err := m.prepareDisk(ctx, device, "btrfs:"+volume.Name, memberSizeMiB(disk.SizeBytes))
	if err != nil {
		return err
	}
	rawPart := part
	if volume.Encryption != nil {
		if part, err = m.encryptNewMember(ctx, volume, part, password, nil); err != nil {
			return err
		}
	}
	if _, err := m.runner.Run(ctx, "", "btrfs", "device", "add", "-f", part, point); err != nil {
		m.undoNewMember(ctx, volume, rawPart)
		return err
	}
	// From here on the disk belongs to the file system: say so before the
	// long part, so that a restart knows how many disks to wait for.
	if err := m.saveLayout(volume.Name, profile, len(parts)+1); err != nil {
		return err
	}
	return m.startBalance(ctx, volume.Name, profile)
}

// ConvertBtrfs changes the profile of a Btrfs volume without new disks, for
// example from raid1c3 to raid1 or from raid1 to single. The current profile
// finishes what is left of it.
func (m *Manager) ConvertBtrfs(ctx context.Context, name, profile string) error {
	m.actions.Lock()
	defer m.actions.Unlock()
	if m.ReadOnly {
		return ErrReadOnly
	}
	if m.GrowthPending() || m.Reshaping() {
		return ErrBusy
	}
	volume, ok := m.find(name)
	if !ok || volume.Filesystem != "btrfs" {
		return ErrNotFound
	}
	layout, ok := btrfsLayouts[profile]
	if !ok {
		return ErrInvalidLevel
	}
	if !m.readMounts()[m.MountPoint(volume.Name)] || m.btrfsState(volume.Name).Missing > 0 {
		return fmt.Errorf("%w: the volume must be complete and mounted", ErrNotPossible)
	}
	if profile == btrfsProfile(volume) {
		// Nothing to change, unless chunks of another profile are left from
		// a time with a disk missing or from a conversion that broke off.
		df, err := m.runner.Run(ctx, "", "btrfs", "filesystem", "df", m.MountPoint(volume.Name))
		if err != nil {
			return err
		}
		if other, _, _ := btrfsOtherChunks(df, layout); !other {
			return nil
		}
		return m.startBalance(ctx, volume.Name, profile)
	}
	if btrfsDiskCount(volume) < layout.minDisks {
		return ErrTooFewDisks
	}
	if len(volume.Outdated) > 0 || openReturned(volume) {
		return ErrOutdatedCopies // see RemoveBtrfsDisk
	}
	slog.Info("converting Btrfs volume", "name", name, "from", btrfsProfile(volume), "to", profile)
	if err := m.saveLayout(volume.Name, profile, btrfsDiskCount(volume)); err != nil {
		return err
	}
	return m.startBalance(ctx, volume.Name, profile)
}

// RemoveBtrfsDisk takes a disk out of a healthy Btrfs volume. Btrfs first
// moves its data to the other disks, which can take hours; this returns
// as soon as that has started. The remaining disks must hold the data and
// the profile.
func (m *Manager) RemoveBtrfsDisk(ctx context.Context, name, diskName string) error {
	m.actions.Lock()
	defer m.actions.Unlock()
	if m.ReadOnly {
		return ErrReadOnly
	}
	if m.GrowthPending() || m.Reshaping() {
		return ErrBusy
	}
	volume, ok := m.find(name)
	if !ok || volume.Filesystem != "btrfs" {
		return ErrNotFound
	}
	point := m.MountPoint(volume.Name)
	if !m.readMounts()[point] || m.btrfsState(volume.Name).Missing > 0 {
		return fmt.Errorf("%w: the volume must be complete and mounted", ErrNotPossible)
	}
	if len(volume.Outdated) > 0 || openReturned(volume) {
		// Moving the data reads one copy of each block; for files without
		// checksums that can be the old one, which would then be the only one.
		return ErrOutdatedCopies
	}
	devices, err := m.blockDevices(ctx)
	if err != nil {
		return err
	}
	parts := btrfsParts(devices, volume.FilesystemUUID)
	if len(parts)-1 < btrfsLayouts[btrfsProfile(volume)].minDisks {
		return fmt.Errorf("%w: change the profile first, %s needs more disks", ErrTooFewDisks, btrfsProfile(volume))
	}
	device, found := findDevice(devices, diskName)
	if !found {
		return fmt.Errorf("%w: %s not found", ErrDiskUnavailable, diskName)
	}
	var part blockDevice
	var others []uint64
	onDevice := map[string]bool{}
	device.walk(func(node blockDevice) { onDevice[node.KName] = true })
	for _, p := range parts {
		// p is the partition, or the opened LUKS device on it.
		if onDevice[p.KName] {
			part = p
		} else {
			others = append(others, p.Size)
		}
	}
	// The LUKS container below the Btrfs device of an encrypted member.
	luksUUID, luksPart := "", ""
	if volume.Encryption != nil {
		for uuid, node := range luksNodes([]blockDevice{device}, volume.Encryption.UUIDs) {
			luksUUID, luksPart = uuid, node
		}
	}
	if part.KName == "" {
		return fmt.Errorf("%w: %s is not a disk of %s", ErrDiskUnavailable, diskName, name)
	}
	// What is stored must fit on what remains.
	usage, err := m.runner.Run(ctx, "", "btrfs", "filesystem", "usage", "-b", point)
	if err != nil {
		return err
	}
	if used := btrfsDataUsed(usage); used == 0 || used > btrfsUsable(btrfsProfile(volume), others)*95/100 {
		return fmt.Errorf("%w: the other disks cannot hold the data", ErrDiskTooSmall)
	}
	// The partition that leaves, by its own ID: the names of the kernel
	// (sdc) can go to another disk while the removal runs for hours.
	memberID := ""
	device.walk(func(node blockDevice) {
		if node.Type == "part" && (node.KName == part.KName || node.KName == luksPart) {
			memberID = node.PartUUID
		}
	})
	slog.Info("removing disk from Btrfs volume", "name", name, "disk", diskName)
	m.mu.Lock()
	if m.btrfsRemoving == nil {
		m.btrfsRemoving = map[string]string{}
	}
	m.btrfsRemoving[volume.Name] = diskName
	m.mu.Unlock()
	go func() {
		ctx := context.WithoutCancel(ctx)
		_, err := m.runner.Run(ctx, "", "btrfs", "device", "remove", part.KName, point)
		m.actions.Lock()
		defer m.actions.Unlock()
		if err != nil {
			slog.Error("removing disk from Btrfs volume failed", "name", name, "disk", diskName, "err", err)
		} else {
			if err := m.saveLayout(volume.Name, btrfsProfile(volume), len(parts)-1); err != nil {
				slog.Error("Btrfs layout not saved after removing a disk", "name", name, "err", err)
			}
			if luksUUID != "" {
				_ = m.luksClose(ctx, cryptName(volume, luksUUID)) // cleanup, best effort: nothing more can be done if it fails
				if err := m.updateVolume(volume.Name, func(v *VolumeConfig) {
					if v.Encryption != nil {
						v.Encryption.UUIDs = uuidsWithout(v.Encryption.UUIDs, luksUUID)
					}
				}); err != nil {
					slog.Error("LUKS UUID of a removed disk not forgotten", "name", name, "err", err)
				}
			}
			// Wiped is what is found now under the ID of the partition,
			// not what was called sdc when the removal began. Btrfs has
			// cleared its own signature already; when the disk cannot be
			// found for sure, it is left as it is.
			_, _ = m.runner.Run(ctx, "", "udevadm", "settle") // only waits for the kernel and udev; the next step checks the result
			if disk, member, ok := m.removedMember(ctx, memberID, volume.FilesystemUUID, luksUUID); ok {
				if luksUUID != "" {
					_ = m.eraseLUKS(ctx, member.KName) // cleanup, best effort: nothing more can be done if it fails
				}
				_, _ = m.runner.Run(ctx, "", "wipefs", "--all", "--force", member.KName) // cleanup, best effort: nothing more can be done if it fails
				if target := wipeTarget(disk, member); target != member.KName {
					_, _ = m.runner.Run(ctx, "", "wipefs", "--all", "--force", target) // cleanup, best effort: nothing more can be done if it fails
				}
			} else {
				slog.Warn("removed disk not wiped: it could not be identified for sure", "name", name, "disk", diskName)
			}
			_, _ = m.runner.Run(ctx, "", "udevadm", "settle") // only waits for the kernel and udev; the next step checks the result
			slog.Info("disk removed from Btrfs volume", "name", name, "disk", diskName)
		}
		m.mu.Lock()
		delete(m.btrfsRemoving, volume.Name)
		m.mu.Unlock()
		if m.OnReshaped != nil {
			m.OnReshaped(volume.Name, err)
		}
	}()
	return nil
}

var btrfsUsedLine = regexp.MustCompile(`(?m)^\s*Used:\s+(\d+)\s*$`)

// btrfsDataUsed reads the bytes in use from `btrfs filesystem usage -b`,
// counted once (not per copy): the first "Used:" of the overall section is
// raw, so the data lines are taken instead, one per profile in use.
func btrfsDataUsed(output string) uint64 {
	used := uint64(0)
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Data,") {
			continue
		}
		if _, after, ok := strings.Cut(line, "Used:"); ok {
			fields := strings.FieldsFunc(after, func(r rune) bool { return r == ' ' || r == '(' || r == ',' })
			if len(fields) > 0 {
				n, _ := strconv.ParseUint(fields[0], 10, 64)
				used += n
			}
		}
	}
	if used > 0 {
		return used
	}
	if match := btrfsUsedLine.FindStringSubmatch(output); match != nil {
		n, _ := strconv.ParseUint(match[1], 10, 64)
		return n
	}
	return 0
}

func (m *Manager) startBalance(ctx context.Context, name, profile string) error {
	m.mu.Lock()
	if m.btrfsBalanced == nil {
		m.btrfsBalanced = map[string]time.Time{}
	}
	m.btrfsBalanced[name] = m.now()
	m.mu.Unlock()
	if _, err := m.runner.Run(ctx, "", "btrfs", balanceArgs(profile, m.MountPoint(name))...); err != nil {
		return err
	}
	m.setBtrfsProgress(name, VolumeReshaping)
	return nil
}

// saveLayout writes profile and number of disks of a Btrfs volume.
func (m *Manager) saveLayout(name, profile string, devices int) error {
	volumes := m.configured()
	for i := range volumes {
		if volumes[i].Name == name {
			volumes[i].Profile, volumes[i].Devices, volumes[i].Level = profile, devices, profile
		}
	}
	return m.saveVolumes(volumes)
}

func (m *Manager) btrfsState(name string) btrfsProgress {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.btrfsProgress[name]
}

// FilesystemOf names the file system of a configured volume, "" if unknown.
func (m *Manager) FilesystemOf(name string) string {
	volume, _ := m.find(name)
	return volume.Filesystem
}

// removedMember finds, after a member left its Btrfs volume, the disk and
// partition it was on by the ID of the partition. It reports false when
// that partition is gone, still carries the volume, or (encrypted) is no
// longer the LUKS container that was removed.
func (m *Manager) removedMember(ctx context.Context, partUUID, filesystemUUID, luksUUID string) (blockDevice, blockDevice, bool) {
	if partUUID == "" {
		return blockDevice{}, blockDevice{}, false
	}
	devices, err := m.blockDevices(ctx)
	if err != nil {
		return blockDevice{}, blockDevice{}, false
	}
	for _, disk := range devices {
		for _, part := range disk.partitions() {
			if part.PartUUID != partUUID {
				continue
			}
			still := false
			part.walk(func(node blockDevice) {
				if node.UUID == filesystemUUID && node.FSType == "btrfs" {
					still = true
				}
			})
			if still || (luksUUID != "" && part.UUID != luksUUID) || (luksUUID == "" && part.FSType != "") {
				return blockDevice{}, blockDevice{}, false
			}
			return disk, part, true
		}
	}
	return blockDevice{}, blockDevice{}, false
}
