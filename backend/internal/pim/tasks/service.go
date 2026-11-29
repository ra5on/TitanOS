package tasks

import (
	"cmp"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/pim/calweb"
	"github.com/ra5on/TitanOS/backend/internal/pim/recur"
	"github.com/ra5on/TitanOS/backend/internal/pim/store"
)

// Service is the reminders of the accounts over pim/store: the one place
// the web API and the agent's tools go through. Every write goes through
// store.Put/DeleteObject/…, so it moves ctag and sync token (the iPhone
// sees it on its next sync) and reaches the store's change signal like a
// change of an event. Account names are those of the caller (the account
// signed in, or the agent's); nothing here checks rights.
type Service struct {
	Store *store.Store
	// Now is the clock (DTSTAMP, COMPLETED); nil = time.Now.
	Now func() time.Time
	// Shared (1.49): the lists other accounts shared with the account are
	// listed and reached as well, each with the rights of its share
	// (store.Resolve). Without it only own lists are (the agent's tools).
	Shared bool
}

// ref resolves a list id of the account: an own list, or with Shared one
// shared with it.
func (s Service) ref(account, list string) (store.Ref, error) {
	if !s.Shared {
		return store.Ref{Kind: store.Tasks, Viewer: account, Owner: account, Col: list, ID: list, Rights: store.RightOwner}, nil
	}
	return s.Store.Resolve(store.Tasks, account, list)
}

// writable is ref for a write of reminders: store.ErrReadOnly for a list
// shared read-only.
func (s Service) writable(account, list string) (store.Ref, error) {
	r, err := s.ref(account, list)
	if err == nil && !r.CanWrite() {
		return store.Ref{}, store.ErrReadOnly
	}
	return r, err
}

// lists are the refs of all lists of the account: the own ones, then with
// Shared those shared with it.
func (s Service) lists(account string) ([]store.Ref, error) {
	cols, err := s.Store.Collections(store.Tasks, account)
	if err != nil {
		return nil, err
	}
	out := make([]store.Ref, 0, len(cols))
	for _, c := range cols {
		out = append(out, store.Ref{Kind: store.Tasks, Viewer: account, Owner: account, Col: c.ID, ID: c.ID, Rights: store.RightOwner})
	}
	if s.Shared {
		shared, err := s.Store.SharedRefs(store.Tasks, account)
		if err != nil {
			return nil, err
		}
		out = append(out, shared...)
	}
	return out, nil
}

// ErrNoStore: no store (titand -dev without PIM), answered like no volume.
var ErrNoStore = store.ErrUnavailable

func (s Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s Service) ready() error {
	if s.Store == nil {
		return ErrNoStore
	}
	return nil
}

func (s Service) local() *time.Location { return s.Store.Zone() }

func defaultName(lang string) string {
	if n, ok := DefaultListNames[lang]; ok {
		return n
	}
	return store.DefaultTaskListName
}

// Lists are the reminder lists of an account by order: the own ones, or
// the virtual default list (named in lang) until there is one.
func (s Service) Lists(account, lang string) ([]List, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	cols, err := s.Store.Collections(store.Tasks, account)
	if err != nil {
		return nil, err
	}
	refs := make([]store.Ref, len(cols))
	for i, c := range cols {
		refs[i] = store.Ref{Kind: store.Tasks, Viewer: account, Owner: account, Col: c.ID, ID: c.ID, Rights: store.RightOwner}
	}
	var counts map[string]int
	if s.Shared {
		shared, err := s.Store.SharedCollections(store.Tasks, account)
		if err != nil {
			return nil, err
		}
		cols = append(cols, shared...)
		for _, c := range shared {
			r, err := s.Store.Resolve(store.Tasks, account, c.ID)
			if err != nil {
				return nil, err
			}
			refs = append(refs, r)
		}
		if counts, err = s.Store.SharedCounts(store.Tasks, account); err != nil {
			return nil, err
		}
	}
	out := make([]List, 0, len(cols))
	for i, c := range cols {
		l := List{ID: c.ID, Name: c.Name, Color: c.Color, Order: c.Order, Virtual: c.Virtual, SharedBy: c.SharedBy, ReadOnly: c.ReadOnly}
		if c.SharedBy == "" {
			l.SharedWith = counts[c.ID]
		}
		if l.Color == "" {
			l.Color = store.DefaultTaskColor
		}
		if c.Virtual {
			l.Name = defaultName(lang)
		}
		objs, err := s.Store.Objects(store.Tasks, refs[i].Owner, refs[i].Col)
		if err != nil {
			return nil, err
		}
		l.Count = len(objs)
		for _, o := range objs {
			if !o.Task.Done() && !o.Task.Cancelled() {
				l.Open++
			}
		}
		out = append(out, l)
	}
	return out, nil
}

// CreateList makes a list; its id comes from the name like a calendar's
// (calweb.CalendarID) and is free among calendars and lists. The first own
// list makes the virtual default real as well (store.CreateCollection).
func (s Service) CreateList(account string, in ListInput) (List, error) {
	if err := s.ready(); err != nil {
		return List{}, err
	}
	if in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		return List{}, invalid("a list needs a name")
	}
	name := strings.TrimSpace(*in.Name)
	meta := store.Meta{Name: name, Color: store.DefaultTaskColor}
	if in.Color != nil && *in.Color != "" {
		meta.Color = *in.Color
	}
	var made store.Collection
	var err error
	for range 3 { // a list or calendar of the same name meanwhile: the next id
		var cols []store.Collection
		if cols, err = s.Store.Collections(store.Tasks, account); err != nil {
			return List{}, err
		}
		meta.Order = 0
		for _, c := range cols {
			meta.Order = max(meta.Order, c.Order+1)
		}
		if in.Order != nil {
			meta.Order = *in.Order
		}
		id := calweb.CalendarID(name, func(id string) bool {
			return s.Store.Holds(store.Tasks, account, id) || s.Store.Holds(store.Calendar, account, id)
		})
		if made, err = s.Store.CreateCollection(store.Tasks, account, id, meta); !errors.Is(err, store.ErrExists) {
			break
		}
	}
	if err != nil {
		return List{}, err
	}
	return List{ID: made.ID, Name: made.Name, Color: made.Color, Order: made.Order}, nil
}

// UpdateList changes name, color or order of a list.
func (s Service) UpdateList(account, id string, in ListInput) (List, error) {
	if err := s.ready(); err != nil {
		return List{}, err
	}
	patch := store.MetaPatch{Color: in.Color, Order: in.Order}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return List{}, invalid("a list needs a name")
		}
		patch.Name = &name
	}
	if r, err := s.ref(account, id); err != nil {
		return List{}, err
	} else if r.Shared() {
		return List{}, store.ErrOwnerOnly
	}
	c, err := s.Store.UpdateCollection(store.Tasks, account, id, patch)
	if err != nil {
		return List{}, err
	}
	return List{ID: c.ID, Name: c.Name, Color: c.Color, Order: c.Order, Count: c.Count}, nil
}

// DeleteList deletes a list with its reminders; the last one stays
// (store.ErrLastCollection).
func (s Service) DeleteList(account, id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if r, err := s.ref(account, id); err != nil {
		return err
	} else if r.Shared() {
		return store.ErrOwnerOnly // the recipient leaves it instead (store.Leave)
	}
	return s.Store.DeleteCollection(store.Tasks, account, id, "")
}

// Tasks lists reminders from the index (no disk): open ones by due (none
// last), priority (none last) and title; done ones by completion, newest
// first.
func (s Service) Tasks(account string, f Filter) ([]Item, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	var lists []store.Ref
	if f.List != "" {
		r, err := s.ref(account, f.List)
		if err != nil {
			return nil, err
		}
		lists = []store.Ref{r}
	} else {
		var err error
		if lists, err = s.lists(account); err != nil {
			return nil, err
		}
	}
	switch f.Status {
	case "", "open", "done", "all":
	default:
		return nil, invalid("status %q (open, done, all)", f.Status)
	}
	loc := s.local()
	out := []Item{}
	dueAt := map[string]time.Time{}
	for _, ref := range lists {
		id := ref.ID
		objs, err := s.Store.Objects(store.Tasks, ref.Owner, ref.Col)
		if err != nil {
			return nil, err
		}
		for _, o := range objs {
			done := o.Task.Done() || o.Task.Cancelled()
			switch f.Status {
			case "", "open":
				if done {
					continue
				}
			case "done":
				if !done {
					continue
				}
			}
			at := o.Task.DueAt(loc)
			if !f.DueBefore.IsZero() && (at.IsZero() || !at.Before(f.DueBefore)) {
				continue
			}
			it := itemOf(id, o, loc)
			dueAt[id+"/"+o.Name] = at
			out = append(out, it)
		}
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		if a.Done != b.Done {
			if a.Done {
				return 1
			}
			return -1
		}
		if a.Done {
			return -cmp.Compare(a.Completed, b.Completed)
		}
		da, db := dueAt[a.List+"/"+a.ID], dueAt[b.List+"/"+b.ID]
		switch {
		case da.IsZero() != db.IsZero():
			if da.IsZero() {
				return 1
			}
			return -1
		case !da.Equal(db):
			return da.Compare(db)
		}
		pa, pb := a.Priority, b.Priority
		if pa == 0 {
			pa = 10
		}
		if pb == 0 {
			pb = 10
		}
		if pa != pb {
			return pa - pb
		}
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
	return out, nil
}

// Due are the open reminders of all lists with DUE in [from, to) (the
// calendar shows them on their day): at most 400 days. A series shows its
// current occurrence only (the one iOS shows; the next one comes once it
// is ticked off).
func (s Service) Due(account string, from, to time.Time) ([]Item, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if !to.After(from) || to.After(from.AddDate(0, 0, recur.MaxWindowDays)) {
		return nil, recur.ErrWindow
	}
	all, err := s.Tasks(account, Filter{DueBefore: to})
	if err != nil {
		return nil, err
	}
	loc := s.local()
	out := all[:0]
	for _, it := range all {
		at, err := dueInstant(it, loc)
		if err == nil && !at.Before(from) {
			out = append(out, it)
		}
	}
	return out, nil
}

func dueInstant(it Item, loc *time.Location) (time.Time, error) {
	if it.DueAllDay {
		return time.ParseInLocation(time.DateOnly, it.Due, loc)
	}
	return time.Parse(time.RFC3339, it.Due)
}

// Get reads one reminder.
func (s Service) Get(account, list, id string) (Task, error) {
	if err := s.ready(); err != nil {
		return Task{}, err
	}
	r, err := s.ref(account, list)
	if err != nil {
		return Task{}, err
	}
	obj, err := s.Store.Get(store.Tasks, r.Owner, r.Col, id)
	if err != nil {
		return Task{}, err
	}
	t, err := Open(list, id, obj.ETag, obj.Data, s.local())
	t.ReadOnly = !r.CanWrite()
	return t, err
}

// target is the list of a new reminder: the one named, else the first.
// A write into the virtual default list makes it real with its name in
// in.Lang.
func (s Service) target(account string, in Input) (store.Ref, error) {
	list := in.List
	cols, err := s.Store.Collections(store.Tasks, account)
	if err != nil {
		return store.Ref{}, err
	}
	if list == "" && len(cols) > 0 {
		list = cols[0].ID
	}
	for _, c := range cols {
		if c.ID == list && c.Virtual && in.Lang != "" && defaultName(in.Lang) != c.Name {
			_, err := s.Store.CreateCollection(store.Tasks, account, c.ID, store.Meta{Name: defaultName(in.Lang), Color: store.DefaultTaskColor})
			if err != nil && !errors.Is(err, store.ErrExists) {
				return store.Ref{}, err
			}
		}
	}
	return s.writable(account, list)
}

// Create writes a new reminder (file <UID>.ics, a new UID).
func (s Service) Create(account string, in Input) (Task, error) {
	if err := s.ready(); err != nil {
		return Task{}, err
	}
	uid := newUID()
	data, err := Build(in, uid, s.now(), s.local())
	if err != nil {
		return Task{}, err
	}
	ref, err := s.target(account, in)
	if err != nil {
		return Task{}, err
	}
	name := uid + ".ics"
	res, err := s.Store.Put(store.Tasks, ref.Owner, ref.Col, name, data, store.PutOptions{IfNoneMatch: true, BeforeCommit: s.Store.Guard(ref, nil)})
	if err != nil {
		return Task{}, err
	}
	return Open(ref.ID, name, res.ETag, data, s.local())
}

// Update changes a reminder read with etag (store.ErrPrecondition when it
// changed meanwhile); a list other than its own in in.List moves it
// there (a new file there, then the old one deleted). An input that
// changes nothing writes nothing (the ETag stays; changed false).
func (s Service) Update(account, list, id, etag string, in Input) (Task, bool, error) {
	if err := s.ready(); err != nil {
		return Task{}, false, err
	}
	if etag == "" {
		return Task{}, false, invalid("etag missing")
	}
	src, err := s.writable(account, list)
	if err != nil {
		return Task{}, false, err
	}
	obj, err := s.Store.Get(store.Tasks, src.Owner, src.Col, id)
	if err != nil {
		return Task{}, false, err
	}
	if unquote(etag) != obj.ETag {
		return Task{}, false, store.ErrPrecondition
	}
	data, changed, err := Edit(obj.Data, in, s.now(), s.local())
	if err != nil {
		return Task{}, false, err
	}
	if in.List != "" && in.List != list {
		dst, err := s.writable(account, in.List)
		if err != nil {
			return Task{}, false, err
		}
		res, err := s.Store.Put(store.Tasks, dst.Owner, dst.Col, id, data, store.PutOptions{IfNoneMatch: true, BeforeCommit: s.Store.Guard(dst, nil)})
		if err != nil {
			return Task{}, false, err
		}
		if err := s.Store.DeleteObjectGuarded(store.Tasks, src.Owner, src.Col, id, obj.ETag, s.Store.Guard(src, nil)); err != nil {
			// Not moved: the copy goes again, the reminder stays where it was.
			if rerr := s.Store.DeleteObjectGuarded(store.Tasks, dst.Owner, dst.Col, id, res.ETag, s.Store.Guard(dst, nil)); rerr != nil {
				slog.Warn("Reminders: copy of a reminder not moved stays in the target list", "account", account, "err", rerr)
			}
			return Task{}, false, err
		}
		t, err := Open(in.List, id, res.ETag, data, s.local())
		return t, true, err
	}
	if !changed {
		t, err := Open(list, id, obj.ETag, obj.Data, s.local())
		return t, false, err
	}
	res, err := s.Store.Put(store.Tasks, src.Owner, src.Col, id, data, store.PutOptions{IfMatch: obj.ETag, BeforeCommit: s.Store.Guard(src, nil)})
	if err != nil {
		return Task{}, false, err
	}
	t, err := Open(list, id, res.ETag, data, s.local())
	return t, true, err
}

// SetDone ticks a reminder read with etag off (done) or opens it again
// (SetDone on the bytes: a series moves to its next occurrence and keeps
// the done one as a copy in the same list).
func (s Service) SetDone(account, list, id, etag string, done bool) (Done, error) {
	if err := s.ready(); err != nil {
		return Done{}, err
	}
	if etag == "" {
		return Done{}, invalid("etag missing")
	}
	ref, err := s.writable(account, list)
	if err != nil {
		return Done{}, err
	}
	owner, col := ref.Owner, ref.Col
	obj, err := s.Store.Get(store.Tasks, owner, col, id)
	if err != nil {
		return Done{}, err
	}
	if unquote(etag) != obj.ETag {
		return Done{}, store.ErrPrecondition
	}
	c, err := SetDone(obj.Data, done, s.now(), s.local())
	if err != nil {
		return Done{}, err
	}
	loc := s.local()
	if c.Data == nil {
		info, err := s.Store.Stat(store.Tasks, owner, col, id)
		if err != nil {
			return Done{}, err
		}
		return Done{Task: itemOf(list, info, loc)}, nil
	}
	if _, err := s.Store.Put(store.Tasks, owner, col, id, c.Data, store.PutOptions{IfMatch: obj.ETag, BeforeCommit: s.Store.Guard(ref, nil)}); err != nil {
		return Done{}, err
	}
	info, err := s.Store.Stat(store.Tasks, owner, col, id)
	if err != nil {
		return Done{}, err
	}
	out := Done{Task: itemOf(list, info, loc)}
	if c.Copy != nil {
		name := c.CopyUID + ".ics"
		if _, err := s.Store.Put(store.Tasks, owner, col, name, c.Copy, store.PutOptions{IfNoneMatch: true, BeforeCommit: s.Store.Guard(ref, nil)}); err != nil {
			// The series moved on; only the done copy is missing.
			slog.Warn("Reminders: done copy of a series not written", "account", account, "list", list, "err", err)
		} else if ci, err := s.Store.Stat(store.Tasks, owner, col, name); err == nil {
			it := itemOf(list, ci, loc)
			out.Copy = &it
		}
	}
	return out, nil
}

// Delete deletes a reminder read with etag (its sub-tasks stay).
func (s Service) Delete(account, list, id, etag string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if etag == "" {
		return invalid("etag missing")
	}
	ref, err := s.writable(account, list)
	if err != nil {
		return err
	}
	return s.Store.DeleteObjectGuarded(store.Tasks, ref.Owner, ref.Col, id, etag, s.Store.Guard(ref, nil))
}

// unquote takes an entity tag with or without its quotes.
func unquote(tag string) string {
	tag = strings.TrimSpace(tag)
	if len(tag) >= 2 && tag[0] == '"' && tag[len(tag)-1] == '"' {
		return tag[1 : len(tag)-1]
	}
	return tag
}
