package storage

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// ReturnedDisk is a disk that came back with old copies (noteOutdated). The
// scrub renews files with checksums; VM disks (NOCOW) can stay old on it, so
// the note stays until the disk was rebuilt or a person has checked the VMs.
type ReturnedDisk struct {
	ID     string    `json:"id"` // Btrfs device ID
	Model  string    `json:"model"`
	Serial string    `json:"serial"`
	Found  time.Time `json:"found"`
	// Checked is when a person said the VMs are in order. The old copies may
	// still be on the disk: if another one comes back, both matter.
	Checked *time.Time `json:"checked,omitempty"`
	// PartUUID is the partition of the disk, Others those of the other
	// members then: they tell what has been rebuilt since.
	PartUUID string   `json:"partUUID,omitempty"`
	Others   []string `json:"others,omitempty"`
}

var (
	// ErrOutdatedCopies refuses what copies data from any one disk: of files
	// without checksums that can be the old copy, and then the only one.
	ErrOutdatedCopies = errors.New("storage: a disk may hold outdated copies of VM disks; rebuild it or confirm that the VMs were checked first")
	// ErrReturnedChanged means the person has not seen all returned disks.
	ErrReturnedChanged = errors.New("storage: the returned disks have changed; look at the volume again")
)

func openReturned(v VolumeConfig) bool {
	return slices.ContainsFunc(v.Returned, func(d ReturnedDisk) bool { return d.Checked == nil })
}

func returnedView(v VolumeConfig) []ReturnedDisk {
	view := slices.Clone(v.Returned)
	for i := range view {
		view[i].PartUUID, view[i].Others = "", nil
	}
	return view
}

// MayHoldOldVMs reports whether VM disks on a volume can be old: no VM on it
// may start without a person.
func (m *Manager) MayHoldOldVMs(name string) bool {
	volume, ok := m.find(name)
	return ok && openReturned(volume)
}

// ConfirmReturned records that a person has checked or restored the VMs of a
// volume. seen are the disks they were shown (ID and Found): one that came
// back since is not confirmed unseen.
func (m *Manager) ConfirmReturned(name string, seen []ReturnedDisk) error {
	m.actions.Lock()
	defer m.actions.Unlock()
	if m.ReadOnly {
		return ErrReadOnly
	}
	volume, ok := m.find(name)
	if !ok {
		return ErrNotFound
	}
	if !openReturned(volume) {
		return ErrReturnedChanged
	}
	now := m.now().UTC().Truncate(time.Second)
	for i, disk := range volume.Returned {
		if disk.Checked != nil {
			continue
		}
		if !slices.ContainsFunc(seen, func(d ReturnedDisk) bool { return d.ID == disk.ID && d.Found.Equal(disk.Found) }) {
			return ErrReturnedChanged
		}
		volume.Returned[i].Checked = &now
	}
	return m.updateVolume(name, func(v *VolumeConfig) { v.Returned = volume.Returned })
}

// forgetRebuilt drops the returned disks that were rebuilt: another
// partition has their device ID now. show is `btrfs filesystem show` of the
// complete, idle volume. An open note is only dropped if the data for it can
// come from nowhere but disks that never were away; with a second returned
// disk, or another one replaced meanwhile, a person has to look. Called with
// actions held.
func (m *Manager) forgetRebuilt(ctx context.Context, volume VolumeConfig, show string) VolumeConfig {
	if len(volume.Returned) == 0 {
		return volume
	}
	devices, err := m.blockDevices(ctx)
	if err != nil {
		return volume
	}
	members := map[string]string{}
	for _, match := range btrfsDeviceLine.FindAllStringSubmatch(show, -1) {
		members[match[1]] = partUUIDOf(devices, strings.TrimSpace(match[3]))
	}
	var keep []ReturnedDisk
	open := false
	for _, disk := range volume.Returned {
		now, member := members[disk.ID]
		rebuilt := now != "" && disk.PartUUID != "" && now != disk.PartUUID
		if disk.Checked == nil {
			for id, part := range members {
				rebuilt = rebuilt && (id == disk.ID || part != "" && slices.Contains(disk.Others, part))
			}
			rebuilt = rebuilt && len(volume.Returned) == 1
			open = open || rebuilt
		} else if !member && len(members) > 0 {
			rebuilt = true // taken out since
		}
		if !rebuilt {
			keep = append(keep, disk)
			continue
		}
		slog.Info("a returned disk of a Btrfs volume was rebuilt or taken out", "name", volume.Name, "devid", disk.ID, "model", disk.Model, "serial", disk.Serial)
	}
	if len(keep) == len(volume.Returned) {
		return volume
	}
	m.saveOutdated(volume.Name, func(v *VolumeConfig) { v.Returned = keep })
	if open {
		m.tellOutdated(volume.Name, OutdatedRebuilt)
	}
	volume.Returned = keep
	return volume
}

// partUUIDOf returns the partition a device is or, for an opened LUKS
// device, lies on; empty when there is none.
func partUUIDOf(devices []blockDevice, name string) string {
	var search func(nodes []blockDevice, above string) (string, bool)
	search = func(nodes []blockDevice, above string) (string, bool) {
		for _, node := range nodes {
			part := above
			if node.PartUUID != "" {
				part = node.PartUUID
			}
			if node.KName == name || node.Name == name {
				return part, true
			}
			if found, ok := search(node.Children, part); ok {
				return found, true
			}
		}
		return "", false
	}
	part, _ := search(devices, "")
	return part
}
