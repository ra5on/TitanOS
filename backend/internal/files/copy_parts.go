package files

import (
	"io/fs"
	"log/slog"
	"os"
	"path"
	"syscall"
)

// A copy writes each file as .titanos-copy-<id>.titanos-part next to its
// target. When titand stops in the middle, the part stays. For targets on a
// data volume the copy leaves a note like an upload does (sweep.go), and
// the hourly sweep removes parts that are older than a day and do not
// belong to a running job. A save over WebDAV, an extraction and an undo
// across file systems do the same, the last two with a folder. USB drives have no notes; their parts go when a
// move or a new copy meets them there.

// holdCopyPart marks a part file as in use and leaves a note for the sweep.
func (m *Manager) holdCopyPart(root Root, id, part string) {
	m.mu.Lock()
	if m.copyParts == nil {
		m.copyParts = map[string]bool{}
	}
	m.copyParts[id] = true
	m.mu.Unlock()
	if root.Dir != "" {
		m.noteUpload(root, id, part)
	}
}

// releaseCopyPart forgets a part file that was published or removed.
func (m *Manager) releaseCopyPart(root Root, id string) {
	m.letGoCopyPart(id)
	if root.Dir != "" {
		m.forgetUpload(root, id)
	}
}

// letGoCopyPart ends the work on a part that may still be there; its note
// stays for the sweep.
func (m *Manager) letGoCopyPart(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.copyParts, id)
}

// dropPart removes a part file or stage folder that is not needed any more
// (or has been published, then there is nothing to remove).
func (m *Manager) dropPart(r *os.Root, root Root, id, part string) {
	if err := r.RemoveAll(part); err != nil {
		slog.Warn("unfinished files cannot be removed, the sweep tries again", "root", root.ID, "err", err)
		m.letGoCopyPart(id)
		return
	}
	m.releaseCopyPart(root, id)
}

func (m *Manager) copyPartActive(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.copyParts[id]
}

// stalePart reports whether p is a part file of titand (a copy or an
// upload) that nobody has written to for a day and no running job holds.
func (m *Manager) stalePart(info fs.FileInfo, name string) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || stat.Nlink != 1 || stat.Uid != uint32(os.Geteuid()) || m.now().Sub(info.ModTime()) <= uploadIdle {
		return false
	}
	if match := copyPartName.FindStringSubmatch(name); match != nil {
		return !m.copyPartActive(match[1])
	}
	return false
}

// removeStalePart removes p if it is a stale part file and reports whether
// it is gone.
func (m *Manager) removeStalePart(r *os.Root, p string) bool {
	info, err := r.Lstat(p)
	if err != nil || !m.stalePart(info, path.Base(p)) {
		return false
	}
	return r.Remove(p) == nil
}
