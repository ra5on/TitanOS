package notes

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// 1.60 (PLAN §147, "Schreiben & Ordnen"): #tags in the text, the
// Papierkorb (30 days, then gone), templates and the notes that link to a
// note with [[Titel]].

// TrashDays is how long a note stays in the Papierkorb.
const TrashDays = 30

const maxTags = 30

var (
	tagRE   = regexp.MustCompile(`(?:^|[\s(\[,;])#([\p{L}\p{N}][\p{L}\p{N}_/-]{0,39})`)
	fenceRE = regexp.MustCompile("(?ms)^\\s*(```|~~~).*?^\\s*(```|~~~)\\s*$")
	codeRE  = regexp.MustCompile("`[^`\n]*`")
	letter  = regexp.MustCompile(`\p{L}`)
)

// TagsOf are the #tags of a text (lower case, without code, at most 30): a
// word after "#" with at least one letter ("#1" is no tag, "# Titel" a
// heading).
func TagsOf(text string) []string {
	text = codeRE.ReplaceAllString(fenceRE.ReplaceAllString(text, ""), "")
	var out []string
	for _, m := range tagRE.FindAllStringSubmatch(text, -1) {
		tag := strings.ToLower(strings.TrimRight(m[1], "/-_"))
		if tag == "" || !letter.MatchString(tag) || slices.Contains(out, tag) {
			continue
		}
		out = append(out, tag)
		if len(out) == maxTags {
			break
		}
	}
	return out
}

// tagLocked works out the tags of a note of 1.59 or before once (RAM only;
// they are saved with the next change).
func (s *Store) tagLocked(root *os.Root, acc *account, n *Meta) {
	if n.tagged {
		return
	}
	n.tagged = true
	if n.Size == 0 || n.Locked || (len(n.Tags) > 0 && n.Excerpt != "") {
		return
	}
	if text, err := readText(root, acc.name, n.ID); err == nil {
		n.Tags = TagsOf(text)
		n.Excerpt = excerptOf(text)
	}
}

// purgeLocked deletes the own notes that have been in the Papierkorb for
// longer than TrashDays.
func (s *Store) purgeLocked(root *os.Root, acc *account) {
	limit := s.now().Add(-TrashDays * 24 * time.Hour)
	var old []string
	for _, n := range acc.ix.Notes {
		if !n.Trashed.IsZero() && n.Trashed.Before(limit) {
			old = append(old, n.ID)
		}
	}
	if len(old) > 0 {
		_ = s.deleteNotesLocked(root, acc, old)
	}
}

// Trash lists the own notes in the Papierkorb, newest first; notes older
// than TrashDays go for good on the way.
func (s *Store) Trash(viewer string) ([]NoteView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	me, err := s.accountLocked(root, viewer)
	if err != nil {
		return nil, err
	}
	out := []NoteView{}
	if me.stale {
		return out, nil
	}
	s.purgeLocked(root, me)
	for i := range me.ix.Notes {
		n := &me.ix.Notes[i]
		if !n.Trashed.IsZero() {
			out = append(out, s.noteView(Ref{Viewer: viewer, Owner: viewer, ID: n.ID, Handle: n.ID, Rights: RightOwner}, me, n, me))
		}
	}
	slices.SortStableFunc(out, func(a, b NoteView) int { return b.Trashed.Compare(a.Trashed) })
	return out, nil
}

// EmptyTrash deletes every own note in the Papierkorb for good.
func (s *Store) EmptyTrash(viewer string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return 0, err
	}
	defer root.Close()
	me, err := s.accountLocked(root, viewer)
	if err != nil {
		return 0, err
	}
	var ids []string
	for _, n := range me.ix.Notes {
		if !n.Trashed.IsZero() {
			ids = append(ids, n.ID)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	return len(ids), s.deleteNotesLocked(root, me, ids)
}

// linkRE are the [[Titel]] links of a text ([[Titel|shown words]] too).
var linkRE = regexp.MustCompile(`\[\[([^\[\]|\n]{1,200})(?:\|[^\[\]\n]{0,200})?\]\]`)

// LinksOf are the titles a text links to with [[Titel]] (lower case).
func LinksOf(text string) []string {
	var out []string
	for _, m := range linkRE.FindAllStringSubmatch(text, -1) {
		t := strings.ToLower(strings.TrimSpace(m[1]))
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// Backlinks are the notes the viewer reaches that link to a note with
// [[its title]] (not in the Papierkorb, at most MaxHits).
func (s *Store) Backlinks(viewer, handle string) ([]NoteView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openLocked()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	r, acc, err := s.resolveLocked(root, viewer, handle, "note")
	if err != nil {
		return nil, err
	}
	_, target := acc.note(r.ID)
	title := strings.ToLower(strings.TrimSpace(target.Title))
	out := []NoteView{}
	if title == "" {
		return out, nil
	}
	me, err := s.accountLocked(root, viewer)
	if err != nil {
		return nil, err
	}
	var readErr error
	err = s.visibleLocked(root, viewer, func(vr Ref, a *account, n *Meta) {
		if readErr != nil || len(out) >= MaxHits || n.Locked || (a == acc && n.ID == target.ID) {
			return
		}
		text, err := readText(root, a.name, n.ID)
		if err != nil {
			readErr = err
			return
		}
		if slices.Contains(LinksOf(text), title) {
			out = append(out, s.noteView(vr, a, n, me))
		}
	})
	if err == nil {
		err = readErr
	}
	return out, err
}
