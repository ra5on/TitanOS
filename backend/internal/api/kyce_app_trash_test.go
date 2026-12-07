package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/pim/store"
)

// Kyce deletes only into the trash: an event it deletes stays as a copy in
// TitanOS, and the person puts it back in Settings › Kyce.
func TestKyceTrash(t *testing.T) {
	inst := &fakeKyceInstances{}
	ts := newTestServerWith(t, func(o *Options) { o.KyceInstances = inst })
	ts.setup()
	ts.withShare()
	s := ts.server
	pim, _, _ := pimTestStore(t)
	s.opts.PIM = pim
	owner, _ := s.opts.Users.Get("alex")
	inst.account, inst.created = owner.Name, owner.Created
	if _, err := pim.CreateCollection(store.Calendar, owner.Name, "termine", store.Meta{Name: "Termine"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pim.Put(store.Calendar, owner.Name, "termine", "termin.ics", pimEvent("Zahnarzt"), store.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := pim.Put(store.Contacts, owner.Name, store.DefaultBook, "kim.vcf", pimCard("Kim"), store.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	do := func(method, path string, bearer bool, body any) (int, []byte) {
		t.Helper()
		data, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, ts.url+path, bytes.NewReader(data))
		client := http.DefaultClient
		if bearer {
			req.Header.Set("Authorization", "Bearer kyce-instance-token")
		} else {
			req.Header.Set("Origin", ts.url)
			client = ts.client
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, out
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{"calendar": "write", "contacts": "write"}}); res.StatusCode != 200 {
		t.Fatalf("ceiling: %d %s", res.StatusCode, b)
	}
	code, body := do("POST", kyceAppPrefix+"plan", true, map[string]any{"tool": "calendar_delete", "args": map[string]string{"id": "cal:termine/termin.ics"}})
	var plan struct {
		Summary  string          `json:"summary"`
		Args     json.RawMessage `json:"args"`
		Approval string          `json:"approval"`
	}
	if json.Unmarshal(body, &plan); code != 200 || plan.Approval == "" {
		t.Fatalf("plan: %d %s", code, body)
	}
	if c, b := do("POST", "/api/v1/kyce-app/approvals/"+plan.Approval, false, map[string]bool{"approve": true}); c != 200 {
		t.Fatalf("approve: %d %s", c, b)
	}
	if c, b := do("POST", kyceAppPrefix+"do", true, map[string]any{"tool": "calendar_delete", "summary": plan.Summary, "args": plan.Args, "approval": plan.Approval}); c != 200 {
		t.Fatalf("do: %d %s", c, b)
	}
	if _, err := pim.Get(store.Calendar, owner.Name, "termine", "termin.ics"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("still there: %v", err)
	}
	// The instance cannot read the trash; the person can.
	if c, _ := do("GET", "/api/v1/kyce-app/trash", true, nil); c != 401 && c != 403 {
		t.Fatalf("trash with the instance token: %d", c)
	}
	c, b := do("GET", "/api/v1/kyce-app/trash", false, nil)
	var trash struct {
		Trash []kyceTrashEntry `json:"trash"`
	}
	if json.Unmarshal(b, &trash); c != 200 || len(trash.Trash) != 1 || trash.Trash[0].Tool != "calendar_delete" || trash.Trash[0].Data != nil || !strings.Contains(trash.Trash[0].Summary, "Zahnarzt") {
		t.Fatalf("trash: %d %s", c, b)
	}
	dir, _ := s.kyceTrashDir(owner.Name)
	if fi, err := os.Stat(filepath.Join(dir, trash.Trash[0].ID+".json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("copy: %v %v", fi, err)
	}
	if c, b := do("POST", "/api/v1/kyce-app/trash/"+trash.Trash[0].ID+"/restore", false, nil); c != 200 {
		t.Fatalf("restore: %d %s", c, b)
	}
	if obj, err := pim.Get(store.Calendar, owner.Name, "termine", "termin.ics"); err != nil || !bytes.Contains(obj.Data, []byte("Zahnarzt")) {
		t.Fatalf("not back: %v", err)
	}
	if c, _ := do("POST", "/api/v1/kyce-app/trash/"+trash.Trash[0].ID+"/restore", false, nil); c != 404 {
		t.Fatalf("restored twice: %d", c)
	}
	// Another origin may not restore.
	if c, _ := do("POST", "/api/v1/kyce-app/trash/000000000000000000000000/restore", true, nil); c != 401 && c != 403 {
		t.Fatalf("restore with the token: %d", c)
	}

	// A contact the same way.
	code, body = do("POST", kyceAppPrefix+"plan", true, map[string]any{"tool": "contacts_delete", "args": map[string]string{"id": "card:" + store.DefaultBook + "/kim.vcf"}})
	plan.Approval = ""
	if json.Unmarshal(body, &plan); code != 200 || plan.Approval == "" {
		t.Fatalf("plan contact: %d %s", code, body)
	}
	if c, b := do("POST", "/api/v1/kyce-app/approvals/"+plan.Approval, false, map[string]bool{"approve": true}); c != 200 {
		t.Fatalf("approve contact: %d %s", c, b)
	}
	if c, b := do("POST", kyceAppPrefix+"do", true, map[string]any{"tool": "contacts_delete", "summary": plan.Summary, "args": plan.Args, "approval": plan.Approval}); c != 200 {
		t.Fatalf("do contact: %d %s", c, b)
	}
	c, b = do("GET", "/api/v1/kyce-app/trash", false, nil)
	trash.Trash = nil
	if json.Unmarshal(b, &trash); c != 200 || len(trash.Trash) != 1 || trash.Trash[0].Kind != store.Contacts {
		t.Fatalf("contact trash: %s", b)
	}
	if c, b := do("POST", "/api/v1/kyce-app/trash/"+trash.Trash[0].ID+"/restore", false, nil); c != 200 {
		t.Fatalf("restore contact: %d %s", c, b)
	}
	if _, err := pim.Get(store.Contacts, owner.Name, store.DefaultBook, "kim.vcf"); err != nil {
		t.Fatalf("contact not back: %v", err)
	}
}

// Due reminders and the person's decisions reach the feed of the account
// only, reminders only while the calendar may be read.
func TestKyceEventsReminderAndApproval(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	s := ts.server
	owner, _ := s.opts.Users.Get("alex")
	other := auth.User{Name: "kim", Role: auth.RoleUser}
	s.kyceOnReminder(owner.Name, firedReminder{Calendar: "termine", ID: "a.ics", Title: "Zahnarzt", Start: "2026-12-08T09:00:00+01:00"})
	s.kyceOnApproval(owner.Name, "abc", true)
	mine, _, _ := s.kyceEv.since(0, func(ev kyceEvent) bool { return s.kyceSees(owner, ev) })
	if len(mine) != 2 || mine[0].ID != "cal:termine/a.ics" || mine[0].Kind != "calendar_reminder" || mine[1].Kind != "approval_approved" || mine[1].Approval != "abc" {
		t.Fatalf("events: %+v", mine)
	}
	if theirs, _, _ := s.kyceEv.since(0, func(ev kyceEvent) bool { return s.kyceSees(other, ev) }); len(theirs) != 0 {
		t.Fatalf("another account sees them: %+v", theirs)
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{"calendar": "never"}}); res.StatusCode != 200 {
		t.Fatalf("ceiling: %d %s", res.StatusCode, b)
	}
	owner, _ = s.opts.Users.Get("alex")
	if mine, _, _ = s.kyceEv.since(0, func(ev kyceEvent) bool { return s.kyceSees(owner, ev) }); len(mine) != 1 || mine[0].Source != "approval" {
		t.Fatalf("calendar never: %+v", mine)
	}
}
