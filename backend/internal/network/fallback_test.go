package network

import (
	"context"
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// refusedAtStart is a NAS whose stored topology names a port this machine
// no longer has (board or card swapped): Load refuses it and the image's
// own DHCP carries the NAS.
func refusedAtStart(t *testing.T) (*Manager, *fakeRunner, Config) {
	t.Helper()
	m, runner := newTestManager(t)
	m.portWait = 0
	stored := exampleTopology()
	stored.Networks[0].Parent = "enp9s0"
	if err := m.store.WriteJSON(topologyFile, stored); err != nil {
		t.Fatal(err)
	}
	if err := m.Load(context.Background()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Load: %v", err)
	}
	if len(files(t, m)) != 0 || m.Status(context.Background()).NotApplied == "" {
		t.Fatalf("a refused configuration left files: %v", files(t, m))
	}
	return m, runner, stored
}

// onImageDefaults checks that the NAS runs on the image's DHCP again, says
// so, and still has the stored configuration.
func onImageDefaults(t *testing.T, m *Manager, stored Config) {
	t.Helper()
	if got := files(t, m); len(got) != 0 {
		t.Errorf("the refused configuration was put in place: %v", slices.Sorted(maps.Keys(got)))
	}
	status := m.Status(context.Background())
	if status.Pending != nil || status.NotApplied == "" {
		t.Errorf("status: pending %v, not applied %q", status.Pending, status.NotApplied)
	}
	var kept Config
	if err := m.store.ReadJSON(topologyFile, &kept); err != nil || !reflect.DeepEqual(kept.Networks, stored.Networks) {
		t.Errorf("stored topology: %+v, %v", kept, err)
	}
}

func TestRollbackFromARefusedConfigurationGoesToTheImageDefaults(t *testing.T) {
	ctx := context.Background()
	t.Run("trial runs out", func(t *testing.T) {
		m, _, stored := refusedAtStart(t)
		m.trial = 20 * time.Millisecond
		if err := m.Change(ctx, exampleTopology()); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(2 * time.Second)
		for m.PendingSeconds() > 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		onImageDefaults(t, m, stored)
	})
	t.Run("taken back", func(t *testing.T) {
		m, runner, stored := refusedAtStart(t)
		if err := m.Change(ctx, exampleTopology()); err != nil {
			t.Fatal(err)
		}
		if status := m.Status(ctx); status.NotApplied != "" || len(files(t, m)) == 0 {
			t.Fatalf("on trial: %q", status.NotApplied)
		}
		// The first attempt fails; the retry goes to the same place.
		runner.fail = "networkctl reload"
		if err := m.Revert(ctx); err == nil {
			t.Fatal("failed rollback not reported")
		}
		runner.fail = ""
		if err := m.Revert(ctx); err != nil {
			t.Fatal(err)
		}
		onImageDefaults(t, m, stored)
	})
	t.Run("change not applicable", func(t *testing.T) {
		m, runner, stored := refusedAtStart(t)
		runner.fail = "networkctl reconfigure"
		if err := m.Change(ctx, exampleTopology()); err == nil {
			t.Fatal("failure ignored")
		}
		runner.fail = ""
		if err := m.Revert(ctx); err != nil && !errors.Is(err, ErrNoPending) {
			t.Fatal(err)
		}
		onImageDefaults(t, m, stored)
	})
}

// A new name does not put the refused configuration in place: only the name
// is set and stored.
func TestHostnameLeavesARefusedConfigurationAlone(t *testing.T) {
	m, runner, stored := refusedAtStart(t)
	runner.commands = nil
	if err := m.SetHostname(context.Background(), "keller"); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(runner.commands, func(c string) bool { return strings.HasPrefix(c, "networkctl") }) || !slices.Contains(runner.commands, "hostnamectl hostname keller") {
		t.Errorf("commands: %v", runner.commands)
	}
	onImageDefaults(t, m, stored)
	var kept Config
	if err := m.store.ReadJSON(topologyFile, &kept); err != nil || kept.Hostname != "keller" || m.Status(context.Background()).Config.Hostname != "keller" {
		t.Errorf("name not stored: %q, %v", kept.Hostname, err)
	}
}

// Once a new configuration is confirmed the note is gone for good, and the
// way back of the local recovery is one this machine can use.
func TestConfirmReplacesARefusedConfiguration(t *testing.T) {
	m, _, _ := refusedAtStart(t)
	ctx := context.Background()
	if err := m.Change(ctx, exampleTopology()); err != nil {
		t.Fatal(err)
	}
	if err := m.ConfirmFrom(ctx, &net.TCPAddr{IP: net.ParseIP("192.168.1.20"), Port: 443}); err != nil {
		t.Fatal(err)
	}
	if status := m.Status(ctx); status.NotApplied != "" || status.Config.Networks[0].Parent != "enp1s0" {
		t.Fatalf("after confirming: %+v", status)
	}
	// From now on a trial goes back to the confirmed configuration.
	next := exampleTopology()
	next.Networks[0].Address = "192.168.1.30/24"
	if err := m.Change(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err := m.Revert(ctx); err != nil {
		t.Fatal(err)
	}
	if got := files(t, m)[prefix+"br0.network"]; !strings.Contains(got, "Address=192.168.1.20/24") {
		t.Fatalf("rollback after confirming: %q", got)
	}
	recovery := NewManager(m.store)
	recovery.dir, recovery.sys, recovery.runner = m.dir, m.sys, m.runner
	if err := recovery.Recover(ctx, ""); err != nil {
		t.Fatalf("previous state not recoverable: %v", err)
	}
	if got := files(t, recovery); len(got) != 0 {
		t.Fatalf("recovered: %v", got)
	}
	if _, err := os.Stat(filepath.Join(m.store.Dir(), topologyFile)); !os.IsNotExist(err) {
		t.Fatalf("topology still there: %v", err)
	}
}

// The local recovery checks the previous configuration against the machine
// before it touches anything.
func TestRecoverRefusesAConfigurationOfAnotherMachine(t *testing.T) {
	m, runner := newTestManager(t)
	gone := exampleTopology()
	gone.Networks[0].Parent = "enp9s0"
	if err := m.store.WriteJSON(lastGoodFile, gone); err != nil {
		t.Fatal(err)
	}
	if err := m.Recover(context.Background(), ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Recover: %v", err)
	}
	if len(files(t, m)) != 0 || len(runner.commands) != 0 {
		t.Fatalf("touched: %v %v", files(t, m), runner.commands)
	}
}

// titand starts again while a change is on trial (an update, a crash): the
// stored state does not bring the trial's files down by itself.
func TestRestartDuringATrialEndsIt(t *testing.T) {
	ctx := context.Background()
	restart := func(m *Manager) *Manager {
		again := NewManager(m.store)
		again.dir, again.sys, again.runner, again.portWait = m.dir, m.sys, m.runner, 0
		return again
	}
	t.Run("stored configuration refused", func(t *testing.T) {
		m, runner, stored := refusedAtStart(t)
		if err := m.Change(ctx, exampleTopology()); err != nil {
			t.Fatal(err)
		}
		defer m.timer.Stop()
		again := restart(m)
		runner.fail, runner.commands = "networkctl reload", nil
		if err := again.Load(ctx); !errors.Is(err, ErrInvalid) {
			t.Fatalf("Load: %v", err)
		}
		runner.fail, runner.commands = "", nil
		again = restart(m) // the first try failed: the next start tries again
		if err := again.Load(ctx); !errors.Is(err, ErrInvalid) {
			t.Fatalf("Load: %v", err)
		}
		onImageDefaults(t, again, stored)
		if !slices.Contains(runner.commands, "networkctl reload") {
			t.Errorf("networkd not told: %v", runner.commands)
		}
		// The trial is over: later starts have nothing to clear away.
		runner.commands = nil
		if err := restart(m).Load(ctx); !errors.Is(err, ErrInvalid) || slices.Contains(runner.commands, "networkctl reload") {
			t.Errorf("next start: %v, %v", err, runner.commands)
		}
	})
	t.Run("nothing stored", func(t *testing.T) {
		m, _ := newTestManager(t)
		if err := m.Load(ctx); err != nil {
			t.Fatal(err)
		}
		if err := m.Change(ctx, exampleTopology()); err != nil {
			t.Fatal(err)
		}
		defer m.timer.Stop()
		again := restart(m)
		if err := again.Load(ctx); err != nil {
			t.Fatal(err)
		}
		if got := files(t, again); len(got) != 0 {
			t.Errorf("trial left: %v", slices.Sorted(maps.Keys(got)))
		}
	})
}

// A confirmed configuration in use is left alone when a port disappears
// later (one of a bond, a USB adapter) and titand starts again: what still
// works must not be taken down.
func TestRestartKeepsAConfirmedConfiguration(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	if err := m.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Change(ctx, exampleTopology()); err != nil {
		t.Fatal(err)
	}
	if err := m.ConfirmFrom(ctx, &net.TCPAddr{IP: net.ParseIP("192.168.1.20"), Port: 443}); err != nil {
		t.Fatal(err)
	}
	before := files(t, m)
	if err := os.RemoveAll(filepath.Join(m.sys, "class/net/enp1s0")); err != nil {
		t.Fatal(err)
	}
	again := NewManager(m.store)
	again.dir, again.sys, again.runner, again.portWait = m.dir, m.sys, m.runner, 0
	if err := again.Load(ctx); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Load: %v", err)
	}
	if got := files(t, again); !maps.Equal(got, before) {
		t.Errorf("files changed: %v", slices.Sorted(maps.Keys(got)))
	}
	// A trial goes back to exactly that, not to the image's DHCP.
	next := exampleTopology()
	next.Networks[0].Parent = "enp2s0"
	next.Networks = next.Networks[:1]
	if err := again.Change(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err := again.Revert(ctx); err != nil {
		t.Fatal(err)
	}
	if got := files(t, again); got[prefix+"br0.network"] != before[prefix+"br0.network"] || got[prefix+"enp1s0.network"] != before[prefix+"enp1s0.network"] {
		t.Errorf("after the rollback: %v", slices.Sorted(maps.Keys(got)))
	}
}
