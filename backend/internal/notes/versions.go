package notes

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"time"
)

// 1.58 (PLAN §146, owner 30.11.2026: "dass man zum vorherigen zurück kann.
// Vielleicht öfter zurück kann"): each note keeps its last 20 earlier
// versions in <account>/v/<id>.json. Saving by itself every few seconds
// does not fill them: the text before a change becomes a version when it
// stood for VersionGap, another account wrote it, or the newest version is
// VersionGap old (long typing). Restoring is an
// ordinary change of the text, so the text before becomes a version too.

const (
	MaxVersions      = 20
	maxVersionsBytes = 8 << 20 // all versions of one note together
	// VersionGap is the least time between two versions of the same writer.
	VersionGap = 5 * time.Minute
)

// Version is one earlier text of a note.
type Version struct {
	Rev   int64     `json:"rev"`
	Saved time.Time `json:"saved"`
	By    string    `json:"by,omitempty"`
	Title string    `json:"title"`
	Size  int       `json:"size"`
	Text  string    `json:"text,omitempty"`
}

func readVersions(root *os.Root, owner, id string) ([]Version, error) {
	data, err := root.ReadFile(owner + "/" + versionsDir + "/" + id + ".json")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Join(ErrUnavailable, err)
	}
	var list []Version
	if json.Unmarshal(data, &list) != nil {
		return nil, nil // unreadable: as if there were none
	}
	return list, nil
}

// keepVersionLocked keeps the text a note had before a change (newest
// first). A failure keeps the change going: the text matters more than
// its history.
func (s *Store) keepVersionLocked(root *os.Root, acc *account, n Meta, text, writer string) {
	list, err := readVersions(root, acc.name, n.ID)
	if err != nil {
		return
	}
	// Kept: the first, another writer's text, a text that stood for a while
	// (a pause), and during long typing one every VersionGap.
	now := s.now()
	if len(list) > 0 && n.By == writer && now.Sub(n.Updated) < VersionGap && now.Sub(list[0].Saved) < VersionGap {
		return
	}
	v := Version{Rev: n.Rev, Saved: n.Updated, By: n.By, Title: TitleOf(text), Size: len(text), Text: text}
	list = append([]Version{v}, list...)
	total := 0
	for i, x := range list {
		total += len(x.Text)
		if i >= MaxVersions || (i > 0 && total > maxVersionsBytes) {
			list = list[:i]
			break
		}
	}
	data, err := json.Marshal(list)
	if err != nil {
		return
	}
	if !dirExists(root, acc.name+"/"+versionsDir) {
		if err := root.Mkdir(acc.name+"/"+versionsDir, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return
		}
	}
	_ = writeFile(root, acc, versionsDir, n.ID+".json", data)
}

// Versions lists the earlier versions of a note the viewer may read,
// newest first, without their texts.
func (s *Store) Versions(viewer, handle string) ([]Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, handle, "note")
	if err != nil {
		return nil, err
	}
	list, err := readVersions(root, acc.name, r.ID)
	if err != nil {
		return nil, err
	}
	out := make([]Version, 0, len(list))
	for _, v := range list {
		v.Text = ""
		out = append(out, v)
	}
	return out, nil
}

// VersionText returns one earlier version with its text.
func (s *Store) VersionText(viewer, handle string, rev int64) (Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return Version{}, err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, handle, "note")
	if err != nil {
		return Version{}, err
	}
	list, err := readVersions(root, acc.name, r.ID)
	if err != nil {
		return Version{}, err
	}
	for _, v := range list {
		if v.Rev == rev {
			return v, nil
		}
	}
	return Version{}, ErrNotFound
}
