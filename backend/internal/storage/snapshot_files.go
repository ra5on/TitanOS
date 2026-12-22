package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/ra5on/TitanOS/backend/internal/retention"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/volumedata"
	"golang.org/x/sys/unix"
)

type SnapshotEntry struct {
	Path      string    `json:"path"`
	Directory bool      `json:"directory"`
	Bytes     int64     `json:"bytes"`
	Modified  time.Time `json:"modified"`
}
type SnapshotListing struct {
	Entries []SnapshotEntry `json:"entries"`
	Next    int             `json:"next"`
}
type SnapshotRestore struct {
	UUID         string   `json:"uuid,omitempty"`
	Paths        []string `json:"paths"`
	TargetVolume string   `json:"targetVolume"`
}
type SnapshotRestored struct {
	Folder string `json:"folder"`
	Files  int    `json:"files"`
	Bytes  int64  `json:"bytes"`
}

func safeSnapshotPath(value string) bool {
	if value == "" || value == "." {
		return true
	}
	if path.Clean(value) != value || strings.HasPrefix(value, "/") || strings.ContainsAny(value, "\\\x00\r\n") {
		return false
	}
	for _, part := range strings.Split(value, "/") {
		if part == ".." || part == ".titanos" || part == ".recycle" || strings.Contains(part, ".titanos-") {
			return false
		}
	}
	return true
}
func noSnapshotLinks(root *os.Root, value string) error {
	if !safeSnapshotPath(value) {
		return ErrNotPossible
	}
	current := ""
	for _, part := range strings.Split(value, "/") {
		if part == "" || part == "." {
			continue
		}
		current = path.Join(current, part)
		st, err := root.Lstat(current)
		if err != nil {
			return err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return ErrNotPossible
		}
	}
	return nil
}
func (m *Manager) openSnapshot(volume, name string) (*os.Root, error) {
	if m.ReadOnly {
		return nil, ErrReadOnly
	}
	if !snapshotName.MatchString(name) {
		return nil, ErrInvalidName
	}
	dir, err := m.snapshotDir(volume)
	if err != nil {
		return nil, err
	}
	parent, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	if err := noSnapshotLinks(parent, name); err != nil {
		return nil, err
	}
	return parent.OpenRoot(name)
}
func (m *Manager) SnapshotFiles(ctx context.Context, volume, name, folder string, offset int) (SnapshotListing, error) {
	m.actions.Lock()
	defer m.actions.Unlock()
	out := SnapshotListing{Entries: []SnapshotEntry{}}
	if offset < 0 || offset > 50000 {
		return out, ErrNotPossible
	}
	root, err := m.openSnapshot(volume, name)
	if err != nil {
		return out, err
	}
	defer root.Close()
	if err := noSnapshotLinks(root, folder); err != nil {
		return out, err
	}
	if folder == "" {
		folder = "."
	}
	dir, err := root.Open(folder)
	if err != nil {
		return out, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(50001)
	if err != nil && !errors.Is(err, io.EOF) {
		return out, err
	}
	if len(entries) > 50000 {
		return out, errors.New("folder exceeds 50000 entries")
	}
	entries = slices.DeleteFunc(entries, func(e os.DirEntry) bool {
		return !safeSnapshotPath(path.Join(folder, e.Name())) || e.Type()&os.ModeSymlink != 0
	})
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	end := min(offset+200, len(entries))
	if offset > len(entries) {
		return out, ErrNotPossible
	}
	for _, e := range entries[offset:end] {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		st, err := e.Info()
		if err != nil {
			return out, err
		}
		if !st.Mode().IsRegular() && !st.IsDir() {
			continue
		}
		out.Entries = append(out.Entries, SnapshotEntry{path.Join(folder, e.Name()), st.IsDir(), st.Size(), st.ModTime()})
	}
	if end < len(entries) {
		out.Next = end
	}
	return out, nil
}

// fileRestore is a running restore of single files: it reads from
// snapshot of volume and writes to target.
type fileRestore struct {
	id                       uint64
	volume, snapshot, target string
}

// RestoreSnapshotFiles copies files from a snapshot into a new folder
// restored/snapshot-<token> on the target volume. The checks and making
// the copy visible hold actions; the copy itself (up to 10 GiB) does not:
// it is registered as a running restore instead, so that the snapshot is
// not deleted and neither volume locked or unmounted meanwhile, and app
// updates and maintenance wait (SnapshotRestoresRunning).
func (m *Manager) RestoreSnapshotFiles(ctx context.Context, volume, name string, req SnapshotRestore) (out SnapshotRestored, result error) {
	m.actions.Lock()
	locked := true
	defer func() {
		if locked {
			m.actions.Unlock()
		}
	}()
	if len(req.Paths) == 0 || len(req.Paths) > 200 {
		return out, ErrNotPossible
	}
	// As for the folder restore (restoreSource): nothing is written to a
	// volume while an array is expanded.
	if m.GrowthPending() {
		return out, ErrBusy
	}
	// The UUID of the preview stays optional: older API and MCP clients do
	// not send it (S-28, owner's decision).
	if req.UUID != "" {
		identity, err := m.snapshotIdentity(ctx, volume, name)
		if err != nil {
			return out, err
		}
		if identity != req.UUID {
			return out, errors.New("snapshot identity changed; preview again")
		}
	}
	source, err := m.openSnapshot(volume, name)
	if err != nil {
		return out, err
	}
	defer source.Close()
	volumeRoot, err := os.OpenRoot(m.MountPoint(req.TargetVolume))
	if err != nil {
		return out, err
	}
	defer volumeRoot.Close()
	target, err := volumedata.Open(m.mountRoot, req.TargetVolume, "restores", m.Mounted())
	if err != nil {
		return out, err
	}
	defer target.Close()
	if err := volumedata.SameMount(volumeRoot, target); err != nil {
		return out, err
	}
	// Held until the staging folder is published or gone: the sweep after
	// a start (cleanRestores) leaves the folder alone meanwhile.
	release, err := volumedata.Share(target)
	if errors.Is(err, volumedata.ErrHeld) {
		return out, fmt.Errorf("%w: %v", ErrBusy, err)
	}
	if err != nil {
		return out, err
	}
	defer release()
	var id [12]byte
	if _, err := rand.Read(id[:]); err != nil {
		return out, err
	}
	token := hex.EncodeToString(id[:])
	// Registered before its staging folder exists and ended after a failed
	// one is removed again (defers run in reverse).
	defer m.beginFileRestore(volume, name, req.TargetVolume)()
	if err := target.Mkdir(token, 0700); err != nil {
		return out, err
	}
	defer func() {
		if result != nil {
			target.RemoveAll(token)
		}
	}()
	stage, err := target.OpenRoot(token)
	if err != nil {
		return out, err
	}
	defer stage.Close()
	m.actions.Unlock()
	locked = false
	for _, value := range req.Paths {
		if value == "" || value == "." {
			return out, ErrNotPossible
		}
		if err := noSnapshotLinks(source, value); err != nil {
			return out, err
		}
		before, err := source.Stat(value)
		if err != nil {
			return out, err
		}
		if !before.Mode().IsRegular() {
			return out, errors.New("select regular files; browse folders first")
		}
		if before.Size() > 10<<30-out.Bytes {
			return out, errors.New("restore limit is 10 GiB per operation")
		}
		if err := stage.MkdirAll(path.Dir(value), 0700); err != nil {
			return out, err
		}
		input, err := source.Open(value)
		if err != nil {
			return out, err
		}
		output, err := stage.OpenFile(value, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			input.Close()
			return out, err
		}
		buf := make([]byte, 256<<10)
		var copied int64
		for {
			if ctx.Err() != nil {
				err = ctx.Err()
				break
			}
			n, e := input.Read(buf)
			if n > 0 {
				var w int
				w, err = output.Write(buf[:n])
				copied += int64(w)
				if err != nil {
					break
				}
			}
			if e != nil {
				if e != io.EOF {
					err = e
				}
				break
			}
			if copied > before.Size() {
				err = errors.New("snapshot file changed")
				break
			}
		}
		after, e := input.Stat()
		input.Close()
		if err == nil {
			err = e
		}
		if err == nil && (copied != before.Size() || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime())) {
			err = errors.New("snapshot file changed")
		}
		if err == nil {
			err = output.Sync()
		}
		e = output.Close()
		if err == nil {
			err = e
		}
		if err != nil {
			return out, err
		}
		out.Files++
		out.Bytes += copied
	}
	// Only a complete selection becomes visible. The destination name is unpredictable and never reused.
	m.actions.Lock()
	locked = true
	if !slices.Contains(m.Mounted(), req.TargetVolume) {
		return out, volumedata.ErrUnavailable
	}
	if err := volumeRoot.Mkdir("restored", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return out, err
	}
	st, err := volumeRoot.Lstat("restored")
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || st.Mode().Perm()&0022 != 0 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return out, ErrNotPossible
	}
	final := "snapshot-" + token
	if _, err := volumeRoot.Lstat("restored/" + final); !os.IsNotExist(err) {
		return out, ErrExists
	}
	fromDir, e := target.Open(".")
	if e != nil {
		return out, e
	}
	defer fromDir.Close()
	toDir, e := volumeRoot.Open("restored")
	if e != nil {
		return out, e
	}
	defer toDir.Close()
	if err := unix.Renameat2(int(fromDir.Fd()), token, int(toDir.Fd()), final, unix.RENAME_NOREPLACE); err != nil {
		return out, err
	}
	if err := toDir.Sync(); err != nil {
		return out, err
	}
	out.Folder = "restored/" + final
	return out, nil
}

// Snapshot inventory version 2 records Btrfs UUIDs. The legacy name-only file
// stays empty, including on downgrade, so it cannot grant ownership of a replacement.
type scheduledSnapshot struct {
	Name string `json:"name"`
	UUID string `json:"uuid"`
}

func (m *Manager) snapshotIdentity(ctx context.Context, volume, name string) (string, error) {
	dir, err := m.snapshotDir(volume)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", ErrNotPossible
	}
	out, err := m.runner.Run(ctx, "", "btrfs", "subvolume", "show", path)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok && key == "UUID" && snapshotUUID.MatchString(strings.TrimSpace(value)) {
			return strings.ToLower(strings.TrimSpace(value)), nil
		}
	}
	return "", errors.New("snapshot UUID is unavailable")
}

var snapshotUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// maxScheduled is how many snapshots of one plan are kept track of: more
// than a plan keeps by number (at most 9999) or holds locked (8760, one an
// hour, each for a year). Only rules without any count, which keep every
// snapshot, get there in the end; the web UI does not offer them.
const maxScheduled = 20000

// scheduledBytes is the most the inventory of maxScheduled snapshots takes.
const scheduledBytes = 4 << 20

// ScheduledSnapshot takes a snapshot for a maintenance job and removes the
// oldest beyond keep, or, with versions, those the rules by day, week and
// month do not keep. lockDays > 0 forbids deleting it for that long.
func (m *Manager) ScheduledSnapshot(ctx context.Context, volume, id string, keep, lockDays int, versions *retention.Keep) error {
	m.actions.Lock()
	defer m.actions.Unlock()
	if !regexp.MustCompile(`^[A-Za-z0-9-]{1,32}$`).MatchString(id) || keep < 1 || keep > 100 {
		return ErrNotPossible
	}
	root, err := volumedata.Open(m.mountRoot, volume, "snapplans", m.Mounted())
	if err != nil {
		return err
	}
	defer root.Close()
	copies := []scheduledSnapshot{}
	inventory := id + ".v2.json"
	if err := volumedata.ReadJSON(root, inventory, &copies, scheduledBytes); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	prefix := "auto-" + id + "-"
	for _, copy := range copies {
		if !strings.HasPrefix(copy.Name, prefix) || !snapshotName.MatchString(copy.Name) || copy.UUID == "" {
			return errors.New("invalid scheduled snapshot inventory")
		}
	}
	// Unknown legacy copies are retained; names alone never establish identity.
	if err := volumedata.WriteJSON(root, id+".json", []string{}); err != nil {
		return err
	}
	if len(copies) >= maxScheduled {
		// Only what the rules let go anyway makes room.
		if copies, err = m.pruneScheduled(ctx, volume, root, inventory, prefix, copies, keep, versions); err != nil {
			return fmt.Errorf("no snapshot made, retention failed: %w", err)
		}
		if len(copies) >= maxScheduled {
			return fmt.Errorf("no snapshot made: the plan has %d snapshots it may not delete yet, the limit is %d", len(copies), maxScheduled)
		}
	}
	now := time.Now().UTC()
	name := prefix + now.Format("20060102T150405") + fmt.Sprintf("-%09d", now.Nanosecond())
	if err := m.snapshotAction(ctx, volume, name, "create", ""); err != nil {
		return err
	}
	if lockDays > 0 {
		if err := m.lockSnapshot(volume, name, now.AddDate(0, 0, lockDays)); err != nil {
			return fmt.Errorf("snapshot %s created, its lock could not be saved: %w", name, err)
		}
	}
	uuid, err := m.snapshotIdentity(ctx, volume, name)
	if err != nil {
		return fmt.Errorf("snapshot %s retained without pruning: %w", name, err)
	}
	copies = append(copies, scheduledSnapshot{Name: name, UUID: uuid})
	if err := volumedata.WriteJSON(root, inventory, copies); err != nil {
		return fmt.Errorf("snapshot %s created, inventory could not be saved: %w", name, err)
	}
	if _, err := m.pruneScheduled(ctx, volume, root, inventory, prefix, copies, keep, versions); err != nil {
		return fmt.Errorf("snapshot created, retention failed: %w", err)
	}
	return nil
}

// pruneScheduled removes the snapshots of a plan its rules do not keep and
// returns the others. The inventory is written once at the end: a snapshot
// it still names although it is gone is skipped the next time.
func (m *Manager) pruneScheduled(ctx context.Context, volume string, root *os.Root, inventory, prefix string, copies []scheduledSnapshot, keep int, versions *retention.Keep) ([]scheduledSnapshot, error) {
	locked := m.snapshotLocks(volume)
	expired := expiredByCount(copies, keep, locked)
	if versions != nil {
		expired = expiredByVersions(copies, prefix, *versions, locked)
	}
	if len(expired) == 0 {
		return copies, nil
	}
	var left []scheduledSnapshot
	var failed error
	for _, c := range copies {
		if failed == nil && expired[c.Name] {
			if failed = m.removeScheduled(ctx, volume, c); failed == nil {
				continue
			}
		}
		left = append(left, c)
	}
	return left, errors.Join(failed, volumedata.WriteJSON(root, inventory, left))
}

// removeScheduled deletes a snapshot of a plan if it is still the one the
// plan made; one that is gone or was replaced by hand is only forgotten.
func (m *Manager) removeScheduled(ctx context.Context, volume string, c scheduledSnapshot) error {
	identity, err := m.snapshotIdentity(ctx, volume, c.Name)
	if errors.Is(err, os.ErrNotExist) || err == nil && identity != c.UUID {
		return nil
	}
	if err != nil {
		return err
	}
	if err := m.snapshotAction(ctx, volume, c.Name, "delete", c.Name); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}

// expiredByCount returns the oldest beyond keep. A locked snapshot stays,
// and with it the ones after it: retention goes on once the lock has ended.
func expiredByCount(copies []scheduledSnapshot, keep int, locked func(string) time.Time) map[string]bool {
	expired := map[string]bool{}
	for i := 0; i < len(copies)-keep && locked(copies[i].Name).IsZero(); i++ {
		expired[copies[i].Name] = true
	}
	return expired
}

// expiredByVersions returns the snapshots the rules do not keep. Locked ones
// and ones whose time cannot be read stay.
func expiredByVersions(copies []scheduledSnapshot, prefix string, keep retention.Keep, locked func(string) time.Time) map[string]bool {
	var versions []retention.Version
	for _, c := range copies {
		stamp, _, _ := strings.Cut(strings.TrimPrefix(c.Name, prefix), "-")
		at, err := time.Parse("20060102T150405", stamp)
		if err != nil {
			continue
		}
		versions = append(versions, retention.Version{ID: c.Name, Time: at.In(time.Local)})
	}
	stays := retention.Select(keep, versions, time.Now())
	expired := map[string]bool{}
	for _, v := range versions {
		if !stays[v.ID] && locked(v.ID).IsZero() {
			expired[v.ID] = true
		}
	}
	return expired
}

type SnapshotRestorePreview struct {
	UUID  string `json:"uuid"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
}

// PreviewSnapshotRestore validates a bounded regular-file selection without
// creating a directory. Restore rechecks identity and file access before copying.
func (m *Manager) PreviewSnapshotRestore(ctx context.Context, volume, name string, req SnapshotRestore) (SnapshotRestorePreview, error) {
	m.actions.Lock()
	defer m.actions.Unlock()
	out := SnapshotRestorePreview{}
	if len(req.Paths) == 0 || len(req.Paths) > 200 || !slices.Contains(m.Mounted(), req.TargetVolume) {
		return out, ErrNotPossible
	}
	uuid, err := m.snapshotIdentity(ctx, volume, name)
	if err != nil {
		return out, err
	}
	out.UUID = uuid
	root, err := m.openSnapshot(volume, name)
	if err != nil {
		return out, err
	}
	defer root.Close()
	seen := map[string]bool{}
	for _, p := range req.Paths {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if seen[p] {
			return out, ErrNotPossible
		}
		seen[p] = true
		if err := noSnapshotLinks(root, p); err != nil {
			return out, err
		}
		st, err := root.Stat(p)
		if err != nil {
			return out, err
		}
		if !st.Mode().IsRegular() {
			return out, ErrNotPossible
		}
		out.Files++
		out.Bytes += st.Size()
		if out.Bytes > 10<<30 {
			return out, ErrNotPossible
		}
	}
	var target syscall.Statfs_t
	if err := syscall.Statfs(m.MountPoint(req.TargetVolume), &target); err != nil {
		return out, err
	}
	if uint64(out.Bytes) > target.Bavail*uint64(target.Bsize) {
		return out, errors.New("insufficient restore space")
	}
	return out, nil
}

// beginFileRestore registers a running file restore; the function it
// returns ends it.
func (m *Manager) beginFileRestore(volume, snapshot, target string) func() {
	m.restoreMu.Lock()
	defer m.restoreMu.Unlock()
	m.fileRestoreSeq++
	entry := fileRestore{id: m.fileRestoreSeq, volume: volume, snapshot: snapshot, target: target}
	m.fileRestores = append(m.fileRestores, entry)
	return func() {
		m.restoreMu.Lock()
		defer m.restoreMu.Unlock()
		m.fileRestores = slices.DeleteFunc(m.fileRestores, func(f fileRestore) bool { return f.id == entry.id })
	}
}
