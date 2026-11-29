package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

// Sharing between accounts (1.49, PLAN 133). The owner of a calendar, a
// reminder list or the address book shares it with single accounts, each
// with read or read+write rights. The entries stay once, in the owner's
// collection: the recipient sees it under an id of its own (a random UUID
// per grant) and every side reads and writes the same files, so the one
// change log drives both.
//
// The grants live next to the collection in shares.json (never in
// state.json: an older titand would write that anew without them; it
// ignores shares.json). The file goes with the collection's folder. A
// grant names the recipient with its creation time, so a new account of
// the same name inherits nothing.
//
// Nothing below resolves on its own: the functions of the store keep
// taking the real owner. A caller that may show shared collections asks
// Resolve (or ResolveCalDAV) and uses the Ref; one that does not (the
// archive, counts, suggestions) never sees them.

// Rights of a viewer on a collection.
type Rights int

const (
	// RightRead: read the entries.
	RightRead Rights = iota + 1
	// RightWrite: read, make, change and delete entries.
	RightWrite
	// RightOwner: everything, the collection's properties and sharing too.
	RightOwner
)

// ErrReadOnly: the viewer may not do this here (a read-only share, or a
// change of a shared collection only its owner makes). 403.
var ErrReadOnly = errors.New("pim: not allowed on this shared collection")

// ErrOwnerOnly: a change only the owner of a shared collection makes
// (name, colour, deleting it, sharing). 403.
var ErrOwnerOnly = errors.New("pim: only the owner changes this")

// ErrShareInvalid: a grant that cannot be made (oneself, an unknown
// account, too many). 400.
var ErrShareInvalid = errors.New("pim: invalid share")

// MaxGrants bounds the accounts one collection is shared with.
const MaxGrants = 100

const (
	sharesFile    = "shares.json"
	maxSharesFile = 256 << 10
)

// Ref is a collection as a viewer reaches it: the owner's account and
// collection (what the store functions take) and the id the viewer knows
// it by.
type Ref struct {
	Kind   Kind
	Viewer string
	Owner  string
	Col    string
	ID     string
	Rights Rights
}

// Shared reports whether the collection is another account's.
func (r Ref) Shared() bool { return r.Owner != r.Viewer }

// CanWrite reports whether the viewer may write entries.
func (r Ref) CanWrite() bool { return r.Rights >= RightWrite }

// Grant is one account a collection is shared with.
type Grant struct {
	Account string    `json:"account"`
	Created time.Time `json:"created,omitzero"`
	// ID is the id the recipient knows the collection by (a UUID).
	ID    string    `json:"id"`
	Write bool      `json:"write"`
	Since time.Time `json:"since,omitzero"`
}

// GrantSpec is what the owner asks for: an account and its rights.
type GrantSpec struct {
	Account string
	Write   bool
}

// sharesDoc is shares.json.
type sharesDoc struct {
	Version int     `json:"version"`
	Owner   owner   `json:"owner"`
	With    []Grant `json:"with"`
}

func newSharesDoc(name string, created time.Time, with []Grant) sharesDoc {
	return sharesDoc{Version: 1, Owner: owner{Name: name, Created: created}, With: with}
}

// shareIndex is what RAM knows of the grants of one kind on one volume:
// read once by a scan of .titanos/<kind>/*/*/shares.json.
type shareIndex struct {
	volume string
	// byOwner: owner → collection → grants.
	byOwner map[string]map[string]*shareSet
	// byID: recipient → grant id → where it points.
	byID map[string]map[string]shareTarget
}

type shareSet struct {
	ownerCreated time.Time
	with         []Grant
}

type shareTarget struct {
	owner, col string
}

func newShareIndex(volume string) *shareIndex {
	return &shareIndex{volume: volume, byOwner: map[string]map[string]*shareSet{}, byID: map[string]map[string]shareTarget{}}
}

// put replaces the grants of one collection.
func (ix *shareIndex) put(owner, col string, set *shareSet) {
	if old := ix.byOwner[owner][col]; old != nil {
		for _, g := range old.with {
			delete(ix.byID[g.Account], g.ID)
			if len(ix.byID[g.Account]) == 0 {
				delete(ix.byID, g.Account)
			}
		}
		delete(ix.byOwner[owner], col)
		if len(ix.byOwner[owner]) == 0 {
			delete(ix.byOwner, owner)
		}
	}
	if set == nil || len(set.with) == 0 {
		return
	}
	if ix.byOwner[owner] == nil {
		ix.byOwner[owner] = map[string]*shareSet{}
	}
	ix.byOwner[owner][col] = set
	for _, g := range set.with {
		if ix.byID[g.Account] == nil {
			ix.byID[g.Account] = map[string]shareTarget{}
		}
		ix.byID[g.Account][g.ID] = shareTarget{owner: owner, col: col}
	}
}

// newGrantID is a random UUID (version 4, lower case): it passes
// ValidCollection and never looks like an own name the web UI makes.
func newGrantID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // crypto/rand does not fail on Linux
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// shareKinds are the kinds that can be shared.
var shareKinds = []Kind{Calendar, Tasks, Contacts}

// sharesLocked returns the index of a kind for the current volume, read
// once (shareMu held by the caller).
func (s *Store) sharesLocked(kind Kind) (*shareIndex, error) {
	volume := "."
	if s.Current != nil {
		volume = s.Current(string(kind))
	}
	if volume == "" {
		delete(s.shares, kind)
		return nil, ErrUnavailable
	}
	if s.shares == nil {
		s.shares = map[Kind]*shareIndex{}
	}
	if ix := s.shares[kind]; ix != nil && ix.volume == volume {
		return ix, nil
	}
	ix, err := s.scanShares(kind, volume)
	if err != nil {
		return nil, err
	}
	s.shares[kind] = ix
	return ix, nil
}

// loadedShares is the index of a kind if RAM has it for the current
// volume, else nil (no disk).
func (s *Store) loadedShares(kind Kind) *shareIndex {
	volume := "."
	if s.Current != nil {
		volume = s.Current(string(kind))
	}
	if ix := s.shares[kind]; ix != nil && volume != "" && ix.volume == volume {
		return ix
	}
	return nil
}

// scanShares reads every shares.json of a kind: only folders of accounts
// that exist with the creation time of their owner.json, only valid
// collections. A file that cannot be parsed grants nothing (journal); a
// folder that cannot be read fails the scan (503, never "not shared",
// which would make iOS drop its copy).
func (s *Store) scanShares(kind Kind, volume string) (*shareIndex, error) {
	ix := newShareIndex(volume)
	root, release, err := s.open(kind, false)
	if errors.Is(err, fs.ErrNotExist) {
		return ix, nil
	}
	if err != nil {
		return nil, err
	}
	defer release()
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	list, err := dir.ReadDir(-1)
	dir.Close()
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		name := e.Name()
		if !e.IsDir() || !ValidAccount(name) {
			continue
		}
		var created time.Time
		if s.Account != nil {
			c, ok := s.Account(name)
			if !ok {
				continue
			}
			created = c
		}
		if err := s.scanAccountShares(ix, kind, root, name, created); err != nil {
			return nil, err
		}
	}
	return ix, nil
}

func (s *Store) scanAccountShares(ix *shareIndex, kind Kind, root *os.Root, name string, created time.Time) error {
	st, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	ar, err := root.OpenRoot(name)
	if err != nil {
		return err
	}
	defer ar.Close()
	var o owner
	if err := volumedata.ReadJSON(ar, ownerFile, &o, 4096); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if ioError(err) {
			return err // not readable now: 503, never "not shared" (Sicherheitsdurchsicht 1.49, T-1)
		}
		slog.Warn("Calendar: owner.json not readable; its shares are not used", "kind", kind, "account", name, "err", err)
		return nil
	}
	if !sameAccount(o, name, created) {
		return nil // an earlier account of the name: it grants nothing
	}
	dir, err := ar.Open(".")
	if err != nil {
		return err
	}
	cols, err := dir.ReadDir(-1)
	dir.Close()
	if err != nil {
		return err
	}
	for _, c := range cols {
		col := c.Name()
		if !c.IsDir() || !ValidCollection(col) || (kind == Contacts && col != DefaultBook) {
			continue
		}
		cr, err := ar.OpenRoot(col)
		if err != nil {
			return err
		}
		var doc sharesDoc
		err = volumedata.ReadJSON(cr, sharesFile, &doc, maxSharesFile)
		cr.Close()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if ioError(err) {
			// A disk that fails now ends no share: the scan fails (503) and
			// is not kept, the next request reads again (T-1).
			return err
		}
		if err != nil {
			slog.Warn("Calendar: shares.json not readable; the collection is not shared", "kind", kind, "account", name, "collection", col, "err", err)
			continue
		}
		if !sameAccount(doc.Owner, name, created) {
			continue
		}
		ix.put(name, col, &shareSet{ownerCreated: created, with: cleanGrants(name, doc.With)})
	}
	return nil
}

// ioError: the file system failed (EIO, EACCES …), as opposed to a file
// that is there but cannot be parsed or is too large.
func ioError(err error) bool {
	var pe *fs.PathError
	return errors.As(err, &pe) && !errors.Is(err, fs.ErrNotExist)
}

// sharedCTag is the ctag of a collection as a recipient sees it: the
// owner's, with the rights (T-3: a change of rights changes the ctag, so
// iOS reads the privileges and the pages their lists again).
func sharedCTag(ctag string, write bool) string {
	if ctag == "" {
		return ""
	}
	if write {
		return ctag + "~w"
	}
	return ctag + "~r"
}

// cleanGrants keeps the grants that can be: valid names and ids, not the
// owner, each account and id once.
func cleanGrants(owner string, in []Grant) []Grant {
	var out []Grant
	seen := map[string]bool{}
	for _, g := range in {
		if !ValidAccount(g.Account) || g.Account == owner || !uuidRE.MatchString(g.ID) || seen[g.Account] || seen["id:"+g.ID] {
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

// grantValid reports whether a grant still holds: owner and recipient
// exist with the creation times the grant was made for.
func (s *Store) grantValid(set *shareSet, owner string, g Grant) bool {
	if s.Account == nil {
		return true
	}
	oc, ok := s.Account(owner)
	if !ok || !oc.Equal(set.ownerCreated) {
		return false
	}
	rc, ok := s.Account(g.Account)
	return ok && rc.Equal(g.Created)
}

// grantOf finds the grant of a viewer's id (shareMu held).
func (s *Store) grantOfLocked(ix *shareIndex, viewer, id string) (shareTarget, Grant, bool) {
	t, ok := ix.byID[viewer][id]
	if !ok {
		return shareTarget{}, Grant{}, false
	}
	set := ix.byOwner[t.owner][t.col]
	if set == nil {
		return shareTarget{}, Grant{}, false
	}
	i := slices.IndexFunc(set.with, func(g Grant) bool { return g.Account == viewer && g.ID == id })
	if i < 0 || !s.grantValid(set, t.owner, set.with[i]) {
		return shareTarget{}, Grant{}, false
	}
	return t, set.with[i], true
}

// Resolve says what a viewer reaches with a collection id of a kind: an
// own collection (owner rights), a collection shared with the viewer
// (the grant's rights), else ErrNotFound. Own names that are no UUID are
// never looked up among the grants; when the grants cannot be read the
// answer is the error (503), never ErrNotFound.
func (s *Store) Resolve(kind Kind, viewer, id string) (Ref, error) {
	if !kind.valid() {
		return Ref{}, ErrInvalidCollection
	}
	if !ValidCollection(id) {
		return Ref{}, ErrInvalidCollection
	}
	if !ValidAccount(viewer) {
		return Ref{}, ErrInvalidAccount
	}
	own := Ref{Kind: kind, Viewer: viewer, Owner: viewer, Col: id, ID: id, Rights: RightOwner}
	if !uuidRE.MatchString(id) {
		return own, nil
	}
	held, err := s.holds(kind, viewer, id)
	if err != nil {
		return Ref{}, err
	}
	if held {
		return own, nil
	}
	s.shareMu.Lock()
	defer s.shareMu.Unlock()
	ix, err := s.sharesLocked(kind)
	if err != nil {
		return Ref{}, err
	}
	t, g, ok := s.grantOfLocked(ix, viewer, id)
	if !ok {
		return own, nil // not shared: the store answers ErrNotFound for it
	}
	r := Ref{Kind: kind, Viewer: viewer, Owner: t.owner, Col: t.col, ID: id, Rights: RightRead}
	if g.Write {
		r.Rights = RightWrite
	}
	return r, nil
}

// ResolveCalDAV is Resolve for an id of the CalDAV home, where calendars
// and reminder lists stand side by side: the kind comes with the Ref.
// An id neither knows is a calendar (ErrNotFound from the store, or a new
// one with MKCALENDAR).
func (s *Store) ResolveCalDAV(viewer, id string) (Ref, error) {
	if !ValidCollection(id) {
		return Ref{}, ErrInvalidCollection
	}
	kind, err := s.CalDAVKind(viewer, id)
	switch {
	case err == nil:
		return Ref{Kind: kind, Viewer: viewer, Owner: viewer, Col: id, ID: id, Rights: RightOwner}, nil
	case !errors.Is(err, ErrNotFound):
		return Ref{}, err
	}
	for _, k := range []Kind{Calendar, Tasks} {
		r, err := s.Resolve(k, viewer, id)
		if err != nil {
			return Ref{}, err
		}
		if r.Shared() {
			return r, nil
		}
	}
	return Ref{Kind: Calendar, Viewer: viewer, Owner: viewer, Col: id, ID: id, Rights: RightOwner}, nil
}

// Check says whether a Ref still holds (the grant is there with its
// rights); for an own one it is nil. Writes call it under the lock of
// the collection (PutOptions.BeforeCommit, DeleteObjectGuarded), so that
// ending a share and a write that runs meanwhile never cross.
func (s *Store) Check(r Ref, write bool) error {
	if !r.Shared() {
		return nil
	}
	s.shareMu.Lock()
	defer s.shareMu.Unlock()
	ix, err := s.sharesLocked(r.Kind)
	if err != nil {
		return err
	}
	t, g, ok := s.grantOfLocked(ix, r.Viewer, r.ID)
	if !ok || t.owner != r.Owner || t.col != r.Col {
		return ErrNotFound
	}
	if write && !g.Write {
		return ErrReadOnly
	}
	return nil
}

// Guard is a BeforeCommit for a write through a Ref: the grant is checked
// again under the collection's lock, then next (if any).
func (s *Store) Guard(r Ref, next func() error) func() error {
	if !r.Shared() {
		return next
	}
	return func() error {
		if err := s.Check(r, true); err != nil {
			return err
		}
		if next != nil {
			return next()
		}
		return nil
	}
}

// Collection returns the collection of a Ref as its viewer sees it: the
// viewer's id, and for a shared one the owner and whether it is read-only.
func (s *Store) Collection(r Ref) (Collection, error) {
	c, err := s.GetCollection(r.Kind, r.Owner, r.Col)
	if err != nil {
		return Collection{}, err
	}
	return r.view(c), nil
}

func (r Ref) view(c Collection) Collection {
	if !r.Shared() {
		return c
	}
	c.ID, c.SharedBy, c.ReadOnly, c.Virtual = r.ID, r.Owner, !r.CanWrite(), false
	c.CTag = sharedCTag(c.CTag, r.CanWrite())
	return c
}

// SharedCollections lists the collections of a kind shared with a
// viewer, by owner and then by the owner's order; ids are the viewer's.
// A collection of an owner whose data cannot be read now fails the list
// (503): a list without it would make iOS drop its copy.
func (s *Store) SharedCollections(kind Kind, viewer string) ([]Collection, error) {
	refs, err := s.SharedRefs(kind, viewer)
	if err != nil {
		return nil, err
	}
	out := make([]Collection, 0, len(refs))
	for _, r := range refs {
		c, err := s.Collection(r)
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoAccount) {
			continue // deleted meanwhile
		}
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b Collection) int {
		if a.SharedBy != b.SharedBy {
			return strings.Compare(a.SharedBy, b.SharedBy)
		}
		if a.Order != b.Order {
			return a.Order - b.Order
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

// SharedRefs are the Refs of the collections of a kind shared with a
// viewer (from RAM after the first scan).
func (s *Store) SharedRefs(kind Kind, viewer string) ([]Ref, error) {
	if !kind.valid() {
		return nil, ErrInvalidCollection
	}
	if !ValidAccount(viewer) {
		return nil, ErrInvalidAccount
	}
	if s.Account != nil {
		if _, ok := s.Account(viewer); !ok {
			return nil, ErrNoAccount
		}
	}
	s.shareMu.Lock()
	defer s.shareMu.Unlock()
	ix, err := s.sharesLocked(kind)
	if err != nil {
		return nil, err
	}
	var out []Ref
	for id := range ix.byID[viewer] {
		t, g, ok := s.grantOfLocked(ix, viewer, id)
		if !ok {
			continue
		}
		r := Ref{Kind: kind, Viewer: viewer, Owner: t.owner, Col: t.col, ID: id, Rights: RightRead}
		if g.Write {
			r.Rights = RightWrite
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b Ref) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// Shares lists the grants of an own collection (its owner asks); a
// grant whose recipient no longer exists is left out.
func (s *Store) Shares(kind Kind, owner, col string) ([]Grant, error) {
	if _, err := s.GetCollection(kind, owner, col); err != nil {
		return nil, err
	}
	s.shareMu.Lock()
	defer s.shareMu.Unlock()
	ix, err := s.sharesLocked(kind)
	if err != nil {
		return nil, err
	}
	set := ix.byOwner[owner][col]
	if set == nil {
		return []Grant{}, nil
	}
	out := []Grant{}
	for _, g := range set.with {
		if s.grantValid(set, owner, g) {
			out = append(out, g)
		}
	}
	return out, nil
}

// SharedCounts is the number of accounts each own collection of a kind
// is shared with (RAM after the first scan): the lists mark them.
func (s *Store) SharedCounts(kind Kind, owner string) (map[string]int, error) {
	s.shareMu.Lock()
	defer s.shareMu.Unlock()
	ix, err := s.sharesLocked(kind)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for col, set := range ix.byOwner[owner] {
		for _, g := range set.with {
			if s.grantValid(set, owner, g) {
				out[col]++
			}
		}
	}
	return out, nil
}

// grantIDUsed reports whether id is the id of a grant of an account in
// the kind or its CalDAV sibling: such an id is not made as an own
// collection (a CalDAV home holds each id once).
func (s *Store) grantIDUsed(kind Kind, account, id string) (bool, error) {
	if !uuidRE.MatchString(id) {
		return false, nil
	}
	s.shareMu.Lock()
	defer s.shareMu.Unlock()
	for _, k := range []Kind{kind, siblingKind(kind)} {
		if k == "" {
			continue
		}
		ix, err := s.sharesLocked(k)
		if err != nil {
			return false, err
		}
		if _, ok := ix.byID[account][strings.ToLower(id)]; ok {
			return true, nil
		}
		if _, ok := ix.byID[account][id]; ok {
			return true, nil
		}
	}
	return false, nil
}

// SetShares replaces the grants of an own collection: accounts kept keep
// their id and time, new ones get a new id, missing ones lose access at
// once. The virtual default becomes an own collection. An empty list
// ends sharing (the file goes).
func (s *Store) SetShares(kind Kind, owner, col string, want []GrantSpec) ([]Grant, error) {
	if len(want) > MaxGrants {
		return nil, ErrShareInvalid
	}
	seen := map[string]bool{}
	for _, w := range want {
		if !ValidAccount(w.Account) || w.Account == owner || seen[w.Account] {
			return nil, ErrShareInvalid
		}
		seen[w.Account] = true
		if s.Account != nil {
			if _, ok := s.Account(w.Account); !ok {
				return nil, ErrShareInvalid
			}
		}
	}
	return s.updateShares(kind, owner, col, func(old []Grant) []Grant {
		now := s.now().UTC().Truncate(time.Second)
		out := make([]Grant, 0, len(want))
		for _, w := range want {
			var created time.Time
			if s.Account != nil {
				created, _ = s.Account(w.Account)
			}
			g := Grant{Account: w.Account, Created: created, ID: newGrantID(), Write: w.Write, Since: now}
			if i := slices.IndexFunc(old, func(o Grant) bool { return o.Account == w.Account && o.Created.Equal(created) }); i >= 0 {
				g.ID, g.Since = old[i].ID, old[i].Since
			}
			out = append(out, g)
		}
		return out
	})
}

// Leave takes a collection shared with a viewer out of the viewer's view:
// the grant goes, nothing of the owner's is deleted. An id that is no
// share of the viewer is ErrNotFound.
func (s *Store) Leave(kind Kind, viewer, id string) error {
	r, err := s.Resolve(kind, viewer, id)
	if err != nil {
		return err
	}
	if !r.Shared() {
		return ErrNotFound
	}
	_, err = s.updateShares(kind, r.Owner, r.Col, func(old []Grant) []Grant {
		return slices.DeleteFunc(slices.Clone(old), func(g Grant) bool { return g.Account == viewer && g.ID == id })
	})
	return err
}

// shareEvent is a change to tell a recipient.
type shareEvent struct {
	account, id string
	gone, write bool
}

// updateShares changes the grants of an own collection under its lock
// (the same lock every write takes, so a write through a grant that goes
// meanwhile fails in its BeforeCommit).
func (s *Store) updateShares(kind Kind, owner, col string, change func(old []Grant) []Grant) ([]Grant, error) {
	if !kind.valid() || !ValidCollection(col) {
		return nil, ErrInvalidCollection
	}
	acc, done, err := s.beginWrite(kind, owner)
	if err != nil {
		return nil, err
	}
	var events []shareEvent
	var told *collection
	defer func() {
		if told != nil {
			s.changed(kind, owner, col, told)
		}
		s.tellShares(kind, events, told)
	}()
	defer done()
	c, err := acc.lookup(col)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.deleted {
		return nil, ErrNotFound
	}
	s.shareMu.Lock()
	ix, err := s.sharesLocked(kind)
	var old []Grant
	if err == nil {
		if set := ix.byOwner[owner][col]; set != nil {
			old = slices.Clone(set.with)
		}
	}
	s.shareMu.Unlock()
	if err != nil {
		return nil, err
	}
	// Grants of an earlier account of a recipient's name are dropped here.
	old = slices.DeleteFunc(old, func(g Grant) bool {
		return !s.grantValid(&shareSet{ownerCreated: acc.created, with: nil}, owner, g)
	})
	next := cleanGrants(owner, change(slices.Clone(old)))
	if len(next) == 0 && len(old) == 0 && c.virtual {
		return []Grant{}, nil // nothing to keep: the default stays virtual
	}
	ar, release, err := s.openWrite(acc)
	if err != nil {
		return nil, err
	}
	defer release()
	if c.virtual {
		if err := s.materialize(acc, ar, c); err != nil {
			return nil, err
		}
		cr, err := ar.OpenRoot(col)
		if err != nil {
			return nil, err
		}
		err = s.writeState(cr, c.st)
		cr.Close()
		if err != nil {
			return nil, err
		}
		told = c
	}
	cr, err := ar.OpenRoot(col)
	if err != nil {
		return nil, err
	}
	defer cr.Close()
	if len(next) == 0 {
		if err := cr.Remove(sharesFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if err := syncDir(cr); err != nil {
			return nil, err
		}
	} else if err := volumedata.WriteJSON(cr, sharesFile, newSharesDoc(owner, acc.created, next)); err != nil {
		return nil, err
	}
	s.shareMu.Lock()
	if ix, err := s.sharesLocked(kind); err == nil {
		ix.put(owner, col, &shareSet{ownerCreated: acc.created, with: next})
	}
	s.shareMu.Unlock()
	for _, g := range old {
		if !slices.ContainsFunc(next, func(n Grant) bool { return n.ID == g.ID }) {
			events = append(events, shareEvent{account: g.Account, id: g.ID, gone: true})
		}
	}
	for _, g := range next {
		events = append(events, shareEvent{account: g.Account, id: g.ID, write: g.Write})
	}
	if told == nil {
		told = c
	}
	return slices.Clone(next), nil
}

// tellShares tells the recipients of a change of sharing (OnChanged with
// their account and id; CTag "" when the collection is gone for them).
func (s *Store) tellShares(kind Kind, events []shareEvent, c *collection) {
	if s.OnChanged == nil || len(events) == 0 {
		return
	}
	ctag := ""
	if c != nil {
		c.mu.Lock()
		if !c.deleted {
			ctag = c.st.CTag()
		}
		c.mu.Unlock()
	}
	for _, e := range events {
		ev := Changed{Kind: kind, Account: e.account, Collection: e.id}
		if !e.gone {
			ev.CTag = sharedCTag(ctag, e.write)
		}
		s.OnChanged(ev)
	}
}

// recipientsOf are the current grants of a collection from RAM (no disk):
// a change of it goes to them as well.
func (s *Store) recipientsOf(kind Kind, owner, col string) []Grant {
	s.shareMu.Lock()
	defer s.shareMu.Unlock()
	ix := s.loadedShares(kind)
	if ix == nil {
		return nil
	}
	set := ix.byOwner[owner][col]
	if set == nil {
		return nil
	}
	var out []Grant
	for _, g := range set.with {
		if s.grantValid(set, owner, g) {
			out = append(out, g)
		}
	}
	return out
}

// dropShares forgets the grants of a deleted collection (its folder took
// shares.json along) and tells the recipients.
func (s *Store) dropShares(kind Kind, owner, col string) {
	s.shareMu.Lock()
	var gone []shareEvent
	if ix := s.loadedShares(kind); ix != nil {
		if set := ix.byOwner[owner][col]; set != nil {
			for _, g := range set.with {
				gone = append(gone, shareEvent{account: g.Account, id: g.ID, gone: true})
			}
		}
		ix.put(owner, col, nil)
	}
	s.shareMu.Unlock()
	s.tellShares(kind, gone, nil)
}

// forgetShares runs in ForgetUser: the account's own grants go with its
// folders (told to the recipients), and the account is taken out of the
// grants of every other owner (their shares.json written anew). Without
// a volume the files stay; the creation time in each grant keeps a new
// account of the name out.
func (s *Store) forgetShares(name string) {
	for _, kind := range shareKinds {
		s.shareMu.Lock()
		ix, err := s.sharesLocked(kind)
		var gone []shareEvent
		var from []shareTarget
		if err == nil {
			for col, set := range ix.byOwner[name] {
				for _, g := range set.with {
					gone = append(gone, shareEvent{account: g.Account, id: g.ID, gone: true})
				}
				ix.put(name, col, nil)
			}
			for _, t := range ix.byID[name] {
				from = append(from, t)
			}
		}
		s.shareMu.Unlock()
		if err != nil {
			slog.Info("Calendar: shares of a deleted account stay until the volume is there; a new account of the name does not get them", "kind", kind, "account", name, "err", err)
			continue
		}
		s.tellShares(kind, gone, nil)
		for _, t := range from {
			if _, err := s.updateShares(kind, t.owner, t.col, func(old []Grant) []Grant {
				return slices.DeleteFunc(old, func(g Grant) bool { return g.Account == name })
			}); err != nil && !errors.Is(err, ErrNotFound) {
				slog.Warn("Calendar: a deleted account not taken out of a share", "kind", kind, "account", name, "owner", t.owner, "err", errorKind(err))
			}
		}
	}
}

// errorKind is a short word for the journal (never a file name).
func errorKind(err error) string {
	switch {
	case errors.Is(err, ErrUnavailable):
		return "unavailable"
	case errors.Is(err, fs.ErrPermission):
		return "permission"
	}
	return "io"
}
