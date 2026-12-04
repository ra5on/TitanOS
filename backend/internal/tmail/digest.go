package tmail

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// The digest of a folder for the personal Agent (1.83, AP F.1): who wrote
// how many mails since a point, read from the heads only. No body is read;
// a preview (the first words of the text, without HTML, at most
// previewRunes) only when the caller asks for it. The counts cover every
// mail of the range; the heads of one page at most DigestQuery.Max.

const (
	// digestScan bounds the mails of one range (oldest first).
	digestScan = 5000
	// digestBatch is how many heads one FETCH asks for.
	digestBatch = 50
	// digestPageMax bounds DigestQuery.Max.
	digestPageMax = 1000
)

// headList are the list headers that mark a newsletter or a mailing list.
var headList = []string{"List-Unsubscribe", "List-Id"}

// DigestQuery is a range of a folder: after a UID of the same UIDVALIDITY
// (AfterUID, with Validity), up to UpTo (0: the newest), since a time
// (exact, by the date of arrival), only unread ones. Max is the most heads
// of one page; Preview asks for the first words of each text.
type DigestQuery struct {
	Folder   string
	Validity uint32
	AfterUID uint32
	UpTo     uint32
	Since    time.Time
	// ResetSince replaces Since when the folder's UIDVALIDITY differs from
	// Validity (the folder was numbered anew: AfterUID means nothing).
	ResetSince time.Time
	Unread     bool
	Max        int
	Preview    bool
}

// DigestMail is the head of one mail of a digest.
type DigestMail struct {
	UID     uint32
	From    Address
	Subject string
	Date    time.Time
	// Arrived is the date of arrival (INTERNALDATE).
	Arrived time.Time
	Unread  bool
	// List: the mail carries List-Unsubscribe or List-Id (a newsletter).
	List    bool
	Preview string
}

// DigestPage is one page of a digest. Validity is the folder's UIDVALIDITY
// now; Reset says it differs from the query's (AfterUID was not used).
// Total and Unread count the whole range; Mails are the page, oldest
// first; Next is the UID to continue after (0: the range ends here), Top
// the highest UID of the range (the bound of the next pages) and Last the
// highest UID the folder has now.
type DigestPage struct {
	Validity uint32
	Reset    bool
	Total    int
	Unread   int
	Mails    []DigestMail
	Next     uint32
	Top      uint32
	Last     uint32
	// Clipped: the range had more than digestScan mails; the oldest
	// digestScan are counted.
	Clipped bool
}

// Digest reads one page of a digest of a folder.
func (m *Manager) Digest(ctx context.Context, user, id string, q DigestQuery) (DigestPage, error) {
	if q.Max <= 0 || q.Max > digestPageMax {
		q.Max = digestPageMax
	}
	page, err := m.digest(ctx, user, id, q)
	if errors.Is(err, ErrTooLarge) && q.Preview {
		// A server that ignores the cut of BODY[TEXT]: the heads alone.
		q.Preview = false
		page, err = m.digest(ctx, user, id, q)
	}
	return page, err
}

func (m *Manager) digest(ctx context.Context, user, id string, q DigestQuery) (DigestPage, error) {
	var page DigestPage
	err := m.withIMAP(ctx, user, id, commandTimeout, func(c *imapclient.Client, s *session) error {
		// STATUS, not the cached selection: a folder made anew has a new
		// UIDVALIDITY while the pooled session may still hold the old one.
		status, err := c.Status(q.Folder, &imap.StatusOptions{UIDValidity: true, UIDNext: true}).Wait()
		if err != nil {
			var imapErr *imap.Error
			if errors.As(err, &imapErr) {
				return ErrNotFound
			}
			return err
		}
		if status.UIDValidity == 0 || status.UIDNext == 0 {
			return ErrInvalid
		}
		if s.selected == q.Folder && s.validity != status.UIDValidity {
			s.selected = ""
		}
		if _, err := selectFolder(c, s, q.Folder); err != nil {
			return err
		}
		page.Validity = status.UIDValidity
		page.Last = uint32(status.UIDNext) - 1
		page.Reset = q.Validity != 0 && q.Validity != status.UIDValidity
		since := q.Since
		if page.Reset && !q.ResetSince.IsZero() {
			since = q.ResetSince
		}
		criteria := &imap.SearchCriteria{NotFlag: []imap.Flag{imap.FlagDeleted}}
		if q.Unread {
			criteria.NotFlag = append(criteria.NotFlag, imap.FlagSeen)
		}
		top := page.Last
		if q.UpTo > 0 && !page.Reset {
			top = min(top, q.UpTo)
		}
		low := uint32(1)
		if q.AfterUID > 0 && !page.Reset {
			low = q.AfterUID + 1
		}
		if top == 0 || low > top {
			return nil // nothing new
		}
		criteria.UID = []imap.UIDSet{{{Start: imap.UID(low), Stop: imap.UID(top)}}}
		if !since.IsZero() {
			// SINCE knows days only (and the server's zone): a day earlier,
			// the exact time is checked with the date of arrival below.
			criteria.Since = since.AddDate(0, 0, -1)
		}
		found, err := uidSearch(c, criteria, true)
		if err != nil {
			return err
		}
		uids := uidsFrom(found.All, low, digestScan+1)
		uids = slices.DeleteFunc(uids, func(u uint32) bool { return u < low || u > top })
		if len(uids) > digestScan {
			uids, page.Clipped = uids[:digestScan], true
		}
		// The cheap pass over the whole range: arrival and flags.
		var inRange []uint32
		for start := 0; start < len(uids); start += 500 {
			part := uids[start:min(start+500, len(uids))]
			s.budget.set(budgetCommand)
			msgs, err := collect(c.Fetch(uidSet(part...), &imap.FetchOptions{UID: true, Flags: true, InternalDate: true}))
			if err != nil {
				return err
			}
			for _, b := range msgs {
				uid := uint32(b.UID)
				if uid < low || uid > top || !since.IsZero() && !b.InternalDate.After(since) {
					continue
				}
				seen := slices.Contains(b.Flags, imap.FlagSeen)
				if q.Unread && seen {
					continue
				}
				inRange = append(inRange, uid)
				if !seen {
					page.Unread++
				}
			}
		}
		slices.Sort(inRange)
		inRange = slices.Compact(inRange)
		page.Total = len(inRange)
		if len(inRange) == 0 {
			return nil
		}
		page.Top = inRange[len(inRange)-1]
		pick := inRange
		if len(pick) > q.Max {
			pick = pick[:q.Max]
			page.Next = pick[len(pick)-1]
		}
		for start := 0; start < len(pick); start += digestBatch {
			part := pick[start:min(start+digestBatch, len(pick))]
			s.budget.set(budgetCommand)
			msgs, err := collect(c.Fetch(uidSet(part...), digestFetch(q.Preview)))
			if err != nil {
				return err
			}
			for _, b := range msgs {
				page.Mails = append(page.Mails, digestMailOf(b, q.Preview))
			}
		}
		slices.SortFunc(page.Mails, func(a, b DigestMail) int { return int(int64(a.UID) - int64(b.UID)) })
		return nil
	})
	return page, err
}

// digestFetch asks for the heads a digest needs: sender, subject, date
// and the list headers, each group cut (headSections); the text's first
// bytes only for a preview.
func digestFetch(preview bool) *imap.FetchOptions {
	opts := &imap.FetchOptions{UID: true, Flags: true, InternalDate: true, BodySection: headSections(headSender, headList)}
	if preview {
		opts.BodySection = append(opts.BodySection, fresh(listTypeSection), fresh(listTextSection))
	}
	return opts
}

func digestMailOf(b *imapclient.FetchMessageBuffer, preview bool) DigestMail {
	e := headEnvelope(b)
	fields := headFieldsOf(b)
	d := DigestMail{UID: uint32(b.UID), Subject: clean(e.Subject, 1000), Date: e.Date, Arrived: b.InternalDate, Unread: !slices.Contains(b.Flags, imap.FlagSeen),
		List: strings.TrimSpace(fields["list-unsubscribe"]) != "" || strings.TrimSpace(fields["list-id"]) != ""}
	if from := addresses(e.From); len(from) > 0 {
		d.From = from[0]
	}
	if d.Date.IsZero() {
		d.Date = b.InternalDate
	}
	if preview {
		if text := findSection(b, listTextSection); text != nil {
			d.Preview = previewOf(fields["content-type"], fields["content-transfer-encoding"], text)
		}
	}
	return d
}
