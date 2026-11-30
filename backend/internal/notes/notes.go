// Package notes keeps the notes of the program "Notizen" (1.56, PLAN
// §140, docs/NOTIZEN.md): Markdown notes in folders and subfolders, pinned
// notes, checklists, pictures and other attachments, per account and
// shared between accounts per person with "Ansehen" or "Bearbeiten" (the
// rules of §133, docs/KALENDER.md "Teilen zwischen Konten").
//
// Everything lies in .titanos/notes on the volume of the web apps (the
// volume is chosen once, when Notizen is installed, see App), one folder
// per account:
//
//	<account>/index.json   owner {name, created}, folders, notes, shares, pins
//	<account>/n/<id>.md    the text of one note
//	<account>/a/<id>       one attachment
//	<account>/v/<id>.json  the earlier versions of one note (1.58)
//
// The index names its account with the account's creation time: a new
// account of the same name neither reads nor keeps what an earlier one
// left (the folder goes with its first write). Every file is written
// atomically (volumedata.Write) and belongs to root, 0600.
//
// Nothing below resolves on its own: who may read or write a note is
// decided by Resolve for the account that asks, and checked again under
// the store's lock right before every write.
package notes

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"iter"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

// Limits (docs/NOTIZEN.md "Grenzen").
const (
	MaxNoteBytes       = 1 << 20  // the Markdown of one note
	MaxNotes           = 10000    // per account
	MaxFolders         = 1000     // per account
	MaxDepth           = 8        // folders inside folders
	MaxAttachmentBytes = 25 << 20 // one attachment
	MaxAttachments     = 50       // per note
	MaxGrants          = 100      // accounts per note or folder
	MaxNameRunes       = 120      // a folder's or an attachment's name
	maxIndexBytes      = 32 << 20
	indexFile          = "index.json"
	notesDir           = "n"
	attachDir          = "a"
	versionsDir        = "v"
)

var (
	// ErrUnavailable: the volume of the notes is not there (503).
	ErrUnavailable = errors.New("notes: the volume of the notes is not available")
	// ErrNotFound: no such note or folder for this account (404).
	ErrNotFound = errors.New("notes: not found")
	// ErrReadOnly: shared with the account to read only (403).
	ErrReadOnly = errors.New("notes: shared to read only")
	// ErrOwnerOnly: only the owner moves, deletes or shares this (403).
	ErrOwnerOnly = errors.New("notes: only the owner may do this")
	// ErrConflict: the note changed since it was read (409).
	ErrConflict = errors.New("notes: the note changed meanwhile")
	// ErrInvalid: a name, a text or a target that cannot be (400).
	ErrInvalid = errors.New("notes: invalid")
	// ErrTooBig: a note or an attachment over its limit (413).
	ErrTooBig = errors.New("notes: too big")
	// ErrFull: too many notes, folders, attachments or grants (507).
	ErrFull = errors.New("notes: limit reached")
	// ErrShareInvalid: a grant that cannot be made (400).
	ErrShareInvalid = errors.New("notes: invalid share")
	// ErrNoAccount: the account does not exist (404).
	ErrNoAccount = errors.New("notes: no such account")
)

var (
	accountRE = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	idRE      = regexp.MustCompile(`^[0-9a-f]{16}$`)
	uuidRE    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

// ValidAccount is the account name rule of auth.
func ValidAccount(name string) bool { return accountRE.MatchString(name) }

// Folder is one folder of an account.
type Folder struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Parent  string    `json:"parent,omitempty"`
	Created time.Time `json:"created"`
}

// Attachment is a picture or another file of a note.
type Attachment struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Type    string    `json:"type"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created"`
	// Encrypted (1.62): encrypted in the browser for a locked note; always
	// a download, never shown inline.
	Encrypted bool `json:"encrypted,omitempty"`
}

// Meta is what the index knows of a note (its text is a file of its own).
type Meta struct {
	ID          string       `json:"id"`
	Folder      string       `json:"folder,omitempty"`
	Title       string       `json:"title"`
	Excerpt     string       `json:"excerpt,omitempty"`
	Pinned      bool         `json:"pinned,omitempty"`
	Created     time.Time    `json:"created"`
	Updated     time.Time    `json:"updated"`
	Rev         int64        `json:"rev"`
	Size        int          `json:"size"`
	By          string       `json:"by,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
	// 1.60 (PLAN §147): the #tags of the text, when it went to the
	// Papierkorb, and whether it is a template ("Als Vorlage").
	Tags     []string  `json:"tags,omitempty"`
	Trashed  time.Time `json:"trashed,omitzero"`
	Template bool      `json:"template,omitempty"`
	// Locked (1.62): the text is an envelope (lock.go); the title is the
	// plain one the browser sent.
	Locked bool `json:"locked,omitempty"`
	// tagged: Tags were worked out (notes of 1.59 and before get them on
	// the first look).
	tagged bool
}

// Grant is one account a note or a folder is shared with.
type Grant struct {
	Account string    `json:"account"`
	Created time.Time `json:"created,omitzero"`
	// ID is the id the recipient knows the note or folder by (a UUID).
	ID    string    `json:"id"`
	Write bool      `json:"write"`
	Since time.Time `json:"since,omitzero"`
}

// Share is the grants of one note ("note") or folder ("folder").
type Share struct {
	Kind   string  `json:"kind"`
	Target string  `json:"target"`
	With   []Grant `json:"with"`
}

type owner struct {
	Name    string    `json:"name"`
	Created time.Time `json:"created,omitzero"`
}

// index is index.json. New fields are optional: an older reader keeps
// what it knows (there is none before 1.56).
type index struct {
	Version int      `json:"version"`
	Owner   owner    `json:"owner"`
	Folders []Folder `json:"folders"`
	Notes   []Meta   `json:"notes"`
	Shares  []Share  `json:"shares,omitempty"`
	// Pins are the notes shared with the account that it pinned (their
	// handles); its own notes carry Pinned.
	Pins []string `json:"pins,omitempty"`
}

type account struct {
	name    string
	created time.Time
	ix      index
	// stale: the folder on the volume belongs to an earlier account of the
	// name (or cannot be read as one); it is not shown and goes with the
	// first write.
	stale bool
}

// Store keeps the notes of every account on one volume.
type Store struct {
	// Open opens .titanos/notes on the volume of the notes and names the
	// volume; ErrUnavailable (or another error) when there is none.
	Open func() (*os.Root, string, error)
	// Account returns the creation time of an account; ok is false when it
	// does not exist. Nil: every valid name, without a time (tests).
	Account func(name string) (created time.Time, ok bool)
	// Now is the clock; nil is time.Now.
	Now func() time.Time

	mu       sync.Mutex
	volume   string
	accounts map[string]*account
	scanned  bool
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// open pins the folder of the notes; a change of volume drops what RAM knew.
func (s *Store) openLocked() (*os.Root, error) {
	if s.Open == nil {
		return nil, ErrUnavailable
	}
	root, volume, err := s.Open()
	if err != nil {
		if errors.Is(err, volumedata.ErrUnavailable) {
			return nil, ErrUnavailable
		}
		return nil, errors.Join(ErrUnavailable, err)
	}
	if volume != s.volume || s.accounts == nil {
		s.volume, s.accounts, s.scanned = volume, map[string]*account{}, false
	}
	return root, nil
}

func (s *Store) created(name string) (time.Time, bool) {
	if !accountRE.MatchString(name) {
		return time.Time{}, false
	}
	if s.Account == nil {
		return time.Time{}, true
	}
	return s.Account(name)
}

// sameAccount: a folder without a creation time does not belong to an
// account with one; only an account without a known time goes by name.
func sameAccount(o owner, name string, created time.Time) bool {
	if o.Name != name {
		return false
	}
	if created.IsZero() {
		return true
	}
	return !o.Created.IsZero() && o.Created.Equal(created)
}

// accountLocked loads an account (s.mu held). An account that does not
// exist is ErrNoAccount; an account without a folder is empty.
func (s *Store) accountLocked(root *os.Root, name string) (*account, error) {
	created, ok := s.created(name)
	if !ok {
		return nil, ErrNoAccount
	}
	if acc := s.accounts[name]; acc != nil {
		if acc.created.Equal(created) {
			return acc, nil
		}
		delete(s.accounts, name) // a new account of the name
	}
	acc := &account{name: name, created: created, ix: newIndex(name, created)}
	var ix index
	err := volumedata.ReadJSON(root, name+"/"+indexFile, &ix, maxIndexBytes)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if _, err := root.Lstat(name); err == nil {
			acc.stale = true // a folder without an index: not this account's
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, errors.Join(ErrUnavailable, err)
		}
	case err != nil:
		if ioError(err) {
			return nil, errors.Join(ErrUnavailable, err)
		}
		acc.stale = true
	case !sameAccount(ix.Owner, name, created):
		acc.stale = true
	default:
		acc.ix = cleanIndex(ix, name, created)
	}
	s.accounts[name] = acc
	return acc, nil
}

func ioError(err error) bool {
	var pe *fs.PathError
	return errors.As(err, &pe) && !errors.Is(err, fs.ErrNotExist)
}

func newIndex(name string, created time.Time) index {
	return index{Version: 1, Owner: owner{Name: name, Created: created}, Folders: []Folder{}, Notes: []Meta{}}
}

// cleanIndex keeps what can be: valid ids, folders whose parents exist,
// notes in existing folders.
func cleanIndex(ix index, name string, created time.Time) index {
	out := newIndex(name, created)
	seen := map[string]bool{}
	for _, f := range ix.Folders {
		if idRE.MatchString(f.ID) && !seen[f.ID] && validName(f.Name) {
			seen[f.ID] = true
			out.Folders = append(out.Folders, f)
		}
	}
	folders := map[string]bool{}
	for _, f := range out.Folders {
		folders[f.ID] = true
	}
	kept := out.Folders[:0]
	for _, f := range out.Folders {
		if f.Parent == "" || folders[f.Parent] && f.Parent != f.ID {
			kept = append(kept, f)
		}
	}
	out.Folders = kept
	for _, n := range ix.Notes {
		if !idRE.MatchString(n.ID) || seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		if n.Folder != "" && !folders[n.Folder] {
			n.Folder = ""
		}
		out.Notes = append(out.Notes, n)
	}
	for _, sh := range ix.Shares {
		if (sh.Kind == "note" || sh.Kind == "folder") && idRE.MatchString(sh.Target) {
			sh.With = cleanGrants(name, sh.With)
			if len(sh.With) > 0 {
				out.Shares = append(out.Shares, sh)
			}
		}
	}
	for _, p := range ix.Pins {
		if validHandle(p) && !slicesContains(out.Pins, p) {
			out.Pins = append(out.Pins, p)
		}
	}
	return out
}

func slicesContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// saveLocked writes the index of an account. A stale folder of an earlier
// account of the name goes first.
func (s *Store) saveLocked(root *os.Root, acc *account) error {
	if acc.stale {
		if err := root.RemoveAll(acc.name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return errors.Join(ErrUnavailable, err)
		}
		acc.stale = false
	}
	for _, dir := range []string{acc.name, acc.name + "/" + notesDir, acc.name + "/" + attachDir, acc.name + "/" + versionsDir} {
		if err := root.Mkdir(dir, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return errors.Join(ErrUnavailable, err)
		}
	}
	sub, err := root.OpenRoot(acc.name)
	if err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	defer sub.Close()
	acc.ix.Version, acc.ix.Owner = 1, owner{Name: acc.name, Created: acc.created}
	if err := volumedata.WriteJSON(sub, indexFile, acc.ix); err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	return nil
}

// writeFile writes one file of an account (text or attachment) atomically.
func writeFile(root *os.Root, acc *account, dir, name string, data []byte) error {
	sub, err := root.OpenRoot(acc.name + "/" + dir)
	if err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	defer sub.Close()
	if err := volumedata.Write(sub, name, data); err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	return nil
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// validName: a folder's or an attachment's name, shown only, never a path:
// not empty, no control characters, at most MaxNameRunes.
func validName(name string) bool {
	if strings.TrimSpace(name) != name || name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > MaxNameRunes {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// CleanName trims a name a person typed; ErrInvalid when nothing is left.
func CleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if !validName(name) {
		return "", ErrInvalid
	}
	return name, nil
}

var styledWords = regexp.MustCompile(`\[([^\[\]\n]*)\]\{tn:(?:system|serif|mono):(?:14|16|18|20|24|32)\}`)

// previewLines keeps tool payloads out of note titles and list excerpts.
// Plain code keeps its existing preview, even when it quotes a tool fence.
func previewLines(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		var fence string
		var tool bool
		for line := range strings.SplitSeq(text, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
				run := len(trimmed) - len(strings.TrimLeft(trimmed, trimmed[:1]))
				if fence == "" {
					fence = trimmed[:run]
					tool = strings.TrimSpace(trimmed[run:]) == "titanos-note"
				} else if strings.HasPrefix(trimmed, fence) && strings.TrimSpace(trimmed[run:]) == "" {
					fence = ""
					tool = false
				}
				continue
			}
			if tool || trimmed == "" {
				continue
			}
			if strings.Contains(trimmed, "]{tn:") {
				trimmed = styledWords.ReplaceAllString(trimmed, "$1")
			}
			if !yield(trimmed) {
				return
			}
		}
	}
}

// TitleOf is the title of a note: its first line with text, without the
// signs of Markdown at its start ("# ", "- [ ] ", "> "). The whole line:
// the pages wrap it, nothing is cut (docs/rules/WEB-UI.md).
func TitleOf(text string) string {
	for line := range previewLines(text) {
		for {
			before := line
			for _, p := range []string{"#", ">", "- [ ]", "- [x]", "- [X]", "* [ ]", "* [x]", "- ", "* ", "+ "} {
				line = strings.TrimSpace(strings.TrimPrefix(line, p))
			}
			if line == before {
				break
			}
		}
		if line == "" {
			continue
		}
		return limitRunes(line, 500)
	}
	return ""
}

// excerptOf returns the first readable line following the title for the list.
func excerptOf(text string) string {
	if IsEnvelope(text) {
		return ""
	}
	sawTitle := false
	for line := range previewLines(text) {
		if !sawTitle {
			sawTitle = true
			continue
		}
		line = strings.TrimSpace(strings.TrimLeft(line, "#> "))
		for _, prefix := range []string{"- [ ]", "- [x]", "- [X]", "- ", "* "} {
			line = strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
		if line != "" {
			return limitRunes(line, 120)
		}
	}
	return ""
}

func limitRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	cut := string(r[:n])
	// Whole words only: back to the last space if there is one.
	if i := strings.LastIndexByte(cut, ' '); i > n/2 {
		cut = cut[:i]
	}
	return cut
}

// checkText checks the text of a note.
func checkText(text string) error {
	if len(text) > MaxNoteBytes {
		return ErrTooBig
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return ErrInvalid
	}
	return nil
}

func (acc *account) note(id string) (int, *Meta) {
	for i := range acc.ix.Notes {
		if acc.ix.Notes[i].ID == id {
			return i, &acc.ix.Notes[i]
		}
	}
	return -1, nil
}

func (acc *account) folder(id string) (int, *Folder) {
	for i := range acc.ix.Folders {
		if acc.ix.Folders[i].ID == id {
			return i, &acc.ix.Folders[i]
		}
	}
	return -1, nil
}

// depth is the number of folders from the top to id (1 for a top folder).
func (acc *account) depth(id string) int {
	d := 0
	for id != "" && d <= MaxDepth+1 {
		_, f := acc.folder(id)
		if f == nil {
			break
		}
		d++
		id = f.Parent
	}
	return d
}

// within reports whether folder lies in top or below it.
func (acc *account) within(folder, top string) bool {
	for i := 0; folder != "" && i <= MaxDepth+1; i++ {
		if folder == top {
			return true
		}
		_, f := acc.folder(folder)
		if f == nil {
			return false
		}
		folder = f.Parent
	}
	return false
}

// below lists top and every folder under it.
func (acc *account) below(top string) []string {
	out := []string{top}
	for i := 0; i < len(out); i++ {
		for _, f := range acc.ix.Folders {
			if f.Parent == out[i] {
				out = append(out, f.ID)
			}
		}
	}
	return out
}

// readText reads the text of a note.
func readText(root *os.Root, owner, id string) (string, error) {
	data, err := root.ReadFile(owner + "/" + notesDir + "/" + id + ".md")
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil // written as empty or lost: an empty note
	}
	if err != nil {
		return "", errors.Join(ErrUnavailable, err)
	}
	return string(data), nil
}
