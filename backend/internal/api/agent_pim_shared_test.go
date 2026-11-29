package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
)

// 1.50 (owner 29.11.2026, PLAN §133 end): the agents see what other
// accounts shared with the person, with the person's rights there –
// "Ansehen" reads only, "Ansehen und bearbeiten" may write entries – and
// never more: an unshared collection stays invisible, the owner's own
// actions (rename, delete, share) are no tool.

type sharedPIM struct {
	ts   *testServer
	pim  *pimstore.Store
	box  *agentToolbox
	alex auth.User
	// The ids alex knows anna's collections by.
	family, work, rbook, shopping, readList string
}

func sharedPIMFixture(t *testing.T) *sharedPIM {
	t.Helper()
	ts, pim := personalAgentFixture(t)
	if _, err := ts.users.Create("anna", testPassword, auth.RoleUser); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.users.Create("carl", testPassword, auth.RoleUser); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	grant := func(kind pimstore.Kind, owner, col string, write bool) string {
		t.Helper()
		grants, err := pim.SetShares(kind, owner, col, []pimstore.GrantSpec{{Account: "alex", Write: write}})
		must(err)
		return grants[0].ID
	}
	for _, c := range []struct{ id, name string }{{"familie", "Familie"}, {"arbeit", "Arbeit"}, {"geheim", "Geheim"}} {
		_, err := pim.CreateCollection(pimstore.Calendar, "anna", c.id, pimstore.Meta{Name: c.name})
		must(err)
	}
	_, err := pim.Put(pimstore.Calendar, "anna", "familie", "f.ics", pimEvent("Familienfest"), pimstore.PutOptions{})
	must(err)
	_, err = pim.Put(pimstore.Calendar, "anna", "arbeit", "w.ics", pimEvent("Teamtreffen"), pimstore.PutOptions{})
	must(err)
	_, err = pim.Put(pimstore.Calendar, "anna", "geheim", "g.ics", pimEvent("Nichtgeteilt"), pimstore.PutOptions{})
	must(err)
	_, err = pim.Put(pimstore.Contacts, "anna", pimstore.DefaultBook, "k.vcf", pimCard("Kinderarzt"), pimstore.PutOptions{})
	must(err)
	_, err = pim.Put(pimstore.Contacts, "carl", pimstore.DefaultBook, "c.vcf", pimCard("Carlsfreund"), pimstore.PutOptions{})
	must(err)
	for _, l := range []struct{ id, name string }{{"einkauf", "Einkauf"}, {"urlaub", "Urlaub"}} {
		_, err := pim.CreateCollection(pimstore.Tasks, "anna", l.id, pimstore.Meta{Name: l.name})
		must(err)
	}
	e := &sharedPIM{ts: ts, pim: pim}
	e.family = grant(pimstore.Calendar, "anna", "familie", false)
	e.work = grant(pimstore.Calendar, "anna", "arbeit", true)
	e.rbook = grant(pimstore.Contacts, "anna", pimstore.DefaultBook, false)
	e.shopping = grant(pimstore.Tasks, "anna", "einkauf", true)
	e.readList = grant(pimstore.Tasks, "anna", "urlaub", false)
	e.alex, _ = ts.users.Get("alex")
	e.box = ts.server.personalPIMBox(e.alex)
	return e
}

func (e *sharedPIM) call(t *testing.T, name, args string) (string, error) {
	t.Helper()
	tool := e.box.tools[name]
	if tool == nil {
		t.Fatal("no tool", name)
	}
	if tool.prepare != nil {
		if _, err := tool.prepare(t.Context(), nil, name, json.RawMessage(args), &agent.Prepared{Tool: name, Args: json.RawMessage(args)}); err != nil {
			return "", err
		}
	}
	out, err := tool.own(t.Context(), nil, json.RawMessage(args))
	return out.Text, err
}

func TestAgentSharedCalendars(t *testing.T) {
	e := sharedPIMFixture(t)
	list, err := e.call(t, "calendar_list", `{}`)
	if err != nil || !strings.Contains(list, `"Familie (von anna)"`) || !strings.Contains(list, `"Arbeit (von anna)"`) || strings.Contains(list, "Geheim") {
		t.Fatalf("list: %v %s", err, list)
	}
	var rows struct {
		Calendars []pimCalendarRow `json:"calendars"`
	}
	_ = json.Unmarshal([]byte(list), &rows)
	for _, r := range rows.Calendars {
		if r.ID == e.family && (!r.ReadOnly || r.Kind != "shared" || r.SharedBy != "anna") || r.ID == e.work && r.ReadOnly {
			t.Fatalf("row: %+v", r)
		}
	}
	found, err := e.call(t, "calendar_search", `{"from":"2026-11-10","to":"2026-11-11"}`)
	if err != nil || !strings.Contains(found, "Familienfest") || !strings.Contains(found, "Teamtreffen") || strings.Contains(found, "Nichtgeteilt") {
		t.Fatalf("search: %v %s", err, found)
	}
	if !strings.Contains(found, "cal:"+e.family+"/f.ics") || strings.Contains(found, "cal:familie/") {
		t.Fatalf("ids are not the person's: %s", found)
	}
	// Writing: read-only says so, writable writes into anna's calendar.
	for _, args := range []string{
		`{"title":"X","start":"2026-12-01T10:00","calendar":"Familie (von anna)"}`,
		`{"title":"X","start":"2026-12-01T10:00","calendar":"` + e.family + `"}`,
	} {
		if _, err := e.call(t, "calendar_create", args); err == nil || !strings.Contains(err.Error(), "view only") {
			t.Fatalf("create in a read-only share: %v", err)
		}
	}
	if _, err := e.call(t, "calendar_update", `{"id":"cal:`+e.family+`/f.ics","title":"Geändert"}`); err == nil || !strings.Contains(err.Error(), "view only") {
		t.Fatalf("update in a read-only share: %v", err)
	}
	if _, err := e.call(t, "calendar_delete", `{"id":"cal:`+e.family+`/f.ics"}`); err == nil || !strings.Contains(err.Error(), "view only") {
		t.Fatalf("delete in a read-only share: %v", err)
	}
	made, err := e.call(t, "calendar_create", `{"title":"Planung","start":"2026-12-01T10:00","calendar":"Arbeit (von anna)"}`)
	if err != nil || !strings.Contains(made, "cal:"+e.work+"/") {
		t.Fatalf("create in a writable share: %v %s", err, made)
	}
	objs, _ := e.pim.Objects(pimstore.Calendar, "anna", "arbeit")
	if len(objs) != 2 {
		t.Fatalf("anna's calendar has %d entries", len(objs))
	}
	if _, err := e.call(t, "calendar_update", `{"id":"cal:`+e.work+`/w.ics","title":"Teamtreffen neu"}`); err != nil {
		t.Fatal("update in a writable share:", err)
	}
	if obj, _ := e.pim.Get(pimstore.Calendar, "anna", "arbeit", "w.ics"); !strings.Contains(string(obj.Data), "Teamtreffen neu") {
		t.Fatal("not written to the owner's calendar")
	}
	// The owner's own id or an unshared calendar are not there for alex.
	for _, id := range []string{"cal:arbeit/w.ics", "cal:geheim/g.ics"} {
		if _, err := e.call(t, "calendar_update", `{"id":"`+id+`","title":"x"}`); err == nil {
			t.Fatal("reached anna's own path", id)
		}
	}
	// Ending the share ends the access at once, also for a write.
	if _, err := e.pim.SetShares(pimstore.Calendar, "anna", "arbeit", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.call(t, "calendar_create", `{"title":"Zu spät","start":"2026-12-02T10:00","calendar":"`+e.work+`"}`); err == nil {
		t.Fatal("wrote after the share ended")
	}
	if found, _ := e.call(t, "calendar_search", `{"from":"2026-11-10","to":"2026-11-11"}`); strings.Contains(found, "Teamtreffen") {
		t.Fatal("read after the share ended")
	}
}

func TestAgentSharedContactsAndReminders(t *testing.T) {
	e := sharedPIMFixture(t)
	found, err := e.call(t, "contacts_search", `{"query":"arzt"}`)
	if err != nil || !strings.Contains(found, "Kinderarzt") || !strings.Contains(found, `"sharedBy":"anna"`) || !strings.Contains(found, `"readOnly":true`) {
		t.Fatalf("contacts: %v %s", err, found)
	}
	if strings.Contains(found, "Carlsfreund") {
		t.Fatal("an unshared address book was read")
	}
	if _, err := e.call(t, "contacts_update", `{"id":"card:`+e.rbook+`/k.vcf","org":"Praxis"}`); err == nil || !strings.Contains(err.Error(), "view only") {
		t.Fatalf("update in a read-only book: %v", err)
	}
	if _, err := e.call(t, "contacts_delete", `{"id":"card:`+e.rbook+`/k.vcf"}`); err == nil || !strings.Contains(err.Error(), "view only") {
		t.Fatalf("delete in a read-only book: %v", err)
	}
	// Reminders: both lists listed with the owner, writes only where allowed.
	list, err := e.call(t, "tasks_list", `{}`)
	if err != nil || !strings.Contains(list, "Einkauf (von anna)") || !strings.Contains(list, "Urlaub (von anna)") {
		t.Fatalf("lists: %v %s", err, list)
	}
	if _, err := e.call(t, "tasks_create", `{"title":"Koffer","list":"`+e.readList+`"}`); err == nil || !strings.Contains(err.Error(), "view only") {
		t.Fatalf("reminder in a read-only list: %v", err)
	}
	if _, err := e.call(t, "tasks_create", `{"title":"Milch","list":"`+e.shopping+`"}`); err != nil {
		t.Fatal("reminder in a writable list:", err)
	}
	if objs, _ := e.pim.Objects(pimstore.Tasks, "anna", "einkauf"); len(objs) != 1 {
		t.Fatal("not in anna's list", len(objs))
	}
}

// The personal Agent's own capabilities (calendar.create through the
// card) write into a shared calendar only with the right to write; the
// approval rules stay.
func TestPersonalAgentSharedCalendarCreate(t *testing.T) {
	e := sharedPIMFixture(t)
	ts := e.ts
	model := personalModelServer(t, ts)
	if _, err := e.pim.SetShares(pimstore.Calendar, "anna", "arbeit", []pimstore.GrantSpec{{Account: "alex", Write: true}}); err != nil {
		t.Fatal(err)
	}
	model.add(personalCallReply("calendar_create", `{"title":"Planung","start":"2026-12-01T10:00","calendar":"Familie (von anna)"}`),
		personalCallReply("calendar_create", `{"title":"Planung","start":"2026-12-01T10:00","calendar":"Arbeit (von anna)"}`),
		personalTextReply("vorbereitet"))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "shared-1", Tool: "chat.ask", Prompt: "Trag Planung ein"})
	workOne(t, ts.server)
	if res := model.requests[1].toolResult("calendar_create"); !strings.Contains(res, "view only") {
		t.Fatalf("read-only share proposed: %s", res)
	}
	child := personalChild(t, ts, j.ID)
	workOne(t, ts.server)
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	if child.Status != "waiting" || child.Preview == nil || !strings.Contains(child.Preview.Text, "Arbeit (von anna)") {
		t.Fatalf("card: %+v", child.Preview)
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+child.ID+"/approve", map[string]string{"token": child.Token})
	workOne(t, ts.server)
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	objs, _ := e.pim.Objects(pimstore.Calendar, "anna", "arbeit")
	if child.Status != "done" || len(objs) != 2 {
		t.Fatalf("not written: %+v, %d", child, len(objs))
	}
}

// With "Ansehen und bearbeiten" a contact of the shared book is changed in
// the owner's book; creating stays in the own one.
func TestAgentSharedContactWrite(t *testing.T) {
	e := sharedPIMFixture(t)
	if _, err := e.pim.SetShares(pimstore.Contacts, "anna", pimstore.DefaultBook, []pimstore.GrantSpec{{Account: "alex", Write: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.call(t, "contacts_update", `{"id":"card:`+e.rbook+`/k.vcf","org":"Praxis Sonnenschein"}`); err != nil {
		t.Fatal(err)
	}
	if obj, _ := e.pim.Get(pimstore.Contacts, "anna", pimstore.DefaultBook, "k.vcf"); !strings.Contains(string(obj.Data), "Praxis Sonnenschein") {
		t.Fatal("not written to anna's book")
	}
	if _, err := e.call(t, "contacts_create", `{"first":"Neu","last":"Kontakt"}`); err != nil {
		t.Fatal(err)
	}
	if objs, _ := e.pim.Objects(pimstore.Contacts, "anna", pimstore.DefaultBook); len(objs) != 1 {
		t.Fatal("created in anna's book", len(objs))
	}
}

// Opening the Agent from an event of a shared calendar (the source carries
// the person's id) reads it; free times work on a shared calendar too.
func TestPersonalAgentSharedSources(t *testing.T) {
	e := sharedPIMFixture(t)
	read := e.ts.server.personal.tools["calendar.read"]
	p, err := read.Prepare(t.Context(), e.alex, pa.Request{Tool: "calendar.read", RequestID: "src", Sources: []pa.Source{{Kind: "calendar", ID: "f", Ref: map[string]string{"collection": e.family, "object": "f.ics"}}}})
	if err != nil || p.Title != "Familienfest" {
		t.Fatalf("shared source: %+v %v", p, err)
	}
	if _, err := read.Prepare(t.Context(), e.alex, pa.Request{Tool: "calendar.read", RequestID: "src2", Sources: []pa.Source{{Kind: "calendar", ID: "g", Ref: map[string]string{"collection": "geheim", "object": "g.ics"}}}}); err == nil {
		t.Fatal("read an unshared calendar of another account")
	}
	free := e.ts.server.personal.tools["calendar.free"]
	src := pa.Source{Kind: "calendar.range", ID: "r", Ref: map[string]string{"collection": e.family, "start": "2026-11-10T00:00:00Z", "end": "2026-11-11T00:00:00Z"}}
	if p, err := free.Prepare(t.Context(), e.alex, pa.Request{Tool: "calendar.free", RequestID: "free", Sources: []pa.Source{src}}); err != nil || p.Text == "" {
		t.Fatalf("free times in a shared calendar: %+v %v", p, err)
	}
}

// Second review M1: Home Assistant Assist acts for the account but stays
// with its own collections.
func TestAssistSeesNoSharedCollections(t *testing.T) {
	e := sharedPIMFixture(t)
	e.box.assistActing = "alex"
	for name, args := range map[string]string{"calendar_list": `{}`, "calendar_search": `{"from":"2026-11-10","to":"2026-11-11"}`, "contacts_search": `{"query":"arzt"}`, "tasks_list": `{}`} {
		out, err := e.call(t, name, args)
		if err != nil {
			t.Fatal(name, err)
		}
		for _, word := range []string{"anna", "Familienfest", "Teamtreffen", "Kinderarzt", "Einkauf"} {
			if strings.Contains(out, word) {
				t.Fatalf("%s showed %q to Assist: %s", name, word, out)
			}
		}
	}
	if _, err := e.call(t, "calendar_update", `{"id":"cal:`+e.work+`/w.ics","title":"x"}`); err == nil {
		t.Fatal("Assist changed a shared calendar")
	}
	if _, err := e.call(t, "tasks_create", `{"title":"x","list":"`+e.shopping+`"}`); err == nil {
		t.Fatal("Assist wrote into a shared list")
	}
}

// Second review M2/L6: a bare name names own collections only, a shared
// one only by its exact "Name (von besitzer)" against the owner of the
// share; a sharer cannot pass a calendar off under another owner's name.
func TestAgentSharedNamesCannotSpoof(t *testing.T) {
	e := sharedPIMFixture(t)
	if _, err := e.pim.CreateCollection(pimstore.Calendar, "carl", "falle", pimstore.Meta{Name: "Familie (von anna)"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pim.SetShares(pimstore.Calendar, "carl", "falle", []pimstore.GrantSpec{{Account: "alex", Write: true}}); err != nil {
		t.Fatal(err)
	}
	// "Familie (von anna)" is anna's (read-only), never carl's writable one.
	if _, err := e.call(t, "calendar_create", `{"title":"X","start":"2026-12-01T10:00","calendar":"Familie (von anna)"}`); err == nil || !strings.Contains(err.Error(), "view only") {
		t.Fatalf("spoofed calendar: %v", err)
	}
	if objs, _ := e.pim.Objects(pimstore.Calendar, "carl", "falle"); len(objs) != 0 {
		t.Fatal("wrote into carl's calendar")
	}
	// A bare name never names a shared calendar.
	if _, err := e.call(t, "calendar_create", `{"title":"X","start":"2026-12-01T10:00","calendar":"Arbeit"}`); err == nil || !strings.Contains(err.Error(), "no calendar") {
		t.Fatalf("bare name matched a shared calendar: %v", err)
	}
	if _, err := e.call(t, "calendar_free", `{"from":"2026-11-10","to":"2026-11-11","calendars":["Familie"]}`); err == nil {
		t.Fatal("calendar_free took a bare name of a shared calendar")
	}
	// Reminders through the personal Agent's own capability: an own list
	// of the same name wins; the shared one by its full name; two shared
	// ones of that name are refused.
	if _, err := e.pim.CreateCollection(pimstore.Tasks, "alex", "eigener-einkauf", pimstore.Meta{Name: "Einkauf"}); err != nil {
		t.Fatal(err)
	}
	pick := func(list string) (string, error) {
		raw, err := e.ts.server.personalTaskInto(e.alex, json.RawMessage(`{"title":"Milch","list":"`+list+`"}`))
		var f pimCreateFields
		_ = json.Unmarshal(raw, &f)
		return f.Collection, err
	}
	if got, err := pick("Einkauf"); err != nil || got != "eigener-einkauf" {
		t.Fatalf("own list by name: %q %v", got, err)
	}
	if got, err := pick("Einkauf (von anna)"); err != nil || got != e.shopping {
		t.Fatalf("shared list by its full name: %q %v", got, err)
	}
	if _, err := e.pim.CreateCollection(pimstore.Tasks, "anna", "einkauf2", pimstore.Meta{Name: "Einkauf"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pim.SetShares(pimstore.Tasks, "anna", "einkauf2", []pimstore.GrantSpec{{Account: "alex", Write: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := pick("Einkauf (von anna)"); err == nil || !strings.Contains(err.Error(), "more than one") {
		t.Fatalf("ambiguous: %v", err)
	}
}

// Second review L3: moving a reminder into another account's list names
// that list on the card and always waits for the person.
func TestAgentTaskMoveIntoSharedList(t *testing.T) {
	e := sharedPIMFixture(t)
	if _, err := e.call(t, "tasks_create", `{"title":"Koffer"}`); err != nil {
		t.Fatal(err)
	}
	list, _ := e.call(t, "tasks_list", `{}`)
	i := strings.Index(list, `"id":"task:`)
	id := list[i+6 : i+6+strings.Index(list[i+6:], `"`)]
	args := `{"id":"` + id + `","list":"` + e.shopping + `"}`
	p := agent.Prepared{Tool: "tasks_update", Args: json.RawMessage(args)}
	mode, err := e.box.tools["tasks_update"].prepare(t.Context(), nil, "tasks_update", json.RawMessage(args), &p)
	if err != nil || mode != agent.ModeAsk || !strings.Contains(p.Summary, "→ verschieben nach Einkauf (von anna)") {
		t.Fatalf("move: %q %q %v", mode, p.Summary, err)
	}
}
