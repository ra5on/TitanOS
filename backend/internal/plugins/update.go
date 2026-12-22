package plugins

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

var releaseVersion = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(?:-[a-z0-9.]+)?$`)

// variantRE accepts the kernel variants of a release.
var variantRE = regexp.MustCompile(`^(|stable|new)$`)

// Each release has a complete immutable-on-publication set. Choosing a set
// depends on the running OS version, not on the next boot slot. Old TitanOS
// versions still see the original files at the root of the plugin directory.
func (m *Manager) baseDir(volume string) string {
	return filepath.Join(m.mountRoot, volume, ".titanos", "plugins")
}

func (m *Manager) releaseDir(volume, key string) string {
	return filepath.Join(m.baseDir(volume), "releases", key)
}

// releaseKey names the plugin set of a release: its version, with the kernel
// variant behind a "+" when that is not the default kernel. Both variants of
// one version can lie in the two boot slots at the same time.
func releaseKey(version, variant string) string {
	if variant == "" || variant == "stable" {
		return version
	}
	return version + "+" + variant
}

// key is releaseKey of the running system.
func (m *Manager) key() string { return releaseKey(m.Release, m.Variant) }

// PrepareUpdate is called before the updater writes a bootable target slot.
// fetch and download use the updater's bounded, resumable HTTP implementation.
//
// The plugin repository is asked for the sets of the target kernel first
// (kernelPackage comes from the target's signed manifest; older manifests
// lack it, then only the common set fits). A plugin it does not have comes
// from the target release as before.
//
// The set lies in place afterwards, except where another one of the same
// release and kernel is there already (left by an earlier attempt, or by a
// version one went back from): the other slot may still start with that one.
// ReplacePrepared puts the new one in its place.
func (m *Manager) PrepareUpdate(ctx context.Context, version, variant, kernel, kernelPackage, base string, assets map[string]string, mounted []string,
	fetch func(context.Context, string, int64) ([]byte, error),
	download func(context.Context, string, string, string, int64) error) error {
	m.actions.Lock()
	defer m.actions.Unlock()
	if m.Disabled {
		return ErrDisabled
	}
	if m.UpdateAllowed != nil && !m.UpdateAllowed() {
		return ErrBusy
	}
	if !releaseVersion.MatchString(version) || !variantRE.MatchString(variant) || releaseKey(version, variant) == m.key() {
		return ErrInvalid
	}
	key := releaseKey(version, variant)
	settings := m.current()
	if settings.PendingDriver != nil {
		return ErrDriverPending
	}
	// A new OS gets its own bundled plugin set, never the old driver selection.
	settings.DriverSet = ""
	if settings.Volume == "" {
		return m.store.WriteJSON(releaseSettingsPath(key), settings)
	}
	if !slices.Contains(mounted, settings.Volume) {
		return ErrUnknownVolume
	}
	installed := m.installed(settings.Volume)
	for _, name := range settings.Enabled {
		if _, ok := installed[name]; !ok {
			return fmt.Errorf("%w: enabled plugin %s is missing or invalid", ErrInvalid, name)
		}
	}
	if len(installed) == 0 {
		return m.store.WriteJSON(releaseSettingsPath(key), settings)
	}
	parent := filepath.Join(m.baseDir(settings.Volume), "releases")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	type source struct {
		base, asset string
		set         *repoSet
		item        repoIndexItem
	}
	sources := map[string]source{}
	for name, asset := range assets {
		sources[name] = source{base: base, asset: asset}
	}
	common, kernelSet, err := m.fetchRepoSets(ctx, repoTarget{base: version, kernel: kernel, kernelPackage: kernelPackage}, m.fetchMetadata)
	// An unreachable repository leaves the plugins of the target release,
	// which carries copies of them; anything not authentic stops the update.
	if errors.Is(err, ErrInvalid) {
		return fmt.Errorf("plugin repository: %w", err)
	} else if err != nil && !errors.Is(err, errNoPluginSet) {
		slog.Warn("plugin repository unavailable, using the plugins of the release", "err", err)
	}
	for _, set := range []*repoSet{common, kernelSet} {
		if set != nil {
			for _, item := range set.index.Plugins {
				sources[item.Name] = source{base: set.base, asset: item.Name + manifestSuffix, set: set, item: item}
			}
		}
	}
	// What an attempt left that broke off or was never finished.
	m.prepared = nil
	if left, err := filepath.Glob(filepath.Join(parent, ".prepare-*")); err == nil {
		for _, dir := range left {
			os.RemoveAll(dir)
		}
	}
	stage, err := os.MkdirTemp(parent, ".prepare-")
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(stage)
		}
	}()
	for name, old := range installed {
		oldPath := filepath.Join(m.dir(settings.Volume), name+manifestSuffix)
		manifest := old
		_, localErr := m.localDriver(m.dir(settings.Volume))
		trusted := m.official(oldPath) || (name == "nvidia" && localErr == nil)
		if src, available := sources[name]; available && trusted {
			data, err := fetch(ctx, src.base+src.asset, 64<<10)
			if err != nil {
				return fmt.Errorf("plugin %s: %w", name, err)
			}
			sig, err := fetch(ctx, src.base+src.asset+".minisig", 4096)
			if err != nil {
				return err
			}
			path := filepath.Join(stage, name+manifestSuffix)
			if err := os.WriteFile(path, data, 0o600); err != nil {
				return err
			}
			if err := os.WriteFile(path+".minisig", sig, 0o600); err != nil {
				return err
			}
			manifest, err = readManifest(path)
			if err != nil || !m.official(path) {
				return fmt.Errorf("%w: plugin %s signature or metadata", ErrInvalid, name)
			}
			if src.set != nil {
				if _, err := verifySetManifest(src.set, src.item, data); err != nil {
					return err
				}
			} else if manifest.Name != name || (manifest.Version != version && !strings.HasSuffix(manifest.Version, "-titanos-"+version)) {
				return fmt.Errorf("%w: plugin %s targets another release", ErrInvalid, name)
			}
			if manifest.Kernel != "" && manifest.Kernel != kernel {
				return fmt.Errorf("%w: plugin %s targets another kernel", ErrInvalid, name)
			}
			if err := download(ctx, src.base+name+".raw", filepath.Join(stage, name+".raw"), manifest.SHA256, manifest.Size); err != nil {
				return err
			}
		} else {
			// Kernel-independent community extensions can be kept unchanged.
			// Never silently drop an enabled driver when no compatible build exists.
			if old.LocalBuild || (old.Kernel != "" && old.Kernel != kernel) {
				return fmt.Errorf("%w: no trusted build of %s for kernel %s; remove it before updating", ErrInvalid, name, kernel)
			}
			for _, suffix := range []string{".raw", manifestSuffix} {
				if err := copyFile(filepath.Join(m.dir(settings.Volume), name+suffix), filepath.Join(stage, name+suffix), 0o600); err != nil {
					return err
				}
			}
			if m.official(oldPath) {
				if err := copyFile(oldPath+".minisig", filepath.Join(stage, name+manifestSuffix+".minisig"), 0o600); err != nil {
					return err
				}
			}
		}
		if sum, size, err := hashFile(filepath.Join(stage, name+".raw"), maxImageBytes); err != nil || sum != manifest.SHA256 || size != manifest.Size {
			return fmt.Errorf("%w: plugin %s image integrity", ErrInvalid, name)
		}
	}
	// A ready marker is written last. A failed/interrupted preparation can
	// never be selected at boot, even if its directory is visible on disk.
	if err := os.WriteFile(filepath.Join(stage, ".ready"), []byte(version+"\n"), 0o600); err != nil {
		return err
	}
	if err := syncTree(stage); err != nil {
		return err
	}
	dest := m.releaseDir(settings.Volume, key)
	// This is the inactive OS version only. Keep the current and fallback sets.
	if _, err := os.Stat(dest); err == nil {
		same, err := sameSet(stage, dest)
		if err != nil {
			return err
		}
		if !same {
			// Said now, before the updater empties the other slot.
			if m.setInUse(dest) {
				return fmt.Errorf("%w: a different plugin set for %s is in use", ErrExists, version)
			}
			m.prepared, keep = &preparedSet{key: key, stage: stage, dest: dest, settings: settings}, true
			return nil
		}
		return m.store.WriteJSON(releaseSettingsPath(key), settings)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(stage, dest); err != nil {
		return err
	}
	if err := syncDirectory(parent); err != nil {
		return err
	}
	return m.store.WriteJSON(releaseSettingsPath(key), settings)
}

// preparedSet is a plugin set that waits for ReplacePrepared.
type preparedSet struct {
	key, stage, dest string
	settings         Settings
}

// sameSet tells whether two plugin sets hold the same files.
func sameSet(a, b string) (bool, error) {
	entries, err := os.ReadDir(a)
	if err != nil {
		return false, err
	}
	existing, err := os.ReadDir(b)
	if err != nil {
		return false, err
	}
	if len(existing) != len(entries) {
		return false, nil
	}
	for _, entry := range entries {
		sum, size, err := hashFile(filepath.Join(a, entry.Name()), maxImageBytes)
		if err != nil {
			return false, err
		}
		// A file that is missing or unreadable there is a difference.
		other, otherSize, err := hashFile(filepath.Join(b, entry.Name()), maxImageBytes)
		if err != nil || sum != other || size != otherSize {
			return false, nil
		}
	}
	return true, nil
}

// setInUse tells whether the running system uses a plugin set: its own one,
// or one an active extension comes from. Caller holds actions.
func (m *Manager) setInUse(dir string) bool {
	if dir == m.dir(m.current().Volume) {
		return true
	}
	links, _ := os.ReadDir(m.extDir)
	for _, link := range links {
		target, err := filepath.EvalSymlinks(filepath.Join(m.extDir, link.Name()))
		if err == nil && strings.HasPrefix(target, dir+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// ReplacePrepared puts the set that PrepareUpdate held back in the place of
// the other one of its release. The updater calls it once the slot that could
// start with the old one is empty. The two change places in one step; after
// an error the old one is still there. Without a held-back set it does
// nothing.
func (m *Manager) ReplacePrepared(version, variant string) error {
	m.actions.Lock()
	defer m.actions.Unlock()
	set := m.prepared
	if set == nil || set.key != releaseKey(version, variant) {
		return nil
	}
	if m.setInUse(set.dest) {
		return fmt.Errorf("%w: a different plugin set for %s is in use", ErrExists, version)
	}
	if err := swapDirectories(set.stage, set.dest); err != nil {
		return err
	}
	m.prepared = nil
	slog.Info("plugin set of an earlier attempt replaced", "release", set.key)
	os.RemoveAll(set.stage) // now the old one; what stays goes with the next preparation
	if err := syncDirectory(filepath.Dir(set.dest)); err != nil {
		return err
	}
	return m.store.WriteJSON(releaseSettingsPath(set.key), set.settings)
}

// DropPrepared removes the set PrepareUpdate held back: the update failed.
func (m *Manager) DropPrepared() {
	m.actions.Lock()
	defer m.actions.Unlock()
	if m.prepared != nil {
		os.RemoveAll(m.prepared.stage)
		m.prepared = nil
	}
}

// swapDirectories exchanges two directories on one filesystem.
func swapDirectories(fresh, old string) error {
	err := unix.Renameat2(unix.AT_FDCWD, fresh, unix.AT_FDCWD, old, unix.RENAME_EXCHANGE)
	if !errors.Is(err, unix.EINVAL) && !errors.Is(err, unix.ENOSYS) {
		return err
	}
	// A filesystem that cannot exchange: two steps, the first taken back
	// when the second fails.
	aside := fresh + ".old"
	if err := os.Rename(old, aside); err != nil {
		return err
	}
	if err := os.Rename(fresh, old); err != nil {
		return errors.Join(err, os.Rename(aside, old))
	}
	return os.Rename(aside, fresh)
}

func syncDirectory(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func syncTree(path string) error {
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := syncDirectory(filepath.Join(path, entry.Name())); err != nil {
			return err
		}
	}
	return syncDirectory(path)
}

// Healthy checks only enabled plugins. It performs no reads from /config.
func (m *Manager) Healthy() bool {
	m.actions.Lock()
	defer m.actions.Unlock()
	m.mu.Lock()
	loaded := m.loaded
	m.mu.Unlock()
	if !loaded {
		return false
	}
	for _, name := range m.current().Enabled {
		if _, ok := m.active[name]; !ok {
			return false
		}
	}
	return true
}

func releaseSettingsPath(version string) string { return "plugins/releases/" + version + ".json" }
func (m *Manager) settingsPath() string {
	if releaseVersion.MatchString(m.Release) {
		return releaseSettingsPath(m.key())
	}
	return settingsFile
}

// The first mutation in a new-style installation forks legacy plugin files.
// This keeps the original images usable by an older fallback OS as well.
// Caller holds actions and has checked that the volume is mounted.
func (m *Manager) ensureReleaseSet(volume string) error {
	if !releaseVersion.MatchString(m.Release) || m.dir(volume) != m.baseDir(volume) {
		return nil
	}
	parent := filepath.Join(m.baseDir(volume), "releases")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".initial-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for name := range m.installed(volume) {
		for _, suffix := range []string{".raw", manifestSuffix, manifestSuffix + ".minisig"} {
			source := filepath.Join(m.baseDir(volume), name+suffix)
			if _, err := os.Stat(source); os.IsNotExist(err) && strings.HasSuffix(suffix, ".minisig") {
				continue
			}
			if err := copyFile(source, filepath.Join(stage, name+suffix), 0o600); err != nil {
				return err
			}
		}
	}
	if err := os.WriteFile(filepath.Join(stage, ".ready"), []byte(m.Release+"\n"), 0o600); err != nil {
		return err
	}
	if err := syncTree(stage); err != nil {
		return err
	}
	if err := os.Rename(stage, m.releaseDir(volume, m.key())); err != nil {
		return err
	}
	return syncDirectory(parent)
}
