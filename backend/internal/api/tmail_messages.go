package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"path"
	"slices"
	"strconv"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/files"
	"github.com/ra5on/TitanOS/backend/internal/tmail"
)

// The folders and mails of a mailbox, attachments and sending (T-Mail,
// docs/TMAIL.md "API").

func (a tmailArea) handleFolders(w http.ResponseWriter, r *http.Request) {
	list, err := a.mail.Folders(r.Context(), currentUser(r).Name, r.PathValue("id"))
	if err != nil {
		a.mailError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a tmailArea) handleFolderCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := a.mail.CreateFolder(r.Context(), currentUser(r).Name, r.PathValue("id"), req.Path); err != nil {
		a.mailError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a tmailArea) handleFolderRename(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
		To   string `json:"to"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := a.mail.RenameFolder(r.Context(), currentUser(r).Name, r.PathValue("id"), req.Path, req.To); err != nil {
		a.mailError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a tmailArea) handleFolderDelete(w http.ResponseWriter, r *http.Request) {
	if err := a.mail.DeleteFolder(r.Context(), currentUser(r).Name, r.PathValue("id"), r.URL.Query().Get("path")); err != nil {
		a.mailError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// queryUID reads a UID parameter; 0 if it is missing or not a number.
func queryUID(r *http.Request, name string) uint32 {
	n, err := strconv.ParseUint(r.URL.Query().Get(name), 10, 32)
	if err != nil {
		return 0
	}
	return uint32(n)
}

func queryBool(r *http.Request, name string) bool {
	v := r.URL.Query().Get(name)
	return v == "1" || v == "true"
}

// listQuery reads the query of a list or search; false (answered with
// mail_invalid) for a day that is no YYYY-MM-DD.
func listQuery(w http.ResponseWriter, r *http.Request) (tmail.ListQuery, bool) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	out := tmail.ListQuery{Folder: q.Get("folder"), Before: queryUID(r, "before"), Limit: limit, Q: q.Get("q"),
		Unread: queryBool(r, "unread"), Flagged: queryBool(r, "flagged"), From: q.Get("from"), Attachment: queryBool(r, "attachment")}
	for name, day := range map[string]*time.Time{"since": &out.Since, "until": &out.Until} {
		v := q.Get(name)
		if v == "" {
			continue
		}
		t, err := time.Parse(time.DateOnly, v)
		if err != nil || t.Year() < 1970 || t.Year() > 9999 {
			writeError(w, http.StatusBadRequest, "mail_invalid", name+" is not a day (YYYY-MM-DD)")
			return out, false
		}
		*day = t
	}
	return out, true
}

func (a tmailArea) handleMessages(w http.ResponseWriter, r *http.Request) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	// 1.74: cached=1 answers at once from the list kept in RAM (no IMAP);
	// 204 when nothing is kept. The web UI shows it, then asks again.
	if queryBool(r, "cached") {
		page, ok := a.mail.CachedList(currentUser(r).Name, r.PathValue("id"), q.Folder, q.Limit)
		if !ok || q.Before != 0 || !q.Plain() {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, page)
		return
	}
	page, err := a.mail.List(r.Context(), currentUser(r).Name, r.PathValue("id"), q)
	if err != nil {
		a.mailError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// handleSearch searches all folders of a mailbox (1.12).
func (a tmailArea) handleSearch(w http.ResponseWriter, r *http.Request) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	res, err := a.mail.Search(r.Context(), currentUser(r).Name, r.PathValue("id"), q)
	if err != nil {
		a.mailError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a tmailArea) handleMessage(w http.ResponseWriter, r *http.Request) {
	uid := queryUID(r, "uid")
	if uid == 0 {
		writeError(w, http.StatusBadRequest, "mail_invalid", "uid is required")
		return
	}
	msg, err := a.mail.Read(r.Context(), currentUser(r).Name, r.PathValue("id"), r.URL.Query().Get("folder"), uid, queryBool(r, "images"))
	if err != nil {
		a.mailError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, msg)
}

// partWriter sets the headers of a download at its first byte, so that an
// error before it is still answered as JSON.
type partWriter struct {
	w       http.ResponseWriter
	headers func(h http.Header)
	started bool
	// kind names the limit of the writes (partWriteLimit), counted from
	// the first byte.
	kind string
}

func (p *partWriter) start() {
	if !p.started {
		p.started = true
		writeLimit(p.w, p.kind)
		p.headers(p.w.Header())
		p.w.WriteHeader(http.StatusOK)
	}
}

func (p *partWriter) Write(b []byte) (int, error) {
	p.start()
	return p.w.Write(b)
}

// handlePart hands out an attachment: always as a download, never shown
// by the browser under the address of TitanOS (not HTML, SVG or PDF
// either).
// RAM that the heavy requests hold (Begin, More), after their real size:
// a saved part lies whole in memory once, a mail to send with its
// attachments about three times (body, files, encoded mail). Downloads
// stream and reserve nothing; a text-only mail or draft needs no room.
const (
	heavySend   = 3*tmail.MaxAttachments + (8 << 20)
	heavyFactor = 3
)

// heavy admits a heavy request or answers 503 mail_busy at once.
func (a tmailArea) heavy(w http.ResponseWriter, r *http.Request, bytes int64) (func(), bool) {
	release, err := a.mail.Begin(r.Context(), currentUser(r).Name, bytes)
	if err != nil {
		writeMailError(w, err)
		return nil, false
	}
	return release, true
}

// partWriteLimit bounds the writes of a download to the browser (tests
// shorten it): a browser that stops reading would otherwise hold the
// download's turn and its mailbox's connection until TCP gives up, since
// titand's server has no write timeout.
var partWriteLimit = map[string]time.Duration{"part": tmail.PartTimeout, "cid": tmail.PictureTimeout}

// writeLimit sets the deadline of a download's writes; a writer that
// cannot have one (none in titand) is left as it is.
func writeLimit(w http.ResponseWriter, kind string) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(partWriteLimit[kind])) // see partWriteLimit
}

func (a tmailArea) handlePart(w http.ResponseWriter, r *http.Request) {
	ctx, stop := a.holding(r)
	defer stop()
	q := r.URL.Query()
	pw := &partWriter{w: w, kind: "part"}
	err := a.mail.Part(ctx, currentUser(r).Name, r.PathValue("id"), q.Get("folder"), queryUID(r, "uid"), q.Get("part"),
		func(info tmail.PartInfo) io.Writer {
			pw.headers = func(h http.Header) {
				h.Set("Content-Type", "application/octet-stream")
				h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": info.Name}))
				h.Set("X-Content-Type-Options", "nosniff")
				h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
				h.Set("Cache-Control", "no-store")
			}
			return pw
		})
	a.finishPart(w, r, pw, err)
}

func (a tmailArea) finishPart(w http.ResponseWriter, r *http.Request, pw *partWriter, err error) {
	switch {
	case err == nil:
		pw.start() // an empty part
	case !pw.started:
		a.mailError(w, r, err)
	}
}

// handleCID hands out a picture embedded in a mail (cid:): only PNG, JPEG,
// GIF and WebP, inline, without scripts.
func (a tmailArea) handleCID(w http.ResponseWriter, r *http.Request) {
	ctx, stop := a.holding(r)
	defer stop()
	q := r.URL.Query()
	pw := &partWriter{w: w, kind: "cid"}
	err := a.mail.CID(ctx, currentUser(r).Name, r.PathValue("id"), q.Get("folder"), queryUID(r, "uid"), q.Get("cid"),
		func(info tmail.PartInfo) io.Writer {
			pw.headers = func(h http.Header) {
				h.Set("Content-Type", info.Type)
				h.Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": info.Name}))
				h.Set("X-Content-Type-Options", "nosniff")
				h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
				h.Set("Cache-Control", "private, no-store")
			}
			return pw
		})
	a.finishPart(w, r, pw, err)
}

// holding is the context of a download: it ends with the login (logout,
// lock screen, locked account) and with the grant of T-Mail.
func (a tmailArea) holding(r *http.Request) (context.Context, func()) {
	user := currentUser(r)
	ctx, cancel := a.whileLoginHolds(r, user)
	go func() {
		tick := time.NewTicker(3 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if !a.mail.Allowed(user.Name) {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, cancel
}

// maxSaveBytes bounds an attachment saved to the NAS: it passes through
// RAM.
const maxSaveBytes = 64 << 20

// rootOf finds a root of the files of the account behind a request; the
// same answer for "missing" and "not yours".
func (a tmailArea) rootOf(w http.ResponseWriter, r *http.Request, id string) (files.Root, bool) {
	for _, root := range a.roots(r) {
		if root.ID == id {
			return root, true
		}
	}
	writeError(w, http.StatusNotFound, "file_not_found", "no such share")
	return files.Root{}, false
}

// handlePartSave saves an attachment into the files of the NAS with the
// rights of the account: {folder, uid, part, root, path}. The file must
// not exist yet.
func (a tmailArea) handlePartSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Folder string `json:"folder"`
		UID    uint32 `json:"uid"`
		Part   string `json:"part"`
		Root   string `json:"root"`
		Path   string `json:"path"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	root, ok := a.rootOf(w, r, req.Root)
	if !ok {
		return
	}
	user := currentUser(r)
	att, err := a.mail.PartAttachment(r.Context(), user.Name, r.PathValue("id"), req.Folder, req.UID, req.Part)
	if err != nil {
		a.mailError(w, r, err)
		return
	}
	if att.Size > maxSaveBytes {
		writeMailError(w, tmail.ErrTooLarge)
		return
	}
	// The part may not be larger than reserved, whatever the server sends
	// now (it may answer differently than for the size).
	limit := min(int64(maxSaveBytes), att.Size+(64<<10))
	release, ok := a.heavy(w, r, limit+(1<<20))
	if !ok {
		return
	}
	defer release()
	data, _, err := a.mail.PartBytes(r.Context(), user.Name, r.PathValue("id"), req.Folder, req.UID, req.Part, limit)
	if err != nil {
		a.mailError(w, r, err)
		return
	}
	noteTarget(r, filePlace(req.Root, req.Path))
	result, err := a.files.WriteContent(root, req.Path, bytes.NewReader(data), int64(len(data)), user.UID, files.Expectation{None: true})
	if err != nil {
		writeFileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type mailUIDs struct {
	Folder string   `json:"folder"`
	UIDs   []uint32 `json:"uids"`
}

func (a tmailArea) handleFlags(w http.ResponseWriter, r *http.Request) {
	var req struct {
		mailUIDs
		Add    []string `json:"add"`
		Remove []string `json:"remove"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := a.mail.SetFlags(r.Context(), currentUser(r).Name, r.PathValue("id"), req.Folder, req.UIDs, req.Add, req.Remove); err != nil {
		a.mailError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a tmailArea) handleMove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		mailUIDs
		To string `json:"to"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := a.mail.Move(r.Context(), currentUser(r).Name, r.PathValue("id"), req.Folder, req.UIDs, req.To); err != nil {
		a.mailError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleArchive moves mails into the archive (1.12).
func (a tmailArea) handleArchive(w http.ResponseWriter, r *http.Request) {
	var req mailUIDs
	if !readJSON(w, r, &req) {
		return
	}
	to, err := a.mail.Archive(r.Context(), currentUser(r).Name, r.PathValue("id"), req.Folder, req.UIDs)
	if err != nil {
		a.mailError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"to": to})
}

func (a tmailArea) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req mailUIDs
	if !readJSON(w, r, &req) {
		return
	}
	if err := a.mail.Delete(r.Context(), currentUser(r).Name, r.PathValue("id"), req.Folder, req.UIDs); err != nil {
		a.mailError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// recipients take "Name <addr>", "addr" or {name, addr}.
type recipients []tmail.Address

func (rs *recipients) UnmarshalJSON(data []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	for _, item := range raw {
		var text string
		if json.Unmarshal(item, &text) == nil {
			a, err := parseRecipient(text)
			if err != nil {
				return err
			}
			*rs = append(*rs, a)
			continue
		}
		var a tmail.Address
		if err := json.Unmarshal(item, &a); err != nil {
			return err
		}
		*rs = append(*rs, a)
	}
	return nil
}

func parseRecipient(text string) (tmail.Address, error) {
	a, err := mail.ParseAddress(text)
	if err != nil {
		return tmail.Address{}, err
	}
	return tmail.Address{Name: a.Name, Addr: a.Address}, nil
}

func extOf(name string) string { return path.Ext(name) }

// sendMeta is the part "meta" of POST …/send and …/draft.
type sendMeta struct {
	To         recipients `json:"to"`
	Cc         recipients `json:"cc"`
	Bcc        recipients `json:"bcc"`
	Subject    string     `json:"subject"`
	Text       string     `json:"text"`
	InReplyTo  string     `json:"inReplyTo"`
	References string     `json:"references"`
	Signature  string     `json:"signature"`
	DraftUID   uint32     `json:"draftUid"`
	// OldDraft is the draft instead of DraftUID when it lies in another
	// mailbox of the account: {account, uid} (2.07, the sender was changed).
	OldDraft *tmail.MailRef `json:"oldDraft"`
	// Answers is the mail this one answers (marked "answered").
	Answers *tmail.MailRef `json:"answers"`
	// Forwards is the mail this one forwards (marked $Forwarded, 1.12).
	Forwards *tmail.MailRef `json:"forwards"`
	// AttachFrom takes parts of a mail along (forwarding, a draft opened
	// again). Without uid it is the draft draftUid or oldDraft, its folder
	// found by T-Mail; parts ["*"] (or none, for the draft) are all
	// attachments. Account is the mailbox of the mail, "" the one written
	// from.
	AttachFrom *struct {
		Account string   `json:"account"`
		Folder  string   `json:"folder"`
		UID     uint32   `json:"uid"`
		Parts   []string `json:"parts"`
	} `json:"attachFrom"`
}

// nasFile names a file of the NAS by root and path (GET /files/roots).
type nasFile struct {
	Root string `json:"root"`
	Path string `json:"path"`
}

// handleSend sends a mail (draft=false) or keeps it as a draft: multipart
// with "meta" (JSON), files as "file" and "nasFiles" (JSON list of {root,
// path}, read with the account's rights).
func (a tmailArea) handleSend(draft bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := currentUser(r)
		id := r.PathValue("id")
		var defers []func()
		// The upload as sent; files of the NAS and parts of mails reserve
		// their own room below.
		size := int64(heavySend)
		if r.ContentLength >= 0 {
			size = min(size, heavyFactor*r.ContentLength)
		}
		release, ok := a.heavy(w, r, size)
		if !ok {
			return
		}
		defer release()
		more := func(bytes int64) bool {
			extra, err := a.mail.More(r.Context(), heavyFactor*bytes)
			if err != nil {
				writeMailError(w, err)
				return false
			}
			defers = append(defers, extra)
			return true
		}
		defer func() {
			for _, f := range defers {
				f()
			}
		}()
		r.Body = http.MaxBytesReader(w, r.Body, tmail.MaxAttachments+(4<<20))
		mr, err := r.MultipartReader()
		if err != nil {
			writeError(w, http.StatusBadRequest, "mail_invalid", "a multipart body with meta is required")
			return
		}
		var meta *sendMeta
		var attached []tmail.File
		var nas []nasFile
		left := int64(tmail.MaxAttachments)
		tooLarge := func() { writeMailError(w, tmail.ErrTooLarge) }
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				var maxErr *http.MaxBytesError
				if errors.As(err, &maxErr) {
					tooLarge()
					return
				}
				writeError(w, http.StatusBadRequest, "mail_invalid", "the multipart body could not be read")
				return
			}
			switch part.FormName() {
			case "meta":
				meta = &sendMeta{}
				if err := json.NewDecoder(io.LimitReader(part, 8<<20)).Decode(meta); err != nil {
					writeError(w, http.StatusBadRequest, "mail_invalid", "meta: "+err.Error())
					return
				}
			case "nasFiles":
				if err := json.NewDecoder(io.LimitReader(part, 64<<10)).Decode(&nas); err != nil || len(nas) > 100 {
					writeError(w, http.StatusBadRequest, "mail_invalid", "nasFiles")
					return
				}
			case "file":
				data, err := io.ReadAll(io.LimitReader(part, left+1))
				if err != nil {
					var maxErr *http.MaxBytesError
					if errors.As(err, &maxErr) {
						tooLarge()
						return
					}
					writeError(w, http.StatusBadRequest, "mail_invalid", "file")
					return
				}
				if int64(len(data)) > left {
					tooLarge()
					return
				}
				left -= int64(len(data))
				attached = append(attached, tmail.File{Name: part.FileName(), Type: part.Header.Get("Content-Type"), Data: data})
			}
		}
		if meta == nil {
			writeError(w, http.StatusBadRequest, "mail_invalid", "meta is required")
			return
		}
		for _, f := range nas {
			root, ok := a.rootOf(w, r, f.Root)
			if !ok {
				return
			}
			file, info, err := a.files.Open(root, f.Path)
			if err != nil {
				writeFileError(w, err)
				return
			}
			if info.Mode().IsRegular() && info.Size() <= left && !more(info.Size()) {
				file.Close()
				return
			}
			if !info.Mode().IsRegular() || info.Size() > left {
				file.Close()
				if info.Mode().IsRegular() {
					tooLarge()
				} else {
					writeError(w, http.StatusBadRequest, "mail_invalid", "only files can be attached")
				}
				return
			}
			data, err := io.ReadAll(io.LimitReader(file, left+1))
			file.Close()
			if err != nil || int64(len(data)) > left {
				tooLarge()
				return
			}
			left -= int64(len(data))
			attached = append(attached, tmail.File{Name: info.Name(), Type: mime.TypeByExtension(extOf(info.Name())), Data: data})
		}
		if from := meta.AttachFrom; from != nil {
			source := cmp.Or(from.Account, id)
			replaced := tmail.MailRef{Account: id, UID: meta.DraftUID}
			if meta.DraftUID == 0 && meta.OldDraft != nil {
				replaced = *meta.OldDraft
			}
			if from.UID == 0 && replaced.UID != 0 {
				// The parts of the draft this save replaces: uploads are
				// not sent again with every save.
				source = cmp.Or(replaced.Account, id)
				drafts, err := a.mail.DraftsFolder(r.Context(), user.Name, source)
				if err != nil {
					a.mailError(w, r, err)
					return
				}
				from.Folder, from.UID = drafts, replaced.UID
				if len(from.Parts) == 0 {
					from.Parts = []string{"*"}
				}
			}
			list, err := a.mail.Attachments(r.Context(), user.Name, source, from.Folder, from.UID)
			if err != nil {
				a.mailError(w, r, err)
				return
			}
			if slices.Contains(from.Parts, "*") {
				from.Parts = nil
				for _, att := range list {
					from.Parts = append(from.Parts, att.Part)
				}
			}
			// The limit counts the parts after "*" is unfolded.
			if len(from.Parts) > 100 {
				writeError(w, http.StatusBadRequest, "mail_invalid", "too many parts")
				return
			}
			// Room for what the structure claims (never more than is
			// left), then for what really comes beyond it: the server's
			// word is no measure (security review of 1.05).
			var expected int64
			for _, att := range list {
				if slices.Contains(from.Parts, att.Part) {
					expected += att.Size
				}
			}
			covered := min(expected, left) + (1 << 20)
			if !more(covered) {
				return
			}
			var real int64
			for _, part := range from.Parts {
				data, info, err := a.mail.PartBytes(r.Context(), user.Name, source, from.Folder, from.UID, part, left)
				if err != nil {
					a.mailError(w, r, err)
					return
				}
				left -= int64(len(data))
				real += int64(cap(data))
				if real > covered {
					if !more(real - covered) {
						return
					}
					covered = real
				}
				attached = append(attached, tmail.File{Name: info.Name, Type: info.Type, Data: data})
			}
		}
		out := tmail.Outgoing{To: meta.To, Cc: meta.Cc, Bcc: meta.Bcc, Subject: meta.Subject, Text: meta.Text, InReplyTo: meta.InReplyTo,
			References: meta.References, Signature: meta.Signature, DraftUID: meta.DraftUID, OldDraft: meta.OldDraft, Files: attached, Answers: meta.Answers, Forwards: meta.Forwards}
		if draft {
			uid, list, err := a.mail.SaveDraft(r.Context(), user.Name, id, out)
			if err != nil {
				a.mailError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"uid": uid, "attachments": list})
			return
		}
		res, err := a.mail.Send(r.Context(), user.Name, id, out)
		if err != nil {
			a.mailError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}
}
