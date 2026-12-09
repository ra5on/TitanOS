package kyce

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

// Opener opens the private folder of one account (create: make it when
// missing). Without create and without the folder it answers
// fs.ErrNotExist. release ends the hold against a move of the folder to
// another volume (volumedata.Home.Use).
type Opener func(create bool) (root *os.Root, release func(), err error)

// Feature is the folder of Kyce below .titanos on the system data volume:
// .titanos/kyce-agent/<account>-<id>/. Not .titanos/kyce, which held the
// data of the Kyce containers of 1.92/1.93 (retired separately).
const Feature = "kyce-agent"

// ErrNotFound is a chat, skill or schedule that is not there.
var ErrNotFound = errors.New("kyce: not found")

// Store keeps the data of one account's Kyce in its private folder on the
// system data volume (docs/KYCE.md "Speicher"):
//
//	memory.json         the two texts of the memory
//	skills/<name>.json  one skill each
//	schedules.json      the schedules (also kept in RAM)
//	chats.json          the list of chats (titles, times)
//	chats/<id>.json     one chat with its messages and summary
//
// Every call opens the folder, works and closes it again: nothing stays
// open while the folder may move.
type Store struct {
	open Opener
	mu   sync.Mutex
	// schedules in RAM after the first read (nil: not read yet).
	schedules []Schedule
}

// NewStore makes the store over the account's folder.
func NewStore(open Opener) *Store { return &Store{open: open} }

const (
	fileMemory    = "memory.json"
	fileSchedules = "schedules.json"
	fileChats     = "chats.json"
	dirChats      = "chats"
	dirSkills     = "skills"
	maxSmall      = 1 << 20
	maxChatFile   = 16 << 20
)

// with runs fn on the account's folder; a missing folder without create
// gives fn a nil root.
func (s *Store) with(create bool, fn func(root *os.Root) error) error {
	root, release, err := s.open(create)
	if errors.Is(err, fs.ErrNotExist) && !create {
		return fn(nil)
	}
	if err != nil {
		return err
	}
	defer release()
	defer root.Close()
	return fn(root)
}

// sub opens a folder below root (made when create).
func sub(root *os.Root, name string, create bool) (*os.Root, error) {
	if create {
		if err := root.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	st, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("kyce: %s is not a folder", name)
	}
	return root.OpenRoot(name)
}

func readJSON(root *os.Root, name string, v any, limit int64) error {
	if root == nil {
		return fs.ErrNotExist
	}
	return volumedata.ReadJSON(root, name, v, limit)
}

// ---------- memory ----------

// Memory reads the memory (empty without one).
func (s *Store) Memory() (Memory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memoryLocked()
}

func (s *Store) memoryLocked() (Memory, error) {
	var m Memory
	err := s.with(false, func(root *os.Root) error { return readJSON(root, fileMemory, &m, maxSmall) })
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return m, err
}

// UpdateMemory changes the memory under the store's lock; fn reports
// whether to write.
func (s *Store) UpdateMemory(fn func(*Memory) (bool, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.memoryLocked()
	if err != nil {
		return err
	}
	write, err := fn(&m)
	if err != nil || !write {
		return err
	}
	return s.with(true, func(root *os.Root) error { return volumedata.WriteJSON(root, fileMemory, m) })
}

// MemoryTool runs the tool memory.
func (s *Store) MemoryTool(args json.RawMessage) (string, error) {
	var out string
	err := s.UpdateMemory(func(m *Memory) (bool, error) {
		var changed bool
		var err error
		out, changed, err = m.Apply(args)
		return changed, err
	})
	return out, err
}

// ---------- skills ----------

type lockedSkills struct{ s *Store }

func (l lockedSkills) skill(name string) (Skill, bool, error) {
	var sk Skill
	if !skillName.MatchString(name) {
		return sk, false, nil
	}
	err := l.s.with(false, func(root *os.Root) error {
		if root == nil {
			return fs.ErrNotExist
		}
		dir, err := sub(root, dirSkills, false)
		if err != nil {
			return err
		}
		defer dir.Close()
		return volumedata.ReadJSON(dir, name+".json", &sk, maxSmall)
	})
	if errors.Is(err, fs.ErrNotExist) {
		return sk, false, nil
	}
	return sk, err == nil, err
}

func (l lockedSkills) skills() ([]Skill, error) {
	var out []Skill
	err := l.s.with(false, func(root *os.Root) error {
		if root == nil {
			return nil
		}
		dir, err := sub(root, dirSkills, false)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer dir.Close()
		entries, err := fs.ReadDir(dir.FS(), ".")
		if err != nil {
			return err
		}
		for _, e := range entries {
			name, ok := strings.CutSuffix(e.Name(), ".json")
			if !ok || !skillName.MatchString(name) || !e.Type().IsRegular() {
				continue
			}
			var sk Skill
			if volumedata.ReadJSON(dir, e.Name(), &sk, maxSmall) == nil && sk.Name == name {
				out = append(out, sk)
			}
		}
		return nil
	})
	return out, err
}

func (l lockedSkills) putSkill(sk Skill) error {
	return l.s.with(true, func(root *os.Root) error {
		dir, err := sub(root, dirSkills, true)
		if err != nil {
			return err
		}
		defer dir.Close()
		return volumedata.WriteJSON(dir, sk.Name+".json", sk)
	})
}

func (l lockedSkills) deleteSkill(name string) error {
	if !skillName.MatchString(name) {
		return ErrNotFound
	}
	return l.s.with(false, func(root *os.Root) error {
		if root == nil {
			return nil
		}
		dir, err := sub(root, dirSkills, false)
		if err != nil {
			return err
		}
		defer dir.Close()
		err = dir.Remove(name + ".json")
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

// Skills are all skills by name.
func (s *Store) Skills() ([]Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return sortedSkills(lockedSkills{s})
}

// Skill is one skill (ErrNotFound without it).
func (s *Store) Skill(name string) (Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk, ok, err := lockedSkills{s}.skill(name)
	if err == nil && !ok {
		err = ErrNotFound
	}
	return sk, err
}

// SaveSkill is the person's edit: create (previous "") or replace the skill
// that had the name previous.
func (s *Store) SaveSkill(content, previous string, now time.Time) (SkillHead, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if previous != "" {
		if _, ok, err := (lockedSkills{s}).skill(previous); err != nil || !ok {
			if err == nil {
				err = ErrNotFound
			}
			return SkillHead{}, err
		}
	}
	return saveSkill(lockedSkills{s}, content, previous, previous == "", now)
}

// DeleteSkill removes a skill (ErrNotFound without it).
func (s *Store) DeleteSkill(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok, err := (lockedSkills{s}).skill(name); err != nil || !ok {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	return lockedSkills{s}.deleteSkill(name)
}

// SkillView runs the tool skill_view.
func (s *Store) SkillView(args json.RawMessage) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return skillView(lockedSkills{s}, args)
}

// SkillManage runs the tool skill_manage.
func (s *Store) SkillManage(args json.RawMessage, tainted bool, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return skillManage(lockedSkills{s}, args, tainted, now)
}

// SkillIndex is level 0 of the skills for the system prompt.
func (s *Store) SkillIndex(room int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return skillIndex(lockedSkills{s}, room)
}

// LoadSkills are the texts of the named skills.
func (s *Store) LoadSkills(names []string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return loadSkills(lockedSkills{s}, names)
}

// ---------- schedules ----------

type scheduleFile struct {
	Schedules []Schedule `json:"schedules"`
}

func (s *Store) schedulesLocked() ([]Schedule, error) {
	if s.schedules != nil {
		return slices.Clone(s.schedules), nil
	}
	var f scheduleFile
	err := s.with(false, func(root *os.Root) error { return readJSON(root, fileSchedules, &f, maxSmall) })
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	s.schedules = f.Schedules
	if s.schedules == nil {
		s.schedules = []Schedule{}
	}
	return slices.Clone(s.schedules), nil
}

// Schedules are the account's schedules, oldest first (read once, then
// from RAM).
func (s *Store) Schedules() ([]Schedule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.schedulesLocked()
}

// UpdateSchedules changes the schedules under the store's lock and writes
// them when fn reports a change.
func (s *Store) UpdateSchedules(fn func([]Schedule) ([]Schedule, bool, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.schedulesLocked()
	if err != nil {
		return err
	}
	next, write, err := fn(list)
	if err != nil || !write {
		return err
	}
	if next == nil {
		next = []Schedule{}
	}
	if err := s.with(true, func(root *os.Root) error {
		return volumedata.WriteJSON(root, fileSchedules, scheduleFile{Schedules: next})
	}); err != nil {
		return err
	}
	s.schedules = slices.Clone(next)
	return nil
}

// ---------- chats ----------

type chatsFile struct {
	Chats []ChatInfo `json:"chats"`
}

func (s *Store) indexLocked(root *os.Root) ([]ChatInfo, error) {
	var f chatsFile
	err := readJSON(root, fileChats, &f, maxChatFile)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return f.Chats, err
}

// Chats is the list of chats, newest first.
func (s *Store) Chats() ([]ChatInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []ChatInfo
	err := s.with(false, func(root *os.Root) error {
		var err error
		out, err = s.indexLocked(root)
		return err
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	if out == nil {
		out = []ChatInfo{}
	}
	return out, err
}

func readChat(root *os.Root, id string) (*Chat, error) {
	if root == nil || !ValidChatID(id) {
		return nil, ErrNotFound
	}
	dir, err := sub(root, dirChats, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	var c Chat
	err = volumedata.ReadJSON(dir, id+".json", &c, maxChatFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if c.ID != id {
		return nil, ErrNotFound
	}
	return &c, nil
}

// Chat reads one chat (ErrNotFound without it).
func (s *Store) Chat(id string) (*Chat, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var c *Chat
	err := s.with(false, func(root *os.Root) error {
		var err error
		c, err = readChat(root, id)
		return err
	})
	return c, err
}

// AllChats reads every chat (for the search), newest first.
func (s *Store) AllChats() ([]*Chat, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Chat
	err := s.with(false, func(root *os.Root) error {
		list, err := s.indexLocked(root)
		if err != nil {
			return err
		}
		for _, info := range list {
			if c, err := readChat(root, info.ID); err == nil {
				out = append(out, c)
			}
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, err
}

// UpdateChat changes one chat under the store's lock (a new one when id is
// "" or not there and create is set) and writes it with the list.
func (s *Store) UpdateChat(id string, create bool, fn func(*Chat) error) (*Chat, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out *Chat
	err := s.with(true, func(root *os.Root) error {
		c, err := readChat(root, id)
		isNew := false
		if errors.Is(err, ErrNotFound) && create {
			if id == "" {
				id = NewID()
			}
			c, isNew = &Chat{ID: id, Kind: KindChat, Messages: []Message{}}, true
		} else if err != nil {
			return err
		}
		list, err := s.indexLocked(root)
		if err != nil {
			return err
		}
		if isNew && len(list) >= MaxChats {
			return ErrTooManyChats
		}
		if err := fn(c); err != nil {
			return err
		}
		if len(c.Messages) > MaxMessages {
			return ErrChatFull
		}
		if c.Created.IsZero() {
			c.Created = time.Now()
		}
		if c.Updated.IsZero() {
			c.Updated = c.Created
		}
		dir, err := sub(root, dirChats, true)
		if err != nil {
			return err
		}
		defer dir.Close()
		if err := volumedata.WriteJSON(dir, c.ID+".json", c); err != nil {
			return err
		}
		info := c.Info()
		if i := slices.IndexFunc(list, func(x ChatInfo) bool { return x.ID == c.ID }); i >= 0 {
			list[i] = info
		} else {
			list = append(list, info)
		}
		if err := volumedata.WriteJSON(root, fileChats, chatsFile{Chats: list}); err != nil {
			return err
		}
		out = c
		return nil
	})
	return out, err
}

// DeleteChat removes a chat (ErrNotFound without it).
func (s *Store) DeleteChat(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.with(false, func(root *os.Root) error {
		if root == nil || !ValidChatID(id) {
			return ErrNotFound
		}
		list, err := s.indexLocked(root)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(list, func(x ChatInfo) bool { return x.ID == id })
		if i < 0 {
			return ErrNotFound
		}
		dir, err := sub(root, dirChats, false)
		if err == nil {
			err = dir.Remove(id + ".json")
			dir.Close()
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		list = slices.Delete(list, i, i+1)
		return volumedata.WriteJSON(root, fileChats, chatsFile{Chats: list})
	})
}

// Errors of the store's limits.
var (
	ErrTooManyChats = fmt.Errorf("kyce: at most %d chats", MaxChats)
	ErrChatFull     = fmt.Errorf("kyce: at most %d messages in a chat", MaxMessages)
)
