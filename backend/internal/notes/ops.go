package notes

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// FolderView is a folder as a viewer sees it.
type FolderView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Parent string `json:"parent,omitempty"`
	// SharedBy names the owner of a shared folder; ReadOnly says it may
	// only be read. Shares is the number of accounts an own one is shared
	// with.
	SharedBy string `json:"sharedBy,omitempty"`
	ReadOnly bool   `json:"readOnly,omitempty"`
	Shares   int    `json:"shares,omitempty"`
}

// NoteView is a note as a viewer sees it; Text only when asked for one.
type NoteView struct {
	ID          string       `json:"id"`
	Folder      string       `json:"folder,omitempty"`
	Title       string       `json:"title"`
	Excerpt     string       `json:"excerpt,omitempty"`
	Pinned      bool         `json:"pinned,omitempty"`
	Created     time.Time    `json:"created"`
	Updated     time.Time    `json:"updated"`
	Rev         int64        `json:"rev"`
	Size        int          `json:"size"`
	By          string       `json:"by,omitempty"`
	SharedBy    string       `json:"sharedBy,omitempty"`
	ReadOnly    bool         `json:"readOnly,omitempty"`
	Shares      int          `json:"shares,omitempty"`
	Attachments []Attachment `json:"attachments"`
	Text        *string      `json:"text,omitempty"`
	Tags        []string     `json:"tags,omitempty"`
	Template    bool         `json:"template,omitempty"`
	Trashed     time.Time    `json:"trashed,omitzero"`
	Locked      bool         `json:"locked,omitempty"`
}

// View is everything a viewer reaches: own and shared folders and notes.
type View struct {
	Folders []FolderView `json:"folders"`
	Notes   []NoteView   `json:"notes"`
}

func (s *Store) noteView(r Ref, acc *account, n *Meta, viewer *account) NoteView {
	v := NoteView{ID: handleIn(r, n.ID), Title: n.Title, Created: n.Created, Updated: n.Updated, Rev: n.Rev, Size: n.Size, By: n.By,
		Attachments: slices.Clone(n.Attachments), Tags: slices.Clone(n.Tags), Template: n.Template, Trashed: n.Trashed, Locked: n.Locked}
	if !n.Locked {
		v.Excerpt = n.Excerpt
	}
	if v.Attachments == nil {
		v.Attachments = []Attachment{}
	}
	if r.Shared() {
		v.SharedBy, v.ReadOnly = r.Owner, !r.CanWrite()
		if r.Kind == "folder" && n.Folder != "" {
			v.Folder = handleIn(r, n.Folder)
		}
		v.Pinned = viewer != nil && slices.Contains(viewer.ix.Pins, v.ID)
	} else {
		v.Folder, v.Pinned = n.Folder, n.Pinned
		v.Shares = s.shareCount(acc, "note", n.ID)
	}
	return v
}

func (s *Store) folderView(r Ref, acc *account, f *Folder) FolderView {
	v := FolderView{ID: handleIn(r, f.ID), Name: f.Name}
	if r.Shared() {
		v.SharedBy, v.ReadOnly = r.Owner, !r.CanWrite()
		if f.ID != r.Top && f.Parent != "" {
			v.Parent = handleIn(r, f.Parent)
		}
	} else {
		v.Parent = f.Parent
		v.Shares = s.shareCount(acc, "folder", f.ID)
	}
	return v
}

// visibleLocked calls fn for every note a viewer reaches (s.mu held),
// never one in the Papierkorb (trashLocked lists those).
func (s *Store) visibleLocked(root *os.Root, viewer string, fn func(Ref, *account, *Meta)) error {
	return s.reachLocked(root, viewer, func(r Ref, acc *account, n *Meta) {
		// A locked note is its owner's alone (1.62).
		if n.Trashed.IsZero() && !(n.Locked && r.Shared()) {
			s.tagLocked(root, acc, n)
			fn(r, acc, n)
		}
	})
}

// reachLocked calls fn for every note a viewer reaches, also trashed ones.
func (s *Store) reachLocked(root *os.Root, viewer string, fn func(Ref, *account, *Meta)) error {
	me, err := s.accountLocked(root, viewer)
	if err != nil {
		return err
	}
	if !me.stale {
		for i := range me.ix.Notes {
			n := &me.ix.Notes[i]
			fn(Ref{Viewer: viewer, Owner: viewer, ID: n.ID, Handle: n.ID, Rights: RightOwner}, me, n)
		}
	}
	if err := s.scanLocked(root); err != nil {
		return err
	}
	for _, hit := range s.grantsOfLocked(viewer) {
		r := Ref{Viewer: viewer, Owner: hit.owner.name, Rights: RightRead, Grant: hit.grant.ID, Kind: hit.share.Kind}
		if hit.grant.Write {
			r.Rights = RightWrite
		}
		acc := hit.owner
		if hit.share.Kind == "note" {
			if _, n := acc.note(hit.share.Target); n != nil {
				r.ID, r.Handle = n.ID, hit.grant.ID
				fn(r, acc, n)
			}
			continue
		}
		r.Top = hit.share.Target
		if _, f := acc.folder(r.Top); f == nil {
			continue
		}
		for i := range acc.ix.Notes {
			n := &acc.ix.Notes[i]
			if acc.within(n.Folder, r.Top) {
				nr := r
				nr.ID, nr.Handle = n.ID, handleIn(r, n.ID)
				fn(nr, acc, n)
			}
		}
	}
	return nil
}

// List returns the folders and notes a viewer reaches.
func (s *Store) List(viewer string) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return View{}, err
	}
	defer root.Close()
	out := View{Folders: []FolderView{}, Notes: []NoteView{}}
	me, err := s.accountLocked(root, viewer)
	if err != nil {
		return View{}, err
	}
	if !me.stale {
		s.purgeLocked(root, me)
		for i := range me.ix.Folders {
			out.Folders = append(out.Folders, s.folderView(Ref{Viewer: viewer, Owner: viewer, Rights: RightOwner}, me, &me.ix.Folders[i]))
		}
	}
	if err := s.scanLocked(root); err != nil {
		return View{}, err
	}
	for _, hit := range s.grantsOfLocked(viewer) {
		if hit.share.Kind != "folder" {
			continue
		}
		r := Ref{Viewer: viewer, Owner: hit.owner.name, Rights: RightRead, Grant: hit.grant.ID, Kind: "folder", Top: hit.share.Target}
		if hit.grant.Write {
			r.Rights = RightWrite
		}
		for _, id := range hit.owner.below(r.Top) {
			if _, f := hit.owner.folder(id); f != nil {
				out.Folders = append(out.Folders, s.folderView(r, hit.owner, f))
			}
		}
	}
	err = s.visibleLocked(root, viewer, func(r Ref, acc *account, n *Meta) {
		out.Notes = append(out.Notes, s.noteView(r, acc, n, me))
	})
	if err != nil {
		return View{}, err
	}
	sortNotes(out.Notes)
	return out, nil
}

// sortNotes: pinned first, then the newest change.
func sortNotes(list []NoteView) {
	slices.SortStableFunc(list, func(a, b NoteView) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		if c := b.Updated.Compare(a.Updated); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
}

// Get returns a note with its text.
func (s *Store) Get(viewer, handle string) (NoteView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return NoteView{}, err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, handle, "note")
	if err != nil {
		return NoteView{}, err
	}
	_, n := acc.note(r.ID)
	if (!n.Trashed.IsZero() || n.Locked) && r.Shared() {
		return NoteView{}, ErrNotFound // in the owner's Papierkorb, or locked
	}
	text, err := readText(root, acc.name, n.ID)
	if err != nil {
		return NoteView{}, err
	}
	s.tagLocked(root, acc, n)
	v := s.noteView(r, acc, n, s.accounts[viewer])
	v.Text = &text
	return v, nil
}

// Create makes a note in a folder the viewer may write in ("" = the own
// top level).
func (s *Store) Create(viewer, folder, text string) (NoteView, error) {
	if err := checkText(text); err != nil {
		return NoteView{}, err
	}
	if IsEnvelope(text) { // a note is locked by Update (Lock), never made so
		return NoteView{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return NoteView{}, err
	}
	defer root.Close()
	r := Ref{Viewer: viewer, Owner: viewer, Rights: RightOwner}
	acc, err := s.accountLocked(root, viewer)
	if err != nil {
		return NoteView{}, err
	}
	in := ""
	if folder != "" {
		r, acc, err = s.resolveLocked(root, viewer, folder, "folder")
		if err != nil {
			return NoteView{}, err
		}
		if !r.CanWrite() {
			return NoteView{}, ErrReadOnly
		}
		in = r.ID
	}
	if len(acc.ix.Notes) >= MaxNotes {
		return NoteView{}, ErrFull
	}
	now := s.now()
	n := Meta{ID: newID(), Folder: in, Title: TitleOf(text), Excerpt: excerptOf(text), Created: now, Updated: now, Rev: 1, Size: len(text), By: viewer, Tags: TagsOf(text), tagged: true}
	if err := writeText(root, s, acc, n.ID, text); err != nil {
		return NoteView{}, err
	}
	acc.ix.Notes = append(acc.ix.Notes, n)
	if err := s.saveLocked(root, acc); err != nil {
		acc.ix.Notes = acc.ix.Notes[:len(acc.ix.Notes)-1]
		return NoteView{}, err
	}
	_, m := acc.note(n.ID)
	r.ID = n.ID
	v := s.noteView(r, acc, m, s.accounts[viewer])
	v.Text = &text
	return v, nil
}

// writeText writes the text of a note; a stale folder goes first.
func writeText(root *os.Root, s *Store, acc *account, id, text string) error {
	if acc.stale || !dirExists(root, acc.name+"/"+notesDir) {
		if err := s.saveLocked(root, acc); err != nil {
			return err
		}
	}
	return writeFile(root, acc, notesDir, id+".md", []byte(text))
}

func dirExists(root *os.Root, name string) bool {
	st, err := root.Lstat(name)
	return err == nil && st.IsDir()
}

// Change is what Update changes; nil fields stay.
type Change struct {
	Text *string
	// Rev must be the note's revision when Text is given (409 otherwise).
	Rev    int64
	Folder *string
	Pinned *bool
	// 1.60: Template marks a template (the owner); Restore takes a note
	// out of the Papierkorb (the owner).
	Template *bool
	Restore  bool
	// 1.62: Lock locks the note with Text as its envelope and Title as its
	// plain title; Unlock takes the lock off with the plain Text. Both are
	// the owner's; plain attachments go on Lock, encrypted ones on Unlock
	// (the browser uploaded their new copies before).
	Lock   bool
	Unlock bool
	Title  string
}

// Update changes a note's text (with its revision), its folder (the
// owner only) or whether it is pinned (for a shared note: in the view of
// the viewer only).
func (s *Store) Update(viewer, handle string, c Change) (NoteView, error) {
	if c.Text != nil {
		if err := checkText(*c.Text); err != nil {
			return NoteView{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return NoteView{}, err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, handle, "note")
	if err != nil {
		return NoteView{}, err
	}
	i, n := acc.note(r.ID)
	before := *n
	if !n.Trashed.IsZero() && (c.Text != nil || c.Folder != nil || c.Pinned != nil || c.Template != nil) {
		return NoteView{}, ErrInvalid
	}
	if (c.Restore || c.Template != nil) && r.Shared() {
		return NoteView{}, ErrOwnerOnly
	}
	if c.Folder != nil {
		if r.Shared() {
			return NoteView{}, ErrOwnerOnly
		}
		if *c.Folder != "" {
			if _, f := acc.folder(*c.Folder); f == nil {
				return NoteView{}, ErrNotFound
			}
		}
	}
	if c.Text != nil {
		if !r.CanWrite() {
			return NoteView{}, ErrReadOnly
		}
		if c.Rev != n.Rev {
			return NoteView{}, ErrConflict
		}
	}
	// 1.62 (PLAN §147): the guard of locked notes. The state comes from the
	// index and from the text itself (an older version may have dropped the
	// flag); plain text never goes into a locked note, also not from the
	// Agent's "append".
	envelope := c.Text != nil && IsEnvelope(*c.Text)
	locked := n.Locked
	if !locked && c.Text != nil {
		if old, err := readText(root, acc.name, n.ID); err == nil && IsEnvelope(old) {
			locked = true
		}
	}
	switch {
	case (c.Lock || c.Unlock) && r.Shared():
		return NoteView{}, ErrOwnerOnly
	case c.Lock && c.Unlock, (c.Lock || c.Unlock) && c.Text == nil:
		return NoteView{}, ErrInvalid
	case c.Lock && (!envelope || s.shareCount(acc, "note", n.ID) > 0):
		return NoteView{}, ErrLocked
	case c.Unlock && (!locked || envelope):
		return NoteView{}, ErrInvalid
	case locked && !c.Unlock && c.Text != nil && !envelope:
		return NoteView{}, ErrLocked
	case !locked && !c.Lock && envelope:
		return NoteView{}, ErrInvalid
	}
	if envelope {
		if kid := s.keyKidLocked(root, acc); kid == "" || envelopeKid(*c.Text) != kid {
			return NoteView{}, ErrLocked // not with the account's note key
		}
	}
	me := s.accounts[viewer]
	if c.Pinned != nil && r.Shared() {
		pins := slices.DeleteFunc(slices.Clone(me.ix.Pins), func(p string) bool { return p == handle })
		if *c.Pinned {
			pins = append(pins, handle)
		}
		old := me.ix.Pins
		me.ix.Pins = pins
		if err := s.saveLocked(root, me); err != nil {
			me.ix.Pins = old
			return NoteView{}, err
		}
	}
	changed := false
	if c.Text != nil {
		// 1.58 (PLAN §146): the text before goes into the versions first –
		// never of a locked note, before or after (1.62).
		if old, err := readText(root, acc.name, n.ID); err == nil && old != *c.Text && !locked && !c.Lock {
			s.keepVersionLocked(root, acc, *n, old, viewer)
		}
		if err := writeText(root, s, acc, n.ID, *c.Text); err != nil {
			return NoteView{}, err
		}
		n.Title, n.Size, n.By, n.Updated, n.Rev = TitleOf(*c.Text), len(*c.Text), viewer, s.now(), n.Rev+1
		n.Tags, n.tagged = TagsOf(*c.Text), true
		n.Excerpt = excerptOf(*c.Text)
		if (locked && !c.Unlock) || c.Lock {
			n.Tags, n.Locked = nil, true
			n.Excerpt = ""
			if t := cleanTitle(c.Title); t != "" {
				n.Title = t
			} else {
				n.Title = before.Title
			}
		}
		if c.Unlock {
			n.Locked = false
		}
		changed = true
	}
	if c.Folder != nil && *c.Folder != n.Folder {
		n.Folder, changed = *c.Folder, true
	}
	if c.Pinned != nil && !r.Shared() && *c.Pinned != n.Pinned {
		n.Pinned, changed = *c.Pinned, true
	}
	if c.Template != nil && *c.Template != n.Template {
		n.Template, changed = *c.Template, true
	}
	if c.Restore && !n.Trashed.IsZero() {
		n.Trashed, changed = time.Time{}, true
		if n.Folder != "" {
			if _, f := acc.folder(n.Folder); f == nil {
				n.Folder = ""
			}
		}
	}
	// Lock: the plain attachments go (their encrypted copies are there);
	// Unlock: the encrypted ones go (their plain copies are there).
	var dropped []string
	if c.Lock || c.Unlock {
		keep := n.Attachments[:0:0]
		for _, a := range n.Attachments {
			if a.Encrypted == c.Lock {
				keep = append(keep, a)
			} else {
				dropped = append(dropped, a.ID)
			}
		}
		n.Attachments = keep
	}
	if changed {
		if err := s.saveLocked(root, acc); err != nil {
			acc.ix.Notes[i] = before
			return NoteView{}, err
		}
	}
	for _, id := range dropped {
		_ = root.Remove(acc.name + "/" + attachDir + "/" + id)
	}
	if c.Lock {
		// No plain history of a locked note stays behind.
		_ = root.Remove(acc.name + "/" + versionsDir + "/" + n.ID + ".json")
	}
	_, n = acc.note(r.ID)
	v := s.noteView(r, acc, n, me)
	if c.Text != nil {
		v.Text = c.Text
	}
	return v, nil
}

// Delete deletes a note with its attachments: the owner, or an account
// that may write in a folder shared with it. A note shared on its own is
// only taken out of the view of a recipient (Leave).
func (s *Store) Delete(viewer, handle string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, handle, "note")
	if err != nil {
		return err
	}
	if r.Shared() && (r.Kind != "folder" || !r.CanWrite()) {
		if r.Kind == "folder" {
			return ErrReadOnly
		}
		return ErrOwnerOnly
	}
	// 1.60 (PLAN §147): into the Papierkorb first; gone for good only from
	// there (Purge) or after TrashDays.
	i, n := acc.note(r.ID)
	if !n.Trashed.IsZero() {
		if r.Shared() {
			return ErrOwnerOnly
		}
		return s.deleteNotesLocked(root, acc, []string{r.ID})
	}
	before := *n
	acc.ix.Notes[i].Trashed = s.now()
	if err := s.saveLocked(root, acc); err != nil {
		acc.ix.Notes[i] = before
		return err
	}
	return nil
}

func (s *Store) deleteNotesLocked(root *os.Root, acc *account, ids []string) error {
	beforeNotes, beforeShares := slices.Clone(acc.ix.Notes), slices.Clone(acc.ix.Shares)
	var files []string
	acc.ix.Notes = slices.DeleteFunc(acc.ix.Notes, func(n Meta) bool {
		if !slices.Contains(ids, n.ID) {
			return false
		}
		files = append(files, notesDir+"/"+n.ID+".md", versionsDir+"/"+n.ID+".json")
		for _, a := range n.Attachments {
			files = append(files, attachDir+"/"+a.ID)
		}
		return true
	})
	acc.ix.Shares = slices.DeleteFunc(acc.ix.Shares, func(sh Share) bool { return sh.Kind == "note" && slices.Contains(ids, sh.Target) })
	if err := s.saveLocked(root, acc); err != nil {
		acc.ix.Notes, acc.ix.Shares = beforeNotes, beforeShares
		return err
	}
	// The index no longer names them: a file left behind is never shown.
	for _, f := range files {
		_ = root.Remove(acc.name + "/" + f)
	}
	return nil
}

// CreateFolder makes an own folder ("" = at the top).
func (s *Store) CreateFolder(viewer, parent, name string) (FolderView, error) {
	name, err := CleanName(name)
	if err != nil {
		return FolderView{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return FolderView{}, err
	}
	defer root.Close()
	acc, err := s.accountLocked(root, viewer)
	if err != nil {
		return FolderView{}, err
	}
	if parent != "" {
		r, _, err := s.resolveLocked(root, viewer, parent, "folder")
		if err != nil {
			return FolderView{}, err
		}
		if r.Shared() {
			return FolderView{}, ErrOwnerOnly
		}
		if acc.depth(parent) >= MaxDepth {
			return FolderView{}, ErrFull
		}
	}
	if acc.stale {
		acc.ix = newIndex(acc.name, acc.created)
	}
	if len(acc.ix.Folders) >= MaxFolders {
		return FolderView{}, ErrFull
	}
	f := Folder{ID: newID(), Name: name, Parent: parent, Created: s.now()}
	acc.ix.Folders = append(acc.ix.Folders, f)
	if err := s.saveLocked(root, acc); err != nil {
		acc.ix.Folders = acc.ix.Folders[:len(acc.ix.Folders)-1]
		return FolderView{}, err
	}
	_, fp := acc.folder(f.ID)
	return s.folderView(Ref{Viewer: viewer, Owner: viewer, Rights: RightOwner}, acc, fp), nil
}

// UpdateFolder renames or moves an own folder; never into itself.
func (s *Store) UpdateFolder(viewer, id string, name, parent *string) (FolderView, error) {
	if name != nil {
		clean, err := CleanName(*name)
		if err != nil {
			return FolderView{}, err
		}
		name = &clean
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return FolderView{}, err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, id, "folder")
	if err != nil {
		return FolderView{}, err
	}
	if r.Shared() {
		return FolderView{}, ErrOwnerOnly
	}
	i, f := acc.folder(r.ID)
	before := *f
	if parent != nil && *parent != f.Parent {
		if *parent != "" {
			if _, p := acc.folder(*parent); p == nil {
				return FolderView{}, ErrNotFound
			}
			if acc.within(*parent, f.ID) {
				return FolderView{}, ErrInvalid
			}
			if acc.depth(*parent)+subDepth(acc, f.ID) > MaxDepth {
				return FolderView{}, ErrFull
			}
		}
		f.Parent = *parent
	}
	if name != nil {
		f.Name = *name
	}
	if err := s.saveLocked(root, acc); err != nil {
		acc.ix.Folders[i] = before
		return FolderView{}, err
	}
	return s.folderView(r, acc, &acc.ix.Folders[i]), nil
}

// subDepth is the depth of id with everything below it (1 for no children).
func subDepth(acc *account, id string) int {
	best := 1
	for _, f := range acc.ix.Folders {
		if f.Parent == id {
			best = max(best, 1+subDepth(acc, f.ID))
		}
	}
	return best
}

// FolderContent counts what deleting an own folder takes along.
func (s *Store) FolderContent(viewer, id string) (folders, notes int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return 0, 0, err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, id, "folder")
	if err != nil {
		return 0, 0, err
	}
	all := acc.below(r.ID)
	for _, n := range acc.ix.Notes {
		if slices.Contains(all, n.Folder) {
			notes++
		}
	}
	return len(all) - 1, notes, nil
}

// DeleteFolder deletes an own folder with every folder and note in it.
func (s *Store) DeleteFolder(viewer, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, id, "folder")
	if err != nil {
		return err
	}
	if r.Shared() {
		return ErrOwnerOnly
	}
	all := acc.below(r.ID)
	var ids []string
	for _, n := range acc.ix.Notes {
		if slices.Contains(all, n.Folder) {
			ids = append(ids, n.ID)
		}
	}
	beforeFolders, beforeShares, beforeNotes := slices.Clone(acc.ix.Folders), slices.Clone(acc.ix.Shares), slices.Clone(acc.ix.Notes)
	acc.ix.Folders = slices.DeleteFunc(acc.ix.Folders, func(f Folder) bool { return slices.Contains(all, f.ID) })
	acc.ix.Shares = slices.DeleteFunc(acc.ix.Shares, func(sh Share) bool { return sh.Kind == "folder" && slices.Contains(all, sh.Target) })
	// 1.60: the notes of the folder go into the Papierkorb (without their
	// folder); restored, they stand at the top level.
	now := s.now()
	for i := range acc.ix.Notes {
		if slices.Contains(ids, acc.ix.Notes[i].ID) {
			acc.ix.Notes[i].Folder = ""
			if acc.ix.Notes[i].Trashed.IsZero() {
				acc.ix.Notes[i].Trashed = now
			}
		}
	}
	if err := s.saveLocked(root, acc); err != nil {
		acc.ix.Folders, acc.ix.Shares, acc.ix.Notes = beforeFolders, beforeShares, beforeNotes
		return err
	}
	return nil
}

// ---------- attachments ----------

// inlineTypes are the pictures a page may show inline; everything else is
// only ever downloaded (an SVG or an HTML file of another account must not
// run on the origin of TitanOS).
var inlineTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// Inline reports whether an attachment of this type may be shown inline.
func Inline(typ string) bool { return inlineTypes[typ] }

// AddAttachment stores a file for a note the viewer may write; the type is
// sniffed from its first bytes, never taken from the browser.
func (s *Store) AddAttachment(viewer, handle, name string, body io.Reader) (Attachment, error) {
	return s.AddAttachmentAs(viewer, handle, name, body, AttachPlain)
}

// AttachMode is how an attachment comes (1.62).
type AttachMode int

const (
	// AttachPlain: a plain file; refused for a locked note.
	AttachPlain AttachMode = iota
	// AttachEncrypted: encrypted in the browser for a locked note (the
	// owner's, always a download).
	AttachEncrypted
	// AttachUnlocking: the plain copy for "Sperre entfernen" – only this
	// way does a plain file go into a locked note (an old client or a
	// stale tab never sends it).
	AttachUnlocking
)

// AddAttachmentAs adds an attachment in the given mode.
func (s *Store) AddAttachmentAs(viewer, handle, name string, body io.Reader, mode AttachMode) (Attachment, error) {
	encrypted := mode == AttachEncrypted
	name, err := CleanName(cleanFileName(name))
	if err != nil {
		return Attachment{}, err
	}
	s.mu.Lock()
	root, err := s.openLocked()
	if err != nil {
		s.mu.Unlock()
		return Attachment{}, err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, handle, "note")
	if err == nil && !r.CanWrite() {
		err = ErrReadOnly
	}
	if err == nil {
		if _, n := acc.note(r.ID); len(n.Attachments) >= MaxAttachments {
			err = ErrFull
		} else if encrypted && r.Shared() {
			err = ErrOwnerOnly
		} else if n.Locked && mode == AttachPlain {
			err = ErrLocked
		} else if mode == AttachUnlocking && (!n.Locked || r.Shared()) {
			err = ErrInvalid
		}
	}
	if err == nil && (acc.stale || !dirExists(root, acc.name+"/"+attachDir)) {
		err = s.saveLocked(root, acc)
	}
	owner := r.Owner
	s.mu.Unlock()
	if err != nil {
		return Attachment{}, err
	}
	// The file is written without the lock (it may be large), then taken
	// into the note under it, after the rights are checked again.
	dir, err := root.OpenRoot(owner + "/" + attachDir)
	if err != nil {
		return Attachment{}, errors.Join(ErrUnavailable, err)
	}
	defer dir.Close()
	id := newID()
	tmp := ".pending-" + id
	f, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return Attachment{}, errors.Join(ErrUnavailable, err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = dir.Remove(tmp)
		}
	}()
	head := make([]byte, 512)
	nHead, _ := io.ReadFull(body, head)
	head = head[:nHead]
	size, err := f.Write(head)
	if err == nil {
		var rest int64
		rest, err = io.Copy(f, io.LimitReader(body, MaxAttachmentBytes-int64(size)+1))
		size += int(rest)
	}
	if err == nil && size > MaxAttachmentBytes {
		err = ErrTooBig
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil && cerr != nil {
		err = cerr
	}
	if err != nil {
		if errors.Is(err, ErrTooBig) {
			return Attachment{}, err
		}
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return Attachment{}, ErrTooBig
		}
		return Attachment{}, errors.Join(ErrUnavailable, err)
	}
	if size == 0 {
		return Attachment{}, ErrInvalid
	}
	typ := http.DetectContentType(head)
	if i := strings.IndexByte(typ, ';'); i >= 0 {
		typ = typ[:i]
	}
	if encrypted {
		typ = "application/octet-stream"
	}
	a := Attachment{ID: id, Name: name, Type: typ, Size: int64(size), Created: s.now(), Encrypted: encrypted}
	s.mu.Lock()
	defer s.mu.Unlock()
	root2, err := s.openLocked()
	if err != nil {
		return Attachment{}, err
	}
	defer root2.Close()
	r, acc, err = s.resolveLocked(root2, viewer, handle, "note")
	if err != nil {
		return Attachment{}, err
	}
	if !r.CanWrite() {
		return Attachment{}, ErrReadOnly
	}
	if r.Owner != owner {
		return Attachment{}, ErrNotFound
	}
	i, n := acc.note(r.ID)
	if len(n.Attachments) >= MaxAttachments {
		return Attachment{}, ErrFull
	}
	if err := dir.Rename(tmp, id); err != nil {
		return Attachment{}, errors.Join(ErrUnavailable, err)
	}
	keep = true
	before := slices.Clone(n.Attachments)
	n.Attachments = append(n.Attachments, a)
	n.Updated, n.By = s.now(), viewer
	if err := s.saveLocked(root2, acc); err != nil {
		acc.ix.Notes[i].Attachments = before
		_ = dir.Remove(id)
		return Attachment{}, err
	}
	return a, nil
}

// cleanFileName keeps the last part of a path a browser may send.
func cleanFileName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if !utf8.ValidString(name) {
		return ""
	}
	return name
}

// OpenAttachment opens an attachment of a note the viewer may read.
func (s *Store) OpenAttachment(viewer, handle, id string) (Attachment, *os.File, error) {
	if !idRE.MatchString(id) {
		return Attachment{}, nil, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return Attachment{}, nil, err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, handle, "note")
	if err != nil {
		return Attachment{}, nil, err
	}
	_, n := acc.note(r.ID)
	i := slices.IndexFunc(n.Attachments, func(a Attachment) bool { return a.ID == id })
	if i < 0 {
		return Attachment{}, nil, ErrNotFound
	}
	f, err := root.Open(r.Owner + "/" + attachDir + "/" + id)
	if errors.Is(err, fs.ErrNotExist) {
		return Attachment{}, nil, ErrNotFound
	}
	if err != nil {
		return Attachment{}, nil, errors.Join(ErrUnavailable, err)
	}
	return n.Attachments[i], f, nil
}

// DeleteAttachment removes an attachment of a note the viewer may write.
func (s *Store) DeleteAttachment(viewer, handle, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, handle, "note")
	if err != nil {
		return err
	}
	if !r.CanWrite() {
		return ErrReadOnly
	}
	i, n := acc.note(r.ID)
	j := slices.IndexFunc(n.Attachments, func(a Attachment) bool { return a.ID == id })
	if j < 0 {
		return ErrNotFound
	}
	before := slices.Clone(n.Attachments)
	n.Attachments = slices.Delete(slices.Clone(n.Attachments), j, j+1)
	n.Updated, n.By = s.now(), viewer
	if err := s.saveLocked(root, acc); err != nil {
		acc.ix.Notes[i].Attachments = before
		return err
	}
	_ = root.Remove(r.Owner + "/" + attachDir + "/" + id)
	return nil
}

// ---------- search ----------

// Hit is a note found by Search with the whole line that matched first.
type Hit struct {
	Note NoteView `json:"note"`
	Line string   `json:"line,omitempty"`
}

// MaxHits bounds the answer of Search.
const MaxHits = 100

// Search finds the notes a viewer reaches whose title or text holds every
// word of the query (case does not matter).
func (s *Store) Search(viewer, query string) ([]Hit, error) {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 || len(query) > 200 {
		return nil, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	me, err := s.accountLocked(root, viewer)
	if err != nil {
		return nil, err
	}
	out := []Hit{}
	var readErr error
	err = s.visibleLocked(root, viewer, func(r Ref, acc *account, n *Meta) {
		if readErr != nil {
			return
		}
		var text string
		if !n.Locked { // a locked note is found by its title only (1.62)
			t, err := readText(root, acc.name, n.ID)
			if err != nil {
				readErr = err
				return
			}
			text = t
		}
		hay := strings.ToLower(n.Title + "\n" + text)
		for _, w := range words {
			if !strings.Contains(hay, w) {
				return
			}
		}
		h := Hit{Note: s.noteView(r, acc, n, me)}
		for _, line := range strings.Split(text, "\n") {
			low := strings.ToLower(line)
			if strings.TrimSpace(line) != "" && strings.Contains(low, words[0]) && strings.TrimSpace(line) != n.Title {
				h.Line = limitRunes(strings.TrimSpace(line), 400)
				break
			}
		}
		out = append(out, h)
	})
	if err == nil {
		err = readErr
	}
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b Hit) int { return b.Note.Updated.Compare(a.Note.Updated) })
	if len(out) > MaxHits {
		out = out[:MaxHits]
	}
	return out, nil
}

// Own reports whether everything a viewer reaches is its own and nobody
// else may write into its notes (the agent's rule of own data, 1.51).
func (s *Store) Own(viewer string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return false
	}
	defer root.Close()
	me, err := s.accountLocked(root, viewer)
	if err != nil || s.scanLocked(root) != nil {
		return false
	}
	if len(s.grantsOfLocked(viewer)) > 0 {
		return false
	}
	for _, sh := range me.ix.Shares {
		for _, g := range sh.With {
			if g.Write && s.grantValid(me, g) {
				return false
			}
		}
	}
	return true
}
