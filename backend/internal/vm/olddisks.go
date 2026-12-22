package vm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
)

// ErrOldDisks: a disk of the NAS came back with old copies, and VM disks
// have no checksums to tell the old copy from the new one
// (storage.MayHoldOldVMs). A guest that runs on a mixture damages it for
// good, so TitanOS starts such a VM only when a person asks for it and has
// seen the warning (ByPerson).
var ErrOldDisks = errors.New("vm: a disk of the volume came back with old data, the VM's disks may be out of date; check them or restore them from a backup")

// ErrRebuildPending: the returned disk is cleared at the next start of the
// NAS. Until then not even a person may start the VM: what it writes could
// be mixed with the old copy and spread to the disks that stay.
var ErrRebuildPending = fmt.Errorf("vm: a returned disk of the volume is rebuilt at the next start of the NAS, until then the VM stays off: %w", ErrOldDisks)

type personKey struct{}

// ByPerson marks what a person does right now; accepted is whether they have
// confirmed the warning about ErrOldDisks. Without it a start counts as one
// TitanOS makes by itself.
func ByPerson(ctx context.Context, accepted bool) context.Context {
	return context.WithValue(ctx, personKey{}, accepted)
}

// AcceptedOldDisks reports whether a person has confirmed the warning.
func AcceptedOldDisks(ctx context.Context) bool {
	accepted, _ := ctx.Value(personKey{}).(bool)
	return accepted
}

// mayBeOld reports whether a disk of a VM can be out of date. The firmware
// settings and the TPM lie in the folder of the VM, without checksums too.
func (m *Manager) mayBeOld(vm VM) bool {
	return m.OldDisks != nil && slices.ContainsFunc(m.usedVolumes(vm), m.OldDisks)
}

// usedVolumes are the volumes a VM reads or writes, also through images it
// uses directly.
func (m *Manager) usedVolumes(vm VM) []string {
	volumes := vm.volumes()
	for _, disk := range vm.Disks {
		if volume, ok := m.volumeOf(disk.Path); disk.Path != "" && ok {
			volumes = append(volumes, volume)
		}
	}
	return volumes
}

// RunningOn returns the names of the VMs that are on and use a volume.
func (m *Manager) RunningOn(volume string) []string {
	m.mu.Lock()
	all := slices.Collect(maps.Values(m.vms))
	m.mu.Unlock()
	var names []string
	for _, vm := range all {
		if m.pid(vm.Name) != 0 && slices.Contains(m.usedVolumes(vm), volume) {
			names = append(names, vm.Label())
		}
	}
	slices.Sort(names)
	return names
}

// checkOldDisks refuses to start a VM whose disks can be out of date.
func (m *Manager) checkOldDisks(ctx context.Context, vm VM) error {
	if m.RebuildAsked != nil && slices.ContainsFunc(m.usedVolumes(vm), m.RebuildAsked) {
		return ErrRebuildPending
	}
	if AcceptedOldDisks(ctx) || !m.mayBeOld(vm) {
		return nil
	}
	return ErrOldDisks
}

// noteNotStarted remembers a VM TitanOS would have started; the loop tells
// of all of them at once.
func (m *Manager) noteNotStarted(vm VM) {
	slog.Warn("VM not started: its disks may be out of date since a disk of the volume came back", "vm", vm.Name)
	m.mu.Lock()
	defer m.mu.Unlock()
	if label := vm.Label(); !slices.Contains(m.notStarted, label) {
		m.notStarted = append(m.notStarted, label)
	}
}

func (m *Manager) tellNotStarted() {
	m.mu.Lock()
	names := m.notStarted
	m.notStarted = nil
	m.mu.Unlock()
	if len(names) > 0 {
		slices.Sort(names)
		m.notify("warning", "vm_old_disks", strings.Join(names, ", "))
	}
}
