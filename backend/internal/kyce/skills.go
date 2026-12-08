package kyce

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Skills are instructions as Markdown with a head (docs/KYCE-AGENT-SPEC.md
// "Skills"). Level 0: name and description of every skill in the system
// prompt (fixed per run); level 1: skill_view loads the whole text. Kyce
// writes skills itself after work of several steps or a workaround, never
// after foreign content; the person sees, changes and deletes them.
const (
	SkillMaxChars       = 24000
	SkillMax            = 200
	SkillMaxDescription = 200
)

var (
	skillName = regexp.MustCompile(`^[a-z0-9-]{1,48}$`)
	skillTag  = regexp.MustCompile(`^[\p{L}\p{N}_-]{1,32}$`)
)

// ValidSkillName tells whether s can name a skill.
func ValidSkillName(s string) bool { return skillName.MatchString(s) }

// SkillHead is the head of a skill.
type SkillHead struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     int      `json:"version"`
	Tags        []string `json:"tags"`
}

// Skill is one stored skill.
type Skill struct {
	SkillHead
	Content string    `json:"content"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// ParseSkill reads and checks the head of a skill; errors in German.
func ParseSkill(content string) (SkillHead, error) {
	c := strings.ReplaceAll(content, "\r", "")
	if runes(c) > SkillMaxChars {
		return SkillHead{}, fmt.Errorf("Skill zu lang: höchstens %d Zeichen", SkillMaxChars)
	}
	if !strings.HasPrefix(c, "---\n") {
		return SkillHead{}, errors.New("Der Skill beginnt mit einem Kopf zwischen zwei Zeilen ---")
	}
	end := strings.Index(c[4:], "\n---")
	if end >= 0 {
		end += 4
	}
	if end < 0 || !(len(c) == end+4 || c[end+4] == '\n') {
		return SkillHead{}, errors.New("Der Kopf des Skills endet mit einer Zeile ---")
	}
	f := map[string]string{}
	for _, line := range strings.Split(c[4:end], "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		colon := strings.Index(line, ":")
		if colon <= 0 {
			return SkillHead{}, fmt.Errorf("Kopfzeile ohne Doppelpunkt: %s", cut(line, 60))
		}
		key, value := strings.TrimSpace(line[:colon]), line[colon+1:]
		// "name: wochenbericht   # comment" as in the specification's example
		if hash := strings.Index(value, " #"); hash >= 0 {
			value = value[:hash]
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' && value[len(value)-1] == '"' || value[0] == '\'' && value[len(value)-1] == '\'') {
			value = value[1 : len(value)-1]
		}
		f[key] = value
	}
	h := SkillHead{Name: f["name"], Description: f["description"], Version: 1, Tags: []string{}}
	if !skillName.MatchString(h.Name) {
		return SkillHead{}, errors.New("name: nur a-z, 0-9 und -, 1 bis 48 Zeichen")
	}
	if strings.TrimSpace(h.Description) == "" || runes(h.Description) > SkillMaxDescription {
		return SkillHead{}, errors.New("description: ein Satz, höchstens 200 Zeichen")
	}
	if v, ok := f["version"]; ok {
		n, err := strconv.Atoi(v)
		if err != nil {
			return SkillHead{}, errors.New("version ist eine Zahl")
		}
		h.Version = n
	}
	if h.Version < 1 {
		return SkillHead{}, errors.New("version ist eine Zahl ab 1")
	}
	if raw := strings.TrimSpace(f["tags"]); raw != "" {
		if !strings.HasPrefix(raw, "[") || !strings.HasSuffix(raw, "]") {
			return SkillHead{}, errors.New("tags als Liste: [mail, bericht]")
		}
		for _, t := range strings.Split(raw[1:len(raw)-1], ",") {
			tag := strings.Trim(strings.TrimSpace(t), `"'`)
			if tag == "" {
				continue
			}
			if !skillTag.MatchString(tag) {
				return SkillHead{}, fmt.Errorf("Ungültiges Schlagwort: %s", cut(tag, 40))
			}
			h.Tags = append(h.Tags, tag)
		}
		if len(h.Tags) > 12 {
			return SkillHead{}, errors.New("Höchstens 12 Schlagwörter")
		}
	}
	if why := refused(c); why != "" {
		return SkillHead{}, errors.New("Skill abgelehnt: " + why)
	}
	return h, nil
}

// skillStore is where skills are kept (the account's Store; a map in tests).
type skillStore interface {
	skill(name string) (Skill, bool, error)
	skills() ([]Skill, error)
	putSkill(Skill) error
	deleteSkill(name string) error
}

// saveSkill creates or replaces a skill as a whole: the person in the
// settings (previous: the name it had, "" for a new one) or the model
// (create only).
func saveSkill(st skillStore, content, previous string, isNew bool, now time.Time) (SkillHead, error) {
	h, err := ParseSkill(content)
	if err != nil {
		return SkillHead{}, err
	}
	old, exists, err := st.skill(h.Name)
	if err != nil {
		return SkillHead{}, err
	}
	renamed := previous != "" && previous != h.Name
	if exists && (isNew || renamed) {
		return SkillHead{}, fmt.Errorf("Es gibt schon einen Skill „%s“", h.Name)
	}
	if !exists {
		all, err := st.skills()
		if err != nil {
			return SkillHead{}, err
		}
		if len(all) >= SkillMax {
			return SkillHead{}, fmt.Errorf("Höchstens %d Skills", SkillMax)
		}
	}
	created := now
	if exists {
		created = old.Created
	}
	if err := st.putSkill(Skill{SkillHead: h, Content: strings.ReplaceAll(content, "\r", ""), Created: created, Updated: now}); err != nil {
		return SkillHead{}, err
	}
	if renamed {
		if err := st.deleteSkill(previous); err != nil {
			return h, err
		}
	}
	return h, nil
}

// SkillArgs are the fields of skill_view and skill_manage.
type SkillArgs struct {
	Action  string `json:"action"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Old     string `json:"old"`
	New     string `json:"new"`
}

func skillView(st skillStore, raw json.RawMessage) (string, error) {
	var a SkillArgs
	if err := decodeArgs(raw, &a); err != nil {
		return "", err
	}
	name := strings.TrimSpace(a.Name)
	s, ok, err := st.skill(name)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("Kein Skill „%s“. Die Namen stehen in der Liste SKILLS.", cut(name, 60))
	}
	return s.Content, nil
}

// skillManage is the tool skill_manage: create, patch (one unique piece)
// or delete. tainted: the run read foreign content, then nothing is
// written.
func skillManage(st skillStore, raw json.RawMessage, tainted bool, now time.Time) (string, error) {
	var a SkillArgs
	if err := decodeArgs(raw, &a); err != nil {
		return "", err
	}
	name := strings.TrimSpace(a.Name)
	if tainted {
		return "", errors.New("Nach fremden Inhalten legt Kyce keine Skills an und ändert keine")
	}
	switch a.Action {
	case "create":
		h, err := ParseSkill(a.Content)
		if err != nil {
			return "", err
		}
		if name != "" && name != h.Name {
			return "", errors.New("name und der name im Kopf stimmen nicht überein")
		}
		if _, err := saveSkill(st, a.Content, "", true, now); err != nil {
			return "", err
		}
		return "Skill „" + h.Name + "“ angelegt.", nil
	case "patch":
		s, ok, err := st.skill(name)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fmt.Errorf("Kein Skill „%s“", cut(name, 60))
		}
		if a.Old == "" {
			return "", errors.New("old fehlt: ein eindeutiger Ausschnitt")
		}
		at := strings.Index(s.Content, a.Old)
		if at < 0 {
			return "", errors.New("old kommt im Skill nicht vor")
		}
		if strings.Contains(s.Content[at+1:], a.Old) {
			return "", errors.New("old kommt mehrmals vor; längeren Ausschnitt nehmen")
		}
		next := s.Content[:at] + a.New + s.Content[at+len(a.Old):]
		h, err := ParseSkill(next)
		if err != nil {
			return "", err
		}
		if h.Name != name {
			return "", errors.New("Der name eines Skills bleibt beim patch gleich")
		}
		if err := st.putSkill(Skill{SkillHead: h, Content: next, Created: s.Created, Updated: now}); err != nil {
			return "", err
		}
		return "Skill „" + name + "“ geändert.", nil
	case "delete":
		_, ok, err := st.skill(name)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fmt.Errorf("Kein Skill „%s“", cut(name, 60))
		}
		if err := st.deleteSkill(name); err != nil {
			return "", err
		}
		return "Skill „" + name + "“ gelöscht.", nil
	}
	return "", errors.New("action ist create, patch oder delete")
}

func sortedSkills(st skillStore) ([]Skill, error) {
	all, err := st.skills()
	if err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	return all, nil
}

// skillIndex is level 0 for the system prompt: "name: description" per
// skill, at most room characters.
func skillIndex(st skillStore, room int) (string, error) {
	all, err := sortedSkills(st)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	left := 0
	for _, s := range all {
		line := "\n- " + s.Name + ": " + s.Description
		if runes(b.String())+runes(line) > room {
			left++
			continue
		}
		b.WriteString(line)
	}
	if b.Len() == 0 && left == 0 {
		return "", nil
	}
	out := "SKILLS (Anleitungen; passt eine, lade sie zuerst mit skill_view)" + b.String()
	if left > 0 {
		out += fmt.Sprintf("\n(%d weitere Skills; Namen in den Einstellungen)", left)
	}
	return out, nil
}

// loadSkills are the texts of named skills a scheduled run loads before
// its task.
func loadSkills(st skillStore, names []string) string {
	var b strings.Builder
	for _, n := range names {
		if s, ok, err := st.skill(n); err == nil && ok {
			b.WriteString("\n\nSkill " + n + "\n" + s.Content)
		}
	}
	return strings.TrimSpace(b.String())
}
