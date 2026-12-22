package storage

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type btrfsProgress struct {
	State  string
	Sync   *Sync
	Errors uint64
	// Missing is the number of devices the mounted filesystem misses, or
	// knows and does not use (btrfsUnused).
	Missing int
	// Mixed is set when part of the volume has fewer copies than its
	// profile; profiled when that is known and nothing has happened since.
	Mixed, profiled bool
	// scrubbed is when the last scrub began ("Scrub started"), if that one
	// has reached its end; empty when it was stopped, still runs or never ran.
	scrubbed string
	// canceled is set when the last replacement did not reach its end.
	canceled bool
}

// btrfsUnused counts the disks a mounted file system knows but does not
// write to. A disk that comes back while the volume is mounted without it is
// listed by `btrfs filesystem show` like any other; the kernel only uses it
// again after the next mount, and a balance cannot make copies before.
func (m *Manager) btrfsUnused(uuid string) int {
	if m.sysBtrfs == "" || uuid == "" {
		return 0
	}
	dir := filepath.Join(m.sysBtrfs, uuid, "devinfo")
	entries, _ := os.ReadDir(dir) // kernels without it: nothing is known
	unused := 0
	for _, entry := range entries {
		device := filepath.Join(dir, entry.Name())
		if readSysfs(filepath.Join(device, "writeable")) == "0" && readSysfs(filepath.Join(device, "replace_target")) != "1" {
			unused++
		}
	}
	return unused
}

var btrfsPercent = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)% done`)
var btrfsRunning = regexp.MustCompile(`(?mi)^status:\s*running`)
var btrfsFinished = regexp.MustCompile(`(?mi)^status:\s*finished`)
var btrfsScrubStart = regexp.MustCompile(`(?mi)^scrub started:\s*(\S.*?)\s*$`)
var btrfsCanceled = regexp.MustCompile(`(?m)^Started on .*, canceled on `)
var btrfsSuspended = regexp.MustCompile(`(?m)^Started on .*, suspended on `)
var btrfsErrors = regexp.MustCompile(`uncorrectable_errors:\s*(\d+)`)

func parseBtrfsProgress(scrub, replace string) btrfsProgress {
	var result btrfsProgress
	if match := btrfsErrors.FindStringSubmatch(scrub); match != nil {
		result.Errors, _ = strconv.ParseUint(match[1], 10, 64)
	}
	if match := btrfsScrubStart.FindStringSubmatch(scrub); match != nil && btrfsFinished.MatchString(scrub) {
		result.scrubbed = match[1]
	}
	if btrfsRunning.MatchString(scrub) || strings.Contains(scrub, "running for") {
		result.State = VolumeChecking
		result.Sync = &Sync{RemainingSeconds: -1}
	}
	result.canceled = btrfsCanceled.MatchString(replace)
	if match := btrfsPercent.FindStringSubmatch(replace); match != nil {
		percent, _ := strconv.ParseFloat(match[1], 64)
		result.State = VolumeRebuilding
		result.Sync = &Sync{Percent: min(100, percent), RemainingSeconds: -1}
	}
	return result
}

// How often refreshBtrfs asks btrfs: often while something is going on
// (scrub, replace, balance, a missing device), else rarely. Four commands
// per volume every five seconds cost more than an idle NAS should spend
// (owner decision 7.11.2026).
const (
	btrfsBusyInterval = 5 * time.Second
	btrfsIdleInterval = 30 * time.Second
)

// btrfsDue reports whether refreshBtrfs should ask btrfs now: something
// runs or is missing on a volume, a Btrfs volume was mounted since the
// last look, or the idle interval has passed. Called with actions held.
func (m *Manager) btrfsDue(mounted []string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.btrfsProbed.IsZero() || m.now().Sub(m.btrfsProbed) >= btrfsIdleInterval {
		return true
	}
	if len(mounted) != len(m.btrfsProgress) {
		return true
	}
	for _, name := range mounted {
		state, ok := m.btrfsProgress[name]
		if !ok || state.State != "" || state.Missing > 0 {
			return true
		}
	}
	return false
}

var btrfsMemberPath = regexp.MustCompile(`(?m)^\s*devid\s+\d+\s.*\spath\s+(/dev/\S+)`)

// announceMembers has udev look at the disks of a volume again once a
// replacement or balance has ended. The kernel writes the superblock of a new
// member after udev last looked at the partition and tells nobody: lsblk went
// on showing it without a file system, the volume stayed "degraded" and the
// disk did not count as its member until the next start (seen in a VM).
func (m *Manager) announceMembers(ctx context.Context, show string) {
	args := []string{"trigger", "--action=change"}
	for _, match := range btrfsMemberPath.FindAllStringSubmatch(show, -1) {
		args = append(args, match[1])
	}
	if len(args) == 2 {
		return // without a device it would be every device of the NAS
	}
	if _, err := m.runner.Run(ctx, "", "udevadm", args...); err != nil {
		slog.Warn("udev not told about the disks of a Btrfs volume", "err", err)
	}
}

// These commands read kernel progress/status records, never file contents.
// The caller (Run) comes every btrfsBusyInterval; btrfsDue decides.
func (m *Manager) refreshBtrfs(ctx context.Context) {
	if m.ReadOnly || !m.actions.TryLock() {
		return
	}
	defer m.actions.Unlock()
	m.refreshBtrfsHeld(ctx)
}

// refreshBtrfsHeld is refreshBtrfs for who holds actions.
func (m *Manager) refreshBtrfsHeld(ctx context.Context) {
	m.passOutdatedNews()
	mounts := m.readMounts() // once per round, not once per volume
	var mounted []string
	volumes := m.configured()
	for _, volume := range volumes {
		if volume.Filesystem == "btrfs" && mounts[m.MountPoint(volume.Name)] {
			mounted = append(mounted, volume.Name)
		}
	}
	if !m.btrfsDue(mounted) {
		return
	}
	states := map[string]btrfsProgress{}
	unsure := map[string]bool{} // which disks are in use was not read
	shown, replaced := map[string]string{}, map[string]string{}
	if m.outdatedUnsaved {
		m.outdatedUnsaved = m.saveVolumes(m.configured()) != nil
	}
	for _, volume := range volumes {
		if !slices.Contains(mounted, volume.Name) {
			continue
		}
		probe, cancel := context.WithTimeout(ctx, 3*time.Second)
		scrub, scrubErr := m.runner.Run(probe, "", "btrfs", "scrub", "status", "-R", m.MountPoint(volume.Name))
		replace, replaceErr := m.runner.Run(probe, "", "btrfs", "replace", "status", "-1", m.MountPoint(volume.Name))
		show, showErr := m.runner.Run(probe, "", "btrfs", "filesystem", "show", "--raw", m.MountPoint(volume.Name))
		balance, balanceErr := m.runner.Run(probe, "", "btrfs", "balance", "status", m.MountPoint(volume.Name))
		cancel()
		state := parseBtrfsProgress(scrub, replace)
		if running, percent := parseBtrfsBalance(balance); running {
			state.State, state.Sync = VolumeReshaping, &Sync{Percent: percent, RemainingSeconds: -1}
		}
		m.mu.RLock()
		previous := m.btrfsProgress[volume.Name]
		m.mu.RUnlock()
		state.Missing = btrfsMissing(show)
		if showErr != nil {
			state.Missing = previous.Missing // unknown: keep what was seen
			unsure[volume.Name] = true
		}
		state.Missing = max(state.Missing, m.btrfsUnused(volume.FilesystemUUID))
		// An observation failure must not let the standby worker treat a
		// previously busy mirror as idle.
		if state.State == "" && (scrubErr != nil && previous.State == VolumeChecking || replaceErr != nil && previous.State == VolumeRebuilding || balanceErr != nil && previous.State == VolumeReshaping) {
			state = previous
		}
		if previous.State == VolumeRebuilding && state.State == "" && state.canceled && !m.btrfsReplacing[volume.Name] {
			// Taken up again by the kernel after a restart: nobody waits for it.
			m.replaceFailed(volume.Name, errors.New("canceled by Btrfs, see the kernel log"))
		}
		if (previous.State == VolumeRebuilding || previous.State == VolumeReshaping) && state.State == "" && showErr == nil {
			m.announceMembers(ctx, show)
		}
		state.Mixed, state.profiled = previous.Mixed, previous.profiled
		switch layout := btrfsLayouts[btrfsProfile(volume)]; {
		case layout.copies < 2:
			state.Mixed = false
		case state.State != "" || state.Missing > 0:
			// Both change the chunks: look at them again afterwards.
			state.profiled = false
		case !state.profiled || state.Mixed:
			df, err := m.runner.Run(ctx, "", "btrfs", "filesystem", "df", m.MountPoint(volume.Name))
			if err != nil {
				slog.Warn("Btrfs profiles not read", "name", volume.Name, "err", err)
			} else if _, fewer, known := btrfsOtherChunks(df, layout); known {
				state.Mixed, state.profiled = fewer, true
			}
		}
		states[volume.Name], shown[volume.Name], replaced[volume.Name] = state, show, replace
	}
	m.mu.Lock()
	m.btrfsProgress = states
	m.btrfsProbed = m.now()
	for name, state := range states {
		if state.Missing > 0 || state.State == VolumeRebuilding {
			delete(m.btrfsBalanced, name) // a new disk: its copies are to be made at once
		}
	}
	m.mu.Unlock()
	for _, volume := range volumes {
		if state, ok := states[volume.Name]; ok && state.Mixed && state.State == "" && state.Missing == 0 {
			m.restoreBtrfsCopies(ctx, volume)
		}
	}
	for _, volume := range volumes {
		if state, ok := states[volume.Name]; ok && !unsure[volume.Name] && (state.profiled || state.State != "" || state.Missing > 0) {
			if state.State == "" && state.Missing == 0 {
				if !state.Mixed { // else a balance still makes copies on the new disk
					volume = m.endRebuild(ctx, volume, shown[volume.Name], replaced[volume.Name])
				}
				volume = m.forgetRebuilt(ctx, volume, shown[volume.Name])
			}
			m.renewOutdated(ctx, volume, state)
		}
	}
}
