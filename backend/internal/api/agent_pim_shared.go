package api

import (
	"errors"
	"strings"

	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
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

// pimColMatch reports whether a wish of the model names a collection: its
// id, its name or its name with the owner.
func pimColMatch(c pimCol, name, want string) bool {
	want = strings.TrimSpace(want)
	if c.col.ID == want || strings.EqualFold(name, want) {
		return true
	}
	return c.shared() && strings.EqualFold(pimSharedName(name, c.ref.Owner), want)
}
