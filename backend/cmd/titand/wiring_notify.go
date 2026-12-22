package main

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/appnotify"
	"github.com/ra5on/TitanOS/backend/internal/appphotos"

	"github.com/ra5on/TitanOS/backend/internal/homeassistant"
	"github.com/ra5on/TitanOS/backend/internal/kyce"
	"github.com/ra5on/TitanOS/backend/internal/logkeep"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	"github.com/ra5on/TitanOS/backend/internal/personalagent"
	command "github.com/ra5on/TitanOS/backend/internal/run"
	"github.com/ra5on/TitanOS/backend/internal/shares"
	"github.com/ra5on/TitanOS/backend/internal/shutdown"
	"github.com/ra5on/TitanOS/backend/internal/stickwatch"
	"github.com/ra5on/TitanOS/backend/internal/storage"
	"github.com/ra5on/TitanOS/backend/internal/sysdata"
	"github.com/ra5on/TitanOS/backend/internal/terminal"
	"github.com/ra5on/TitanOS/backend/internal/webpush"
)

// wireNotifications wires the terminal, notifications, Web Push, Home Assistant and what volumes report.
func (w *titand) wireNotifications() error {
	ctx := w.ctx
	// The root shell of the terminal panel.
	w.shells = terminal.NewManager(w.store)
	w.shells.Disabled = w.opts.dev
	if err := w.shells.Load(); err != nil {
		slog.Warn("terminal settings not readable from /config", "err", err)
	}

	// Tells in the web UI, by mail and by push message when a volume or a
	// disk needs attention.
	w.notifier = notify.NewManager(w.store)
	// The journal beyond a restart, on the system data volume (one that
	// never sleeps, else the first one); an earlier start that did not end
	// cleanly becomes a notification.
	w.logs = logkeep.New(command.Exec{})
	w.logs.Target = func() (string, bool) {
		volume := w.systemData.Volume("logs")
		if volume == "" {
			return "", false
		}
		return w.volumes.MountPoint(volume), true
	}
	w.logs.Hold = func() (func(), bool) { return w.systemData.Hold("logs") }
	// A chosen volume for system data that stays away: journal, activity,
	// notifications, SMART and monitoring history wait in memory and never
	// fall back to another volume. Said once after a quarter of an hour,
	// and again when the volume is back.
	w.systemData.OnMissing = func(volume string) {
		slog.Warn("chosen volume for system data is not mounted; its data wait in memory", "volume", volume)
		w.notifier.Notify(notify.Warning, "system_data_volume_missing", volume)
	}
	w.systemData.OnBack = func(volume string) {
		w.notifier.Notify(notify.Info, "system_data_volume_back", volume)
	}
	if !w.opts.dev {
		w.background(func() {
			features := []string{}
			for _, function := range sysdata.Functions {
				if function != sysdata.Config {
					features = append(features, sysdata.Folder(function))
				}
			}
			// Calendars and address books move with the default volume.
			features = append(features, pimFeatures...)
			// So does the index of the Android app's photo backup.
			features = append(features, appphotos.Feature, personalagent.Feature)
			// So does the data of the built-in Kyce (1.94).
			features = append(features, kyce.Feature)
			w.systemData.Watch(ctx, features)
		})
	}
	// The journal was moved to another volume: its marker went along.
	w.systemData.OnMoved = func(feature, from, _ string) {
		if feature == "logs" {
			w.logs.Forget(w.volumes.MountPoint(from))
		}
		// Calendars and address books are read again on their new volume.
		if slices.Contains(pimFeatures, feature) && w.pim != nil {
			w.pim.Moved(feature)
		}
	}
	w.logs.OnUnclean = func(u logkeep.Unclean) {
		when := u.Started.Local().Format("02.01.2006 15:04")
		if !u.LastLine.IsZero() {
			when = u.LastLine.Local().Format("02.01.2006 15:04")
		}
		w.notifier.Notify(notify.Warning, "unclean_shutdown", when)
	}
	w.notifier.Urgent = w.logs.Urgent
	// A failing boot stick: kernel errors and failed writes to /config.
	w.stick = stickwatch.New()
	w.stick.Report = func(string) { w.notifier.Notify(notify.Error, "stick_error", "TITANOS") }
	if !w.opts.dev {
		w.store.OnWriteError = w.stick.Failed
	}
	// Only owners and administrators may point their own channels into the
	// home network; a plain user's go to public addresses only.
	w.notifier.Confined = func(name string) bool {
		user, ok := w.users.Get(name)
		return !ok || !user.Role.CanAdminister()
	}
	if err := w.notifier.Load(); err != nil {
		slog.Warn("notification settings not readable from /config", "err", err)
	}
	w.notifier.Timezone = func() string { return w.settings.CurrentTimezone() }
	w.notifier.AccountCreated = func(name string) time.Time {
		user, ok := w.users.Get(name)
		if !ok {
			return time.Time{}
		}
		return user.Since()
	}
	// The daily summary of the ways out, at the time in the NAS time zone.
	w.background(func() {
		w.notifier.RunDigest(ctx, func() *time.Location {
			if zone, err := time.LoadLocation(w.settings.CurrentTimezone()); err == nil {
				return zone
			}
			return time.Local
		})
	})
	// Notifications on phones and browsers (Web Push): what the bell shows,
	// to owners and administrators who subscribed a device; the agent's
	// own messages to every account.
	w.pushes = webpush.New(w.store)
	w.pushes.Allowed = func(name string) bool {
		user, ok := w.users.Get(name)
		return ok && user.Role.CanAdminister() && !user.Disabled
	}
	// Every account gets its own messages (the KI-Agent's), PLAN 58.
	w.pushes.Personal = func(name string) bool {
		user, ok := w.users.Get(name)
		return ok && !user.Disabled
	}
	if err := w.pushes.Load(); err != nil {
		slog.Warn("web push settings not readable from /config", "err", err)
	}
	// The same messages for the paired Android apps (PLAN 116), in RAM:
	// those to every administrator only for accounts that are one when
	// the app reads them.
	w.appNotify = appnotify.New()
	w.appNotify.Admin = w.pushes.Allowed
	w.pushes.SetMirror(w.appNotify.FromPush)
	w.notifier.Push = func(message notify.Message, title string) {
		// A message about a page (a camera's event, PLAN 82-5) opens it.
		link := message.Link
		if link == "" {
			link = "/"
		}
		w.pushes.Broadcast(webpush.Message{Title: title, Body: message.Text, Tag: message.Kind + ":" + message.Subject, URL: link, Urgent: message.Severity == notify.Error, Severity: message.Severity, Group: notify.GroupOf(message.Kind)})
	}
	// An account whose Linux user cannot be made is left out of the shares.
	w.folders.SetOnEvent(func(severity, kind, subject string) { w.notifier.Notify(severity, kind, subject) })
	// Once per plugin and kind of device; installing stays a click.
	w.extensions.Notify = func(title string) { w.notifier.Notify(notify.Info, "plugin_recommended", title) }
	w.extensions.DriverBuilt = func(version string, err error) {
		if err != nil {
			w.notifier.Notify(notify.Warning, "nvidia_build_failed", version)
			return
		}
		w.notifier.Notify(notify.Info, "nvidia_built", version)
	}
	// Home Assistant: MCP clients switch entities released to them, and
	// messages can go to the Home Assistant app.
	w.home = homeassistant.NewManager(w.store)
	if err := w.home.Load(); err != nil {
		slog.Warn("Home Assistant settings not readable from /config", "err", err)
	}
	// Further connections (PLAN §45); the first one stays w.home.
	w.homes = homeassistant.NewHub(w.store, w.home)
	if err := w.homes.Load(); err != nil {
		slog.Warn("further Home Assistant connections not readable from /config", "err", err)
	}
	w.notifier.SetHomeAssistant(w.homes)
	w.background(func() { w.homes.Run(ctx, func(ctx context.Context, m *homeassistant.Manager) { m.Run(ctx) }) })
	w.background(func() { notify.NewWatcher(w.notifier).Run(ctx, w.volumes.Status) })
	w.volumes.OnSnapshotRestoreDone = func(job storage.SnapshotFolderJob) {
		switch job.State {
		case storage.RestoreDone:
			w.notifier.Notify(notify.Info, "snapshot_restore_done", job.Volume+"/"+job.Target)
		case storage.RestoreFailed:
			w.notifier.Notify(notify.Error, "snapshot_restore_failed", job.Volume+"/"+job.Path)
		}
	}
	w.volumes.OnTestDone = func(test storage.DiskTest) {
		disk := test.Disk
		if test.Serial != "" {
			disk += " (" + test.Model + ", " + test.Serial + ")"
		}
		switch test.Result {
		case storage.TestPassed:
			w.notifier.Notify(notify.Info, "disk_test_passed", disk)
		case storage.TestFailed:
			w.notifier.Notify(notify.Error, "disk_test_failed", disk)
		}
	}
	// A test that a restart stopped and that waits to be continued.
	// Ransomware guard: a share that looks attacked becomes read-only, and
	// a Btrfs volume gets a snapshot of what was still intact.
	w.background(func() {
		w.folders.FollowAudit(ctx, func(share shares.Share) {
			w.notifier.Notify(notify.Error, "share_guard_locked", share.Name)
			if w.volumes.FilesystemOf(share.Volume) == "btrfs" {
				name := "guard-" + time.Now().UTC().Format("20060102T150405")
				if err := w.volumes.SnapshotAction(context.WithoutCancel(ctx), share.Volume, name, "create", ""); err != nil {
					slog.Error("snapshot after ransomware lock failed", "volume", share.Volume, "err", err)
				}
			}
		})
	})
	// Previous versions for Windows follow the snapshots.
	w.background(func() {
		for {
			w.volumes.SyncShadowCopies(ctx, w.folders.PreviousVersionVolumes())
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Minute):
			}
		}
	})
	// Encrypted volumes: notice after a start, stopping and restarting
	// what runs on them around locking (encryption.go).
	wireEncryption(w.volumes, w.folders, w.machines, w.systemContainers, w.notifier, w.logs, func() *shutdown.Manager { return w.ending })
	w.volumes.OnCacheMissing = func(volume string) { w.notifier.Notify(notify.Error, "volume_cache_missing", volume) }
	w.volumes.OnOutdated(func(volume, what string) {
		switch what {
		case storage.OutdatedFound:
			w.notifier.Notify(notify.Warning, "volume_outdated", volume)
		case storage.OutdatedAnother:
			w.notifier.Notify(notify.Error, "volume_outdated_again", volume)
		case storage.OutdatedRebuilt:
			w.notifier.Notify(notify.Info, "volume_returned_rebuilt", volume)
		case storage.OutdatedTarget:
			w.notifier.Notify(notify.Error, "volume_target_unclear", volume)
		case storage.OutdatedNotRebuilt:
			w.notifier.Notify(notify.Warning, "volume_not_rebuilt", volume)
		case storage.OutdatedRebuildStuck:
			w.notifier.Notify(notify.Error, "volume_rebuild_stuck", volume)
		case storage.OutdatedRebuildErrors:
			w.notifier.Notify(notify.Error, "volume_rebuild_errors", volume)
		case storage.OutdatedRenewed:
			w.notifier.Notify(notify.Info, "volume_renewed", volume)
		case storage.OutdatedErrors:
			w.notifier.Notify(notify.Error, "volume_renew_errors", volume)
		}
	})
	w.volumes.OnCacheRemoved = func(volume string) { w.notifier.Notify(notify.Info, "volume_cache_removed", volume) }
	w.background(func() { w.volumes.RunCacheCleaner(ctx) })
	w.volumes.OnReshaped = func(volume string, err error) {
		if err != nil {
			w.notifier.Notify(notify.Error, "volume_disk_remove_failed", volume)
			return
		}
		w.notifier.Notify(notify.Info, "volume_disk_removed", volume)
	}
	w.volumes.OnReplaceFailed = func(volume string, err error) {
		if errors.Is(err, storage.ErrReplaceNoSpace) {
			w.notifier.Notify(notify.Error, "volume_replace_no_space", volume)
			return
		}
		w.notifier.Notify(notify.Error, "volume_replace_failed", volume)
	}
	w.volumes.OnTestInterrupted = func(test storage.DiskTest) {
		disk := test.Disk
		if test.Serial != "" {
			disk += " (" + test.Model + ", " + test.Serial + ")"
		}
		w.notifier.Notify(notify.Warning, "disk_test_waiting", disk)
	}
	return nil
}
