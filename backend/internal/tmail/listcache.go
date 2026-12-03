package tmail

import (
	"slices"
	"time"
)

// 1.74: the last lists of a folder stay in RAM (TMAIL.md "Datenablage":
// no lasting mail cache, a bounded one in RAM). Opening T-Mail shows the
// kept first page at once (CachedList); the next List compares instead of
// fetching everything again: UIDs it knows (same UIDVALIDITY) get only
// their flags, new ones the full summary, gone ones drop out.

// maxKeptLists bounds the kept summaries of all accounts together; a
// summary with its preview takes about 1 KB, so this is some 8000 mails.
const maxKeptLists = 8 << 20

// maxKeptPerFolder bounds one folder (two pages of 100 and more).
const maxKeptPerFolder = 400

type listEntry struct {
	fp       string // the mailbox's settings it was read with
	validity uint32
	by       map[uint32]Summary
	size     int
	// first is the newest page of the folder without filter, as last
	// listed, with its total; CachedList answers from it.
	first     []uint32
	firstNext uint32
	total     int
	hasFirst  bool
	used      time.Time
}

type listCache struct {
	m    map[string]*listEntry
	size int
}

func listKey(user, id, folder string) string { return key(user, id) + "\x00" + folder }

func summarySize(s Summary) int {
	n := 160 + len(s.Subject) + len(s.Preview) + len(s.MessageID) + len(s.InReplyTo) + len(s.References)
	n += len(s.From.Name) + len(s.From.Addr)
	for _, a := range s.To {
		n += 32 + len(a.Name) + len(a.Addr)
	}
	return n
}

// keptSummaries returns what is kept of the given UIDs of a folder with
// this UIDVALIDITY; a changed validity or mailbox setting forgets the folder.
func (m *Manager) keptSummaries(user, id, folder string, validity uint32, uids []uint32) map[uint32]Summary {
	out := map[uint32]Summary{}
	if validity == 0 {
		return out
	}
	fp, ok := m.folderPrint(user, id)
	if !ok {
		return out
	}
	c := &m.conns
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.lists.m[listKey(user, id, folder)]
	if e == nil {
		return out
	}
	if e.fp != fp || e.validity != validity {
		c.lists.drop(listKey(user, id, folder))
		return out
	}
	for _, uid := range uids {
		if s, ok := e.by[uid]; ok {
			out[uid] = s
		}
	}
	return out
}

// keepList stores the summaries of a listed page; first marks the newest
// page without filter, which CachedList shows.
func (m *Manager) keepList(user, id, folder string, validity uint32, page Page, first bool, now time.Time) {
	if validity == 0 {
		return
	}
	fp, ok := m.folderPrint(user, id)
	if !ok {
		return
	}
	k := listKey(user, id, folder)
	c := &m.conns
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lists.m == nil {
		c.lists.m = map[string]*listEntry{}
	}
	e := c.lists.m[k]
	if e == nil || e.fp != fp || e.validity != validity {
		c.lists.drop(k)
		e = &listEntry{fp: fp, validity: validity, by: map[uint32]Summary{}}
		c.lists.m[k] = e
	}
	for _, s := range page.Messages {
		if s.TooLarge {
			continue // asked again next time
		}
		if old, ok := e.by[s.UID]; ok {
			n := summarySize(old)
			e.size -= n
			c.lists.size -= n
		}
		n := summarySize(s)
		e.by[s.UID] = s
		e.size += n
		c.lists.size += n
	}
	if first {
		e.first = make([]uint32, 0, len(page.Messages))
		for _, s := range page.Messages {
			e.first = append(e.first, s.UID)
		}
		e.firstNext, e.total, e.hasFirst = page.Next, page.Total, true
	}
	e.used = now
	// The oldest UIDs of an overfull folder go first (lists are newest first).
	if len(e.by) > maxKeptPerFolder {
		uids := make([]uint32, 0, len(e.by))
		for uid := range e.by {
			uids = append(uids, uid)
		}
		slices.Sort(uids)
		for _, uid := range uids[:len(uids)-maxKeptPerFolder] {
			if slices.Contains(e.first, uid) {
				continue
			}
			n := summarySize(e.by[uid])
			delete(e.by, uid)
			e.size -= n
			c.lists.size -= n
		}
	}
	// All accounts together: the folder used longest ago goes first.
	for c.lists.size > maxKeptLists && len(c.lists.m) > 1 {
		oldest := ""
		for name, entry := range c.lists.m {
			if name != k && (oldest == "" || entry.used.Before(c.lists.m[oldest].used)) {
				oldest = name
			}
		}
		if oldest == "" {
			break
		}
		c.lists.drop(oldest)
	}
	if c.lists.size > maxKeptLists {
		c.lists.drop(k) // one folder alone larger than everything: not kept
	}
}

func (l *listCache) drop(k string) {
	if e := l.m[k]; e != nil {
		l.size -= e.size
		delete(l.m, k)
	}
}

// CachedList returns the newest page of a folder as last listed, without
// asking the server; ok is false when nothing is kept (or the mailbox's
// settings changed since). The web UI shows it while List compares.
func (m *Manager) CachedList(user, id, folder string, limit int) (Page, bool) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	fp, ok := m.folderPrint(user, id)
	if !ok {
		return Page{}, false
	}
	c := &m.conns
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.lists.m[listKey(user, id, folder)]
	if e == nil || e.fp != fp || !e.hasFirst || len(e.first) < limit && e.firstNext != 0 {
		return Page{}, false
	}
	page := Page{Messages: make([]Summary, 0, min(limit, len(e.first))), Total: e.total, Next: e.firstNext}
	for _, uid := range e.first {
		if len(page.Messages) == limit {
			page.Next = page.Messages[len(page.Messages)-1].UID
			break
		}
		s, ok := e.by[uid]
		if !ok {
			return Page{}, false
		}
		page.Messages = append(page.Messages, s)
	}
	return page, true
}

// forgetKept removes UIDs of a folder this request moved or deleted, so
// that the kept first page does not show them again.
func (m *Manager) forgetKept(user, id, folder string, uids []uint32) {
	c := &m.conns
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.lists.m[listKey(user, id, folder)]
	if e == nil {
		return
	}
	for _, uid := range uids {
		if s, ok := e.by[uid]; ok {
			n := summarySize(s)
			delete(e.by, uid)
			e.size -= n
			c.lists.size -= n
		}
	}
	if e.hasFirst {
		before := len(e.first)
		e.first = slices.DeleteFunc(e.first, func(uid uint32) bool { return slices.Contains(uids, uid) })
		e.total -= before - len(e.first)
	}
}

// keptFlags updates the flags of kept mails after this request changed them.
func (m *Manager) keptFlags(user, id, folder string, uids []uint32, change func(*Flags)) {
	c := &m.conns
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.lists.m[listKey(user, id, folder)]
	if e == nil {
		return
	}
	for _, uid := range uids {
		if s, ok := e.by[uid]; ok {
			change(&s.Flags)
			e.by[uid] = s
		}
	}
}
