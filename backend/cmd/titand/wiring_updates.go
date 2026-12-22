package main

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/app"
	"github.com/ra5on/TitanOS/backend/internal/logkeep"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	command "github.com/ra5on/TitanOS/backend/internal/run"
	"github.com/ra5on/TitanOS/backend/internal/shutdown"
	"github.com/ra5on/TitanOS/backend/internal/system"
	"github.com/ra5on/TitanOS/backend/internal/update"
	"github.com/ra5on/TitanOS/backend/internal/version"
	"github.com/ra5on/TitanOS/backend/internal/vm"
)

// wireUpdates wires power, the orderly shutdown and updates.
func (w *titand) wireUpdates() error {
	ctx := w.ctx
	w.power = system.SystemdPower{}
	if w.opts.dev {
		w.power = system.NoPower{}
	}
	// A shutdown after a power failure (UPS) is no planned one: the
	// healthcheck of IPv64 keeps watching then.
	w.upsPower = w.power
	// Planned shutdowns and restarts first pause the healthcheck of IPv64
	// (dynamic DNS, set further down), so that it raises no alarm.
	w.power = announcedPower{Power: w.power, before: func() {
		if w.beforePowerOff != nil {
			w.beforePowerOff()
		}
	}, seal: func() {
		// The guests have ended (package shutdown): last lines and the end
		// of this start go to the volume now, while it is surely mounted.
		ctx, cancel := context.WithTimeout(context.Background(), logkeep.FinalWait)
		defer cancel()
		if err := w.logs.Seal(ctx); err != nil {
			slog.Warn("end of this start not recorded; the next start reports an unclean end", "err", err)
		}
	}, rearm: w.logs.Rearm}
	// Planned restarts and shutdowns first end the VMs, LXC containers and
	// Docker apps, with time for each and visible in the web UI. The UPS
	// keeps the fast way of systemd (upsPower).
	w.ending = shutdown.New(shutdown.Workloads{
		VMs: func() []string { return slices.Collect(maps.Keys(w.machines.RunningNames())) },
		StopVM: func(ctx context.Context, name string) error {
			return w.machines.Action(ctx, name, "shutdown")
		},
		StartVM: func(ctx context.Context, name string) error {
			err := w.machines.Start(ctx, name, w.volumes.Mounted())
			if errors.Is(err, vm.ErrOldDisks) {
				return nil // stays off, the VM manager tells of it
			}
			return err
		},
		// Pulls the plug of a VM that did not shut down in time, as switching
		// the VM service off and locking a volume do.
		ForceVM: func(ctx context.Context, name string) error {
			if err := w.machines.Action(ctx, name, "poweroff"); err != nil && !errors.Is(err, vm.ErrNotRunning) {
				return err
			}
			return nil
		},
		LXC: func() []string { return slices.Collect(maps.Keys(w.systemContainers.RunningNames())) },
		StopLXC: func(ctx context.Context, name string) error {
			return w.systemContainers.Action(ctx, name, "stop", w.volumes.Mounted())
		},
		StartLXC: func(ctx context.Context, name string) error {
			return w.systemContainers.Start(ctx, name, w.volumes.Mounted())
		},
		Containers: w.containers.RunningContainers,
		StopDocker: func(ctx context.Context) error {
			w.holdOrderedApps(ctx)
			return w.containers.StopEngine(ctx)
		},
		StartDocker: func(ctx context.Context) error {
			// Going down was called off: everything as it was. The engine
			// first: the restart policies of the apps of the start order
			// can only be given back once it answers, and those apps do
			// not come up by themselves (their policy was set to "no").
			if err := w.containers.StartEngine(ctx); err != nil {
				return err
			}
			held := w.start.Held()
			if len(held) == 0 {
				return nil
			}
			policies := dockerPolicies(held)
			var err error
			for range 30 {
				if err = w.containers.RestorePolicies(ctx, policies); err == nil {
					break
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(2 * time.Second):
				}
			}
			if err != nil {
				slog.Error("start order: policies not given back after a cancelled shutdown", "err", err)
				return err
			}
			w.start.ClearHeld()
			// Only what ran before the shutdown began (N-102-22); the note
			// was read above, before it was cleared.
			for _, app := range w.start.Apps() {
				if err := w.containers.StartApp(ctx, app, policies); err != nil {
					slog.Warn("start order: app not started again after a cancelled shutdown", "app", app, "err", err)
				}
			}
			return nil
		},
		// The person's shutdown scripts, before the guests end (Tools ›
		// Scripts); w.userScripts is wired further down.
		Scripts: func(ctx context.Context, progress func(name, state string, err error)) {
			if w.userScripts != nil {
				w.userScripts.RunShutdown(ctx, progress)
			}
		},
	})
	// Nobody watches these: after the waiting time they go on by themselves.
	w.unattended = func(action, by string, run func() error) func() error {
		return func() error { return w.ending.Begin(action, by, true, run) }
	}

	// New versions go into the other slot of the stick and start on trial.
	w.slot = system.BootSlot()
	w.updates = update.NewManager(w.store, version.Version, w.slot)
	w.updates.Disabled = w.opts.dev || w.slot == ""
	// Debian's kernel or the newer one of trixie-backports (docs/KERNEL.md).
	w.updates.Variant = update.ReadVariant(update.VariantFile)
	// An encrypted volume waits for its password after the switch to a new
	// system: it must not make the boot check fail (and the update roll
	// back) just because nobody entered it within five minutes. It counts
	// as back, and so do plugins on it.
	w.updates.Mounted = func() []string { return append(w.volumes.Mounted(), w.volumes.WaitingForPassword(ctx)...) }
	// Going back to a system before encryption: it cannot open them, so
	// its boot check must not wait for them (see update.Pending.Volumes).
	w.updates.Encrypted = w.volumes.Encrypted
	w.updates.PluginsHealthy = func() bool {
		return w.extensions.Healthy() || slices.Contains(w.volumes.WaitingForPassword(ctx), w.extensions.Volume())
	}
	w.updates.PreparePlugins = func(ctx context.Context, version, variant, kernel, kernelPackage, baseVersion string, assets map[string]string, fetch func(context.Context, string, int64) ([]byte, error), download func(context.Context, string, string, string, int64) error) error {
		return w.extensions.PrepareUpdate(ctx, version, variant, kernel, kernelPackage, baseVersion, assets, w.volumes.Mounted(), fetch, download)
	}
	w.updates.ReplacePlugins, w.updates.DropPlugins = w.extensions.ReplacePrepared, w.extensions.DropPrepared
	w.updates.Reboot = w.unattended("reboot", "update", w.power.Reboot)
	if !w.opts.dev && w.slot != "" && w.base != "" {
		w.updates.Base, w.updates.Apps = w.base, app.New("/efi", w.slot)
		// Both at once: the check waits for the new titand. From a unit of
		// its own, which the restart of titand does not take down with it.
		w.updates.Restart = func() error {
			_, err := (command.Exec{}).Run(context.Background(), "", "systemd-run", "--no-block", "--collect", "--quiet",
				"--description=TitanOS restart for an app update", "systemctl", "restart", "titand.service", "titanos-app-check.service")
			return err
		}
	}
	w.updates.OnEvent = func(kind, subject string) {
		severity := notify.Info
		if kind == "update_failed" {
			severity = notify.Error
		}
		w.notifier.Notify(severity, kind, subject)
	}
	// Started by GRUB (legacy BIOS, 32-bit UEFI): its try count becomes
	// part of the entry names before anything looks at them.
	w.updates.ReconcileBootLoader()
	w.updates.Timezone = func() string { return w.settings.CurrentTimezone() }
	if err := w.updates.Load(); err != nil {
		slog.Warn("update settings not readable from /config", "err", err)
	}
	w.updates.Confirm()
	w.extensions.ChangeAllowed = func() bool {
		status := w.updates.Status()
		return !w.tailnet.Pending() && !w.mesh.Pending() && status.Pending == nil && status.Progress.Phase != "download" && status.Progress.Phase != "switch"
	}
	w.extensions.UpdateAllowed = func() bool { return !w.tailnet.Pending() && !w.mesh.Pending() }
	w.extensions.CleanupProtected = w.updates.PluginReleaseProtection
	w.background(func() { w.extensions.Run(ctx, w.volumes.Mounted) })
	w.background(func() { w.containers.Run(ctx, w.volumes.Mounted) })
	// Docker › Automatic updates: the loop that opens the window. It was
	// never started (0.35 to 0.74): the page showed the next window, and
	// nothing ever updated. It waits while other work of the NAS runs that
	// an update of an app would disturb (docs/rules/DOCKER.md).
	w.containers.Timezone = w.settings.CurrentTimezone
	w.containers.ExternalBusy = func() bool {
		return w.upkeep.Busy() || w.appBackups.Busy() || w.backups.Busy() || w.replicas.Busy() || w.volumes.ActionsRunning() || w.volumes.SnapshotRestoresRunning() || w.volumes.GrowthPending() || w.volumes.Reshaping() || w.machines.Busy() || w.extensions.Busy() || w.folders.PurgeBusy()
	}
	w.containers.OnEvent = func(severity, kind, subject string) { w.notifier.Notify(severity, kind, subject) }
	w.background(func() { w.containers.RunAutoUpdates(ctx) })
	return nil
}
