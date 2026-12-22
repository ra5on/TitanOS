package tmail

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	gomail "github.com/emersion/go-message/mail"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

// File is an attachment of a mail to send.
type File struct {
	Name string
	Type string
	Data []byte
}

// Outgoing is a mail to send or to keep as a draft. From is always the
// address of the mailbox.
type Outgoing struct {
	// ExpectedFrom binds an approved native draft to the sender identity
	// of the mailbox snapshot actually used by compose and SMTP.
	ExpectedFrom *Address
	// Authorize is optional for native T-Mail. Agent callers supply a new
	// broker check just before SMTP DATA and subsequent mailbox effects.
	Authorize   func(context.Context) error
	To, Cc, Bcc []Address
	Subject     string
	Text        string
	InReplyTo   string
	References  string
	// Signature is the ID of a signature put below the text ("" none).
	Signature string
	// DraftUID is the draft this mail replaces (removed after sending or
	// after the new draft is kept).
	DraftUID uint32
	// OldDraft is that draft when it lies in another mailbox of the account
	// (the sender was changed while writing); its Folder is not used.
	OldDraft *MailRef
	Files    []File
	// Answers is the mail this one answers; it is marked "answered" after
	// sending. Without it the mail of InReplyTo is looked for in the INBOX.
	Answers *MailRef
	// Forwards is the mail this one forwards; it gets $Forwarded after
	// sending (1.12).
	Forwards *MailRef
}

// MailRef names a mail of a mailbox.
type MailRef struct {
	// Account is the mailbox the mail lies in, "" the one that sends.
	Account string `json:"account,omitempty"`
	Folder  string `json:"folder"`
	UID     uint32 `json:"uid"`
}

// otherMailboxes are the mailboxes besides id that hold a mail out names,
// each once. One the account does not have is ErrNotFound.
func (m *Manager) otherMailboxes(user, id string, out Outgoing) ([]string, error) {
	var others []string
	for _, ref := range []*MailRef{out.OldDraft, out.Answers, out.Forwards} {
		if ref == nil || ref.Account == "" || ref.Account == id || slices.Contains(others, ref.Account) {
			continue
		}
		if _, err := m.mailbox(user, ref.Account); err != nil {
			return nil, err
		}
		others = append(others, ref.Account)
	}
	return others, nil
}

// tidyOther removes a draft or sets marks in another mailbox once the mail
// is sent or the new draft kept. The answer waits for it, so a mailbox that
// is busy or does not answer gets little time: the mail must not look
// unsent because of it.
func (m *Manager) tidyOther(ctx context.Context, user, box string, work func(c *imapclient.Client, s *session)) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tidyTimeout)
	defer cancel()
	if err := m.withIMAP(ctx, user, box, tidyTimeout, func(c *imapclient.Client, s *session) error {
		work(c, s)
		return nil
	}); err != nil {
		slog.Warn("T-Mail: old draft or marks in another mailbox not done", "account", user, "code", Code(err))
	}
}

// SendResult says what happened besides sending.
type SendResult struct {
	// SentCopy: a copy lies in the sent folder (by titand or, as with
	// Gmail, by the provider).
	SentCopy bool `json:"sentCopy"`
	// ProviderFilesSent means the provider handles filing. No IMAP APPEND
	// acknowledgement for a Sent copy was obtained in this case.
	ProviderFilesSent bool      `json:"providerFilesSent,omitempty"`
	MessageID         string    `json:"messageId,omitempty"`
	AcceptedAt        time.Time `json:"acceptedAt"`
}

// checkAddresses cleans the recipients: real addresses, one line each.
func checkAddresses(list []Address) ([]*gomail.Address, error) {
	out := []*gomail.Address{}
	for _, a := range list {
		addr := strings.TrimSpace(a.Addr)
		parsed, err := mail.ParseAddress(addr)
		if err != nil || parsed.Address != addr || strings.ContainsAny(a.Name, "\r\n\x00") || len(a.Name) > 256 {
			return nil, invalid("address %q", clean(addr, 100))
		}
		out = append(out, &gomail.Address{Name: strings.TrimSpace(a.Name), Address: addr})
	}
	return out, nil
}

// compose builds the mail as it goes out (without Bcc) and the envelope
// recipients.
func (m *Manager) compose(user string, mb Mailbox, out Outgoing, draft bool) ([]byte, []string, error) {
	to, err := checkAddresses(out.To)
	if err != nil {
		return nil, nil, err
	}
	cc, err := checkAddresses(out.Cc)
	if err != nil {
		return nil, nil, err
	}
	bcc, err := checkAddresses(out.Bcc)
	if err != nil {
		return nil, nil, err
	}
	all := len(to) + len(cc) + len(bcc)
	if all > MaxRecipients {
		return nil, nil, invalid("at most %d recipients", MaxRecipients)
	}
	if all == 0 && !draft {
		return nil, nil, invalid("no recipient")
	}
	if !shortText(out.Subject, 998) || len(out.Text) > MaxText*2 || strings.ContainsRune(out.Text, 0) {
		return nil, nil, invalid("subject or text")
	}
	var size int
	for _, f := range out.Files {
		size += len(f.Data)
	}
	if size > MaxAttachments {
		return nil, nil, ErrTooLarge
	}
	text := strings.ReplaceAll(out.Text, "\r\n", "\n")
	if out.Signature != "" {
		if sig, ok := m.signatureText(user, out.Signature); ok && sig != "" {
			text = strings.TrimRight(text, "\n") + "\n\n-- \n" + sig
		}
	}
	text = strings.ReplaceAll(text, "\n", "\r\n")

	var h gomail.Header
	h.SetDate(m.clock())
	h.SetAddressList("From", []*gomail.Address{{Name: mb.SenderName, Address: mb.Email}})
	if len(to) > 0 {
		h.SetAddressList("To", to)
	}
	if len(cc) > 0 {
		h.SetAddressList("Cc", cc)
	}
	if draft && len(bcc) > 0 {
		// A draft keeps its Bcc so that it can be opened again; it is
		// never sent like this.
		h.SetAddressList("Bcc", bcc)
	}
	h.SetSubject(out.Subject)
	_, domain, _ := strings.Cut(mb.Email, "@")
	if err := h.GenerateMessageIDWithHostname(domain); err != nil {
		return nil, nil, err
	}
	if id := msgIDs(out.InReplyTo, 1); len(id) == 1 {
		h.SetMsgIDList("In-Reply-To", id)
	}
	if refs := msgIDs(out.References, 50); len(refs) > 0 {
		h.SetMsgIDList("References", refs)
	}
	h.Set("User-Agent", "TitanOS Mail")
	var buf bytes.Buffer
	textHeader := gomail.InlineHeader{}
	textHeader.Set("Content-Type", "text/plain; charset=utf-8")
	textHeader.Set("Content-Transfer-Encoding", "quoted-printable")
	if len(out.Files) == 0 {
		h.Set("Content-Type", "text/plain; charset=utf-8")
		h.Set("Content-Transfer-Encoding", "quoted-printable")
		w, err := gomail.CreateSingleInlineWriter(&buf, h)
		if err != nil {
			return nil, nil, err
		}
		if _, err := io.WriteString(w, text); err != nil {
			return nil, nil, err
		}
		if err := w.Close(); err != nil {
			return nil, nil, err
		}
	} else {
		mw, err := gomail.CreateWriter(&buf, h)
		if err != nil {
			return nil, nil, err
		}
		w, err := mw.CreateSingleInline(textHeader)
		if err != nil {
			return nil, nil, err
		}
		if _, err := io.WriteString(w, text); err != nil {
			return nil, nil, err
		}
		if err := w.Close(); err != nil {
			return nil, nil, err
		}
		for _, f := range out.Files {
			var ah gomail.AttachmentHeader
			mediaType := f.Type
			if _, _, err := mime.ParseMediaType(mediaType); err != nil || mediaType == "" {
				mediaType = "application/octet-stream"
			}
			ah.Set("Content-Type", mediaType)
			ah.SetFilename(safeFileName(f.Name))
			aw, err := mw.CreateAttachment(ah)
			if err != nil {
				return nil, nil, err
			}
			if _, err := aw.Write(f.Data); err != nil {
				return nil, nil, err
			}
			if err := aw.Close(); err != nil {
				return nil, nil, err
			}
		}
		if err := mw.Close(); err != nil {
			return nil, nil, err
		}
	}
	var rcpt []string
	for _, list := range [][]*gomail.Address{to, cc, bcc} {
		for _, a := range list {
			rcpt = append(rcpt, a.Address)
		}
	}
	return buf.Bytes(), rcpt, nil
}

// msgIDs takes up to max message IDs out of a header value, without the
// angle brackets (go-message adds them).
func msgIDs(value string, max int) []string {
	var out []string
	for _, field := range strings.Fields(value) {
		id := strings.Trim(field, "<>")
		if id == "" || len(id) > 900 || strings.ContainsAny(id, "<>\r\n\x00 ") || !strings.Contains(id, "@") {
			continue
		}
		out = append(out, id)
		if len(out) == max {
			break
		}
	}
	return out
}

// smtpSend hands a mail to the SMTP server of a mailbox; without data it
// only logs in (the check of the settings).
func (m *Manager) smtpSend(ctx context.Context, user string, mb Mailbox, password, from string, rcpt []string, data []byte, authorize func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	raw, err := m.dial(ctx, user, mb.SMTP)
	if err != nil {
		return err
	}
	// The whole conversation within one budget of bytes and lines: a
	// server cannot make titand keep an endless answer.
	conn := newBudgetConn(raw, budgetSMTP)
	conn.setLines(smtpLines)
	_ = conn.SetDeadline(time.Now().Add(sendTimeout)) // a failure shows in the next read or write
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	err = m.smtpTalk(ctx, conn, user, mb, password, from, rcpt, data, authorize)
	return smtpBudgetOutcome(data != nil, err, conn.tooLarge())
}

func (m *Manager) smtpTalk(ctx context.Context, conn *budgetConn, user string, mb Mailbox, password, from string, rcpt []string, data []byte, authorize func(context.Context) error) error {
	var c *smtp.Client
	var err error
	cfg := m.tlsConfig(mb.SMTP.Host)
	if mb.SMTP.Security == SecurityTLS {
		tc := tls.Client(conn, cfg)
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = conn.Close() // given up
			return tlsError(err)
		}
		c = smtp.NewClient(tc)
	} else {
		c, err = smtp.NewClientStartTLS(conn, cfg)
		if err != nil {
			_ = conn.Close() // given up
			if ctx.Err() != nil {
				return ErrTimeout
			}
			return tlsError(err)
		}
	}
	defer func() { _ = c.Close() }() // after QUIT or an error; nothing to do on a failure
	var auth sasl.Client
	switch {
	case c.SupportsAuth(sasl.Plain):
		auth = sasl.NewPlainClient("", mb.User, password)
	case c.SupportsAuth(sasl.Login):
		auth = sasl.NewLoginClient(mb.User, password)
	default:
		return fmt.Errorf("%w: the server offers no login with password", ErrSendFailed)
	}
	if err := c.Auth(auth); err != nil {
		var smtpErr *smtp.SMTPError
		if errors.As(err, &smtpErr) && (smtpErr.Code == 535 || smtpErr.Code == 534 || smtpErr.Code == 530) {
			return ErrAuthFailed
		}
		return smtpError(ctx, err)
	}
	m.succeeded(user, conn.RemoteAddr())
	if data != nil {
		if authorize != nil {
			if err := authorize(ctx); err != nil {
				return err
			}
		}
		if err := c.SendMail(from, rcpt, bytes.NewReader(data)); err != nil {
			return smtpSubmissionError(ctx, err)
		}
	}
	_ = c.Quit() // the mail is accepted; a failing goodbye changes nothing
	return nil
}

// ErrSMTPUnconfirmed keeps an ambiguous post-submission failure distinct from a refusal.
var ErrSMTPUnconfirmed = errors.New("SMTP submission outcome unconfirmed")

// Once SendMail starts, a transport/protocol failure may follow an accepted
// DATA. Only a complete, explicit negative SMTP response proves rejection.
func smtpSubmissionError(ctx context.Context, cause error) error {
	err := smtpError(ctx, cause)
	if errors.Is(err, ErrSMTPRejected) {
		return err
	}
	return errors.Join(ErrSMTPUnconfirmed, err)
}
func smtpBudgetOutcome(submission bool, err error, exceeded bool) error {
	if !exceeded {
		return err
	}
	if submission && (err == nil || errors.Is(err, ErrSMTPRejected)) {
		return err
	}
	if errors.Is(err, ErrSMTPUnconfirmed) {
		return errors.Join(ErrSMTPUnconfirmed, ErrTooLarge)
	}
	return ErrTooLarge
}

// ErrSMTPRejected identifies a complete negative response from the SMTP peer.
var ErrSMTPRejected = errors.New("SMTP rejected the message")

// smtpError keeps the answer of the server (never a password: none is in
// it) for the person.
func smtpError(ctx context.Context, err error) error {
	var smtpErr *smtp.SMTPError
	if errors.As(err, &smtpErr) && smtpErr.Code >= 400 && smtpErr.Code < 600 {
		return fmt.Errorf("%w: %w: %d %s", ErrSendFailed, ErrSMTPRejected, smtpErr.Code, safeText(smtpErr.Message))
	}
	if ctx.Err() != nil {
		return ErrTimeout
	}
	if c := classify(err); errors.Is(c, ErrTimeout) || errors.Is(c, ErrTLS) {
		return c
	}
	return fmt.Errorf("%w: %s", ErrSendFailed, safeText(err.Error()))
}

// Send sends a mail from a mailbox, keeps a copy in its sent folder,
// removes the draft it came from and learns the recipients.
func (m *Manager) Send(ctx context.Context, user, id string, out Outgoing) (SendResult, error) {
	if !m.Allowed(user) {
		return SendResult{}, ErrDisabled
	}
	mb, err := m.mailbox(user, id)
	if err != nil {
		return SendResult{}, err
	}
	if want := out.ExpectedFrom; want != nil && (want.Name != mb.SenderName || !strings.EqualFold(want.Addr, mb.Email)) {
		return SendResult{}, invalid("mailbox identity changed since approval")
	}
	others, err := m.otherMailboxes(user, id, out)
	if err != nil {
		return SendResult{}, err
	}
	if m.authFailed(user, mb) {
		return SendResult{}, ErrAuthFailed
	}
	data, rcpt, err := m.compose(user, mb, out, false)
	if err != nil {
		return SendResult{}, err
	}
	password, err := m.password(user, mb)
	if err != nil {
		return SendResult{}, err
	}
	if err := m.smtpSend(ctx, user, mb, password, mb.Email, rcpt, data, out.Authorize); err != nil {
		if errors.Is(err, ErrAuthFailed) {
			m.setAuthFailed(user, mb)
		}
		return SendResult{}, err
	}

	result := SendResult{AcceptedAt: m.clock().UTC()}
	if wire, err := mail.ReadMessage(bytes.NewReader(data)); err == nil {
		result.MessageID = wire.Header.Get("Message-ID")
	}
	canContinue := func() bool { return out.Authorize == nil || out.Authorize(ctx) == nil }
	if !canContinue() {
		return result, nil
	}
	m.learn(user, append(append(append([]Address{}, out.To...), out.Cc...), out.Bcc...))
	var marked []MailRef
	// tidy removes the draft and marks the mails answered and forwarded, as
	// far as they lie in the mailbox box.
	tidy := func(c *imapclient.Client, s *session, box string) {
		here := func(ref *MailRef) bool { return ref != nil && cmp.Or(ref.Account, id) == box }
		note := func(ref *MailRef) {
			if ref != nil {
				marked = append(marked, MailRef{Account: box, Folder: ref.Folder, UID: ref.UID})
			}
		}
		if box == id && out.DraftUID != 0 {
			removeDraft(c, s, out.DraftUID)
		}
		if here(out.OldDraft) && out.OldDraft.UID != 0 {
			removeDraft(c, s, out.OldDraft.UID)
		}
		if here(out.Answers) || out.Answers == nil && box == id {
			note(m.markAnswered(c, s, out))
		}
		if here(out.Forwards) {
			note(markForwarded(c, s, out.Forwards))
		}
	}
	// The copy and the draft after the mail went out: their failure does
	// not make the mail unsent.
	err = m.withIMAP(context.WithoutCancel(ctx), user, id, commandTimeout, func(c *imapclient.Client, s *session) error {
		if !canContinue() {
			return nil
		}
		if c.Caps().Has("X-GM-EXT-1") {
			result.SentCopy = true // traditional T-Mail filing status
			result.ProviderFilesSent = true
		} else if sent, err := folderOf(c, RoleSent, "Sent", true); err == nil {
			if !canContinue() {
				return nil
			}
			if _, err := appendMail(c, sent, data, []imap.Flag{imap.FlagSeen}); err == nil {
				result.SentCopy = true
			} else {
				slog.Warn("T-Mail: copy of a sent mail not kept", "account", user, "code", Code(err))
			}
		}
		if !canContinue() {
			return nil
		}
		tidy(c, s, id)
		return nil
	})
	if err != nil {
		slog.Warn("T-Mail: sent mail not filed", "account", user, "code", Code(err))
	}
	// One mailbox after the other, never one inside the other: each holds
	// its connection.
	for _, box := range others {
		if !canContinue() {
			break
		}
		m.tidyOther(ctx, user, box, func(c *imapclient.Client, s *session) { tidy(c, s, box) })
	}
	for _, ref := range marked {
		m.events.publish(user, Event{Type: "flags", Data: map[string]any{"account": ref.Account, "folder": ref.Folder, "uids": []uint32{ref.UID}}})
	}
	return result, nil
}

// markAnswered sets "answered" on the mail an answer answers: the one
// named, else the mail of In-Reply-To in the INBOX. It reports the mail.
func (m *Manager) markAnswered(c *imapclient.Client, s *session, out Outgoing) *MailRef {
	ref := out.Answers
	if ref == nil || ref.UID == 0 || ref.Folder == "" {
		ids := msgIDs(out.InReplyTo, 1)
		if len(ids) == 0 {
			return nil
		}
		if _, err := selectFolder(c, s, "INBOX"); err != nil {
			return nil
		}
		found, err := uidSearch(c, &imap.SearchCriteria{Header: []imap.SearchCriteriaHeaderField{{Key: "Message-ID", Value: "<" + ids[0] + ">"}}}, false)
		if err != nil {
			return nil
		}
		uids := uidsDesc(found.All, 0, 1)
		if len(uids) == 0 {
			return nil
		}
		ref = &MailRef{Folder: "INBOX", UID: uids[0]}
	}
	if _, err := selectFolder(c, s, ref.Folder); err != nil {
		return nil
	}
	if err := c.Store(uidSet(ref.UID), &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagAnswered}}, nil).Close(); err != nil {
		slog.Warn("T-Mail: answered mail not marked", "code", Code(err))
		return nil
	}
	return ref
}

// markForwarded sets $Forwarded on the mail a forward forwards. A server
// that keeps no keywords refuses it: that is logged, the mail stays sent.
func markForwarded(c *imapclient.Client, s *session, ref *MailRef) *MailRef {
	if ref == nil || ref.UID == 0 || ref.Folder == "" {
		return nil
	}
	if _, err := selectFolder(c, s, ref.Folder); err != nil {
		return nil
	}
	if err := c.Store(uidSet(ref.UID), &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{flagForwarded}}, nil).Close(); err != nil {
		slog.Warn("T-Mail: forwarded mail not marked", "code", Code(err))
		return nil
	}
	return ref
}

// SaveDraft keeps a mail in the drafts folder and removes the draft it
// replaces; it returns the UID of the new draft (0 if the server does not
// tell it) and its attachments, whose parts a later save can take along
// (attachFrom) instead of sending the files again.
func (m *Manager) SaveDraft(ctx context.Context, user, id string, out Outgoing) (uint32, []Attachment, error) {
	mb, err := m.mailbox(user, id)
	if err != nil {
		return 0, nil, err
	}
	if _, err := m.otherMailboxes(user, id, out); err != nil {
		return 0, nil, err
	}
	data, _, err := m.compose(user, mb, out, true)
	if err != nil {
		return 0, nil, err
	}
	var uid uint32
	attachments := []Attachment{}
	err = m.withIMAP(ctx, user, id, commandTimeout, func(c *imapclient.Client, s *session) error {
		drafts, err := folderOf(c, RoleDrafts, "Drafts", true)
		if err != nil {
			return err
		}
		if uid, err = appendMail(c, drafts, data, []imap.Flag{imap.FlagSeen, imap.FlagDraft}); err != nil {
			return err
		}
		if out.DraftUID != 0 && out.DraftUID != uid {
			removeDraft(c, s, out.DraftUID)
		}
		if uid != 0 {
			if _, err := selectFolder(c, s, drafts); err == nil {
				if b, err := fetchStructure(c, s.budget, uid, &imap.FetchOptions{BodyStructure: &imap.FetchItemBodyStructure{Extended: true}}); err == nil {
					attachments = walkStructure(b.BodyStructure).attachmentList()
				}
			}
		}
		return nil
	})
	// The old draft in another mailbox goes once the new one is kept and
	// can be named: until then the page still takes the attachments of it.
	if old := out.OldDraft; err == nil && uid != 0 && old != nil && old.UID != 0 {
		m.tidyOther(ctx, user, cmp.Or(old.Account, id), func(c *imapclient.Client, s *session) { removeDraft(c, s, old.UID) })
	}
	return uid, attachments, err
}

// PartAttachment describes one part of a mail (its size before a save).
func (m *Manager) PartAttachment(ctx context.Context, user, id, folder string, uid uint32, part string) (Attachment, error) {
	if _, ok := parsePart(part); !ok {
		return Attachment{}, ErrInvalid
	}
	var out Attachment
	err := m.withIMAP(ctx, user, id, commandTimeout, func(c *imapclient.Client, s *session) error {
		info, err := partOf(c, s, folder, uid, part)
		out = info.attachment()
		return err
	})
	return out, err
}

// DraftsFolder is the path of the drafts folder of a mailbox.
func (m *Manager) DraftsFolder(ctx context.Context, user, id string) (string, error) {
	var path string
	err := m.withIMAP(ctx, user, id, commandTimeout, func(c *imapclient.Client, _ *session) error {
		var err error
		path, err = folderOf(c, RoleDrafts, "Drafts", false)
		return err
	})
	return path, err
}

// Attachments lists the attachments of a mail (not its embedded pictures).
func (m *Manager) Attachments(ctx context.Context, user, id, folder string, uid uint32) ([]Attachment, error) {
	var out []Attachment
	err := m.withIMAP(ctx, user, id, commandTimeout, func(c *imapclient.Client, s *session) error {
		if _, err := selectFolder(c, s, folder); err != nil {
			return err
		}
		b, err := fetchStructure(c, s.budget, uid, &imap.FetchOptions{BodyStructure: &imap.FetchItemBodyStructure{Extended: true}})
		if err != nil {
			return err
		}
		for _, a := range walkStructure(b.BodyStructure).attachmentList() {
			if !a.Inline {
				out = append(out, a)
			}
		}
		return nil
	})
	return out, err
}

func appendMail(c *imapclient.Client, folder string, data []byte, flags []imap.Flag) (uint32, error) {
	cmd := c.Append(folder, int64(len(data)), &imap.AppendOptions{Flags: flags})
	if _, err := cmd.Write(data); err != nil {
		_ = cmd.Close() // the write error is what counts
		return 0, err
	}
	if err := cmd.Close(); err != nil {
		return 0, err
	}
	res, err := cmd.Wait()
	if err != nil {
		return 0, err
	}
	return uint32(res.UID), nil
}

// removeDraft deletes an old draft for good (it was replaced).
func removeDraft(c *imapclient.Client, s *session, uid uint32) {
	drafts, err := folderOf(c, RoleDrafts, "Drafts", false)
	if err != nil {
		return
	}
	if _, err := selectFolder(c, s, drafts); err != nil {
		return
	}
	if err := expunge(c, []uint32{uid}); err != nil {
		slog.Warn("T-Mail: old draft not removed", "code", Code(err))
	}
}
