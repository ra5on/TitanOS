package api

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/pim/calweb"
	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

// Sharing between accounts (1.49, PLAN 133, docs/KALENDER.md "Teilen"):
// the owner of a calendar, a reminder list or the address book shares it
// with single accounts, each with "Ansehen" (read) or "Ansehen und
// bearbeiten" (read and write the entries). The routes sit next to the
// collections they belong to and have the guards of every route of
// T-Kalender and Kontakte (a web session of this node, no token, no MCP,
// no agent, not through the cluster, not in publicRoutes):
//
//	GET    /calendar/share-accounts            the accounts to choose from (names only)
//	GET    /calendar/calendars/{id}/shares     the grants of an own calendar
//	PUT    /calendar/calendars/{id}/shares     replace them {shares:[{account, write}]}
//	DELETE /calendar/calendars/{id}/shares     owner: end sharing; recipient: take it out of the own view
//
// and the same below /calendar/tasklists/{id} and /contacts/books/{id}.

var shareMessages = map[string]string{
	"pimshare_read_only":  "this collection is shared with you to read only",
	"pimshare_owner_only": "only the owner of this shared collection may do this",
	"pimshare_invalid":    "the accounts to share with are not valid",
	"pimshare_not_found":  "no such collection of yours",
}

// registerShares registers the routes of sharing (pimDataArea.register).
func (a pimDataArea) registerShares(mux *routeMux, web func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/calendar/share-accounts", web(a.handleShareAccounts))
	for _, s := range []struct {
		prefix string
		kind   pimstore.Kind
	}{
		{"/api/v1/calendar/calendars/{id}/shares", pimstore.Calendar},
		{"/api/v1/calendar/tasklists/{id}/shares", pimstore.Tasks},
		{"/api/v1/contacts/books/{id}/shares", pimstore.Contacts},
	} {
		kind := s.kind
		mux.HandleFunc("GET "+s.prefix, web(func(w http.ResponseWriter, r *http.Request) { a.handleShares(w, r, kind) }))
		mux.HandleFunc("PUT "+s.prefix, web(func(w http.ResponseWriter, r *http.Request) { a.handleSetShares(w, r, kind) }))
		mux.HandleFunc("DELETE "+s.prefix, web(func(w http.ResponseWriter, r *http.Request) { a.handleEndShares(w, r, kind) }))
	}
}

// shareAccount is an account the owner may share with: the name only
// (as the sign-in page of the home network shows them), never the role,
// lock state or anything else.
type shareAccount struct {
	Name string `json:"name"`
}

// handleShareAccounts lists the other accounts, sorted by name. A locked
// account stays in the list (sharing with it gives access once it is
// unlocked); the account asking is not in it.
func (a pimDataArea) handleShareAccounts(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r).Name
	out := []shareAccount{}
	if a.accounts != nil {
		for _, u := range a.accounts() {
			if u.Name != me && pimstore.ValidAccount(u.Name) {
				out = append(out, shareAccount{Name: u.Name})
			}
		}
	}
	slices.SortFunc(out, func(x, y shareAccount) int { return strings.Compare(x.Name, y.Name) })
	writeJSON(w, http.StatusOK, out)
}

// grantView is a grant as the owner sees it.
type grantView struct {
	Account string    `json:"account"`
	Write   bool      `json:"write"`
	Since   time.Time `json:"since,omitzero"`
}

type sharesView struct {
	ID     string      `json:"id"`
	Kind   string      `json:"kind"`
	Shares []grantView `json:"shares"`
}

func viewGrants(id string, kind pimstore.Kind, grants []pimstore.Grant) sharesView {
	out := sharesView{ID: id, Kind: string(kind), Shares: []grantView{}}
	for _, g := range grants {
		out.Shares = append(out.Shares, grantView{Account: g.Account, Write: g.Write, Since: g.Since})
	}
	slices.SortFunc(out.Shares, func(x, y grantView) int { return strings.Compare(x.Account, y.Account) })
	return out
}

// shareStore is the store when the kind can be read now (503 otherwise).
func (a pimDataArea) shareStore(w http.ResponseWriter, kind pimstore.Kind) (*pimstore.Store, bool) {
	if a.store == nil || (a.store.Current != nil && a.store.Current(string(kind)) == "") {
		writePIMUnavailable(w, unavailableKind(kind))
		return nil, false
	}
	return a.store, true
}

func unavailableKind(kind pimstore.Kind) pimstore.Kind {
	if kind == pimstore.Contacts {
		return pimstore.Contacts
	}
	return pimstore.Calendar
}

// shareFail answers an error of a sharing route.
func shareFail(w http.ResponseWriter, r *http.Request, kind pimstore.Kind, id string, err error) {
	switch {
	case errors.Is(err, pimstore.ErrUnavailable), errors.Is(err, volumedata.ErrHeld):
		writePIMUnavailable(w, unavailableKind(kind))
	case errors.Is(err, pimstore.ErrNotFound), errors.Is(err, pimstore.ErrInvalidCollection), errors.Is(err, pimstore.ErrNoAccount):
		writeError(w, http.StatusNotFound, "pimshare_not_found", shareMessages["pimshare_not_found"])
	case errors.Is(err, pimstore.ErrShareInvalid):
		writeError(w, http.StatusBadRequest, "pimshare_invalid", shareMessages["pimshare_invalid"])
	case errors.Is(err, pimstore.ErrOwnerOnly):
		writeError(w, http.StatusForbidden, "pimshare_owner_only", shareMessages["pimshare_owner_only"])
	case errors.Is(err, pimstore.ErrTooManyCollections):
		writeError(w, http.StatusInsufficientStorage, "calendar_full", calendarMessages["calendar_full"])
	default:
		slog.Error("Calendar: sharing failed", "account", currentUser(r).Name, "kind", kind, "collection", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "the sharing could not be read or written")
	}
}

// ownCollection resolves an id for the owner's routes: an own collection
// (the birthdays are none), never a shared one (share_owner_only).
func (a pimDataArea) ownCollection(store *pimstore.Store, kind pimstore.Kind, user, id string) (pimstore.Ref, error) {
	if id == calweb.BirthdaysID && kind == pimstore.Calendar {
		return pimstore.Ref{}, pimstore.ErrOwnerOnly
	}
	ref, err := store.Resolve(kind, user, id)
	if err != nil {
		return pimstore.Ref{}, err
	}
	if ref.Shared() {
		return pimstore.Ref{}, pimstore.ErrOwnerOnly
	}
	return ref, nil
}

func (a pimDataArea) handleShares(w http.ResponseWriter, r *http.Request, kind pimstore.Kind) {
	store, ok := a.shareStore(w, kind)
	if !ok {
		return
	}
	id, user := r.PathValue("id"), currentUser(r).Name
	ref, err := a.ownCollection(store, kind, user, id)
	if err != nil {
		shareFail(w, r, kind, id, err)
		return
	}
	grants, err := store.Shares(kind, ref.Owner, ref.Col)
	if err != nil {
		shareFail(w, r, kind, id, err)
		return
	}
	writeJSON(w, http.StatusOK, viewGrants(id, kind, grants))
}

type setSharesRequest struct {
	Shares []struct {
		Account string `json:"account"`
		Write   bool   `json:"write"`
	} `json:"shares"`
}

// handleSetShares replaces the grants of an own collection: who is not in
// the list loses access at once; who stays keeps the id the iPhone knows.
func (a pimDataArea) handleSetShares(w http.ResponseWriter, r *http.Request, kind pimstore.Kind) {
	store, ok := a.shareStore(w, kind)
	if !ok {
		return
	}
	var q setSharesRequest
	if !readJSON(w, r, &q) {
		return
	}
	if q.Shares == nil {
		writeError(w, http.StatusBadRequest, "pimshare_invalid", "shares is required (an empty list ends sharing)")
		return
	}
	id, user := r.PathValue("id"), currentUser(r).Name
	ref, err := a.ownCollection(store, kind, user, id)
	if err != nil {
		shareFail(w, r, kind, id, err)
		return
	}
	if _, err := store.GetCollection(kind, ref.Owner, ref.Col); err != nil {
		shareFail(w, r, kind, id, err)
		return
	}
	want := make([]pimstore.GrantSpec, 0, len(q.Shares))
	for _, s := range q.Shares {
		want = append(want, pimstore.GrantSpec{Account: s.Account, Write: s.Write})
	}
	grants, err := store.SetShares(kind, ref.Owner, ref.Col, want)
	if err != nil {
		shareFail(w, r, kind, id, err)
		return
	}
	noteTarget(r, string(kind)+"/"+id)
	writeJSON(w, http.StatusOK, viewGrants(id, kind, grants))
}

// handleEndShares: the owner ends sharing with everyone; a recipient takes
// the shared collection out of the own view (nothing is deleted).
func (a pimDataArea) handleEndShares(w http.ResponseWriter, r *http.Request, kind pimstore.Kind) {
	store, ok := a.shareStore(w, kind)
	if !ok {
		return
	}
	id, user := r.PathValue("id"), currentUser(r).Name
	if id == calweb.BirthdaysID && kind == pimstore.Calendar {
		shareFail(w, r, kind, id, pimstore.ErrNotFound)
		return
	}
	ref, err := store.Resolve(kind, user, id)
	if err != nil {
		shareFail(w, r, kind, id, err)
		return
	}
	if ref.Shared() {
		if err = store.Leave(kind, user, id); err == nil && kind == pimstore.Calendar {
			a.unhide(user, id) // a later share gets a new id anyway
		}
	} else {
		if _, err = store.GetCollection(kind, ref.Owner, ref.Col); err == nil {
			_, err = store.SetShares(kind, ref.Owner, ref.Col, nil)
		}
	}
	if err != nil {
		shareFail(w, r, kind, id, err)
		return
	}
	noteTarget(r, string(kind)+"/"+id)
	w.WriteHeader(http.StatusNoContent)
}

// shareAccountsOf is the hook of the users manager (nil in tests that
// build the area by hand).
func shareAccountsOf(users *auth.Users) func() []auth.User {
	if users == nil {
		return nil
	}
	return users.List
}

// sharedBookList is what the lists of Kontakte add (1.49): the books
// shared with the account and with how many accounts each own book is
// shared.
type sharedBookList struct {
	books  []bookView
	counts map[string]int
}

func (a pimDataArea) sharedBooks(store *pimstore.Store, user string) (sharedBookList, error) {
	out := sharedBookList{books: []bookView{}}
	if !a.shared {
		return out, nil
	}
	refs, err := store.SharedRefs(pimstore.Contacts, user)
	if err != nil {
		return out, err
	}
	for _, ref := range refs {
		col, err := store.Collection(ref)
		if errors.Is(err, pimstore.ErrNotFound) || errors.Is(err, pimstore.ErrNoAccount) {
			continue
		}
		if err != nil {
			return out, err
		}
		ix, _, err := a.cache.bookRef(store, ref)
		if err != nil {
			return out, err
		}
		out.books = append(out.books, bookView{ID: ref.ID, Name: col.Name, Count: ix.Len(), SharedBy: ref.Owner, ReadOnly: !ref.CanWrite()})
	}
	slices.SortFunc(out.books, func(x, y bookView) int { return strings.Compare(x.SharedBy, y.SharedBy) })
	if out.counts, err = store.SharedCounts(pimstore.Contacts, user); err != nil {
		return out, err
	}
	return out, nil
}

// ownBook answers 403 pimshare_owner_only for a book shared with the
// account where only the own one is meant (suggestions of T-Mail, merges;
// Sicherheitsdurchsicht 1.49, T-10); true for the own book.
func (a pimDataArea) ownBook(w http.ResponseWriter, r *http.Request, store *pimstore.Store, user, book string) bool {
	ref, err := a.ref(store, pimstore.Contacts, user, book)
	if err == nil && ref.Shared() {
		err = pimstore.ErrOwnerOnly
	}
	if err != nil {
		contactsFail(w, r, book, err, "contact_not_found")
		return false
	}
	return true
}

// stillShared reports whether a running answer through a Ref may go on
// (T-4: an export or a multiget that runs while the share ends stops).
func stillShared(store *pimstore.Store, ref pimstore.Ref) bool {
	return !ref.Shared() || store.Check(ref, false) == nil
}
