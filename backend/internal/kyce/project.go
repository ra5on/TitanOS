package kyce

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

// Projects (owner 09.12.2026, as Kyce for Android 0.27): a name, a color,
// notes, a checklist, references to files of the NAS and the chats of the
// project. A chat of a project gives the model the project's notes and
// list as context, and the tool project ticks off its points ("Bremsen
// sind fertig"). Kept in projects.json of the account's folder.
const (
	ProjectMax      = 100
	ProjectItems    = 200
	ProjectFiles    = 50
	projectName     = 60
	projectNotes    = 4000
	projectItemText = 200
	fileProjects    = "projects.json"
)

// ProjectColors are the colors a project can have (as the Android app).
var ProjectColors = []string{"#544cf2", "#0a84ff", "#30b0c7", "#34c759", "#ff9f0a", "#ff453a", "#bf5af2", "#8e8e93"}

// Project is one project of an account.
type Project struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	Color   string        `json:"color"`
	Notes   string        `json:"notes"`
	Items   []ProjectItem `json:"items"`
	Files   []ProjectFile `json:"files"`
	Created time.Time     `json:"created"`
	Updated time.Time     `json:"updated"`
}

// ProjectItem is a point of the checklist.
type ProjectItem struct {
	ID   string    `json:"id"`
	Text string    `json:"text"`
	Done bool      `json:"done"`
	At   time.Time `json:"at,omitzero"`
	// By: "Kyce" when the model ticked it, "" the person.
	By string `json:"by,omitempty"`
}

// ProjectFile is a reference to a file of the NAS the account may read
// (nothing is copied; Kyce reads it with the file tools and the person's
// rights).
type ProjectFile struct {
	ID    string    `json:"id"`
	Root  string    `json:"root"`
	Path  string    `json:"path"`
	Name  string    `json:"name"`
	Size  int64     `json:"size,omitempty"`
	Added time.Time `json:"added"`
}

// Open counts the points not done yet.
func (p Project) Open() int {
	n := 0
	for _, it := range p.Items {
		if !it.Done {
			n++
		}
	}
	return n
}

var colorRe = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// ProjectInput are the fields the person (or the tool) sets; nil leaves a
// field as it is.
type ProjectInput struct {
	Name  *string        `json:"name"`
	Color *string        `json:"color"`
	Notes *string        `json:"notes"`
	Items *[]ProjectItem `json:"items"`
}

// projectText checks a text that later goes into the system prompt of
// every run of the project: no invisible characters, nothing that looks
// like an instruction to Kyce; from the model also no secrets.
func projectText(what, text string, model bool) error {
	why := refused(text)
	if why == "" && model && toolCall.MatchString(text) {
		why = "enthält einen Werkzeugaufruf"
	}
	if why != "" && (model || !strings.HasPrefix(why, "enthält ein Geheimnis")) {
		return fmt.Errorf("%s abgelehnt: %s", what, why)
	}
	return nil
}

func oneLine(s string) string { return strings.TrimSpace(spaces.ReplaceAllString(s, " ")) }

// apply puts the fields of in into p.
func (p *Project) apply(in ProjectInput, model bool, now time.Time) error {
	if in.Name != nil {
		name := oneLine(*in.Name)
		if name == "" || runes(name) > projectName {
			return errors.New("Name mit 1 bis 60 Zeichen")
		}
		if err := projectText("Name", name, model); err != nil {
			return err
		}
		p.Name = name
	}
	if in.Color != nil {
		c := strings.ToLower(strings.TrimSpace(*in.Color))
		if !colorRe.MatchString(c) {
			return errors.New("Farbe als #rrggbb")
		}
		p.Color = c
	}
	if in.Notes != nil {
		notes := strings.TrimSpace(strings.ReplaceAll(*in.Notes, "\r", ""))
		if runes(notes) > projectNotes {
			return errors.New("Notizen: höchstens 4000 Zeichen")
		}
		if err := projectText("Notizen", notes, model); err != nil {
			return err
		}
		p.Notes = notes
	}
	if in.Items != nil {
		old := map[string]ProjectItem{}
		for _, it := range p.Items {
			old[it.ID] = it
		}
		var items []ProjectItem
		for _, it := range *in.Items {
			text := oneLine(it.Text)
			if text == "" {
				continue
			}
			if runes(text) > projectItemText {
				return errors.New("Ein Punkt hat höchstens 200 Zeichen")
			}
			if err := projectText("Punkt", text, model); err != nil {
				return err
			}
			was, known := old[it.ID]
			if !known || !ValidChatID(it.ID) {
				it.ID = NewID()
			}
			it.Text = text
			if known && was.Done == it.Done {
				it.At, it.By = was.At, was.By
			} else if it.Done || known {
				it.At, it.By = now, ""
			} else {
				it.At, it.By = time.Time{}, ""
			}
			items = append(items, it)
		}
		if len(items) > ProjectItems {
			return fmt.Errorf("Höchstens %d Punkte je Projekt", ProjectItems)
		}
		p.Items = items
	}
	if p.Items == nil {
		p.Items = []ProjectItem{}
	}
	if p.Files == nil {
		p.Files = []ProjectFile{}
	}
	p.Updated = now
	return nil
}

// ApplyItems puts the person's checklist into p (checked as by the form).
func ApplyItems(p *Project, items []ProjectItem, now time.Time) error {
	return p.apply(ProjectInput{Items: &items}, false, now)
}

// ---------- store ----------

type projectsFile struct {
	Projects []Project `json:"projects"`
}

func (s *Store) projectsLocked() ([]Project, error) {
	var f projectsFile
	err := s.with(false, func(root *os.Root) error { return readJSON(root, fileProjects, &f, 8<<20) })
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if f.Projects == nil {
		f.Projects = []Project{}
	}
	return f.Projects, nil
}

func (s *Store) writeProjectsLocked(list []Project) error {
	return s.with(true, func(root *os.Root) error {
		return volumedata.WriteJSON(root, fileProjects, projectsFile{Projects: list})
	})
}

// Projects are the account's projects, last changed first.
func (s *Store) Projects() ([]Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.projectsLocked()
	slices.SortStableFunc(list, func(a, b Project) int { return b.Updated.Compare(a.Updated) })
	return list, err
}

// Project is one project (ErrNotFound without it).
func (s *Store) Project(id string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.projectsLocked()
	if err != nil {
		return Project{}, err
	}
	if i := slices.IndexFunc(list, func(p Project) bool { return p.ID == id }); i >= 0 {
		return list[i], nil
	}
	return Project{}, noProject(id)
}

// UpdateProject changes one project under the store's lock (id "" makes a
// new one); fn may change it freely, then it is written.
func (s *Store) UpdateProject(id string, fn func(*Project) error) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateProjectLocked(id, fn)
}

func (s *Store) updateProjectLocked(id string, fn func(*Project) error) (Project, error) {
	list, err := s.projectsLocked()
	if err != nil {
		return Project{}, err
	}
	var p Project
	i := -1
	if id == "" {
		if len(list) >= ProjectMax {
			return Project{}, fmt.Errorf("Höchstens %d Projekte", ProjectMax)
		}
		now := time.Now()
		p = Project{ID: NewID(), Color: ProjectColors[0], Items: []ProjectItem{}, Files: []ProjectFile{}, Created: now, Updated: now}
	} else {
		if i = slices.IndexFunc(list, func(p Project) bool { return p.ID == id }); i < 0 {
			return Project{}, noProject(id)
		}
		p = list[i]
	}
	if err := fn(&p); err != nil {
		return Project{}, err
	}
	if p.Name == "" {
		return Project{}, errors.New("Name mit 1 bis 60 Zeichen")
	}
	if i < 0 {
		list = append(list, p)
	} else {
		list[i] = p
	}
	if err := s.writeProjectsLocked(list); err != nil {
		return Project{}, err
	}
	return p, nil
}

// SaveProject creates (id "") or changes a project with the person's
// fields.
func (s *Store) SaveProject(id string, in ProjectInput, now time.Time) (Project, error) {
	if id == "" && in.Name == nil {
		return Project{}, errors.New("Name mit 1 bis 60 Zeichen")
	}
	return s.UpdateProject(id, func(p *Project) error { return p.apply(in, false, now) })
}

// DeleteProject removes a project together with its schedules (in one
// step under the store's lock) and tells how many schedules went. Its
// chats stay.
func (s *Store) DeleteProject(id string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.projectsLocked()
	if err != nil {
		return 0, err
	}
	i := slices.IndexFunc(list, func(p Project) bool { return p.ID == id })
	if i < 0 {
		return 0, noProject(id)
	}
	sched, err := s.schedulesLocked()
	if err != nil {
		return 0, err
	}
	keep := slices.DeleteFunc(slices.Clone(sched), func(x Schedule) bool { return x.Project == id })
	gone := len(sched) - len(keep)
	if gone > 0 {
		if err := s.with(true, func(root *os.Root) error {
			return volumedata.WriteJSON(root, fileSchedules, scheduleFile{Schedules: keep})
		}); err != nil {
			return 0, err
		}
		s.schedules = slices.Clone(keep)
	}
	if err := s.writeProjectsLocked(slices.Delete(list, i, i+1)); err != nil {
		return gone, err
	}
	return gone, nil
}

// ResolveProject is the id of the project raw names (its id or its name,
// case aside), "" for none.
func (s *Store) ResolveProject(raw string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.resolveProjectLocked(raw)
}

func (s *Store) resolveProjectLocked(raw string) (string, error) {
	r := strings.TrimSpace(raw)
	if r == "" {
		return "", nil
	}
	list, err := s.projectsLocked()
	if err != nil {
		return "", err
	}
	for _, p := range list {
		if p.ID == r {
			return p.ID, nil
		}
	}
	for _, p := range list {
		if norm(p.Name) == norm(r) {
			return p.ID, nil
		}
	}
	return "", notFound{"Kein Projekt „" + cut(r, 60) + "“"}
}

func noProject(id string) error {
	return notFound{"Kein Projekt „" + cut(id, 60) + "“"}
}

// ---------- the chat's context ----------

// ProjectContext is what the model knows about the project of a chat, as
// plain lines for the system prompt; "" without the project.
func ProjectContext(p Project, zone *time.Location) string {
	var b strings.Builder
	b.WriteString("Projekt „" + p.Name + "“.")
	if p.Notes != "" {
		b.WriteString("\nNotizen: " + cut(p.Notes, 1200))
	}
	var open, done []string
	for _, it := range p.Items {
		if it.Done {
			d := it.Text
			if !it.At.IsZero() {
				d += " (" + it.At.In(zone).Format("02.01.2006") + ")"
			}
			done = append(done, d)
		} else {
			open = append(open, it.Text)
		}
	}
	if len(open) > 0 {
		b.WriteString("\nOffen: " + strings.Join(open, "; "))
	}
	if len(done) > 0 {
		b.WriteString("\nErledigt: " + strings.Join(done, "; "))
	}
	if len(open) == 0 && len(done) == 0 {
		b.WriteString("\nDie Liste ist noch leer.")
	}
	if len(p.Files) > 0 {
		var names []string
		for _, f := range p.Files {
			names = append(names, f.Name+" (root "+f.Root+", path "+f.Path+")")
		}
		b.WriteString("\nDateien im Projekt (lesen mit den Werkzeugen für Dateien): " + strings.Join(names, "; "))
	}
	return b.String()
}

// ---------- the tool project ----------

// ProjectArgs are the fields of the tool project (as the card tool of the
// Android app): op create (name, items), add (item, project), done, undo,
// remove (item, project), list (project).
type ProjectArgs struct {
	Op      string `json:"op"`
	Project string `json:"project"`
	Item    string `json:"item"`
	Items   string `json:"items"`
	Name    string `json:"name"`
}

// ProjectTool is the description of the tool project for the model. It is
// a tool of TitanOS and of the Android app, not of docs/agent-tools.json
// (on Android a card tool).
func ProjectTool() ToolDef {
	return ToolDef{Name: "project", Description: "Projekte der Person mit Notizen und Checkliste. op list (Stand eines Projekts), create (name, items: Punkte durch Komma), add (item: ein oder mehrere Punkte durch Komma), done (item abhaken, wenn die Person sagt, dass etwas erledigt ist, etwa „Bremsen sind fertig“), undo (item wieder offen) oder remove (item von der Liste nehmen). project: Name des Projekts; im Chat eines Projekts ab Werk dieses. Beispiel: {\"op\":\"done\",\"item\":\"Bremsen\"}",
		Params: obj(map[string]any{
			"op":      enum("list, create, add, done, undo oder remove", "list", "create", "add", "done", "undo", "remove"),
			"project": str("Name des Projekts (im Projekt-Chat weglassen)."),
			"item":    str("Der Punkt der Liste (add, done, undo, remove)."),
			"items":   str("Punkte durch Komma (create)."),
			"name":    str("Name des neuen Projekts (create)."),
		}, "op")}
}

// ProjectAct is the kind of action of a call of project (read, write,
// delete): removing a point counts as deleting.
func ProjectAct(args json.RawMessage) string {
	var a ProjectArgs
	_ = json.Unmarshal(args, &a)
	switch a.Op {
	case "list", "":
		return "read"
	case "remove":
		return "delete"
	}
	return "write"
}

var itemSplit = regexp.MustCompile(`\s*(?:,|;|\n|(?:^|\s)und(?:\s|$))\s*`)

func splitItems(s string) []string {
	var out []string
	for _, x := range itemSplit.Split(s, -1) {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// pickProject is the project a call means: named, the chat's own one, or
// the one changed last.
func pickProject(list []Project, named, own string) (int, error) {
	if strings.TrimSpace(named) != "" {
		n := norm(named)
		for i, p := range list {
			if p.ID == named || norm(p.Name) == n {
				return i, nil
			}
		}
		for i, p := range list {
			if pn := norm(p.Name); pn != "" && (strings.Contains(pn, n) || strings.Contains(n, pn)) {
				return i, nil
			}
		}
		return -1, notFound{"Kein Projekt „" + cut(named, 60) + "“ gefunden."}
	}
	if own != "" {
		for i, p := range list {
			if p.ID == own {
				return i, nil
			}
		}
		// A chat of a deleted project never changes another project.
		return -1, notFound{"Das Projekt dieses Chats gibt es nicht mehr."}
	}
	if len(list) == 0 {
		return -1, notFound{"Es gibt noch kein Projekt. Lege eins mit op create an."}
	}
	best := 0
	for i, p := range list {
		if p.Updated.After(list[best].Updated) {
			best = i
		}
	}
	return best, nil
}

// bestItem is the point meant by words: exact, then contained, then the
// most shared words.
func bestItem(items []ProjectItem, words string) int {
	w := norm(words)
	best, score := -1, 0
	for i, it := range items {
		t := norm(it.Text)
		sc := 0
		switch {
		case t == w:
			sc = 100
		case w != "" && (strings.Contains(t, w) || strings.Contains(w, t)):
			sc = 50
		default:
			have := map[string]bool{}
			for _, x := range strings.Fields(t) {
				have[x] = true
			}
			for _, x := range strings.Fields(w) {
				if runes(x) > 3 && have[x] {
					sc += 10
				}
			}
		}
		if sc > score {
			best, score = i, sc
		}
	}
	return best
}

func projectSummary(p Project) string {
	var b strings.Builder
	b.WriteString("**" + p.Name + "**")
	if p.Notes != "" {
		b.WriteString("\n" + cut(p.Notes, 400))
	}
	var open, done []string
	for _, it := range p.Items {
		if it.Done {
			done = append(done, it.Text)
		} else {
			open = append(open, it.Text)
		}
	}
	if len(open) > 0 {
		b.WriteString("\n\nOffen:\n- " + strings.Join(open, "\n- "))
	}
	if len(done) > 0 {
		b.WriteString("\n\nErledigt:\n- " + strings.Join(done, "\n- "))
	}
	if len(open) == 0 && len(done) == 0 {
		b.WriteString("\n\nDie Liste ist noch leer.")
	}
	return b.String()
}

// ProjectToolRun runs the tool project; own is the project of the chat the
// tool is called in ("" none).
func (s *Store) ProjectToolRun(raw json.RawMessage, own string, now time.Time) (string, error) {
	var a ProjectArgs
	if err := decodeArgs(raw, &a); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if a.Op == "create" {
		name := oneLine(a.Name)
		var items []ProjectItem
		for _, x := range splitItems(a.Items) {
			items = append(items, ProjectItem{Text: x})
		}
		p, err := s.updateProjectLocked("", func(p *Project) error {
			return p.apply(ProjectInput{Name: &name, Items: &items}, true, now)
		})
		if err != nil {
			return "", err
		}
		out := "Projekt **" + p.Name + "** angelegt"
		if len(p.Items) > 0 {
			out += fmt.Sprintf(" mit %d Punkten", len(p.Items))
		}
		return out + ". Die Person findet es in Kyce unter Projekte.", nil
	}
	list, err := s.projectsLocked()
	if err != nil {
		return "", err
	}
	i, err := pickProject(list, a.Project, own)
	if err != nil {
		return "", err
	}
	p := list[i]
	switch a.Op {
	case "list", "":
		return projectSummary(p), nil
	case "add":
		var added []string
		items := slices.Clone(p.Items)
		for _, x := range splitItems(a.Item) {
			items = append(items, ProjectItem{Text: x})
			added = append(added, oneLine(x))
		}
		if len(added) == 0 {
			return "", errors.New("item fehlt: welcher Punkt auf die Liste soll")
		}
		if _, err := s.updateProjectLocked(p.ID, func(q *Project) error {
			return q.apply(ProjectInput{Items: &items}, true, now)
		}); err != nil {
			return "", err
		}
		return strings.Join(added, ", ") + " steht jetzt auf der Liste von **" + p.Name + "**.", nil
	case "done", "undo", "remove":
		k := bestItem(p.Items, a.Item)
		if k < 0 {
			return "„" + cut(a.Item, 100) + "“ steht nicht auf der Liste von **" + p.Name + "**.", nil
		}
		it := p.Items[k]
		var open int
		if _, err := s.updateProjectLocked(p.ID, func(q *Project) error {
			if a.Op == "remove" {
				q.Items = slices.Delete(slices.Clone(q.Items), k, k+1)
			} else {
				q.Items = slices.Clone(q.Items)
				q.Items[k].Done, q.Items[k].At, q.Items[k].By = a.Op == "done", now, "Kyce"
			}
			q.Updated = now
			open = q.Open()
			return nil
		}); err != nil {
			return "", err
		}
		switch a.Op {
		case "done":
			if open == 0 {
				return "Abgehakt: **" + it.Text + "**. Damit ist **" + p.Name + "** komplett erledigt.", nil
			}
			return fmt.Sprintf("Abgehakt: **%s**. Offen in %s: %d.", it.Text, p.Name, open), nil
		case "undo":
			return "**" + it.Text + "** ist wieder offen.", nil
		}
		return "**" + it.Text + "** von der Liste genommen.", nil
	}
	return "", errors.New("op ist list, create, add, done, undo oder remove")
}

// ProjectSummary is the sentence of an approval card for the tool project.
func ProjectSummary(raw json.RawMessage) string {
	var a ProjectArgs
	_ = json.Unmarshal(raw, &a)
	in := ""
	if strings.TrimSpace(a.Project) != "" {
		in = " in „" + cut(oneLine(a.Project), 60) + "“"
	}
	item := "„" + cut(oneLine(a.Item), 200) + "“"
	switch a.Op {
	case "create":
		out := "Kyce möchte das Projekt „" + cut(oneLine(a.Name), 60) + "“ anlegen"
		if a.Items != "" {
			out += " mit: " + cut(oneLine(a.Items), 250)
		}
		return out
	case "add":
		return "Kyce möchte" + in + " auf die Liste setzen: " + item
	case "done":
		return "Kyce möchte" + in + " abhaken: " + item
	case "undo":
		return "Kyce möchte" + in + " wieder öffnen: " + item
	case "remove":
		return "Kyce möchte" + in + " von der Liste nehmen: " + item
	}
	return "Kyce möchte ein Projekt lesen"
}
