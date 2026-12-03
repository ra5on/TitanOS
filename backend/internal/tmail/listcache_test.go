package tmail

import (
	"crypto/tls"
	"fmt"
	"slices"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/ra5on/TitanOS/backend/internal/tmail/tmailtest"
)

// outside changes the folder with another IMAP client, as a phone would.
func (e *testEnv) outside(do func(c *imapclient.Client)) {
	e.t.Helper()
	c, err := imapclient.DialTLS(e.srv.IMAPAddr, &imapclient.Options{TLSConfig: &tls.Config{RootCAs: e.srv.Pool, ServerName: "127.0.0.1"}})
	if err != nil {
		e.t.Fatal(err)
	}
	defer c.Close()
	if err := c.Login(tmailtest.User, tmailtest.Password).Wait(); err != nil {
		e.t.Fatal(err)
	}
	if _, err := c.Select("INBOX", nil).Wait(); err != nil {
		e.t.Fatal(err)
	}
	do(c)
}

func uidsOf(p Page) []uint32 {
	out := []uint32{}
	for _, s := range p.Messages {
		out = append(out, s.UID)
	}
	return out
}

// 1.74: a second list fetches only new mails whole; known ones get their
// flags, gone ones drop out, and the kept first page answers at once.
func TestListComparesWithKeptList(t *testing.T) {
	e := newEnv(t)
	id := e.addMailbox()
	for i := 1; i <= 5; i++ {
		e.deliver("INBOX", plainMail("bob@example.net", fmt.Sprintf("Mail %d", i), "Text"))
	}
	if _, ok := e.m.CachedList("alex", id, "INBOX", 50); ok {
		t.Fatal("a kept list before the first list")
	}
	q := ListQuery{Folder: "INBOX"}
	if _, err := e.m.List(t.Context(), "alex", id, q); err != nil {
		t.Fatal(err)
	}
	if got := e.srv.FullFetches(); len(got) != 1 {
		t.Fatalf("first list: %v", got)
	}
	kept, ok := e.m.CachedList("alex", id, "INBOX", 50)
	if !ok || fmt.Sprint(uidsOf(kept)) != "[5 4 3 2 1]" || kept.Total != 5 || kept.Messages[0].Subject != "Mail 5" {
		t.Fatalf("kept page: %v %+v", ok, kept)
	}

	// Elsewhere: a new mail, mail 2 deleted, mail 3 read.
	e.deliver("INBOX", plainMail("carol@example.net", "Mail 6", "Neu"))
	e.outside(func(c *imapclient.Client) {
		if err := c.Store(imap.UIDSetNum(3), &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}, nil).Close(); err != nil {
			t.Fatal(err)
		}
		if err := c.Store(imap.UIDSetNum(2), &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}, nil).Close(); err != nil {
			t.Fatal(err)
		}
		if err := c.Expunge().Close(); err != nil {
			t.Fatal(err)
		}
	})
	page, err := e.m.List(t.Context(), "alex", id, q)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.srv.FullFetches(); fmt.Sprint(got) != "[6]" {
		t.Fatalf("only the new mail is fetched whole: %v", got)
	}
	if fmt.Sprint(uidsOf(page)) != "[6 5 4 3 1]" || page.Total != 5 {
		t.Fatalf("compared list: %v total %d", uidsOf(page), page.Total)
	}
	i := slices.IndexFunc(page.Messages, func(s Summary) bool { return s.UID == 3 })
	if !page.Messages[i].Flags.Seen || page.Messages[i].Subject != "Mail 3" || page.Messages[i].Preview == "" {
		t.Fatalf("known mail with its new flag: %+v", page.Messages[i])
	}
	kept, _ = e.m.CachedList("alex", id, "INBOX", 50)
	if fmt.Sprint(uidsOf(kept)) != "[6 5 4 3 1]" {
		t.Fatalf("kept page after the compare: %v", uidsOf(kept))
	}

	// Own changes show in the kept page before the next list.
	if err := e.m.SetFlags(t.Context(), "alex", id, "INBOX", []uint32{5}, []string{"flagged"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Delete(t.Context(), "alex", id, "INBOX", []uint32{4}); err != nil {
		t.Fatal(err)
	}
	kept, _ = e.m.CachedList("alex", id, "INBOX", 50)
	if fmt.Sprint(uidsOf(kept)) != "[6 5 3 1]" || !kept.Messages[1].Flags.Flagged || kept.Total != 4 {
		t.Fatalf("kept page after own changes: %v %+v", uidsOf(kept), kept.Messages[1].Flags)
	}

	// A filtered list does not replace the kept first page.
	if _, err := e.m.List(t.Context(), "alex", id, ListQuery{Folder: "INBOX", Unread: true}); err != nil {
		t.Fatal(err)
	}
	kept, _ = e.m.CachedList("alex", id, "INBOX", 50)
	if fmt.Sprint(uidsOf(kept)) != "[6 5 3 1]" {
		t.Fatalf("filter replaced the kept page: %v", uidsOf(kept))
	}

	// Removing the mailbox forgets its lists.
	if err := e.m.RemoveMailbox("alex", id); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.m.CachedList("alex", id, "INBOX", 50); ok {
		t.Fatal("list kept after the mailbox went")
	}
	e.m.conns.mu.Lock()
	left := e.m.conns.lists.size
	e.m.conns.mu.Unlock()
	if left != 0 {
		t.Fatalf("bytes left: %d", left)
	}
}

// The kept lists stay within their budget.
func TestKeptListsAreBounded(t *testing.T) {
	e := newEnv(t)
	id := e.addMailbox()
	fp, _ := e.m.folderPrint("alex", id)
	if fp == "" {
		t.Fatal("no fingerprint")
	}
	big := Summary{Preview: string(make([]byte, 3000)), To: []Address{}}
	for f := range 40 {
		page := Page{}
		for uid := uint32(1); uid <= 100; uid++ {
			s := big
			s.UID = uid
			page.Messages = append(page.Messages, s)
		}
		e.m.keepList("alex", id, fmt.Sprintf("F%d", f), 7, page, true, e.m.clock())
	}
	e.m.conns.mu.Lock()
	size := e.m.conns.lists.size
	sum := 0
	for _, entry := range e.m.conns.lists.m {
		sum += entry.size
	}
	e.m.conns.mu.Unlock()
	if size > maxKeptLists || size != sum {
		t.Fatalf("kept %d bytes (entries %d), limit %d", size, sum, maxKeptLists)
	}
	if _, ok := e.m.CachedList("alex", id, "F39", 50); !ok {
		t.Fatal("the newest folder was dropped")
	}
	// Another UIDVALIDITY forgets what was kept.
	if got := e.m.keptSummaries("alex", id, "F39", 8, []uint32{1}); len(got) != 0 {
		t.Fatalf("kept across a new UIDVALIDITY: %v", got)
	}
}
