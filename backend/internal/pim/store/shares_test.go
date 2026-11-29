package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// shareOne shares alex's calendar col with bea and returns bea's Ref.
func shareOne(t *testing.T, s *Store, kind Kind, col string, write bool) Ref {
	t.Helper()
	grants, err := s.SetShares(kind, "alex", col, []GrantSpec{{Account: "bea", Write: write}})
	if err != nil || len(grants) != 1 {
		t.Fatalf("share: %v %v", grants, err)
	}
	r, err := s.Resolve(kind, "bea", grants[0].ID)
	if err != nil || !r.Shared() || r.Owner != "alex" || r.Col != col {
		t.Fatalf("resolve: %+v %v", r, err)
	}
	return r
}

func TestShareReadWrite(t *testing.T) {
	e := newEnv(t)
	s := e.store()
	if _, err := s.Put(Calendar, "alex", "privat", "a.ics", ics("a", "Alex", "20261201T100000Z"), PutOptions{}); err != nil {
		t.Fatal(err)
	}
	r := shareOne(t, s, Calendar, "privat", false)
	if r.CanWrite() || r.Rights != RightRead {
		t.Fatalf("rights %v", r.Rights)
	}
	// The same entries, the same ctag: no copy.
	own, _ := s.GetCollection(Calendar, "alex", "privat")
	view, err := s.Collection(r)
	if err != nil || view.ID != r.ID || view.SharedBy != "alex" || !view.ReadOnly || view.CTag != own.CTag+"~r" {
		t.Fatalf("view %+v %v (own %+v)", view, err, own)
	}
	if obj, err := s.Get(Calendar, r.Owner, r.Col, "a.ics"); err != nil || !strings.Contains(string(obj.Data), "Alex") {
		t.Fatalf("get %v", err)
	}
	// Read only: the guard refuses a write.
	if _, err := s.Put(Calendar, r.Owner, r.Col, "b.ics", ics("b", "Bea", "20261202T100000Z"), PutOptions{BeforeCommit: s.Guard(r, nil)}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only put: %v", err)
	}
	if err := s.DeleteObjectGuarded(Calendar, r.Owner, r.Col, "a.ics", "", s.Guard(r, nil)); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only delete: %v", err)
	}
	// Write: bea's entry lands in alex's calendar.
	r = shareOne(t, s, Calendar, "privat", true)
	if _, err := s.Put(Calendar, r.Owner, r.Col, "b.ics", ics("b", "Bea", "20261202T100000Z"), PutOptions{BeforeCommit: s.Guard(r, nil)}); err != nil {
		t.Fatal(err)
	}
	if objs, _ := s.Objects(Calendar, "alex", "privat"); len(objs) != 2 {
		t.Fatalf("alex sees %d", len(objs))
	}
	if cols, _ := s.Collections(Calendar, "bea"); len(cols) != 1 || cols[0].ID != DefaultCalendar || !cols[0].Virtual {
		t.Fatalf("bea's own calendars: %+v", cols) // nothing written to bea
	}
	shared, err := s.SharedCollections(Calendar, "bea")
	if err != nil || len(shared) != 1 || shared[0].ID != r.ID || shared[0].ReadOnly || shared[0].Count != 2 {
		t.Fatalf("shared %+v %v", shared, err)
	}
	if cols, _ := s.SharedCollections(Calendar, "alex"); len(cols) != 0 {
		t.Fatalf("alex sees shares of his own: %+v", cols)
	}
}

func TestShareIDsAndOthers(t *testing.T) {
	e := newEnv(t)
	e.setCreated("carl", t1)
	s := e.store()
	r := shareOne(t, s, Calendar, "privat", true)
	// The id belongs to bea: carl and alex do not reach it.
	for _, viewer := range []string{"carl", "alex"} {
		other, err := s.Resolve(Calendar, viewer, r.ID)
		if err != nil || other.Shared() {
			t.Fatalf("%s resolves %+v %v", viewer, other, err)
		}
		if _, err := s.GetCollection(Calendar, other.Owner, other.Col); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: %v", viewer, err)
		}
	}
	// The owner's name is no id of bea's.
	if own, _ := s.Resolve(Calendar, "bea", "privat"); own.Shared() {
		t.Fatal("privat of bea resolves to alex")
	}
	// Another kind with the same id: nothing.
	if other, _ := s.Resolve(Tasks, "bea", r.ID); other.Shared() {
		t.Fatal("a calendar's grant reached as a reminder list")
	}
	// CalDAV finds it as a calendar.
	if c, err := s.ResolveCalDAV("bea", r.ID); err != nil || !c.Shared() || c.Kind != Calendar {
		t.Fatalf("caldav %+v %v", c, err)
	}
	// bea cannot make an own collection with the grant's id.
	if _, err := s.CreateCollection(Calendar, "bea", r.ID, Meta{Name: "x"}); !errors.Is(err, ErrExists) {
		t.Fatalf("create with a grant id: %v", err)
	}
	if _, err := s.CreateCollection(Tasks, "bea", r.ID, Meta{Name: "x"}); !errors.Is(err, ErrExists) {
		t.Fatalf("create a list with a grant id: %v", err)
	}
	// Invalid grants.
	for _, want := range [][]GrantSpec{{{Account: "alex"}}, {{Account: "nobody"}}, {{Account: "bea"}, {Account: "bea"}}, {{Account: "../x"}}} {
		if _, err := s.SetShares(Calendar, "alex", "privat", want); !errors.Is(err, ErrShareInvalid) {
			t.Fatalf("%v: %v", want, err)
		}
	}
	// bea cannot share alex's calendar (it is no own collection of bea).
	if _, err := s.SetShares(Calendar, "bea", r.ID, []GrantSpec{{Account: "carl"}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("recipient shares on: %v", err)
	}
}

func TestShareEndsAtOnce(t *testing.T) {
	e := newEnv(t)
	s := e.store()
	if _, err := s.CreateCollection(Calendar, "alex", "arbeit", Meta{Name: "Arbeit"}); err != nil {
		t.Fatal(err)
	}
	r := shareOne(t, s, Calendar, "arbeit", true)
	// Rights change: the id stays, the recipient's ctag changes.
	before, _ := s.Collection(r)
	grants, err := s.SetShares(Calendar, "alex", "arbeit", []GrantSpec{{Account: "bea", Write: false}})
	if err != nil || grants[0].ID != r.ID || grants[0].Write {
		t.Fatalf("change %+v %v", grants, err)
	}
	if err := s.Check(r, true); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("check after downgrade: %v", err)
	}
	r.Rights = RightRead
	if after, _ := s.Collection(r); after.CTag == before.CTag {
		t.Fatalf("ctag stays after a change of rights: %s", after.CTag)
	}
	// Unshare.
	if _, err := s.SetShares(Calendar, "alex", "arbeit", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Check(r, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("check after unshare: %v", err)
	}
	if again, _ := s.Resolve(Calendar, "bea", r.ID); again.Shared() {
		t.Fatal("still shared")
	}
	if _, err := os.Stat(filepath.Join(e.dir, ".titanos/calendar/alex/arbeit", sharesFile)); !os.IsNotExist(err) {
		t.Fatalf("shares.json stays: %v", err)
	}
	// Shared again: a new id.
	r2 := shareOne(t, s, Calendar, "arbeit", false)
	if r2.ID == r.ID {
		t.Fatal("same id after a new share")
	}
	// The recipient leaves: nothing of alex goes.
	if err := s.Leave(Calendar, "bea", r2.ID); err != nil {
		t.Fatal(err)
	}
	if g, _ := s.Shares(Calendar, "alex", "arbeit"); len(g) != 0 {
		t.Fatalf("grants after leave: %+v", g)
	}
	if _, err := s.GetCollection(Calendar, "alex", "arbeit"); err != nil {
		t.Fatal(err)
	}
	if err := s.Leave(Calendar, "bea", r2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("leave twice: %v", err)
	}
	// The collection deleted: the grant goes with it.
	r3 := shareOne(t, s, Calendar, "arbeit", true)
	if err := s.DeleteCollection(Calendar, "alex", "arbeit", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Check(r3, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if _, err := s.CreateCollection(Calendar, "alex", "arbeit", Meta{Name: "Arbeit"}); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.Resolve(Calendar, "bea", r3.ID); again.Shared() {
		t.Fatal("a new collection of the name is shared")
	}
}

func TestShareGuardUnderLock(t *testing.T) {
	e := newEnv(t)
	s := e.store()
	r := shareOne(t, s, Calendar, "privat", true)
	// The share ends while a write waits in its BeforeCommit: the write
	// fails, the unshare does not wait for nothing.
	started := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-started
		if _, err := s.SetShares(Calendar, "alex", "privat", nil); err != nil {
			t.Error(err)
		}
	}()
	_, err := s.Put(Calendar, r.Owner, r.Col, "x.ics", ics("x", "X", "20261201T100000Z"), PutOptions{BeforeCommit: s.Guard(r, func() error {
		close(started)
		return nil
	})})
	wg.Wait()
	if err != nil {
		t.Fatalf("put that checked before the unshare: %v", err)
	}
	// Now it is gone: the next write fails.
	if _, err := s.Put(Calendar, r.Owner, r.Col, "y.ics", ics("y", "Y", "20261201T110000Z"), PutOptions{BeforeCommit: s.Guard(r, nil)}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("put after unshare: %v", err)
	}
}

func TestShareSurvivesRestartAndBindsAccounts(t *testing.T) {
	e := newEnv(t)
	s := e.store()
	r := shareOne(t, s, Tasks, DefaultTaskList, true)
	// A new store (restart) reads shares.json.
	s2 := e.store()
	r2, err := s2.Resolve(Tasks, "bea", r.ID)
	if err != nil || !r2.Shared() || !r2.CanWrite() {
		t.Fatalf("after restart %+v %v", r2, err)
	}
	// bea deleted and made anew (another creation time): the grant is not hers.
	e.setCreated("bea", t2)
	s3 := e.store()
	if r3, _ := s3.Resolve(Tasks, "bea", r.ID); r3.Shared() {
		t.Fatal("a new account of the name inherits the share")
	}
	if g, _ := s3.Shares(Tasks, "alex", DefaultTaskList); len(g) != 0 {
		t.Fatalf("grant of the earlier bea listed: %+v", g)
	}
	// alex deleted and made anew: his old folder grants nothing.
	e.setCreated("bea", t1)
	e.setCreated("alex", t2)
	s4 := e.store()
	if r4, _ := s4.Resolve(Tasks, "bea", r.ID); r4.Shared() {
		t.Fatal("the folder of an earlier alex is shared")
	}
}

func TestShareForgetUser(t *testing.T) {
	e := newEnv(t)
	e.setCreated("carl", t1)
	s := e.store()
	var mu sync.Mutex
	var heard []Changed
	s.OnChanged = func(c Changed) { mu.Lock(); heard = append(heard, c); mu.Unlock() }
	if _, err := s.SetShares(Contacts, "alex", DefaultBook, []GrantSpec{{Account: "bea"}, {Account: "carl", Write: true}}); err != nil {
		t.Fatal(err)
	}
	refs, err := s.SharedRefs(Contacts, "carl")
	if err != nil || len(refs) != 1 {
		t.Fatalf("carl %v %v", refs, err)
	}
	// carl deleted: taken out of alex's shares.json.
	e.mu.Lock()
	delete(e.created, "carl")
	e.mu.Unlock()
	if err := s.ForgetUser("carl"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(e.dir, ".titanos/contacts/alex/kontakte", sharesFile))
	if err != nil || strings.Contains(string(data), "carl") || !strings.Contains(string(data), "bea") {
		t.Fatalf("shares.json %s %v", data, err)
	}
	// A change of alex's book reaches bea under her id.
	beaRefs, _ := s.SharedRefs(Contacts, "bea")
	mu.Lock()
	heard = nil
	mu.Unlock()
	if _, err := s.Put(Contacts, "alex", DefaultBook, "x.vcf", vcf("x", "X"), PutOptions{}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	got := slices.Clone(heard)
	mu.Unlock()
	if !slices.ContainsFunc(got, func(c Changed) bool { return c.Account == "bea" && c.Collection == beaRefs[0].ID && c.CTag != "" }) {
		t.Fatalf("bea not told: %+v", got)
	}
	// alex deleted: bea is told the book is gone and reaches nothing.
	mu.Lock()
	heard = nil
	mu.Unlock()
	e.mu.Lock()
	delete(e.created, "alex")
	e.mu.Unlock()
	if err := s.ForgetUser("alex"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	got = slices.Clone(heard)
	mu.Unlock()
	if !slices.ContainsFunc(got, func(c Changed) bool { return c.Account == "bea" && c.Collection == beaRefs[0].ID && c.CTag == "" }) {
		t.Fatalf("bea not told of the end: %+v", got)
	}
	if refs, err := s.SharedRefs(Contacts, "bea"); err != nil || len(refs) != 0 {
		t.Fatalf("bea after alex went: %v %v", refs, err)
	}
}

func TestShareWithoutVolume(t *testing.T) {
	e := newEnv(t)
	s := e.store()
	r := shareOne(t, s, Calendar, "privat", true)
	e.present.Store(false)
	// 503, never "not shared": iOS would drop its copy.
	if _, err := s.Resolve(Calendar, "bea", r.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("resolve without volume: %v", err)
	}
	if _, err := s.SharedCollections(Calendar, "bea"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("list without volume: %v", err)
	}
	e.present.Store(true)
	if again, err := s.Resolve(Calendar, "bea", r.ID); err != nil || !again.Shared() {
		t.Fatalf("back: %+v %v", again, err)
	}
	// Another volume: what RAM knew is dropped and read there.
	e.volume.Store("other")
	if _, err := s.SharedRefs(Calendar, "bea"); err != nil {
		t.Fatal(err)
	}
}

func TestShareVirtualDefault(t *testing.T) {
	e := newEnv(t)
	s := e.store()
	// Sharing the virtual "privat" makes it real; ending it keeps it.
	r := shareOne(t, s, Calendar, DefaultCalendar, false)
	if c, _ := s.GetCollection(Calendar, "alex", DefaultCalendar); c.Virtual {
		t.Fatal("still virtual")
	}
	if _, err := os.Stat(filepath.Join(e.dir, ".titanos/calendar/alex/privat/state.json")); err != nil {
		t.Fatal(err)
	}
	if err := s.Leave(Calendar, "bea", r.ID); err != nil {
		t.Fatal(err)
	}
	// Unsharing a virtual default that was never shared writes nothing.
	if _, err := s.SetShares(Tasks, "alex", DefaultTaskList, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, ".titanos/tasks/alex")); !os.IsNotExist(err) {
		t.Fatalf("tasks of alex made: %v", err)
	}
}

func TestShareFileIgnoredWhenForeign(t *testing.T) {
	e := newEnv(t)
	s := e.store()
	r := shareOne(t, s, Calendar, "privat", true)
	// A shares.json that names another owner (copied in by hand) grants nothing.
	p := filepath.Join(e.dir, ".titanos/calendar/alex/privat", sharesFile)
	data, _ := os.ReadFile(p)
	if err := os.WriteFile(p, []byte(strings.Replace(string(data), `"name":"alex"`, `"name":"carl"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if again, _ := e.store().Resolve(Calendar, "bea", r.ID); again.Shared() {
		t.Fatal("foreign shares.json used")
	}
	// A broken one neither.
	if err := os.WriteFile(p, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if again, err := e.store().Resolve(Calendar, "bea", r.ID); err != nil || again.Shared() {
		t.Fatalf("broken shares.json: %+v %v", again, err)
	}
}

// TestShareIOErrorIsNoEnd (Sicherheitsdurchsicht 1.49, T-1): a shares.json
// that cannot be read now (a disk error, not a broken file) fails the scan
// with an error – never "not shared", which made iOS drop its copy – and
// the next request reads it again.
func TestShareIOErrorIsNoEnd(t *testing.T) {
	e := newEnv(t)
	s := e.store()
	r := shareOne(t, s, Calendar, "privat", true)
	p := filepath.Join(e.dir, ".titanos/calendar/alex/privat", sharesFile)
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads a file without rights")
	}
	s2 := e.store()
	if _, err := s2.Resolve(Calendar, "bea", r.ID); err == nil {
		t.Fatal("an unreadable shares.json resolved without error")
	}
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	if again, err := s2.Resolve(Calendar, "bea", r.ID); err != nil || !again.Shared() {
		t.Fatalf("read again: %+v %v", again, err)
	}
}
