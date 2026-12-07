package api

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/storage"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// PLAN 53: the agent as more than a chat bot. Every account sets for itself
// how much the agent does on its own (initiative.json in its private agent
// folder): thinking about the day's chats at night, watching the NAS,
// forecasts, events, learning skills, caring for its memory, personality,
// whether its own tasks may wake a sleeping disk and where it searches.
// What it finds waits in "Vorschläge" (inbox.json) until the person says yes.
// Work in the background never wakes a sleeping disk.

type agentFolderRef struct {
	Root string `json:"root"`
	Path string `json:"path"`
}

type agentInitiative struct {
	Level       string           `json:"level"`
	Reflect     bool             `json:"reflect"`
	ReflectAt   string           `json:"reflectAt"`
	Confirm     bool             `json:"confirm"`
	MorningNote bool             `json:"morningNote"`
	Watch       bool             `json:"watch"`
	Forecast    bool             `json:"forecast"`
	Events      []string         `json:"events"`
	Wake        string           `json:"wake"`
	Search      []agentFolderRef `json:"search"`
	QuietFrom   string           `json:"quietFrom"`
	QuietTo     string           `json:"quietTo"`
	GPUMinutes  int              `json:"gpuMinutes"`
	Weekly      bool             `json:"weekly"`
	MemoryAuto  bool             `json:"memoryAuto"`
	Conflicts   bool             `json:"conflicts"`
	FadeMonths  int              `json:"fadeMonths"`
	LearnSkills bool             `json:"learnSkills"`
	Length      string           `json:"length"`
	Tone        string           `json:"tone"`
	Name        string           `json:"name"`
	Icon        string           `json:"icon"`
	// State kept by titand.
	LastReflect time.Time      `json:"lastReflect,omitzero"`
	Learned     []string       `json:"learned,omitempty"`
	Flows       map[string]int `json:"flows,omitempty"`
}

func defaultInitiative() agentInitiative {
	return agentInitiative{Level: "suggest", Reflect: true, ReflectAt: "03:30", Confirm: true, MorningNote: true,
		Watch: true, Forecast: true, Events: []string{"usb", "update"}, Wake: "wake", Search: []agentFolderRef{},
		QuietFrom: "22:00", QuietTo: "07:00", GPUMinutes: 30, Weekly: true, MemoryAuto: true, Conflicts: true,
		FadeMonths: 6, LearnSkills: true, Length: "normal", Tone: "casual"}
}

// agentInitiativeOf is the old Agent's choice of how much it does on its
// own; since 1.92 its settings are gone and the defaults count (the wake
// rule of sleeping disks among them).
func (s *Server) agentInitiativeOf(string) (agentInitiative, error) {
	return defaultInitiative(), nil
}

// ---------- Vorschläge ----------

// ---------- memory care ----------

// ---------- tools: sleeping disks and search places ----------

// agentAsleep tells whether a disk of the volume behind a root is asleep,
// from what titand already knows (lsblk and its own standby list; no disk
// is touched).
func (s *Server) agentAsleep(ctx context.Context, user auth.User, rootID string) bool {
	env := s.agentEnv()
	if env.storage == nil || rootID == "" {
		return false
	}
	root, err := s.catalogRoot(user, rootID)
	if err != nil || root.Volume == "" {
		return false
	}
	st, err := env.storage.DiskSleepStatus(ctx)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(st.DiskStatus, func(d storage.DiskSleepDisk) bool { return d.Volume == root.Volume && d.State == "asleep" })
}

var agentFileTools = []string{"files_search", "files_list", "file_read", "document_read", "files_read_text", "backup_files", "image_view"}

// initiativeCheck applies the account's choices to a file tool: whether it
// may wake a sleeping disk (background chats never do) and where it searches.
func (b *agentToolbox) initiativeCheck(ctx context.Context, chat *agent.Chat, name string, args json.RawMessage, mode *string) error {
	if !slices.Contains(agentFileTools, name) {
		return nil
	}
	var a struct{ Root string }
	_ = json.Unmarshal(args, &a)
	in, err := b.s.agentInitiativeOf(b.user.Name)
	if err != nil {
		in = defaultInitiative()
	}
	if name == "files_search" && len(in.Search) > 0 && a.Root != "" &&
		!slices.ContainsFunc(in.Search, func(f agentFolderRef) bool { return f.Root == a.Root }) && !namedInChat(chat, a.Root) {
		return toolcatalog.Errorf("%s is not one of the person's search places (Einstellungen › Eigeninitiative); search it only when the person names it", a.Root)
	}
	if !b.s.agentAsleep(ctx, b.user, a.Root) {
		return nil
	}
	background := chat == nil || chat.Origin == "event" || chat.Origin == "reflect" || isMorningReport(chat)
	wake := in.Wake
	// A planned task may choose for itself (PLAN 72); empty keeps the account's choice.
	if w := b.s.scheduleWake(b.user.Name, chat); w != "" {
		wake = w
	}
	switch {
	case background || wake == "never":
		return toolcatalog.Errorf("the disk of %s is asleep and must not be woken now; tell the person and try later", a.Root)
	case wake == "ask":
		*mode = agent.Stricter(*mode, agent.ModeAsk)
	}
	return nil
}

// scheduleWake was the wake choice of the old Agent's planned tasks; 1.92
// has none, so a chat keeps the account's choice.
func (s *Server) scheduleWake(string, *agent.Chat) string { return "" }

// namedInChat: the last message of the person names the root ("Backup").
func namedInChat(chat *agent.Chat, root string) bool {
	if chat == nil {
		return false
	}
	name := strings.ToLower(root[strings.LastIndex(root, "/")+1:])
	for i := len(chat.Entries) - 1; i >= 0; i-- {
		if chat.Entries[i].Role == "user" {
			return strings.Contains(strings.ToLower(chat.Entries[i].Content), name)
		}
	}
	return false
}

// ---------- watch and events ----------

// ---------- forecast ----------

// ---------- learning skills ----------

// isMorningReport: the morning report counts as work in the background.
func isMorningReport(chat *agent.Chat) bool {
	return chat != nil && chat.Origin == "schedule" && len(chat.Entries) > 0 && strings.HasPrefix(chat.Entries[0].Content, "Morgenbericht:")
}
