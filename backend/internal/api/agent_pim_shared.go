package api

import (
	"errors"
	"strings"

	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
	"github.com/ra5on/TitanOS/backend/internal/pim/tasks"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// 1.50 (owner 29.11.2026, PLAN §133 end): the agents – the KI-Agent and the
// personal Agent, both through this toolbox – see the calendars, reminder
// lists and address books other accounts shared with the person, with the
// person's rights there: "Ansehen" reads, "Ansehen und bearbeiten" may
// write entries as well. That comes on top of the agent's own rights (a
// change still asks, a delete is still sensitive). What only the owner
// does – rename, colour, delete the collection, share it – no tool of the
// agent does anyway. Every collection is reached through store.Resolve
// (the id the person knows it by: a UUID for a shared one), every write
// checks the grant again under the collection's lock (store.Guard), like
// the web routes of 1.49.

// pimCol is a collection as the account reaches it: the Ref the store
// functions take (owner, collection) and the collection as the person
// sees it (their id, name, owner, read-only).
type pimCol struct {
	ref pimstore.Ref
	col pimstore.Collection
}

func (c pimCol) shared() bool { return c.ref.Shared() }

// pimSharedName is the name of a shared collection with its owner, as the
// model and the person see it: "Familie (von anna)".
func pimSharedName(name, owner string) string {
	return name + " (von " + owner + ")"
}

// pimShared reports whether this run may see collections shared with the
// account: the two agents yes, Home Assistant Assist never (second review
// M1: the owner's decision named the agents; Assist's consent of 1.11 is
// for the account's own data and stays own-only).
func (b *agentToolbox) pimShared() bool { return b.assistActing == "" }

// pimCols are the collections of a kind of the account: the own ones by
// order, then those shared with it.
func (b *agentToolbox) pimCols(kind pimstore.Kind) ([]pimCol, error) {
	store, user := b.s.opts.PIM, b.pimAccount()
	cols, err := store.Collections(kind, user)
	if err != nil {
		return nil, err
	}
	out := make([]pimCol, 0, len(cols))
	for _, c := range cols {
		out = append(out, pimCol{ref: pimstore.Ref{Kind: kind, Viewer: user, Owner: user, Col: c.ID, ID: c.ID, Rights: pimstore.RightOwner}, col: c})
	}
	if !b.pimShared() {
		return out, nil
	}
	refs, err := store.SharedRefs(kind, user)
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		c, err := store.Collection(r)
		if errors.Is(err, pimstore.ErrNotFound) {
			continue // ended meanwhile
		}
		if err != nil {
			return nil, err
		}
		out = append(out, pimCol{ref: r, col: c})
	}
	return out, nil
}

// pimResolve finds the collection an id of the person names; write asks
// for the right to write entries there.
func (b *agentToolbox) pimResolve(kind pimstore.Kind, id string, write bool) (pimstore.Ref, error) {
	ref, err := b.s.opts.PIM.Resolve(kind, b.pimAccount(), id)
	if err != nil {
		return ref, err
	}
	if ref.Shared() && !b.pimShared() {
		return pimstore.Ref{}, pimstore.ErrNotFound
	}
	if write && !ref.CanWrite() {
		return ref, pimReadOnly(kind, ref.Owner)
	}
	return ref, nil
}

// pimReadOnly is the answer for a write in a collection shared read-only:
// clear, so that the model can tell the person.
func pimReadOnly(kind pimstore.Kind, owner string) error {
	what := map[pimstore.Kind]string{pimstore.Calendar: "calendar", pimstore.Contacts: "address book", pimstore.Tasks: "reminder list"}[kind]
	return toolcatalog.Errorf("this %s is shared by %s with the person to view only (Ansehen): nothing can be added, changed or deleted there. Only %s can allow editing (Teilen › Ansehen und bearbeiten).", what, owner, owner)
}

// pimShareErr turns the errors of a shared collection into words for the
// model; others go on to pimError.
func pimShareErr(err error, kind pimstore.Kind, owner string) error {
	var worded *toolcatalog.ToolError
	switch {
	case errors.As(err, &worded):
		return err
	case errors.Is(err, pimstore.ErrReadOnly):
		return pimReadOnly(kind, owner)
	case errors.Is(err, pimstore.ErrOwnerOnly):
		return toolcatalog.Errorf("only %s, who shared it, can do this", owner)
	}
	return pimError(err, kind)
}

// pimPick finds the collection a wish of the model names (second review
// M2/L6): an id names exactly one; a bare name names own collections only
// (the first of that name); a shared one only by the exact form
// "Name (von besitzer)", compared with the owner of its share – so that a
// sharer cannot pass a collection off as the person's own or as another
// account's by its name. Two shared ones of that form: refused.
func pimPick(cols []pimCol, want string, name func(pimCol) string) (int, error) {
	want = strings.TrimSpace(want)
	for i, c := range cols {
		if c.col.ID == want {
			return i, nil
		}
	}
	for i, c := range cols {
		if !c.shared() && strings.EqualFold(name(c), want) {
			return i, nil
		}
	}
	found := -1
	for i, c := range cols {
		if c.shared() && strings.EqualFold(pimSharedName(name(c), c.ref.Owner), want) {
			if found >= 0 {
				return -1, toolcatalog.Errorf("%q names more than one shared collection; give its id from the list", want)
			}
			found = i
		}
	}
	if found < 0 {
		return -1, errPimNoMatch
	}
	return found, nil
}

var errPimNoMatch = errors.New("no such collection")

// pimListCols are reminder lists as collections for pimPick.
func pimListCols(user string, lists []tasks.List) []pimCol {
	out := make([]pimCol, 0, len(lists))
	for _, l := range lists {
		owner := user
		if l.SharedBy != "" {
			owner = l.SharedBy
		}
		out = append(out, pimCol{ref: pimstore.Ref{Kind: pimstore.Tasks, Viewer: user, Owner: owner, ID: l.ID}, col: pimstore.Collection{ID: l.ID, Name: l.Name}})
	}
	return out
}
