package vm

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// Not even a person starts a VM on a volume whose disk is about to be
// cleared, and the order needs to know which ones are on.
func TestNoVMStartsWhileARebuildWaits(t *testing.T) {
	m, _, _ := oldDisksFixture(t)
	waits := false
	m.RebuildAsked = func(volume string) bool { return waits && volume == "fast" }
	person := ByPerson(context.Background(), true)
	m.put(t, VM{Name: "on", Volume: "fast"})
	m.put(t, VM{Name: "off", Disks: []Disk{{File: "d.qcow2", Volume: "fast"}}})
	m.put(t, VM{Name: "other"})
	if err := m.Start(person, "on", oldMounted); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(person, "other", oldMounted); err != nil {
		t.Fatal(err)
	}
	if on := m.RunningOn("fast"); !slices.Equal(on, []string{"on"}) {
		t.Fatal(on)
	}
	waits = true
	if err := m.Start(person, "off", oldMounted); !errors.Is(err, ErrRebuildPending) || !errors.Is(err, ErrOldDisks) {
		t.Fatal(err)
	}
}
