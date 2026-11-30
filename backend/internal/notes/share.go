package notes

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// Sharing between accounts (1.56, PLAN §140 with the rules of §133): the
// owner shares a note or a folder (with every note and folder below it)
// with single accounts, each with "Ansehen" (read) or "Bearbeiten" (read,
// make, change and delete notes; in a shared folder also make notes).
// Renaming, moving and deleting folders, moving notes between folders and
// sharing stay with the owner. The notes stay once, in the owner's folder.
//
// The recipient knows a shared note or folder by the grant's own id (a
// UUID, never the owner's id): "<grant>" for the shared note or folder
// itself, "<grant>.<id>" for a note or folder inside a shared folder. A
// grant names the recipient with its creation time, so a new account of
// the same name inherits nothing; it is checked on every request.

// Rights of a viewer.
type Rights int

const (
	RightRead Rights = iota + 1
	RightWrite
	RightOwner
)

// Ref is a note or a folder as a viewer reaches it.
type Ref struct {
	Viewer, Owner string
	// ID is the owner's id of the note or folder, Handle the viewer's.
	ID, Handle string
	Rights     Rights
	// Grant is the grant's id for a shared one, Kind its kind and Top the
	// shared folder of a folder grant.
	Grant, Kind, Top string
}

// Shared reports whether the note or folder is another account's.
func (r Ref) Shared() bool { return r.Owner != r.Viewer }

// CanWrite reports whether the viewer may change notes.
func (r Ref) CanWrite() bool { return r.Rights >= RightWrite }

// GrantSpec is what the owner asks for: an account and its right.
type GrantSpec struct {
	Account string
	Write   bool
}

func validHandle(h string) bool {
	if idRE.MatchString(h) || uuidRE.MatchString(h) {
		return true
	}
	g, id, ok := strings.Cut(h, ".")
	return ok && uuidRE.MatchString(g) && idRE.MatchString(id)
}

// ValidHandle reports whether h can name a note or a folder for a viewer.
func ValidHandle(h string) bool { return validHandle(h) }

func cleanGrants(owner string, in []Grant) []Grant {
	var out []Grant
	seen := map[string]bool{}
	for _, g := range in {
		if !accountRE.MatchString(g.Account) || g.Account == owner || !uuidRE.MatchString(g.ID) || seen[g.Account] || seen["id:"+g.ID] {
			continue
		}
		seen[g.Account], seen["id:"+g.ID] = true, true
		out = append(out, g)
		if len(out) == MaxGrants {
			break
		}
	}
	return out
}

// scanLocked loads every account of the volume once, so that the grants of
// all owners are known (s.mu held).
func (s *Store) scanLocked(root *os.Root) error {
	if s.scanned {
		return nil
	}
	dir, err := root.Open(".")
	if err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	entries, err := dir.ReadDir(-1)
	dir.Close()
	if err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	for _, e := range entries {
		if !e.IsDir() || !accountRE.MatchString(e.Name()) {
			continue
		}
		if _, err := s.accountLocked(root, e.Name()); err != nil && !errors.Is(err, ErrNoAccount) {
			return err
		}
	}
	s.scanned = true
	return nil
}

// grantValid: owner and recipient exist with the creation times the grant
// and the folder were made for.
func (s *Store) grantValid(owner *account, g Grant) bool {
	if owner.stale {
		return false
	}
	oc, ok := s.created(owner.name)
	if !ok || !oc.Equal(owner.created) {
		return false
	}
	rc, ok := s.created(g.Account)
	return ok && rc.Equal(g.Created)
}

type grantHit struct {
	owner *account
	share *Share
	grant Grant
}

// grantLocked finds the grant a viewer knows by id (s.mu held, scanned).
func (s *Store) grantLocked(viewer, id string) (grantHit, bool) {
	for _, acc := range s.accounts {
		if acc.name == viewer || acc.stale {
			continue
		}
		for i := range acc.ix.Shares {
			sh := &acc.ix.Shares[i]
			for _, g := range sh.With {
				if g.Account == viewer && g.ID == id && s.grantValid(acc, g) {
					return grantHit{owner: acc, share: sh, grant: g}, true
				}
			}
		}
	}
	return grantHit{}, false
}

// grantsOfLocked lists the grants with a viewer, sorted by owner and id.
func (s *Store) grantsOfLocked(viewer string) []grantHit {
	var out []grantHit
	for _, acc := range s.accounts {
		if acc.name == viewer || acc.stale {
			continue
		}
		for i := range acc.ix.Shares {
			sh := &acc.ix.Shares[i]
			for _, g := range sh.With {
				if g.Account == viewer && s.grantValid(acc, g) {
					out = append(out, grantHit{owner: acc, share: sh, grant: g})
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b grantHit) int {
		if c := strings.Compare(a.owner.name, b.owner.name); c != 0 {
			return c
		}
		return strings.Compare(a.grant.ID, b.grant.ID)
	})
	return out
}

func (acc *account) shareOf(kind, target string) *Share {
	for i := range acc.ix.Shares {
		if acc.ix.Shares[i].Kind == kind && acc.ix.Shares[i].Target == target {
			return &acc.ix.Shares[i]
		}
	}
	return nil
}

// shareCount is the number of accounts a note or folder is shared with.
func (s *Store) shareCount(acc *account, kind, target string) int {
	sh := acc.shareOf(kind, target)
	if sh == nil {
		return 0
	}
	n := 0
	for _, g := range sh.With {
		if s.grantValid(acc, g) {
			n++
		}
	}
	return n
}

// resolveLocked says what a viewer reaches with a handle: kind "note" or
// "folder" (s.mu held). Own ids must exist; a shared one needs a valid
// grant, a note or folder inside a shared folder must lie in it.
func (s *Store) resolveLocked(root *os.Root, viewer, handle, kind string) (Ref, *account, error) {
	if !validHandle(handle) {
		return Ref{}, nil, ErrNotFound
	}
	me, err := s.accountLocked(root, viewer)
	if err != nil {
		return Ref{}, nil, err
	}
	if idRE.MatchString(handle) {
		ok := false
		if kind == "note" {
			_, n := me.note(handle)
			ok = n != nil && !me.stale
		} else {
			_, f := me.folder(handle)
			ok = f != nil && !me.stale
		}
		if !ok {
			return Ref{}, nil, ErrNotFound
		}
		return Ref{Viewer: viewer, Owner: viewer, ID: handle, Handle: handle, Rights: RightOwner}, me, nil
	}
	if err := s.scanLocked(root); err != nil {
		return Ref{}, nil, err
	}
	gid, inner, _ := strings.Cut(handle, ".")
	hit, ok := s.grantLocked(viewer, gid)
	if !ok {
		return Ref{}, nil, ErrNotFound
	}
	r := Ref{Viewer: viewer, Owner: hit.owner.name, Handle: handle, Rights: RightRead, Grant: gid, Kind: hit.share.Kind}
	if hit.grant.Write {
		r.Rights = RightWrite
	}
	acc := hit.owner
	switch {
	case inner == "" && hit.share.Kind == kind:
		r.ID = hit.share.Target
	case inner != "" && hit.share.Kind == "folder":
		r.ID, r.Top = inner, hit.share.Target
	default:
		return Ref{}, nil, ErrNotFound
	}
	if hit.share.Kind == "folder" {
		r.Top = hit.share.Target
		if _, f := acc.folder(r.Top); f == nil {
			return Ref{}, nil, ErrNotFound
		}
	}
	if kind == "note" {
		_, n := acc.note(r.ID)
		if n == nil || r.Top != "" && !acc.within(n.Folder, r.Top) {
			return Ref{}, nil, ErrNotFound
		}
		// A locked note is its owner's alone (1.62): for everybody else it
		// is not there – no read, change, delete, attachment or version.
		if n.Locked {
			return Ref{}, nil, ErrNotFound
		}
	} else {
		_, f := acc.folder(r.ID)
		if f == nil || r.Top != "" && !acc.within(r.ID, r.Top) {
			return Ref{}, nil, ErrNotFound
		}
	}
	return r, acc, nil
}

// handleIn is the viewer's handle of an owner's id reached through ref.
func handleIn(r Ref, id string) string {
	if !r.Shared() {
		return id
	}
	if r.Kind == "folder" && id == r.Top {
		return r.Grant
	}
	if r.Kind == "folder" {
		return r.Grant + "." + id
	}
	return r.Grant
}

// Shares returns the grants of an own note or folder (kind "note" or
// "folder"). Only the owner sees them.
func (s *Store) Shares(viewer, kind, id string) ([]Grant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, id, kind)
	if err != nil {
		return nil, err
	}
	if r.Shared() {
		return nil, ErrOwnerOnly
	}
	out := []Grant{}
	if sh := acc.shareOf(kind, r.ID); sh != nil {
		for _, g := range sh.With {
			if s.grantValid(acc, g) {
				out = append(out, g)
			}
		}
	}
	slices.SortFunc(out, func(a, b Grant) int { return strings.Compare(a.Account, b.Account) })
	return out, nil
}

// SetShares replaces the grants of an own note or folder: who is not in
// the list loses access at once, who stays keeps the id it knows.
func (s *Store) SetShares(viewer, kind, id string, want []GrantSpec) ([]Grant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, id, kind)
	if err != nil {
		return nil, err
	}
	if r.Shared() {
		return nil, ErrOwnerOnly
	}
	if kind == "note" && len(want) > 0 {
		if _, n := acc.note(r.ID); n != nil && n.Locked {
			return nil, ErrLocked // a locked note is its owner's alone (1.62)
		}
	}
	if len(want) > MaxGrants {
		return nil, ErrShareInvalid
	}
	old := map[string]Grant{}
	if sh := acc.shareOf(kind, r.ID); sh != nil {
		for _, g := range sh.With {
			old[g.Account] = g
		}
	}
	now := s.now()
	var with []Grant
	seen := map[string]bool{}
	for _, w := range want {
		if w.Account == viewer || seen[w.Account] {
			return nil, ErrShareInvalid
		}
		created, ok := s.created(w.Account)
		if !ok {
			return nil, ErrShareInvalid
		}
		seen[w.Account] = true
		g, had := old[w.Account]
		if !had || !g.Created.Equal(created) {
			g = Grant{Account: w.Account, Created: created, ID: newUUID(), Since: now}
		}
		g.Write = w.Write
		with = append(with, g)
	}
	shares := acc.ix.Shares[:0:0]
	for _, sh := range acc.ix.Shares {
		if !(sh.Kind == kind && sh.Target == r.ID) {
			shares = append(shares, sh)
		}
	}
	if len(with) > 0 {
		shares = append(shares, Share{Kind: kind, Target: r.ID, With: with})
	}
	before := acc.ix.Shares
	acc.ix.Shares = shares
	if err := s.saveLocked(root, acc); err != nil {
		acc.ix.Shares = before
		return nil, err
	}
	slices.SortFunc(with, func(a, b Grant) int { return strings.Compare(a.Account, b.Account) })
	if with == nil {
		with = []Grant{}
	}
	return with, nil
}

// Leave takes a note or folder shared with the viewer out of its view
// (the grant for the viewer goes; nothing is deleted).
func (s *Store) Leave(viewer, handle string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return err
	}
	defer root.Close()
	if !uuidRE.MatchString(handle) {
		return ErrNotFound
	}
	if _, err := s.accountLocked(root, viewer); err != nil {
		return err
	}
	if err := s.scanLocked(root); err != nil {
		return err
	}
	hit, ok := s.grantLocked(viewer, handle)
	if !ok {
		return ErrNotFound
	}
	acc := hit.owner
	before := slices.Clone(acc.ix.Shares)
	for i := range acc.ix.Shares {
		sh := &acc.ix.Shares[i]
		sh.With = slices.DeleteFunc(slices.Clone(sh.With), func(g Grant) bool { return g.Account == viewer && g.ID == handle })
	}
	acc.ix.Shares = slices.DeleteFunc(acc.ix.Shares, func(sh Share) bool { return len(sh.With) == 0 })
	if err := s.saveLocked(root, acc); err != nil {
		acc.ix.Shares = before
		return err
	}
	if me := s.accounts[viewer]; me != nil {
		pins := slices.DeleteFunc(slices.Clone(me.ix.Pins), func(p string) bool { return p == handle || strings.HasPrefix(p, handle+".") })
		if len(pins) != len(me.ix.Pins) {
			me.ix.Pins = pins
			_ = s.saveLocked(root, me) // a pin that stays points nowhere
		}
	}
	return nil
}

// ForgetUser removes what the notes keep of an account that was deleted
// or made anew: its folder and every grant with it. Without the volume
// the folder stays; its index names the account with its creation time,
// so a new account of the name neither reads nor keeps it.
func (s *Store) ForgetUser(name string) error {
	if !accountRE.MatchString(name) {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		delete(s.accounts, name)
		return err
	}
	defer root.Close()
	delete(s.accounts, name)
	if err := root.RemoveAll(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(ErrUnavailable, err)
	}
	if err := s.scanLocked(root); err != nil {
		return err
	}
	var first error
	for _, acc := range s.accounts {
		changed := false
		for i := range acc.ix.Shares {
			sh := &acc.ix.Shares[i]
			n := len(sh.With)
			sh.With = slices.DeleteFunc(sh.With, func(g Grant) bool { return g.Account == name })
			changed = changed || n != len(sh.With)
		}
		if changed && !acc.stale {
			acc.ix.Shares = slices.DeleteFunc(acc.ix.Shares, func(sh Share) bool { return len(sh.With) == 0 })
			if err := s.saveLocked(root, acc); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}
