package notes

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
)

// 1.61 (PLAN §147, "Links & Dateien"): all own notes as a ZIP of Markdown
// files in their folders (attachments beside them), and back in: a ZIP of
// Markdown files (a folder of another notes program) or a Joplin export
// (.jex). Both go through the public methods of the store, so every rule
// (rights, limits, names) holds as for a note made by hand.

// MaxImportBytes is the largest file that is imported.
const MaxImportBytes = 256 << 20

// ZIP entry comments distinguish native pages, attachment files and empty
// notebooks without adding extra entries visible to other Markdown tools.
const (
	zipPage       = "TitanOS Notes: page"
	zipAttachment = "TitanOS Notes: attachment"
	zipFolder     = "TitanOS Notes: folder"
)

// ImportResult says what an import made.
type ImportResult struct {
	Folder      string   `json:"folder"`
	Notes       int      `json:"notes"`
	Folders     int      `json:"folders"`
	Attachments int      `json:"attachments"`
	Skipped     []string `json:"skipped,omitempty"`
}

var unsafeName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]+`)

func fileName(name, fallback string) string {
	name = strings.TrimSpace(unsafeName.ReplaceAllString(name, "-"))
	name = strings.Trim(name, ". ")
	if name == "" {
		name = fallback
	}
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	return name
}

// Export writes the viewer's own notes (not the Papierkorb, not what
// others share) as a ZIP: <ordner>/<titel>.md, attachments in
// <ordner>/<titel>.dateien/, the att: links of the text pointing there.
func (s *Store) Export(viewer string, w io.Writer) error {
	v, err := s.List(viewer)
	if err != nil {
		return err
	}
	folderPath := map[string]string{}
	var pathOf func(id string) string
	byID := map[string]FolderView{}
	for _, f := range v.Folders {
		if f.SharedBy == "" {
			byID[f.ID] = f
		}
	}
	pathOf = func(id string) string {
		if p, ok := folderPath[id]; ok {
			return p
		}
		f, ok := byID[id]
		if !ok {
			return ""
		}
		p := fileName(f.Name, "Ordner")
		if f.Parent != "" {
			p = path.Join(pathOf(f.Parent), p)
		}
		folderPath[id] = p
		return p
	}
	z := zip.NewWriter(w)
	used := map[string]bool{}
	unique := func(p string) string {
		ext := path.Ext(p)
		base := strings.TrimSuffix(p, ext)
		for i := 2; used[p]; i++ {
			p = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		used[p] = true
		return p
	}
	for _, f := range v.Folders {
		if f.SharedBy == "" {
			if _, err := z.CreateHeader(&zip.FileHeader{Name: pathOf(f.ID) + "/", Comment: zipFolder}); err != nil {
				return err
			}
		}
	}
	var locked []string
	for _, n := range v.Notes {
		if n.SharedBy != "" {
			continue
		}
		if n.Locked {
			// A locked note leaves the NAS only encrypted, in the note itself
			// (1.62): the ZIP names it.
			locked = append(locked, path.Join(pathOf(n.Folder), n.Title))
			continue
		}
		full, err := s.Get(viewer, n.ID)
		if err != nil {
			return err
		}
		text := *full.Text
		dir := pathOf(n.Folder)
		name := unique(path.Join(dir, fileName(n.Title, "Notiz")+".md"))
		files := strings.TrimSuffix(path.Base(name), ".md") + ".dateien"
		for _, a := range n.Attachments {
			att, f, err := s.OpenAttachment(viewer, n.ID, a.ID)
			if err != nil {
				return err
			}
			entryName := unique(path.Join(dir, files, fileName(att.Name, a.ID)))
			rel := strings.TrimPrefix(entryName, dir+"/")
			entry, err := z.CreateHeader(&zip.FileHeader{Name: entryName, Comment: zipAttachment, Method: zip.Deflate, Modified: att.Created})
			if err == nil {
				_, err = io.Copy(entry, f)
			}
			_ = f.Close()
			if err != nil {
				return err
			}
			text = strings.ReplaceAll(text, "(att:"+a.ID+")", "(<"+rel+">)")
			text = pdfReferences(text, func(ref string) string {
				if ref == a.ID {
					return rel
				}
				return ref
			})
		}
		entry, err := z.CreateHeader(&zip.FileHeader{Name: name, Comment: zipPage, Method: zip.Deflate, Modified: n.Updated})
		if err != nil {
			return err
		}
		if _, err := io.WriteString(entry, text); err != nil {
			return err
		}
	}
	if len(locked) > 0 {
		entry, err := z.Create("Gesperrte Notizen.txt")
		if err != nil {
			return err
		}
		body := "Diese Notizen sind gesperrt und wurden nicht exportiert. Entsperre sie in Notizen und lade sie einzeln als Markdown herunter.\n\n" + strings.Join(locked, "\n") + "\n"
		if _, err := io.WriteString(entry, body); err != nil {
			return err
		}
	}
	return z.Close()
}

// importNote is one note found in a file before it is made.
type importNote struct {
	dir   string // folder path, "" at the top of the import
	text  string
	files map[string][]byte // name in the text → content
}

var mdLinkRE = regexp.MustCompile(`(!?\[[^\]\n]*\])\(\s*(?:<([^>\n]+)>|([^)\s]+))\s*\)`)

// A PDF source has a note-local attachment ID on the NAS and a relative file
// name inside an exported ZIP. Rewrite only canonical tool payloads.
var pdfFenceRE = regexp.MustCompile("(?m)^```titanos-note\\r?\\n([^\\n]*)\\r?\\n```[ \\t]*\\r?$")

func pdfReferences(text string, visit func(string) string) string {
	if !strings.Contains(text, "titanos-note") {
		return text
	}
	return pdfFenceRE.ReplaceAllStringFunc(text, func(fence string) string {
		parts := pdfFenceRE.FindStringSubmatchIndex(fence)
		raw := fence[parts[2]:parts[3]]
		var fields map[string]json.RawMessage
		var kind, ref string
		if json.Unmarshal([]byte(raw), &fields) != nil || json.Unmarshal(fields["kind"], &kind) != nil || kind != "pdf" || json.Unmarshal(fields["attachment"], &ref) != nil || ref == "" {
			return fence
		}
		next := visit(ref)
		if next == ref {
			return fence
		}
		fields["attachment"], _ = json.Marshal(next)
		data, err := json.Marshal(fields)
		if err != nil {
			return fence
		}
		return fence[:parts[2]] + string(data) + fence[parts[3]:]
	})
}

// linkTarget is the address of a match of mdLinkRE (in <…> or bare).
func linkTarget(sub []string) string {
	if sub[2] != "" {
		return sub[2]
	}
	return sub[3]
}

// Import reads a ZIP of Markdown files or a Joplin export into a new
// folder "Import <date>" of the viewer.
func (s *Store) Import(viewer, kind string, body io.Reader) (ImportResult, error) {
	data, err := io.ReadAll(io.LimitReader(body, MaxImportBytes+1))
	if err != nil {
		return ImportResult{}, err
	}
	if len(data) > MaxImportBytes {
		return ImportResult{}, ErrTooBig
	}
	var notes []importNote
	var dirs []string
	res := ImportResult{}
	switch kind {
	case "jex":
		notes, dirs, res.Skipped, err = readJoplin(data)
	case "zip":
		notes, dirs, res.Skipped, err = readMarkdownZip(data)
	case "md":
		notes = []importNote{{text: string(data)}}
	default:
		return ImportResult{}, ErrInvalid
	}
	if err != nil {
		return ImportResult{}, err
	}
	if len(notes) == 0 && len(dirs) == 0 {
		return ImportResult{}, ErrInvalid
	}
	top, err := s.CreateFolder(viewer, "", "Import "+s.now().Format("02.01.2006 15:04"))
	if err != nil {
		return ImportResult{}, err
	}
	res.Folder = top.ID
	folders := map[string]string{"": top.ID}
	var mkdir func(dir string) (string, error)
	mkdir = func(dir string) (string, error) {
		if id, ok := folders[dir]; ok {
			return id, nil
		}
		parent := folders[""]
		if up := path.Dir(dir); up != "." {
			var err error
			if parent, err = mkdir(up); err != nil {
				return "", err
			}
		}
		name, err := CleanName(path.Base(dir))
		if err != nil {
			name = "Ordner"
		}
		f, err := s.CreateFolder(viewer, parent, name)
		if err != nil {
			// deeper than allowed: the notes stay in the parent
			folders[dir] = parent
			return parent, nil
		}
		res.Folders++
		folders[dir] = f.ID
		return f.ID, nil
	}
	slices.Sort(dirs)
	for _, d := range dirs {
		if _, err := mkdir(d); err != nil {
			return res, err
		}
	}
	for _, n := range notes {
		folder, err := mkdir(strings.Trim(n.dir, "/"))
		if err != nil {
			return res, err
		}
		text := n.text
		if len(text) > MaxNoteBytes {
			res.Skipped = append(res.Skipped, TitleOf(text))
			continue
		}
		made, err := s.Create(viewer, folder, text)
		if errors.Is(err, ErrFull) {
			return res, err
		}
		if err != nil {
			res.Skipped = append(res.Skipped, TitleOf(text))
			continue
		}
		res.Notes++
		if len(n.files) == 0 {
			continue
		}
		changed := text
		for ref, content := range n.files {
			a, err := s.AddAttachment(viewer, made.ID, path.Base(ref), bytes.NewReader(content))
			if err != nil {
				res.Skipped = append(res.Skipped, path.Base(ref))
				continue
			}
			res.Attachments++
			changed = pdfReferences(changed, func(value string) string {
				if value == ref {
					return a.ID
				}
				return value
			})
			changed = mdLinkRE.ReplaceAllStringFunc(changed, func(m string) string {
				sub := mdLinkRE.FindStringSubmatch(m)
				if linkTarget(sub) == ref {
					return sub[1] + "(att:" + a.ID + ")"
				}
				return m
			})
		}
		if changed != text {
			if _, err := s.Update(viewer, made.ID, Change{Text: &changed, Rev: made.Rev}); err != nil {
				res.Skipped = append(res.Skipped, made.Title)
			}
		}
	}
	return res, nil
}

func readMarkdownZip(data []byte) ([]importNote, []string, []string, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, nil, ErrInvalid
	}
	files := map[string]*zip.File{}
	var dirs []string
	for _, f := range z.File {
		name := path.Clean("/" + strings.ReplaceAll(f.Name, "\\", "/"))[1:]
		if name == "" || strings.HasPrefix(path.Base(name), ".") || strings.Contains(name, "__MACOSX") {
			continue
		}
		if f.FileInfo().IsDir() {
			if f.Comment == zipFolder {
				dirs = append(dirs, name)
			}
			continue
		}
		files[name] = f
	}
	// Everything read together stays under MaxImportBytes (a ZIP that
	// unpacks to much more stops there).
	budget := int64(MaxImportBytes)
	read := func(f *zip.File, limit int64) ([]byte, error) {
		if f.UncompressedSize64 > uint64(limit) || int64(f.UncompressedSize64) > budget {
			return nil, ErrTooBig
		}
		budget -= int64(f.UncompressedSize64)
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, limit))
	}
	var notes []importNote
	var skipped []string
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	sidecars := map[string][]string{}
	for _, name := range names {
		dir := path.Dir(name)
		if strings.HasSuffix(dir, ".dateien") && files[name].Comment != zipPage {
			owner := strings.TrimSuffix(dir, ".dateien") + ".md"
			if files[owner] != nil {
				sidecars[owner] = append(sidecars[owner], path.Join(path.Base(dir), path.Base(name)))
			}
		}
	}
	for _, name := range names {
		if files[name].Comment == zipAttachment {
			continue
		}
		ext := strings.ToLower(path.Ext(name))
		if ext != ".md" && ext != ".markdown" && ext != ".txt" {
			continue
		}
		body, err := read(files[name], MaxNoteBytes)
		if err != nil {
			skipped = append(skipped, name)
			continue
		}
		text := string(body)
		nativePage := files[name].Comment == zipPage
		if !nativePage {
			text = strings.TrimPrefix(text, "\ufeff")
		}
		dir := path.Dir(name)
		if dir == "." {
			dir = ""
		}
		if !nativePage && (TitleOf(text) == "" || !strings.HasPrefix(strings.TrimSpace(text), "#")) {
			// The file name is the title, as in most programs.
			text = "# " + strings.TrimSuffix(path.Base(name), path.Ext(name)) + "\n\n" + text
		}
		n := importNote{dir: dir, text: text, files: map[string][]byte{}}
		var refs []string
		for _, m := range mdLinkRE.FindAllStringSubmatch(text, -1) {
			refs = append(refs, linkTarget(m))
		}
		pdfReferences(text, func(ref string) string { refs = append(refs, ref); return ref })
		// 1.66 and earlier already placed every attachment in the sibling
		// <page>.dateien directory, including files with no link in the text.
		linked := map[string]bool{}
		for _, ref := range refs {
			linked[strings.ReplaceAll(ref, "%20", " ")] = true
		}
		for _, ref := range sidecars[name] {
			if !linked[ref] {
				refs = append(refs, ref)
			}
		}
		for _, ref := range refs {
			if _, ok := n.files[ref]; ok {
				continue
			}
			if strings.Contains(ref, "://") || strings.HasPrefix(ref, "mailto:") || strings.HasPrefix(ref, "#") {
				continue
			}
			target := path.Clean(path.Join(dir, strings.ReplaceAll(ref, "%20", " ")))
			if f, ok := files[target]; ok {
				if content, err := read(f, MaxAttachmentBytes); err == nil {
					n.files[ref] = content
				} else {
					skipped = append(skipped, target)
				}
			}
		}
		notes = append(notes, n)
		if dir != "" && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return notes, dirs, skipped, nil
}

// joplinItem is one entry of a Joplin export: the text and its metadata.
type joplinItem struct {
	body string
	meta map[string]string
}

// parseJoplin reads an item as Joplin writes it (BaseItem.serialize): title,
// body and the lines "key: value", a blank line between the three. Only the
// last block are properties; a line further up that looks like one is text.
func parseJoplin(raw string) joplinItem {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	end := len(lines)
	for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	meta := map[string]string{}
	for ; end > 0; end-- {
		// The blank line above the block has no colon either.
		k, v, ok := strings.Cut(strings.TrimSpace(lines[end-1]), ":")
		if !ok || strings.ContainsAny(k, " \t") {
			break
		}
		meta[k] = strings.TrimSpace(v)
	}
	return joplinItem{body: strings.TrimRight(strings.Join(lines[:end], "\n"), "\n"), meta: meta}
}

func readJoplin(data []byte) ([]importNote, []string, []string, error) {
	t := tar.NewReader(bytes.NewReader(data))
	items := map[string]joplinItem{}
	resources := map[string][]byte{}
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, nil, ErrInvalid
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		name := path.Clean("/" + h.Name)[1:]
		if strings.HasPrefix(name, "resources/") {
			if h.Size <= MaxAttachmentBytes {
				b, _ := io.ReadAll(io.LimitReader(t, MaxAttachmentBytes))
				resources[strings.TrimSuffix(path.Base(name), path.Ext(name))] = b
			}
			continue
		}
		if path.Ext(name) != ".md" || h.Size > 2*MaxNoteBytes {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(t, 2*MaxNoteBytes))
		it := parseJoplin(string(b))
		if id := it.meta["id"]; id != "" {
			items[id] = it
		}
	}
	if len(items) == 0 {
		return nil, nil, nil, ErrInvalid
	}
	// Folders (type_ 2) by their path of titles.
	pathOf := map[string]string{}
	var folderPath func(id string, depth int) string
	folderPath = func(id string, depth int) string {
		if p, ok := pathOf[id]; ok || depth > 20 {
			return p
		}
		it, ok := items[id]
		if !ok || it.meta["type_"] != "2" {
			return ""
		}
		title := strings.TrimSpace(strings.SplitN(it.body, "\n", 2)[0])
		p := fileName(title, "Ordner")
		if parent := it.meta["parent_id"]; parent != "" {
			if pp := folderPath(parent, depth+1); pp != "" {
				p = pp + "/" + p
			}
		}
		pathOf[id] = p
		return p
	}
	var notes []importNote
	var dirs []string
	var skipped []string
	ids := make([]string, 0, len(items))
	for id := range items {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	resRE := regexp.MustCompile(`\(:/([0-9a-f]{32})\)`)
	for _, id := range ids {
		it := items[id]
		if it.meta["type_"] == "2" {
			if p := folderPath(id, 0); p != "" && !slices.Contains(dirs, p) {
				dirs = append(dirs, p)
			}
			continue
		}
		if it.meta["type_"] != "1" {
			continue
		}
		if it.meta["encryption_applied"] == "1" {
			skipped = append(skipped, id)
			continue
		}
		title, body, _ := strings.Cut(it.body, "\n")
		body = strings.TrimLeft(body, "\n")
		text := "# " + strings.TrimSpace(title) + "\n\n" + body
		n := importNote{dir: folderPath(it.meta["parent_id"], 0), files: map[string][]byte{}}
		text = resRE.ReplaceAllStringFunc(text, func(m string) string {
			rid := resRE.FindStringSubmatch(m)[1]
			content, ok := resources[rid]
			if !ok {
				return m
			}
			name := rid
			if r, ok := items[rid]; ok {
				if t := strings.TrimSpace(strings.SplitN(r.body, "\n", 2)[0]); t != "" {
					name = t
				}
			}
			ref := "res/" + rid + "/" + fileName(name, rid)
			n.files[ref] = content
			// In <…> as Export writes it: the name may have spaces or brackets.
			return "(<" + ref + ">)"
		})
		n.text = text
		notes = append(notes, n)
	}
	return notes, dirs, skipped, nil
}
