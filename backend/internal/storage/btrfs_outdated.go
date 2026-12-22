package storage

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A disk that was away while its volume was written to comes back with old
// copies. Btrfs uses it again from the next mount on; it knows old blocks by
// checksum and generation, but renews them only when they are read. A scrub
// reads everything once. Files without checksums (NOCOW: VM disks) stay as
// they are, no check can tell which of their copies is the old one.

var (
	btrfsGeneration = regexp.MustCompile(`(?m)^generation\s+(\d+)\s*$`)
	btrfsDevID      = regexp.MustCompile(`(?m)^dev_item\.devid\s+(\d+)\s*$`)
)

// noteOutdated records, right before a mount, which members missed writes:
// every commit writes its generation to the superblock of each disk in use,
// so one with an older generation was away. It must be before the mount,
// which makes them equal, and in the configuration, because the scrub may
// not finish in this run. A disk that was gone while the volume was not
// mounted, and any normal restart, leave the generations equal.
func (m *Manager) noteOutdated(ctx context.Context, volume VolumeConfig) {
	if volume.Filesystem != "btrfs" || btrfsLayouts[btrfsProfile(volume)].copies < 2 {
		return
	}
	delete(m.btrfsScrubs, volume.Name) // a check does not outlive its mount
	if current, ok := m.find(volume.Name); ok {
		volume = current // a mount that failed may have noted it already
	}
	devices, err := m.blockDevices(ctx)
	if err != nil {
		slog.Warn("Btrfs members not compared before mounting", "name", volume.Name, "err", err)
		return
	}
	generations, labels := map[string]uint64{}, map[string]string{}
	newest := uint64(0)
	for _, part := range btrfsParts(devices, volume.FilesystemUUID) {
		super, err := m.runner.Run(ctx, "", "btrfs", "inspect-internal", "dump-super", part.KName)
		generation, id := btrfsGeneration.FindStringSubmatch(super), btrfsDevID.FindStringSubmatch(super)
		if err != nil || generation == nil || id == nil {
			slog.Warn("generation of a Btrfs member not read", "name", volume.Name, "device", part.KName, "err", err)
			continue
		}
		// A replaced disk that was not wiped has the ID of its successor.
		n, _ := strconv.ParseUint(generation[1], 10, 64)
		if n >= generations[id[1]] {
			generations[id[1]], labels[id[1]] = n, diskLabel(devices, part)
		}
		newest = max(newest, n)
	}
	var outdated []string
	for id, n := range generations {
		if n < newest && !slices.Contains(volume.Outdated, id) {
			outdated = append(outdated, id)
		}
	}
	if len(outdated) == 0 {
		return
	}
	slices.Sort(outdated)
	for _, id := range outdated {
		slog.Warn("a disk of a Btrfs volume is back with old data, a check will renew it", "name", volume.Name, "disk", labels[id], "devid", id, "generation", generations[id], "newest", newest)
	}
	m.setOutdated(volume.Name, append(slices.Clone(volume.Outdated), outdated...))
	m.tellOutdated(volume.Name, OutdatedFound)
}

// diskLabel names the disk a member is on so that a person can find it.
func diskLabel(devices []blockDevice, part blockDevice) string {
	for _, disk := range devices {
		label := ""
		disk.walk(func(node blockDevice) {
			if node.KName == part.KName {
				label = strings.Join(strings.Fields(disk.KName+" "+disk.Model+" "+disk.Serial), " ")
			}
		})
		if label != "" {
			return label
		}
	}
	return part.KName
}

// What is told about outdated copies.
const (
	OutdatedFound   = "found"   // a disk is back with old copies
	OutdatedRenewed = "renewed" // the check has renewed them
	OutdatedErrors  = "errors"  // the check is done, but not all could be corrected
)

// OnOutdated sets who is told about outdated copies. The first mount can be
// before that: what there is to tell waits for it.
func (m *Manager) OnOutdated(tell func(volume, what string)) {
	m.mu.Lock()
	m.onOutdated = tell
	m.mu.Unlock()
}

// tellOutdated tells it now, or with the next look once somebody listens.
// Called with actions held.
func (m *Manager) tellOutdated(volume, what string) {
	m.outdatedNews = append(m.outdatedNews, [2]string{volume, what})
	m.passOutdatedNews()
}

func (m *Manager) passOutdatedNews() {
	m.mu.RLock()
	tell := m.onOutdated
	m.mu.RUnlock()
	if tell == nil {
		return
	}
	for _, news := range m.outdatedNews {
		tell(news[0], news[1])
	}
	m.outdatedNews = nil
}

// setOutdated saves the members with old copies. If the stick cannot be
// written, it holds at least until titand restarts. Called with actions held.
func (m *Manager) setOutdated(name string, ids []string) {
	err := m.updateVolume(name, func(v *VolumeConfig) { v.Outdated = ids })
	if err == nil {
		return
	}
	slog.Error("outdated Btrfs members not saved", "name", name, "err", err)
	volumes := m.configured()
	for i := range volumes {
		if volumes[i].Name == name {
			volumes[i].Outdated = ids
		}
	}
	m.mu.Lock()
	m.volumes = volumes
	m.mu.Unlock()
}

// btrfsScrub is a scrub that renews outdated copies: when it was started
// here or first seen, and what the status said of the one before it.
type btrfsScrub struct {
	at     time.Time
	before string
}

// renewOutdated looks after a volume with outdated members, after its state
// was read: it starts one scrub once every disk is in use and nothing else
// runs, and forgets the members when that scrub has reached its end. One
// that was stopped or broke off is started again after btrfsRestoreRetry or
// with the next start of titand. Called with actions held.
func (m *Manager) renewOutdated(ctx context.Context, volume VolumeConfig, state btrfsProgress) {
	if len(volume.Outdated) == 0 {
		delete(m.btrfsScrubs, volume.Name)
		return
	}
	scrub, known := m.btrfsScrubs[volume.Name]
	switch {
	case state.Missing > 0:
		// A scrub also "finishes" with a disk that does not answer.
		delete(m.btrfsScrubs, volume.Name)
		return
	case state.State == VolumeChecking:
		if !known { // started by hand, or before titand restarted
			m.rememberScrub(volume.Name, "")
		}
		return
	case state.State != "":
		return
	case known && state.scrubbed != "" && state.scrubbed != scrub.before:
		slog.Info("outdated copies of a Btrfs volume renewed", "name", volume.Name, "uncorrectable", state.Errors)
		m.setOutdated(volume.Name, nil)
		delete(m.btrfsScrubs, volume.Name)
		what := OutdatedRenewed
		if state.Errors > 0 {
			what = OutdatedErrors
		}
		m.tellOutdated(volume.Name, what)
		return
	case known && m.now().Sub(scrub.at) < btrfsRestoreRetry:
		return
	case m.GrowthPending() || m.Reshaping():
		return // also when the balance for missing copies just started
	}
	slog.Info("checking a Btrfs volume to renew outdated copies", "name", volume.Name)
	m.rememberScrub(volume.Name, state.scrubbed)
	if err := m.checkBtrfs(ctx, volume, true); err != nil {
		slog.Warn("check of a Btrfs volume with outdated copies not started", "name", volume.Name, "err", err)
	}
}

func (m *Manager) rememberScrub(name, before string) {
	if m.btrfsScrubs == nil {
		m.btrfsScrubs = map[string]btrfsScrub{}
	}
	m.btrfsScrubs[name] = btrfsScrub{at: m.now(), before: before}
}
