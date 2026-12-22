package network

import (
	"context"
	"errors"
	"testing"
)

// The check of titand (cmd/titand), with workloads on a named network and
// on br0.
func protect(m *Manager) {
	m.CheckChange = func(before, after Config, repair bool) error {
		refs := map[string]bool{exampleTopology().Networks[0].ID: true}
		if repair {
			return KeepAttachments(after, refs, true)
		}
		return ProtectAttachments(before, after, refs, true)
	}
}

// After the port of the stored configuration is gone, the web UI can put
// the networks of VMs and containers on a port that is there; the networks
// themselves have to stay.
func TestRepairWithAttachedWorkloads(t *testing.T) {
	ctx := context.Background()
	m, _, _ := refusedAtStart(t)
	protect(m)
	gone := exampleTopology()
	gone.Networks = gone.Networks[1:]
	gone.Networks[0].Management, gone.Networks[0].IPv4, gone.Networks[0].Address = true, "static", "192.168.1.20/24"
	if err := KeepAttachments(gone, map[string]bool{exampleTopology().Networks[0].ID: true}, false); !errors.Is(err, ErrInvalid) {
		t.Errorf("network of a VM removed: %v", err)
	}
	gone.Networks[0].Bridge = false
	if err := KeepAttachments(gone, nil, true); !errors.Is(err, ErrInvalid) {
		t.Errorf("br0 of a VM removed: %v", err)
	}
	flat := exampleTopology()
	flat.Networks[0].Bridge = false
	if err := KeepAttachments(flat, map[string]bool{flat.Networks[0].ID: true}, false); !errors.Is(err, ErrInvalid) {
		t.Errorf("bridge of a VM removed: %v", err)
	}
	if err := KeepAttachments(Config{DHCP: true, Ports: []string{"enp1s0"}}, nil, true); !errors.Is(err, ErrInvalid) {
		t.Errorf("plain port instead of br0: %v", err)
	}
	if err := m.Change(ctx, exampleTopology()); err != nil {
		t.Fatalf("repair refused: %v", err)
	}
}

// With a configuration in use the connection stays protected.
func TestAttachedWorkloadsKeepTheirConnection(t *testing.T) {
	m, _ := newTestManager(t)
	if err := m.store.WriteJSON(topologyFile, exampleTopology()); err != nil {
		t.Fatal(err)
	}
	if err := m.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	protect(m)
	moved := exampleTopology()
	moved.Networks[0].Parent = "enp2s0"
	if err := m.Change(context.Background(), moved); !errors.Is(err, ErrInvalid) {
		t.Fatalf("network in use moved: %v", err)
	}
}
