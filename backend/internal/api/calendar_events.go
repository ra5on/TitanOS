package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/pim/calweb"
	"github.com/ra5on/TitanOS/backend/internal/pim/cardweb"
	"github.com/ra5on/TitanOS/backend/internal/pim/recur"
	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
)

// maxEventBody bounds the JSON of one event (notes up to 32 KiB, escaped).
const maxEventBody = 256 << 10

func (a pimDataArea) now() time.Time {
	if a.clock != nil {
		return a.clock()
	}
	return time.Now()
}

// parseInstant reads from/to of the event list: RFC 3339, or a date or
// wall clock in the zone of the NAS.
func parseInstant(s string, local *time.Location) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// viewStart places a view on the timeline for sorting.
func viewStart(v calweb.View, local *time.Location) time.Time {
	t, _ := parseInstant(v.Start, local)
	return t
}

type calendarEventList struct {
	Events    []calweb.View `json:"events"`
	Truncated bool          `json:"truncated"`
	// BirthdaysUnavailable: the contacts could not be read now; the
	// birthdays are missing from the list (the events are complete).
	BirthdaysUnavailable bool `json:"birthdaysUnavailable,omitempty"`
}

// handleEvents lists the occurrences of [from, to) (at most 400 days) of
// the calendars named, or of all that are not hidden (the birthdays
// included unless hidden), sorted by start.
//
// 1.13: full=1 gives the whole title and place of clipped events (read
// from their files, at most maxFilled occurrences; the rest stays
// clipped), so the page needs no request per event. The answer has an
// ETag of the calendars' and the address book's ctags, the window, the
// zone and full; sent back as If-None-Match it is 304 without a body and
// without any query (the page keeps what it has; the answer stays
// no-store).
func (a pimDataArea) handleEvents(w http.ResponseWriter, r *http.Request) {
	store, ok := a.calendarStore(w)
	if !ok {
		return
	}
	local := store.Zone()
	from, okFrom := parseInstant(r.URL.Query().Get("from"), local)
	to, okTo := parseInstant(r.URL.Query().Get("to"), local)
	if !okFrom || !okTo || !to.After(from) || to.After(from.AddDate(0, 0, recur.MaxWindowDays)) {
		writeError(w, http.StatusBadRequest, "calendar_window", calendarMessages["calendar_window"])
		return
	}
	full := r.URL.Query().Get("full") == "1"
	user := currentUser(r).Name
	cols, _, err := a.viewCalendars(store, user)
	if err != nil {
		calendarFail(w, r, "", err, "calendar_not_found")
		return
	}
	refs, err := a.calendarRefs(store, user, cols)
	if err != nil {
		calendarFail(w, r, "", err, "calendar_not_found")
		return
	}
	var ids []string
	birthdays, explicit := false, false
	if q := r.URL.Query().Get("calendars"); q != "" {
		explicit = true
		for _, id := range strings.Split(q, ",") {
			id = strings.TrimSpace(id)
			switch {
			case id == calweb.BirthdaysID:
				birthdays = true
			case slices.ContainsFunc(cols, func(c pimstore.Collection) bool { return c.ID == id }):
				if !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			default:
				writeError(w, http.StatusNotFound, "calendar_not_found", calendarMessages["calendar_not_found"])
				return
			}
		}
	} else {
		hidden := a.hiddenCalendars(user)
		for _, c := range cols {
			if !slices.Contains(hidden, c.ID) {
				ids = append(ids, c.ID)
			}
		}
		birthdays = !slices.Contains(hidden, calweb.BirthdaysID)
	}
	parts := []string{"events", user, volumeOf(store), local.String(), from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339), fmt.Sprint(full)}
	for _, id := range ids {
		for _, c := range cols {
			if c.ID == id {
				parts = append(parts, id, c.CTag)
			}
		}
	}
	var book *cardweb.ListIndex
	var bookErr error
	if birthdays {
		var ctag string
		book, ctag, bookErr = a.cache.book(store, user, pimstore.DefaultBook)
		switch {
		case bookErr == nil:
			parts = append(parts, calweb.BirthdaysID, ctag)
		case explicit:
			calendarFail(w, r, calweb.BirthdaysID, bookErr, "calendar_not_found")
			return
		default:
			parts = append(parts, calweb.BirthdaysID, "unavailable")
		}
	}
	etag := pimETag(parts...)
	w.Header().Set("ETag", `"`+etag+`"`)
	if notModified(r, etag) {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	out := calendarEventList{Events: []calweb.View{}}
	for _, id := range ids {
		ref := refs[id]
		occs, cut, err := store.Query(ref.Owner, ref.Col, from, to, pimstore.MaxQueryOccurrences)
		if err != nil {
			calendarFail(w, r, id, err, "calendar_not_found")
			return
		}
		out.Truncated = out.Truncated || cut
		for _, o := range occs {
			out.Truncated = out.Truncated || o.Truncated
		}
		views := calweb.Views(id, occs, local)
		if !ref.CanWrite() {
			for i := range views {
				views[i].ReadOnly = true // shared with the account to read only (1.49)
			}
		}
		out.Events = append(out.Events, views...)
		if len(out.Events) > pimstore.MaxQueryOccurrences {
			// The earliest MaxQueryOccurrences of all calendars (S-20).
			out.Events, _ = earliestViews(out.Events, pimstore.MaxQueryOccurrences, local)
			out.Truncated = true
		}
	}
	if birthdays {
		if bookErr == nil {
			out.Events = append(out.Events, book.Birthdays().Between(from, to, local)...)
		} else {
			out.BirthdaysUnavailable = true
		}
	}
	var cut bool
	out.Events, cut = earliestViews(out.Events, pimstore.MaxQueryOccurrences, local)
	out.Truncated = out.Truncated || cut
	if full {
		a.fillClipped(store, refs, out.Events, local)
	}
	writeJSONList(w, r, out)
}

// calendarRefs are the Refs of the calendars an account sees, by its id.
func (a pimDataArea) calendarRefs(store *pimstore.Store, user string, cols []pimstore.Collection) (map[string]pimstore.Ref, error) {
	out := make(map[string]pimstore.Ref, len(cols))
	for _, c := range cols {
		r := pimstore.Ref{Kind: pimstore.Calendar, Viewer: user, Owner: user, Col: c.ID, ID: c.ID, Rights: pimstore.RightOwner}
		if c.SharedBy != "" {
			var err error
			if r, err = a.ref(store, pimstore.Calendar, user, c.ID); err != nil {
				return nil, err
			}
		}
		out[c.ID] = r
	}
	return out, nil
}

// maxFilled bounds the clipped occurrences full=1 reads in whole.
const maxFilled = 200

// fillClipped puts the whole title and place into clipped events: each
// file read once (the volume opened once per calendar), each occurrence
// opened from it. An event changed meanwhile, unreadable or beyond
// maxFilled stays clipped (the page may still ask for it alone).
func (a pimDataArea) fillClipped(store *pimstore.Store, refs map[string]pimstore.Ref, views []calweb.View, local *time.Location) {
	readers := map[string]*pimstore.Reader{}
	defer func() {
		for _, rd := range readers {
			rd.Close()
		}
	}()
	files := map[string]pimstore.Object{}
	filled := 0
	for i := range views {
		v := &views[i]
		if !v.Clipped || v.Kind != "event" || filled == maxFilled {
			continue
		}
		filled++
		key := v.Calendar + "/" + v.ID
		obj, ok := files[key]
		if !ok {
			rd := readers[v.Calendar]
			if rd == nil {
				ref, ok := refs[v.Calendar]
				if !ok {
					continue
				}
				var err error
				if rd, err = store.Reader(pimstore.Calendar, ref.Owner, ref.Col); err != nil {
					continue
				}
				readers[v.Calendar] = rd
			}
			obj, _ = rd.Get(v.ID) // unreadable: an empty object, stays clipped
			files[key] = obj
		}
		if obj.ETag == "" || obj.ETag != v.ETag {
			continue
		}
		whole, err := calweb.Open(obj.Data, v.Occurrence, local)
		if err != nil {
			continue
		}
		v.Title, v.Location, v.Clipped = whole.Title, whole.Location, false
	}
}

// earliestViews sorts views by start and keeps the first limit; true when
// it cut.
func earliestViews(views []calweb.View, limit int, local *time.Location) ([]calweb.View, bool) {
	type keyed struct {
		at time.Time
		v  calweb.View
	}
	ks := make([]keyed, len(views))
	for i, v := range views {
		ks[i] = keyed{viewStart(v, local), v}
	}
	slices.SortStableFunc(ks, func(x, y keyed) int { return x.at.Compare(y.at) })
	for i := range ks {
		views[i] = ks[i].v
	}
	if len(views) <= limit {
		return views, false
	}
	clear(views[limit:])
	return views[:limit], true
}

// birthdayEvent is one birthday of a contact: the occurrence named
// (YYYYMMDD) or the next one from today.
func (a pimDataArea) birthdayEvent(store *pimstore.Store, user, name, occurrence string) (calweb.View, error) {
	info, err := store.Stat(pimstore.Contacts, user, pimstore.DefaultBook, name)
	if err != nil {
		return calweb.View{}, err
	}
	local := store.Zone()
	from := a.now().In(local)
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, local)
	to := from.AddDate(1, 0, 1)
	if occurrence != "" {
		day, err := time.ParseInLocation("20060102", occurrence, local)
		if err != nil {
			return calweb.View{}, calweb.ErrNoOccurrence
		}
		from, to = day, day.AddDate(0, 0, 1)
	}
	views := calweb.Birthdays([]pimstore.ObjectInfo{info}, from, to, local)
	if len(views) == 0 {
		return calweb.View{}, calweb.ErrNoOccurrence
	}
	return views[0], nil
}

// handleEvent returns one event with its notes and etag.
func (a pimDataArea) handleEvent(w http.ResponseWriter, r *http.Request) {
	store, ok := a.calendarStore(w)
	if !ok {
		return
	}
	cal, name, occurrence := r.PathValue("cal"), r.PathValue("obj"), r.URL.Query().Get("occurrence")
	user := currentUser(r).Name
	if cal == calweb.BirthdaysID {
		v, err := a.birthdayEvent(store, user, name, occurrence)
		if err != nil {
			calendarFail(w, r, cal, err, "event_not_found")
			return
		}
		writeJSON(w, http.StatusOK, v)
		return
	}
	v, _, err := a.openEvent(store, user, cal, name, occurrence)
	if err != nil {
		eventFail(w, r, cal, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// openEvent reads an event of an own calendar: the view of the occurrence
// and the stored object. A missing calendar is calendar_not_found.
func (a pimDataArea) openEvent(store *pimstore.Store, user, cal, name, occurrence string) (calweb.View, pimstore.Object, error) {
	ref, err := a.ref(store, pimstore.Calendar, user, cal)
	if err != nil {
		if errors.Is(err, pimstore.ErrInvalidCollection) {
			return calweb.View{}, pimstore.Object{}, errCalendarMissing
		}
		return calweb.View{}, pimstore.Object{}, err
	}
	if _, err := store.GetCollection(pimstore.Calendar, ref.Owner, ref.Col); err != nil {
		if errors.Is(err, pimstore.ErrNotFound) || errors.Is(err, pimstore.ErrInvalidCollection) {
			return calweb.View{}, pimstore.Object{}, errCalendarMissing
		}
		return calweb.View{}, pimstore.Object{}, err
	}
	obj, err := store.Get(pimstore.Calendar, ref.Owner, ref.Col, name)
	if err != nil {
		return calweb.View{}, pimstore.Object{}, err
	}
	v, err := calweb.Open(obj.Data, occurrence, store.Zone())
	if err != nil {
		return calweb.View{}, obj, err
	}
	v.ID, v.Calendar, v.ETag = name, cal, obj.ETag
	v.ReadOnly = v.ReadOnly || !ref.CanWrite()
	return v, obj, nil
}

// errCalendarMissing turns into 404 calendar_not_found.
var errCalendarMissing = errors.New("calendar missing")

func eventFail(w http.ResponseWriter, r *http.Request, cal string, err error) {
	if errors.Is(err, errCalendarMissing) {
		writeError(w, http.StatusNotFound, "calendar_not_found", calendarMessages["calendar_not_found"])
		return
	}
	calendarFail(w, r, cal, err, "event_not_found")
}

func readOnlyCalendar(w http.ResponseWriter) {
	writeError(w, http.StatusForbidden, "calendar_read_only", "the birthdays come from the contacts")
}

type createEventRequest struct {
	Calendar string       `json:"calendar"`
	Event    calweb.Input `json:"event"`
}

type eventWritten struct {
	ID       string `json:"id"`
	ETag     string `json:"etag"`
	Calendar string `json:"calendar"`
	UID      string `json:"uid,omitempty"`
	// Scope applied: "this", "following" or "all" (a single event knows
	// only "all"; "following" at the first occurrence is "all").
	Scope             string `json:"scope,omitempty"`
	DroppedExceptions int    `json:"droppedExceptions"`
	// NewID/NewETag: the new series "this and following" made.
	NewID   string `json:"newId,omitempty"`
	NewETag string `json:"newEtag,omitempty"`
}

func (a pimDataArea) handleCreateEvent(w http.ResponseWriter, r *http.Request) {
	store, ok := a.calendarStore(w)
	if !ok {
		return
	}
	var q createEventRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxEventBody)
	if !readJSONBody(w, r, &q) {
		return
	}
	if q.Calendar == calweb.BirthdaysID {
		readOnlyCalendar(w)
		return
	}
	user := currentUser(r).Name
	ref, err := a.writeRef(store, pimstore.Calendar, user, q.Calendar)
	if err != nil {
		calendarFail(w, r, q.Calendar, err, "calendar_not_found")
		return
	}
	if _, err := store.GetCollection(pimstore.Calendar, ref.Owner, ref.Col); err != nil {
		calendarFail(w, r, q.Calendar, err, "calendar_not_found")
		return
	}
	uid := calweb.NewUID()
	data, err := calweb.Build(q.Event, uid, a.now(), store.Zone())
	if err != nil {
		calendarFail(w, r, q.Calendar, err, "calendar_not_found")
		return
	}
	name := uid + ".ics"
	res, err := store.Put(pimstore.Calendar, ref.Owner, ref.Col, name, data, pimstore.PutOptions{IfNoneMatch: true, BeforeCommit: store.Guard(ref, nil)})
	if err != nil {
		calendarFail(w, r, q.Calendar, err, "calendar_not_found")
		return
	}
	writeJSON(w, http.StatusCreated, eventWritten{ID: name, ETag: res.ETag, Calendar: q.Calendar, UID: uid, Scope: "all"})
}

func parseScope(s string) (recur.Scope, bool) {
	switch s {
	case "", "all":
		return recur.ScopeAll, true
	case "this":
		return recur.ScopeThis, true
	case "following":
		return recur.ScopeFollowing, true
	}
	return 0, false
}

func scopeName(s recur.Scope) string {
	switch s {
	case recur.ScopeThis:
		return "this"
	case recur.ScopeFollowing:
		return "following"
	}
	return "all"
}

func sameETag(given, current string) bool {
	return given != "" && strings.Trim(strings.TrimSpace(given), `"`) == current
}

// conflict answers 409 calendar_conflict with the event as it is now
// (null when it is gone), so the UI can show it and ask again.
func (a pimDataArea) conflict(w http.ResponseWriter, store *pimstore.Store, user, cal, name, occurrence string) {
	body := map[string]any{"error": apiError{Code: "calendar_conflict", Message: calendarMessages["calendar_conflict"]}, "current": nil}
	if v, _, err := a.openEvent(store, user, cal, name, occurrence); err == nil {
		body["current"] = v
	} else if v, _, err := a.openEvent(store, user, cal, name, ""); err == nil {
		body["current"] = v
	}
	writeJSON(w, http.StatusConflict, body)
}

type updateEventRequest struct {
	ETag       string       `json:"etag"`
	Scope      string       `json:"scope"`
	Occurrence string       `json:"occurrence"`
	Event      calweb.Input `json:"event"`
	// Calendar, when another own calendar: move the event there (the
	// whole series only).
	Calendar string `json:"calendar"`
}

// handleUpdateEvent changes an event (this / following / all, TECHNIK
// 2.4) on its component tree, or moves it into another calendar: a new
// file there, the old one removed (both in the change logs).
func (a pimDataArea) handleUpdateEvent(w http.ResponseWriter, r *http.Request) {
	store, ok := a.calendarStore(w)
	if !ok {
		return
	}
	cal, name := r.PathValue("cal"), r.PathValue("obj")
	if cal == calweb.BirthdaysID {
		readOnlyCalendar(w)
		return
	}
	var q updateEventRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxEventBody)
	if !readJSONBody(w, r, &q) {
		return
	}
	scope, ok := parseScope(q.Scope)
	if !ok || q.ETag == "" {
		writeError(w, http.StatusBadRequest, "calendar_invalid", "etag and a scope this, following or all are required")
		return
	}
	user := currentUser(r).Name
	src, err := a.writeRef(store, pimstore.Calendar, user, cal)
	if err != nil {
		calendarFail(w, r, cal, err, "calendar_not_found")
		return
	}
	target, dst := cal, src
	if q.Calendar != "" && q.Calendar != cal {
		if q.Calendar == calweb.BirthdaysID {
			readOnlyCalendar(w)
			return
		}
		var err error
		if dst, err = a.writeRef(store, pimstore.Calendar, user, q.Calendar); err == nil {
			_, err = store.GetCollection(pimstore.Calendar, dst.Owner, dst.Col)
		}
		if err != nil {
			calendarFail(w, r, q.Calendar, err, "calendar_not_found")
			return
		}
		target = q.Calendar
	}
	opened, obj, err := a.openEvent(store, user, cal, name, q.Occurrence)
	if err != nil && obj.ETag == "" {
		eventFail(w, r, cal, err)
		return
	}
	if !sameETag(q.ETag, obj.ETag) {
		a.conflict(w, store, user, cal, name, q.Occurrence)
		return
	}
	if err != nil {
		eventFail(w, r, cal, err)
		return
	}
	if target != cal && opened.Recurring && scope != recur.ScopeAll {
		writeError(w, http.StatusBadRequest, "calendar_move_series", "a series moves to another calendar only as a whole")
		return
	}
	res, changed, err := calweb.Edit(obj.Data, q.Occurrence, scope, q.Event, calweb.EditOptions{Local: store.Zone(), Now: a.now(), NewUID: calweb.NewUID()})
	if err != nil {
		eventFail(w, r, cal, err)
		return
	}
	out := eventWritten{ID: name, ETag: obj.ETag, Calendar: cal, Scope: scopeName(scope), DroppedExceptions: res.DroppedExceptions}
	if changed {
		out.Scope = scopeName(res.Scope)
	}
	if target != cal {
		a.moveEvent(w, r, store, user, src, dst, obj, res.Data, changed, q.Occurrence)
		return
	}
	if !changed {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if res.New != nil {
		newName := res.NewUID + ".ics"
		put, err := store.Put(pimstore.Calendar, src.Owner, src.Col, newName, res.New, pimstore.PutOptions{IfNoneMatch: true, BeforeCommit: store.Guard(src, nil)})
		if err != nil {
			eventFail(w, r, cal, err)
			return
		}
		out.NewID, out.NewETag = newName, put.ETag
	}
	put, err := store.Put(pimstore.Calendar, src.Owner, src.Col, name, res.Data, pimstore.PutOptions{IfMatch: obj.ETag, BeforeCommit: store.Guard(src, nil)})
	if err != nil {
		if out.NewID != "" {
			_ = store.DeleteObjectGuarded(pimstore.Calendar, src.Owner, src.Col, out.NewID, out.NewETag, store.Guard(src, nil))
		}
		if errors.Is(err, pimstore.ErrPrecondition) {
			a.conflict(w, store, user, cal, name, q.Occurrence)
			return
		}
		eventFail(w, r, cal, err)
		return
	}
	out.ETag = put.ETag
	writeJSON(w, http.StatusOK, out)
}

// moveEvent writes the (edited) event into target under its name (or a
// new one when that is taken), then removes it from cal with its etag; a
// change meanwhile removes the copy again.
func (a pimDataArea) moveEvent(w http.ResponseWriter, r *http.Request, store *pimstore.Store, user string, src, dst pimstore.Ref, obj pimstore.Object, data []byte, changed bool, occurrence string) {
	cal, target := src.ID, dst.ID
	if !changed {
		data = obj.Data
	}
	newName := obj.Name
	if _, err := store.Stat(pimstore.Calendar, dst.Owner, dst.Col, newName); err == nil {
		newName = calweb.NewUID() + ".ics"
	}
	put, err := store.Put(pimstore.Calendar, dst.Owner, dst.Col, newName, data, pimstore.PutOptions{IfNoneMatch: true, BeforeCommit: store.Guard(dst, nil)})
	if err != nil {
		eventFail(w, r, target, err)
		return
	}
	if err := store.DeleteObjectGuarded(pimstore.Calendar, src.Owner, src.Col, obj.Name, obj.ETag, store.Guard(src, nil)); err != nil {
		_ = store.DeleteObjectGuarded(pimstore.Calendar, dst.Owner, dst.Col, newName, put.ETag, store.Guard(dst, nil))
		if errors.Is(err, pimstore.ErrPrecondition) {
			a.conflict(w, store, user, cal, obj.Name, occurrence)
			return
		}
		eventFail(w, r, cal, err)
		return
	}
	writeJSON(w, http.StatusOK, eventWritten{ID: newName, ETag: put.ETag, Calendar: target, Scope: "all"})
}

type eventDeleted struct {
	// Removed: the file went (the whole event); else ETag is the new one.
	Removed bool   `json:"removed"`
	ETag    string `json:"etag,omitempty"`
	Scope   string `json:"scope"`
}

// handleDeleteEvent deletes an occurrence, it and the following, or the
// whole event (a calendar is handleDeleteCalendar).
func (a pimDataArea) handleDeleteEvent(w http.ResponseWriter, r *http.Request) {
	store, ok := a.calendarStore(w)
	if !ok {
		return
	}
	cal, name := r.PathValue("cal"), r.PathValue("obj")
	if cal == calweb.BirthdaysID {
		readOnlyCalendar(w)
		return
	}
	q := r.URL.Query()
	scope, ok := parseScope(q.Get("scope"))
	if !ok || q.Get("etag") == "" {
		writeError(w, http.StatusBadRequest, "calendar_invalid", "etag and a scope this, following or all are required")
		return
	}
	user, occurrence := currentUser(r).Name, q.Get("occurrence")
	if _, err := recur.ParseOccurrenceID(occurrence); occurrence != "" && err != nil {
		writeError(w, http.StatusNotFound, "event_not_found", calendarMessages["event_not_found"])
		return
	}
	ref, err := a.writeRef(store, pimstore.Calendar, user, cal)
	if err != nil {
		calendarFail(w, r, cal, err, "calendar_not_found")
		return
	}
	_, obj, err := a.openEvent(store, user, cal, name, "")
	if err != nil && obj.ETag == "" {
		eventFail(w, r, cal, err)
		return
	}
	if !sameETag(q.Get("etag"), obj.ETag) {
		a.conflict(w, store, user, cal, name, occurrence)
		return
	}
	res, err := recur.Delete(obj.Data, "", occurrence, scope, recur.EditOptions{Local: store.Zone(), Now: a.now(), ProdID: calweb.ProdID})
	if err != nil {
		eventFail(w, r, cal, err)
		return
	}
	out := eventDeleted{Removed: res.Delete, Scope: scopeName(res.Scope)}
	if res.Delete {
		err = store.DeleteObjectGuarded(pimstore.Calendar, ref.Owner, ref.Col, name, obj.ETag, store.Guard(ref, nil))
	} else {
		var put pimstore.PutResult
		put, err = store.Put(pimstore.Calendar, ref.Owner, ref.Col, name, res.Data, pimstore.PutOptions{IfMatch: obj.ETag, BeforeCommit: store.Guard(ref, nil)})
		out.ETag = put.ETag
	}
	if errors.Is(err, pimstore.ErrPrecondition) {
		a.conflict(w, store, user, cal, name, occurrence)
		return
	}
	if err != nil {
		eventFail(w, r, cal, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePreview resolves the rule of the window "Neuer Termin": the next
// five occurrences and the rule in words (one resolution, on the server).
func (a pimDataArea) handlePreview(w http.ResponseWriter, r *http.Request) {
	store, ok := a.calendarStore(w)
	if !ok {
		return
	}
	var in calweb.PreviewInput
	if !readJSON(w, r, &in) {
		return
	}
	res, err := calweb.Preview(in, 5, store.Zone())
	if err != nil {
		calendarFail(w, r, "", err, "event_not_found")
		return
	}
	writeJSON(w, http.StatusOK, res)
}
