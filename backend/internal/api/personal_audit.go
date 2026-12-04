package api

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

// 1.83 (AP K.1): the account-wide audit log of the Agent. Every decision
// about a tool – run by itself (auto), queued for the person, approved,
// rejected, expired, blocked, failed – and the events of the emergency
// stop, of a day limit and of a suspected prompt injection get one line in
// <konto>/audit.jsonl next to the account file on the Agent's volume.
//
// The lines form a SHA-256 hash chain: every line names the hash of the
// one before (prevHash) and its own (hash, over the line with an empty
// hash). A changed, deleted or inserted line breaks the chain; a small
// head file (audit.head.json, written with every flush) holds the last
// hash, so that also a deleted last line is seen. "Unveränderlich" means
// recognisable here, not secured: whoever has root on the NAS can write a
// new valid chain (and head) – there is no secret key.
//
// Writing is buffered in RAM and never part of the account file's write:
// a flush appends the lines of all accounts once their oldest line is two
// seconds old (personalClaim, the worker's 1.2-second tick), when the log
// is read and when titand stops (ServePersonalBroker). A crash loses at
// most those few seconds. The file rotates after 5 MiB or 90 days into one
// archive file (audit.1.jsonl, replacing the older archive); the first line
// of the new file names the last hash of the archive, so the chain goes
// on across the rotation. Nothing is written without a decision: no cycle
// of its own, nothing on /config or the stick.
const (
	personalAuditFile       = "audit.jsonl"
	personalAuditArchive    = "audit.1.jsonl"
	personalAuditHeadFile   = "audit.head.json"
	personalAuditRotateSize = 5 << 20
	personalAuditRotateAge  = 90 * 24 * time.Hour
	personalAuditSummaryMax = 200
	personalAuditDelay      = 2 * time.Second
	personalAuditBufferMax  = 5000             // lines in RAM per account (volume missing)
	personalAuditReadMax    = 8 << 20          // one file read for the log or the check
	personalAuditPageMax    = 1000             // entries of one page
	personalAuditPageSize   = 200              // default page
	personalAuditExportMax  = 20000            // entries of one export
	personalAuditLineMax    = 4 << 10          // one line, bounded by its fields
	personalAuditArgsKeep   = 128 << 10        // args hashed at most (larger: hash of the start)
	personalAuditTimeLayout = time.RFC3339Nano // what the hash covers
)

// Decisions (the enum of the specification) and events (what is no
// decision about one call).
const (
	personalAuditAuto     = "auto"
	personalAuditQueued   = "queued"
	personalAuditApproved = "approved"
	personalAuditRejected = "rejected"
	personalAuditExpired  = "expired"
	personalAuditBlocked  = "blocked"
	personalAuditError    = "error"

	personalAuditEventInjection = "injection_suspected"
	personalAuditEventKill      = "kill"
	personalAuditEventResume    = "resume"
	personalAuditEventLimit     = "limit"
	personalAuditEventLost      = "lost"
)

var personalAuditDecisions = []string{personalAuditAuto, personalAuditQueued, personalAuditApproved, personalAuditRejected,
	personalAuditExpired, personalAuditBlocked, personalAuditError}
var personalAuditEvents = []string{personalAuditEventInjection, personalAuditEventKill, personalAuditEventResume, personalAuditEventLimit, personalAuditEventLost}

// personalAuditLine is one line of the log. Hash is the last field: the
// hash covers the line as written with an empty hash.
type personalAuditLine struct {
	T        time.Time `json:"t"`
	Run      string    `json:"run,omitempty"`
	Task     string    `json:"task,omitempty"`
	Trigger  string    `json:"trigger,omitempty"`
	Tool     string    `json:"tool,omitempty"`
	Class    string    `json:"class,omitempty"`
	Decision string    `json:"decision,omitempty"`
	Event    string    `json:"event,omitempty"`
	Foreign  []string  `json:"foreign,omitempty"`
	ArgsHash string    `json:"argsHash,omitempty"`
	Summary  string    `json:"summary,omitempty"`
	PrevHash string    `json:"prevHash"`
	Hash     string    `json:"hash"`
}

// personalAuditHead is the head file of an account's log.
type personalAuditHead struct {
	Last        string    `json:"last"`                  // hash of the last line written
	Lines       int       `json:"lines"`                 // lines of the current file
	Size        int64     `json:"size"`                  // bytes of the current file
	First       time.Time `json:"first,omitzero"`        // time of its first line
	ArchiveLast string    `json:"archiveLast,omitempty"` // last hash of the archive
	Rotated     time.Time `json:"rotated,omitzero"`
}

// personalAuditState is the buffer of lines not written yet (RAM).
type personalAuditState struct {
	mu      sync.Mutex
	pending map[string][]personalAuditLine // account key → lines
	oldest  time.Time
	lost    map[string]int
}

// personalAuditArgsHash is the SHA-256 of the arguments of a call: the log
// proves which call it was without keeping its values (they may be a mail
// text or a secret).
func personalAuditArgsHash(args []byte) string {
	if len(args) == 0 {
		return ""
	}
	if len(args) > personalAuditArgsKeep {
		args = args[:personalAuditArgsKeep]
	}
	sum := sha256.Sum256(args)
	return hex.EncodeToString(sum[:])
}

// personalAuditSummaryOf is a summary for the log: one line, through the
// secret filter of the journals, at most 200 characters.
func personalAuditSummaryOf(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	return personalLimitText(personalRunScrub(text), personalAuditSummaryMax)
}

// personalAuditAdd keeps a line for the account; it is written with the
// next flush. Safe inside account transactions (own lock, no I/O).
func (s *Server) personalAuditAdd(u auth.User, l personalAuditLine) {
	s.personalAuditAddKey(personalKey(u), l)
}

func (s *Server) personalAuditAddKey(key string, l personalAuditLine) {
	if l.T.IsZero() {
		l.T = s.personalNow()
	}
	l.T = l.T.UTC().Truncate(time.Millisecond)
	l.Summary = personalAuditSummaryOf(l.Summary)
	l.PrevHash, l.Hash = "", ""
	if len(l.Foreign) > 0 {
		l.Foreign = slices.Clone(l.Foreign)
		slices.Sort(l.Foreign)
	}
	st := &s.personal.audit
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.pending == nil {
		st.pending = map[string][]personalAuditLine{}
	}
	if len(st.pending) == 0 {
		st.oldest = time.Now()
	}
	lines := st.pending[key]
	if len(lines) >= personalAuditBufferMax {
		// The volume is missing for long: the oldest lines go, counted, and
		// the next flush says how many (event "lost").
		lines = lines[1:]
		if st.lost == nil {
			st.lost = map[string]int{}
		}
		st.lost[key]++
	}
	st.pending[key] = append(lines, l)
}

// personalAuditFlush writes the buffered lines; without force only once
// the oldest is personalAuditDelay old. It writes nothing when nothing is
// buffered. On a storage error the lines stay for the next try.
func (s *Server) personalAuditFlush(force bool) error {
	st := &s.personal.audit
	st.mu.Lock()
	if len(st.pending) == 0 || !force && time.Since(st.oldest) < personalAuditDelay {
		st.mu.Unlock()
		return nil
	}
	batch, lost := st.pending, st.lost
	st.pending, st.lost = nil, nil
	st.mu.Unlock()
	now := s.personalNow()
	for key, n := range lost {
		batch[key] = append([]personalAuditLine{{T: now.UTC().Truncate(time.Millisecond), Event: personalAuditEventLost,
			Summary: strconv.Itoa(n) + " Einträge verloren (Speicher fehlte) / entries lost (storage missing)"}}, batch[key]...)
	}
	written := map[string]bool{}
	err := s.personalVolume(func(root *os.Root) error {
		keys := make([]string, 0, len(batch))
		for key := range batch {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			if err := personalAuditWrite(root, key, batch[key], now); err != nil {
				return err
			}
			written[key] = true
		}
		return nil
	})
	if err != nil {
		// Keep what was not written, before what came since.
		st.mu.Lock()
		if st.pending == nil {
			st.pending = map[string][]personalAuditLine{}
		}
		for key, lines := range batch {
			if !written[key] {
				st.pending[key] = append(lines, st.pending[key]...)
			}
		}
		st.oldest = time.Now()
		st.mu.Unlock()
	}
	return err
}

func personalAuditPath(key, name string) string { return key + "/" + name }

// personalAuditReadHead reads the head file; missing (first write, or an
// older crash before it existed) it is made from the files themselves.
func personalAuditReadHead(root *os.Root, key string) (personalAuditHead, error) {
	var h personalAuditHead
	err := volumedata.ReadJSON(root, personalAuditPath(key, personalAuditHeadFile), &h, 64<<10)
	if err == nil {
		return h, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return h, err
	}
	h = personalAuditHead{}
	if lines, _, _, err := personalAuditReadLines(root, personalAuditPath(key, personalAuditArchive)); err == nil && len(lines) > 0 {
		h.ArchiveLast = lines[len(lines)-1].line.Hash
		h.Last = h.ArchiveLast
	}
	lines, size, _, err := personalAuditReadLines(root, personalAuditPath(key, personalAuditFile))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return h, err
	case len(lines) > 0:
		h.Last, h.Lines, h.Size, h.First = lines[len(lines)-1].line.Hash, len(lines), size, lines[0].line.T
	}
	return h, nil
}

// personalAuditWrite appends lines to the account's log: rotate when due,
// chain, append with fsync, then the head file.
func personalAuditWrite(root *os.Root, key string, lines []personalAuditLine, now time.Time) error {
	if len(lines) == 0 {
		return nil
	}
	if err := root.MkdirAll(key, 0700); err != nil {
		return err
	}
	head, err := personalAuditReadHead(root, key)
	if err != nil {
		return err
	}
	if head.Lines > 0 && (head.Size >= personalAuditRotateSize || !head.First.IsZero() && now.Sub(head.First) >= personalAuditRotateAge) {
		// The archive replaces the older one; the chain goes on: the next
		// line names the last hash of the archive.
		if err := root.Rename(personalAuditPath(key, personalAuditFile), personalAuditPath(key, personalAuditArchive)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		head.ArchiveLast, head.Lines, head.Size, head.First, head.Rotated = head.Last, 0, 0, time.Time{}, now.UTC()
	}
	var buf bytes.Buffer
	for _, l := range lines {
		l.PrevHash = head.Last
		raw, err := personalAuditSeal(&l)
		if err != nil {
			return err
		}
		buf.Write(raw)
		buf.WriteByte('\n')
		head.Last = l.Hash
		head.Lines++
		if head.First.IsZero() {
			head.First = l.T
		}
	}
	f, err := root.OpenFile(personalAuditPath(key, personalAuditFile), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	head.Size += int64(buf.Len())
	return volumedata.WriteJSON(root, personalAuditPath(key, personalAuditHeadFile), head)
}

var personalAuditEmptyHash = []byte(`"hash":""}`)

// personalAuditSeal sets the hash of a line and returns its bytes.
func personalAuditSeal(l *personalAuditLine) ([]byte, error) {
	l.Hash = ""
	raw, err := json.Marshal(l)
	if err != nil || !bytes.HasSuffix(raw, personalAuditEmptyHash) {
		return nil, errors.New("audit line not sealable")
	}
	sum := sha256.Sum256(raw)
	l.Hash = hex.EncodeToString(sum[:])
	return append(raw[:len(raw)-len(personalAuditEmptyHash)], []byte(`"hash":"`+l.Hash+`"}`)...), nil
}

// personalAuditRead is one line as read, with whether its own hash fits.
type personalAuditRead struct {
	line   personalAuditLine
	sealed bool // the hash fits the bytes of the line
	ok     bool // the line could be read at all
}

// personalAuditReadLines reads a log file line by line. residue: the file
// does not end with a newline (a write cut by a crash).
func personalAuditReadLines(root *os.Root, name string) ([]personalAuditRead, int64, bool, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, 0, false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, personalAuditReadMax+1))
	if err != nil {
		return nil, 0, false, err
	}
	if len(data) > personalAuditReadMax {
		return nil, 0, false, errors.New("audit file too large")
	}
	residue := len(data) > 0 && data[len(data)-1] != '\n'
	var out []personalAuditRead
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		raw := sc.Bytes()
		if len(raw) == 0 {
			continue
		}
		out = append(out, personalAuditParse(raw))
	}
	if residue && len(out) > 0 {
		out = out[:len(out)-1] // the cut last line is no line of the chain
	}
	return out, int64(len(data)), residue, sc.Err()
}

// personalAuditParse reads one line and checks its own hash.
func personalAuditParse(raw []byte) personalAuditRead {
	var r personalAuditRead
	if json.Unmarshal(raw, &r.line) != nil {
		return r
	}
	r.ok = true
	suffix := []byte(`"hash":"` + r.line.Hash + `"}`)
	if len(r.line.Hash) != 64 || !bytes.HasSuffix(raw, suffix) {
		return r
	}
	blank := append(slices.Clone(raw[:len(raw)-len(suffix)]), personalAuditEmptyHash...)
	sum := sha256.Sum256(blank)
	r.sealed = hex.EncodeToString(sum[:]) == r.line.Hash
	return r
}

// personalAuditVerify is the result of the check of the chain.
type personalAuditVerify struct {
	// Status: ok, empty, warning (the newest lines are not confirmed by the
	// head file: a crash between the two writes, or lines appended later),
	// broken (a line changed, deleted or inserted).
	Status string `json:"status"`
	// Problem: changed, unreadable, missing_or_inserted, tail_missing,
	// unconfirmed_tail, archive_missing.
	Problem  string    `json:"problem,omitempty"`
	File     string    `json:"file,omitempty"` // current or archive
	Line     int       `json:"line,omitempty"` // 1-based line of the problem
	Lines    int       `json:"lines"`
	Archived int       `json:"archived"`
	Residue  bool      `json:"residue,omitempty"`
	First    time.Time `json:"first,omitzero"`
	Last     time.Time `json:"last,omitzero"`
	Checked  time.Time `json:"checked"`
}

// personalAuditCheck checks the chain of an account's log: archive, then
// the current file, then the head file.
func personalAuditCheck(root *os.Root, key string, now time.Time) personalAuditVerify {
	out := personalAuditVerify{Status: "ok", Checked: now.UTC()}
	var head personalAuditHead
	headErr := volumedata.ReadJSON(root, personalAuditPath(key, personalAuditHeadFile), &head, 64<<10)
	arch, _, archResidue, archErr := personalAuditReadLines(root, personalAuditPath(key, personalAuditArchive))
	cur, _, curResidue, curErr := personalAuditReadLines(root, personalAuditPath(key, personalAuditFile))
	if archErr != nil && !errors.Is(archErr, fs.ErrNotExist) || curErr != nil && !errors.Is(curErr, fs.ErrNotExist) {
		out.Status, out.Problem = "broken", "unreadable"
		return out
	}
	out.Residue = archResidue || curResidue
	out.Lines, out.Archived = len(cur), len(arch)
	if len(arch)+len(cur) == 0 {
		if headErr == nil && head.Last != "" {
			out.Status, out.Problem, out.File = "broken", "tail_missing", "current"
			return out
		}
		out.Status = "empty"
		return out
	}
	prev, anchored := "", false
	switch {
	case len(arch) > 0:
		// The first line of the archive names a line of the archive before
		// it, which is gone: it is the anchor of the chain.
	case headErr == nil && head.ArchiveLast != "":
		// No archive any more (removed by hand): the current file must still
		// name its last hash.
		prev, anchored = head.ArchiveLast, true
		out.Problem = "archive_missing"
	default:
		// Never rotated: the first line begins the chain.
		anchored = true
	}
	check := func(file string, lines []personalAuditRead) bool {
		for i, l := range lines {
			switch {
			case !l.ok:
				out.Status, out.Problem, out.File, out.Line = "broken", "unreadable", file, i+1
				return false
			case !l.sealed:
				out.Status, out.Problem, out.File, out.Line = "broken", "changed", file, i+1
				return false
			case anchored && l.line.PrevHash != prev:
				out.Status, out.Problem, out.File, out.Line = "broken", "missing_or_inserted", file, i+1
				return false
			}
			if out.First.IsZero() {
				out.First = l.line.T
			}
			out.Last = l.line.T
			prev, anchored = l.line.Hash, true
		}
		return true
	}
	if !check("archive", arch) || !check("current", cur) {
		return out
	}
	if headErr == nil && head.Last == prev && head.Lines != len(cur) {
		// The end fits, the number of lines does not: one was taken out at
		// the start of the file (or one put in).
		out.Status, out.Problem, out.File = "broken", "missing_or_inserted", "current"
		return out
	}
	if headErr != nil || head.Last == prev {
		if out.Problem == "archive_missing" {
			out.Status = "warning"
		}
		return out
	}
	// The head names a hash the file does not end with.
	for _, group := range [][]personalAuditRead{arch, cur} {
		for _, l := range group {
			if l.line.Hash == head.Last {
				out.Status, out.Problem, out.File = "warning", "unconfirmed_tail", "current"
				return out
			}
		}
	}
	out.Status, out.Problem, out.File = "broken", "tail_missing", "current"
	return out
}

// personalAuditFilter selects entries of the log (GET …/audit).
type personalAuditFilter struct {
	Task, Tool, Decision string
	From, To             time.Time
}

func (f personalAuditFilter) match(l personalAuditLine) bool {
	switch {
	case f.Task != "" && l.Task != f.Task:
		return false
	case f.Tool != "" && l.Tool != f.Tool:
		return false
	case f.Decision != "" && l.Decision != f.Decision && l.Event != f.Decision:
		return false
	case !f.From.IsZero() && l.T.Before(f.From):
		return false
	case !f.To.IsZero() && !l.T.Before(f.To):
		return false
	}
	return true
}

// personalAuditParseFilter reads the filter of a request; from and to are
// dates (YYYY-MM-DD, zone of the NAS; to includes its day) or RFC 3339.
func (s *Server) personalAuditParseFilter(r *http.Request) (personalAuditFilter, error) {
	q := r.URL.Query()
	f := personalAuditFilter{Task: strings.TrimSpace(q.Get("task")), Tool: strings.TrimSpace(q.Get("tool")), Decision: strings.TrimSpace(q.Get("decision"))}
	if len(f.Task) > 64 || len(f.Tool) > 64 {
		return f, errPersonalInvalid
	}
	if f.Decision != "" && !slices.Contains(personalAuditDecisions, f.Decision) && !slices.Contains(personalAuditEvents, f.Decision) {
		return f, errPersonalInvalid
	}
	zone := s.personalZone()
	at := func(v string, end bool) (time.Time, error) {
		if v == "" {
			return time.Time{}, nil
		}
		if d, err := time.ParseInLocation(time.DateOnly, v, zone); err == nil {
			if end {
				d = d.AddDate(0, 0, 1)
			}
			return d, nil
		}
		return time.Parse(time.RFC3339, v)
	}
	var err error
	if f.From, err = at(q.Get("from"), false); err != nil {
		return f, errPersonalInvalid
	}
	if f.To, err = at(q.Get("to"), true); err != nil {
		return f, errPersonalInvalid
	}
	return f, nil
}

// personalAuditPage is the answer of GET …/audit.
type personalAuditPage struct {
	Entries   []personalAuditLine `json:"entries"`
	Total     int                 `json:"total"`
	Truncated bool                `json:"truncated,omitempty"`
	// Tasks and Tools are what the filters can offer (all entries).
	Tools []string `json:"tools,omitempty"`
}

// personalAuditLog is GET /api/v1/personal-agent/audit: the entries of the
// own account, newest first, filtered; with export=1 all of them (oldest
// first) as a file with the result of the check. Only the own account.
func (s *Server) personalAuditLog(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	f, err := s.personalAuditParseFilter(r)
	if err != nil {
		personalRespond(w, nil, err)
		return
	}
	limit := personalAuditPageSize
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err != nil || n < 1 || n > personalAuditPageMax {
			personalRespond(w, nil, errPersonalInvalid)
			return
		}
		limit, _ = strconv.Atoi(v)
	}
	export := r.URL.Query().Get("export") == "1"
	if err := s.personalAuditOwn(u); err != nil {
		personalRespond(w, nil, err)
		return
	}
	_ = s.personalAuditFlush(true)
	var all []personalAuditLine
	var verify personalAuditVerify
	key := personalKey(u)
	err = s.personalVolume(func(root *os.Root) error {
		for _, name := range []string{personalAuditArchive, personalAuditFile} {
			lines, _, _, err := personalAuditReadLines(root, personalAuditPath(key, name))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			for _, l := range lines {
				if l.ok {
					all = append(all, l.line)
				}
			}
		}
		if export {
			verify = personalAuditCheck(root, key, s.personalNow())
		}
		return nil
	})
	if err != nil {
		personalRespond(w, nil, err)
		return
	}
	tools := map[string]bool{}
	var hits []personalAuditLine
	for _, l := range all {
		if l.Tool != "" {
			tools[l.Tool] = true
		}
		if f.match(l) {
			hits = append(hits, l)
		}
	}
	if export {
		if len(hits) > personalAuditExportMax {
			hits = hits[len(hits)-personalAuditExportMax:]
		}
		if hits == nil {
			hits = []personalAuditLine{}
		}
		w.Header().Set("Content-Disposition", `attachment; filename="agent-audit-`+s.personalNow().In(s.personalZone()).Format(time.DateOnly)+`.json"`)
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{"format": "titanos-agent-audit", "version": 1, "exported": s.personalNow().UTC(), "verify": verify, "entries": hits})
		return
	}
	page := personalAuditPage{Total: len(hits), Entries: []personalAuditLine{}}
	for i := len(hits) - 1; i >= 0 && len(page.Entries) < limit; i-- {
		page.Entries = append(page.Entries, hits[i])
	}
	page.Truncated = len(hits) > len(page.Entries)
	for t := range tools {
		page.Tools = append(page.Tools, t)
	}
	slices.Sort(page.Tools)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, page)
}

// personalAuditVerifyRoute is GET /api/v1/personal-agent/audit/verify.
func (s *Server) personalAuditVerifyRoute(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if err := s.personalAuditOwn(u); err != nil {
		personalRespond(w, nil, err)
		return
	}
	_ = s.personalAuditFlush(true)
	var out personalAuditVerify
	err := s.personalVolume(func(root *os.Root) error {
		out = personalAuditCheck(root, personalKey(u), s.personalNow())
		return nil
	})
	personalRespond(w, out, err)
}

// personalAuditOwn checks that the account (as it is now) may read its
// Agent data: the same check as every account transaction.
func (s *Server) personalAuditOwn(u auth.User) error {
	now, ok := s.opts.Users.Get(u.Name)
	if !ok || now.Disabled || !now.Created.Equal(u.Created) || now.UID != u.UID {
		return errPersonalDenied
	}
	return nil
}

// ---------- the lines of the answers (personal_agent_loop.go) ----------

// personalAuditCall notes one call of the model: its decision (or an
// event), the tool, its class, what foreign content the answer had read,
// the hash of the arguments and a short summary without their values.
// For reads, refusals, errors and events at once; a change is noted when
// its proposal becomes a job (personalAuditProposal).
func (s *Server) personalAuditCall(u auth.User, st *personalTurnState, offered map[string]*personalModelTool, name string, args []byte, decision, event, summary string) {
	if decision == "" && event == "" {
		return
	}
	capID := personalToolCaps[name]
	if mt := offered[name]; mt != nil {
		capID = mt.Cap
	}
	s.personalAuditAdd(u, s.personalAuditLineOf(st, name, capID, args, decision, event, summary))
}

// personalAuditLineOf is the audit line of a call of an answer.
func (s *Server) personalAuditLineOf(st *personalTurnState, name, capID string, args []byte, decision, event, summary string) personalAuditLine {
	l := personalAuditLine{Tool: name, Class: s.personalCallClass(name, capID), Decision: decision, Event: event,
		Foreign: st.foreignList(), ArgsHash: personalAuditArgsHash(args), Trigger: "chat"}
	if st.run != nil {
		l.Run, l.Task, l.Trigger = st.run.RunID, st.run.TaskID, st.run.Trigger
		if l.Trigger == "" {
			l.Trigger = "task"
		}
	}
	if summary == "" {
		summary = name
		if detail := personalAuditDetail(name, args); detail != "" {
			summary += ": " + detail
		}
	}
	l.Summary = summary
	return l
}

// personalAuditProposal is the audit line a proposal carries until it
// becomes a job in the write at the end of the answer (pa.Proposal.Audit):
// a change dropped because the answer failed is never logged as done.
func (s *Server) personalAuditProposal(st *personalTurnState, name, capID string, args []byte, decision string) any {
	l := s.personalAuditLineOf(st, name, capID, args, decision, "", "")
	return &l
}

// personalAuditDecisionOf is the decision about a call from what the call
// said (personalAgentCall sets st.decision where it refuses).
func personalAuditDecisionOf(st *personalTurnState, text, stop string) string {
	if st.decision != "" {
		return st.decision
	}
	t := strings.TrimSpace(text)
	switch {
	case stop != "", strings.Contains(t, `"status":"queued"`), strings.Contains(t, `"status":"proposed"`),
		strings.Contains(t, `"status":"already proposed"`):
		// A proposal (a card, an approval or a change run by the rights) is
		// noted when it becomes a job (personalEnqueueProposals).
		return ""
	case strings.Contains(t, `"status":"waiting"`):
		return personalAuditBlocked // depends on an open approval
	case !personalRunOK(text):
		return personalAuditError
	}
	return personalAuditAuto
}

// personalAuditDetail names the target of a call in a few words: a host,
// an address without its query, a name, a path – never a text, a subject
// or a body.
func personalAuditDetail(name string, args []byte) string {
	var a map[string]any
	if json.Unmarshal(args, &a) != nil {
		return ""
	}
	str := func(k string) string {
		v, _ := a[k].(string)
		return strings.TrimSpace(v)
	}
	if u := str("url"); u != "" {
		if i := strings.IndexAny(u, "?#"); i >= 0 {
			u = u[:i]
		}
		return personalLimitText(u, 120)
	}
	mail := strings.Contains(name, "mail")
	var parts []string
	for _, k := range []string{"host", "place", "team", "container", "vm", "volume", "app", "entity", "root", "path", "folder", "account", "to", "id", "metric", "target", "kind", "template", "query", "title"} {
		if k == "title" && mail || k == "query" && mail {
			continue
		}
		v := str(k)
		if v == "" {
			if list, ok := a[k].([]any); ok && len(list) > 0 {
				var items []string
				for _, x := range list {
					if s, ok := x.(string); ok {
						items = append(items, s)
					}
				}
				v = strings.Join(items, ", ")
			}
		}
		if v != "" {
			parts = append(parts, k+"="+personalLimitText(v, 80))
		}
		if len(parts) == 3 {
			break
		}
	}
	return strings.Join(parts, " · ")
}
