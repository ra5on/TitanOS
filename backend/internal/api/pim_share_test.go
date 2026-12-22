package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
)

// shareEnv is alex (owner of the test server) and bea, carl (plain
// accounts), each signed in.
type shareEnv struct {
	t         *testing.T
	ts        *testServer
	pim       *pimstore.Store
	alex      *http.Client
	bea, carl *http.Client
}

func newShareEnv(t *testing.T) *shareEnv {
	t.Helper()
	ts, pim, _, _ := pimServer(t)
	pim.SetLocal(func() *time.Location { return calBerlin })
	return &shareEnv{t: t, ts: ts, pim: pim, alex: ts.client, bea: ts.signIn("bea", auth.RoleUser), carl: ts.signIn("carl", auth.RoleUser)}
}

func (e *shareEnv) do(c *http.Client, method, path string, body any, want int, v any) []byte {
	e.t.Helper()
	res, data := e.ts.do(c, method, path, body)
	if res.StatusCode != want {
		e.t.Fatalf("%s %s: %d, want %d: %s", method, path, res.StatusCode, want, data)
	}
	if v != nil {
		if err := json.Unmarshal(data, v); err != nil {
			e.t.Fatalf("%s %s: %v %s", method, path, err, data)
		}
	}
	return data
}

// share puts alex's grants of a collection and returns bea's id of it.
func (e *shareEnv) share(kind pimstore.Kind, path string, shares ...map[string]any) string {
	e.t.Helper()
	var out sharesView
	e.do(e.alex, "PUT", path, map[string]any{"shares": shares}, http.StatusOK, &out)
	if len(out.Shares) != len(shares) {
		e.t.Fatalf("shares %+v", out)
	}
	refs, err := e.pim.SharedRefs(kind, "bea")
	if err != nil {
		e.t.Fatal(err)
	}
	for _, r := range refs {
		return r.ID
	}
	return ""
}

func TestShareAccounts(t *testing.T) {
	e := newShareEnv(t)
	var list []shareAccount
	e.do(e.bea, "GET", "/api/v1/calendar/share-accounts", nil, http.StatusOK, &list)
	if !slices.Equal(list, []shareAccount{{"alex"}, {"carl"}}) {
		t.Fatalf("accounts for bea: %+v", list)
	}
	raw := e.do(e.alex, "GET", "/api/v1/calendar/share-accounts", nil, http.StatusOK, nil)
	mustLack(t, "share-accounts", string(raw), "role", "owner", `"alex"`)
}

func TestShareCalendarWeb(t *testing.T) {
	e := newShareEnv(t)
	if _, err := e.pim.Put(pimstore.Calendar, "alex", "privat", "a.ics", pimEvent("a"), pimstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	id := e.share(pimstore.Calendar, "/api/v1/calendar/calendars/privat/shares", map[string]any{"account": "bea", "write": false})
	// The owner sees with whom; the list marks it.
	var grants sharesView
	e.do(e.alex, "GET", "/api/v1/calendar/calendars/privat/shares", nil, http.StatusOK, &grants)
	if len(grants.Shares) != 1 || grants.Shares[0].Account != "bea" || grants.Shares[0].Write {
		t.Fatalf("grants %+v", grants)
	}
	var cals []calendarView
	e.do(e.alex, "GET", "/api/v1/calendar/calendars", nil, http.StatusOK, &cals)
	if cals[0].ID != "privat" || cals[0].SharedWith != 1 {
		t.Fatalf("alex's list %+v", cals)
	}
	// bea's list: her own, then alex's, read only, then the birthdays.
	e.do(e.bea, "GET", "/api/v1/calendar/calendars", nil, http.StatusOK, &cals)
	if len(cals) != 3 || cals[1].ID != id || cals[1].Kind != "shared" || cals[1].SharedBy != "alex" || !cals[1].ReadOnly || cals[2].Kind != "birthdays" {
		t.Fatalf("bea's list %+v", cals)
	}
	var list calendarEventList
	e.do(e.bea, "GET", "/api/v1/calendar/events?from=2026-11-01&to=2026-12-01", nil, http.StatusOK, &list)
	if len(list.Events) != 1 || list.Events[0].Calendar != id || !list.Events[0].ReadOnly {
		t.Fatalf("bea's events %+v", list.Events)
	}
	var one struct {
		ETag     string `json:"etag"`
		ReadOnly bool   `json:"readOnly"`
	}
	e.do(e.bea, "GET", "/api/v1/calendar/events/"+id+"/a.ics", nil, http.StatusOK, &one)
	if !one.ReadOnly {
		t.Fatal("event not read-only")
	}
	// Read only: every write 403 share_read_only, nothing changes.
	ev := map[string]any{"title": "Bea", "start": "2026-11-20T10:00", "end": "2026-11-20T11:00"}
	for _, w := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/v1/calendar/events", map[string]any{"calendar": id, "event": ev}},
		{"PUT", "/api/v1/calendar/events/" + id + "/a.ics", map[string]any{"etag": one.ETag, "scope": "all", "event": ev}},
		{"DELETE", "/api/v1/calendar/events/" + id + "/a.ics?scope=all&etag=" + one.ETag, nil},
	} {
		res, body := e.ts.do(e.bea, w.method, w.path, w.body)
		if res.StatusCode != http.StatusForbidden || errorCode(t, body) != "pimshare_read_only" {
			t.Errorf("%s %s: %d %s", w.method, w.path, res.StatusCode, body)
		}
	}
	// Owner only: name, delete, sharing on.
	for _, w := range []struct {
		method, path string
		body         any
		code         string
	}{
		{"PUT", "/api/v1/calendar/calendars/" + id, map[string]any{"name": "Meins"}, "pimshare_owner_only"},
		{"DELETE", "/api/v1/calendar/calendars/" + id, nil, "pimshare_owner_only"},
		{"PUT", "/api/v1/calendar/calendars/" + id + "/shares", map[string]any{"shares": []any{map[string]any{"account": "carl"}}}, "pimshare_owner_only"},
		{"GET", "/api/v1/calendar/calendars/" + id + "/shares", nil, "pimshare_owner_only"},
		{"POST", "/api/v1/calendar/calendars/" + id + "/import", nil, ""},
	} {
		res, body := e.ts.do(e.bea, w.method, w.path, w.body)
		if res.StatusCode/100 != 4 || (w.code != "" && errorCode(t, body) != w.code) {
			t.Errorf("%s %s: %d %s", w.method, w.path, res.StatusCode, body)
		}
	}
	// carl and alex cannot use bea's id.
	for _, c := range []*http.Client{e.carl, e.alex} {
		if res, body := e.ts.do(c, "GET", "/api/v1/calendar/events/"+id+"/a.ics", nil); res.StatusCode != http.StatusNotFound {
			t.Errorf("other account: %d %s", res.StatusCode, body)
		}
	}
	// Read and write: bea's event lands in alex's calendar.
	e.share(pimstore.Calendar, "/api/v1/calendar/calendars/privat/shares", map[string]any{"account": "bea", "write": true})
	var made eventWritten
	e.do(e.bea, "POST", "/api/v1/calendar/events", map[string]any{"calendar": id, "event": ev}, http.StatusCreated, &made)
	if made.Calendar != id {
		t.Fatalf("written %+v", made)
	}
	if _, err := e.pim.Get(pimstore.Calendar, "alex", "privat", made.ID); err != nil {
		t.Fatalf("not in alex's calendar: %v", err)
	}
	// Moving between an own and the shared calendar goes both ways.
	var moved eventWritten
	e.do(e.bea, "PUT", "/api/v1/calendar/events/"+id+"/"+made.ID, map[string]any{"etag": made.ETag, "scope": "all", "calendar": "privat", "event": map[string]any{}}, http.StatusOK, &moved)
	if moved.Calendar != "privat" {
		t.Fatalf("moved %+v", moved)
	}
	if _, err := e.pim.Get(pimstore.Calendar, "alex", "privat", made.ID); err == nil {
		t.Fatal("still in alex's calendar")
	}
	if _, err := e.pim.Get(pimstore.Calendar, "bea", "privat", moved.ID); err != nil {
		t.Fatalf("not in bea's own: %v", err)
	}
	// Export with read rights.
	raw := e.do(e.bea, "GET", "/api/v1/calendar/calendars/"+id+"/export", nil, http.StatusOK, nil)
	mustHave(t, "export", string(raw), "UID:a")
	// bea takes it out of her view: alex keeps everything, the grant goes.
	e.do(e.bea, "DELETE", "/api/v1/calendar/calendars/"+id+"/shares", nil, http.StatusNoContent, nil)
	e.do(e.alex, "GET", "/api/v1/calendar/calendars/privat/shares", nil, http.StatusOK, &grants)
	if len(grants.Shares) != 0 {
		t.Fatalf("grants after bea left %+v", grants)
	}
	if res, _ := e.ts.do(e.bea, "GET", "/api/v1/calendar/events/"+id+"/a.ics", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("after leaving: %d", res.StatusCode)
	}
	if _, err := e.pim.Get(pimstore.Calendar, "alex", "privat", "a.ics"); err != nil {
		t.Fatal(err)
	}
}

func TestShareInvalidAndOwnerEnds(t *testing.T) {
	e := newShareEnv(t)
	for _, body := range []any{
		map[string]any{"shares": []any{map[string]any{"account": "alex"}}},
		map[string]any{"shares": []any{map[string]any{"account": "nobody"}}},
		map[string]any{"shares": []any{map[string]any{"account": "bea"}, map[string]any{"account": "bea"}}},
		map[string]any{},
	} {
		if res, data := e.ts.do(e.alex, "PUT", "/api/v1/calendar/calendars/privat/shares", body); res.StatusCode != http.StatusBadRequest || errorCode(t, data) != "pimshare_invalid" {
			t.Errorf("%v: %d %s", body, res.StatusCode, data)
		}
	}
	if res, data := e.ts.do(e.alex, "PUT", "/api/v1/calendar/calendars/geburtstage/shares", map[string]any{"shares": []any{}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("birthdays: %d %s", res.StatusCode, data)
	}
	if res, data := e.ts.do(e.alex, "PUT", "/api/v1/calendar/calendars/nope/shares", map[string]any{"shares": []any{}}); res.StatusCode != http.StatusNotFound {
		t.Errorf("unknown: %d %s", res.StatusCode, data)
	}
	id := e.share(pimstore.Calendar, "/api/v1/calendar/calendars/privat/shares", map[string]any{"account": "bea"})
	e.do(e.alex, "DELETE", "/api/v1/calendar/calendars/privat/shares", nil, http.StatusNoContent, nil)
	if res, _ := e.ts.do(e.bea, "GET", "/api/v1/calendar/events/"+id+"/x.ics", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("after the end: %d", res.StatusCode)
	}
	var cals []calendarView
	e.do(e.bea, "GET", "/api/v1/calendar/calendars", nil, http.StatusOK, &cals)
	if slices.ContainsFunc(cals, func(c calendarView) bool { return c.ID == id }) {
		t.Fatal("still listed")
	}
}

func TestShareTasksAndContactsWeb(t *testing.T) {
	e := newShareEnv(t)
	// A reminder list shared read and write.
	list := e.share(pimstore.Tasks, "/api/v1/calendar/tasklists/"+pimstore.DefaultTaskList+"/shares", map[string]any{"account": "bea", "write": true})
	var lists []struct {
		ID       string `json:"id"`
		SharedBy string `json:"sharedBy"`
		ReadOnly bool   `json:"readOnly"`
	}
	e.do(e.bea, "GET", "/api/v1/calendar/tasklists", nil, http.StatusOK, &lists)
	if len(lists) != 2 || lists[1].ID != list || lists[1].SharedBy != "alex" || lists[1].ReadOnly {
		t.Fatalf("bea's lists %+v", lists)
	}
	var task struct {
		ID   string `json:"id"`
		List string `json:"list"`
		ETag string `json:"etag"`
	}
	e.do(e.bea, "POST", "/api/v1/calendar/tasks", map[string]any{"list": list, "title": "Milch"}, http.StatusCreated, &task)
	if task.List != list {
		t.Fatalf("task %+v", task)
	}
	if objs, _ := e.pim.Objects(pimstore.Tasks, "alex", pimstore.DefaultTaskList); len(objs) != 1 {
		t.Fatalf("alex's list has %d", len(objs))
	}
	if res, data := e.ts.do(e.bea, "PUT", "/api/v1/calendar/tasklists/"+list, map[string]any{"name": "x"}); res.StatusCode != http.StatusForbidden || errorCode(t, data) != "pimshare_owner_only" {
		t.Errorf("rename list: %d %s", res.StatusCode, data)
	}
	if res, data := e.ts.do(e.bea, "DELETE", "/api/v1/calendar/tasklists/"+list, nil); res.StatusCode != http.StatusForbidden {
		t.Errorf("delete list: %d %s", res.StatusCode, data)
	}
	// The address book shared read only.
	if _, err := e.pim.Put(pimstore.Contacts, "alex", pimstore.DefaultBook, "c.vcf", pimCard("Carla"), pimstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	book := e.share(pimstore.Contacts, "/api/v1/contacts/books/kontakte/shares", map[string]any{"account": "bea"})
	var over contactsOverview
	e.do(e.bea, "GET", "/api/v1/contacts/overview", nil, http.StatusOK, &over)
	if len(over.Books) != 2 || over.Books[0].ID != "kontakte" || over.Books[1].ID != book || over.Books[1].SharedBy != "alex" || !over.Books[1].ReadOnly || over.Books[1].Count != 1 {
		t.Fatalf("overview %+v", over.Books)
	}
	// "All" stays bea's own; the shared book when asked for.
	raw := e.do(e.bea, "GET", "/api/v1/contacts", nil, http.StatusOK, nil)
	mustLack(t, "bea's own", string(raw), "Carla")
	raw = e.do(e.bea, "GET", "/api/v1/contacts?book="+book, nil, http.StatusOK, nil)
	mustHave(t, "shared book", string(raw), "Carla", `"book":"`+book+`"`)
	// Kontakte searches there with q.
	raw = e.do(e.bea, "GET", "/api/v1/contacts?book="+book+"&q=carl", nil, http.StatusOK, nil)
	mustHave(t, "search the shared book", string(raw), "Carla")
	raw = e.do(e.bea, "GET", "/api/v1/contacts?book="+book+"&q=niemand", nil, http.StatusOK, nil)
	mustLack(t, "search the shared book", string(raw), "Carla")
	var c struct {
		ETag string `json:"etag"`
		Book string `json:"book"`
	}
	e.do(e.bea, "GET", "/api/v1/contacts/"+book+"/c.vcf", nil, http.StatusOK, &c)
	if c.Book != book {
		t.Fatalf("contact %+v", c)
	}
	if res, data := e.ts.do(e.bea, "PUT", "/api/v1/contacts/"+book+"/c.vcf", map[string]any{"etag": c.ETag, "contact": map[string]any{"first": "X"}}); res.StatusCode != http.StatusForbidden || errorCode(t, data) != "pimshare_read_only" {
		t.Errorf("read-only edit: %d %s", res.StatusCode, data)
	}
	if res, data := e.ts.do(e.bea, "POST", "/api/v1/contacts", map[string]any{"book": book, "contact": map[string]any{"first": "X"}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("read-only create: %d %s", res.StatusCode, data)
	}
	if res, data := e.ts.do(e.bea, "DELETE", "/api/v1/contacts/"+book+"/c.vcf?etag="+c.ETag, nil); res.StatusCode != http.StatusForbidden {
		t.Errorf("read-only delete: %d %s", res.StatusCode, data)
	}
	// Groups, duplicates and merges stay in the own book only.
	if res, data := e.ts.do(e.bea, "POST", "/api/v1/contacts/groups", map[string]any{"book": book, "name": "G"}); res.StatusCode/100 != 4 {
		t.Errorf("group in a shared book: %d %s", res.StatusCode, data)
	}
	// Suggestions of T-Mail and merges stay in the own book (T-10).
	if res, data := e.ts.do(e.bea, "POST", "/api/v1/contacts/from-suggestion", map[string]any{"book": book, "addr": "x@example.com"}); res.StatusCode != http.StatusForbidden || errorCode(t, data) != "pimshare_owner_only" {
		t.Errorf("suggestion into a shared book: %d %s", res.StatusCode, data)
	}
	if res, data := e.ts.do(e.bea, "POST", "/api/v1/contacts/merge", map[string]any{"book": book, "keep": map[string]any{"id": "c.vcf", "etag": c.ETag}, "drop": map[string]any{"id": "d.vcf", "etag": "x"}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("merge in a shared book: %d %s", res.StatusCode, data)
	}
	// alex deleted: nothing of his left at bea.
	e.pim.Account = func(name string) (time.Time, bool) {
		if name == "alex" {
			return time.Time{}, false
		}
		u, ok := e.ts.users.Get(name)
		return u.Since(), ok
	}
	e.ts.server.pimForgetUser("alex")
	e.do(e.bea, "GET", "/api/v1/contacts/overview", nil, http.StatusOK, &over)
	if len(over.Books) != 1 {
		t.Fatalf("after alex went %+v", over.Books)
	}
	if res, _ := e.ts.do(e.bea, "GET", "/api/v1/contacts?book="+book, nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("book after alex went: %d", res.StatusCode)
	}
	if res, _ := e.ts.do(e.bea, "GET", "/api/v1/calendar/tasks?list="+list, nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("list after alex went: %d", res.StatusCode)
	}
	if strings.Contains(string(e.do(e.bea, "GET", "/api/v1/calendar/tasklists", nil, http.StatusOK, nil)), list) {
		t.Fatal("list still listed")
	}
}

// TestShareStream: a change of alex's shared calendar reaches bea's open
// page under her id; carl hears nothing; the end of the share too.
func TestShareStream(t *testing.T) {
	e := newShareEnv(t)
	id := e.share(pimstore.Calendar, "/api/v1/calendar/calendars/privat/shares", map[string]any{"account": "bea", "write": true})
	beaStream := openStream(t, e.ts, e.bea)
	carlStream := openStream(t, e.ts, e.carl)
	name, data, ok := beaStream.next(5 * time.Second)
	if !ok || name != "ready" || !strings.Contains(data, `"calendar/`+id+`"`) {
		t.Fatalf("ready: %s %s", name, data)
	}
	if name, _, ok := carlStream.next(5 * time.Second); !ok || name != "ready" {
		t.Fatal("carl's ready")
	}
	if _, err := e.pim.Put(pimstore.Calendar, "alex", "privat", "a.ics", pimEvent("a"), pimstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	cal, _ := e.pim.GetCollection(pimstore.Calendar, "alex", "privat")
	name, data, ok = beaStream.next(5 * time.Second)
	var ev pimChanged
	if !ok || name != "pim" || json.Unmarshal([]byte(data), &ev) != nil || ev != (pimChanged{Account: "bea", Kind: "calendar", Collection: id, Generation: cal.CTag + "~w"}) {
		t.Fatalf("bea's change: %s %s", name, data)
	}
	e.do(e.alex, "DELETE", "/api/v1/calendar/calendars/privat/shares", nil, http.StatusNoContent, nil)
	name, data, ok = beaStream.next(5 * time.Second)
	if !ok || name != "pim" || !strings.Contains(data, `"collection":"`+id+`"`) || !strings.Contains(data, `"generation":""`) {
		t.Fatalf("end: %s %s", name, data)
	}
	if name, data, ok := carlStream.next(500 * time.Millisecond); ok {
		t.Fatalf("carl heard %s %s", name, data)
	}
}

// TestShareAgentArea: the area the agents' tools use resolves no shared id
// by itself (1.49); since 1.50 the tools resolve with the person's rights
// first (agent_pim_shared.go) and hand the area the owner's collection.
func TestShareAgentArea(t *testing.T) {
	e := newShareEnv(t)
	if _, err := e.pim.Put(pimstore.Calendar, "alex", "privat", "a.ics", pimEvent("a"), pimstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	id := e.share(pimstore.Calendar, "/api/v1/calendar/calendars/privat/shares", map[string]any{"account": "bea", "write": true})
	agentArea := pimDataArea{store: e.pim}
	if _, _, err := agentArea.openEvent(e.pim, "bea", id, "a.ics", ""); err == nil {
		t.Fatal("the agent's area reads a shared calendar")
	}
	web := e.ts.server.pimDataArea()
	web.shared = true
	if _, _, err := web.openEvent(e.pim, "bea", id, "a.ics", ""); err != nil {
		t.Fatalf("the web area: %v", err)
	}
	// 1.50 (PLAN §133 end): the agents' tools resolve shares themselves
	// (agent_pim_shared.go, agent_pim_shared_test.go); the raw area stays
	// own-only, the reminder tools list the shared list with its owner.
	e.share(pimstore.Tasks, "/api/v1/calendar/tasklists/"+pimstore.DefaultTaskList+"/shares", map[string]any{"account": "bea", "write": true})
	b := &agentToolbox{s: e.ts.server}
	if lists, err := b.tasksService().Lists("bea", "de"); err != nil || len(lists) != 2 || lists[1].SharedBy != "alex" {
		t.Fatalf("agent's lists %+v %v", lists, err)
	}
}
