package kyce

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// Chat is one conversation of an account with its Kyce. A turn is a
// message of the person and the answer of the run it started; the steps
// of a run (tool calls with their results, approvals) are messages of
// role "tool" between them. Only the turns go into later histories: a call
// is never split from its result.
type Chat struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Kind    string    `json:"kind"` // chat, scheduled, assist
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	// Schedule is the schedule a scheduled chat belongs to.
	Schedule string `json:"schedule,omitempty"`
	// Project is the project the chat belongs to ("" none); it stays when
	// the project is deleted (the tool project then refuses).
	Project  string    `json:"project,omitempty"`
	Messages []Message `json:"messages"`
	Summary  *Summary  `json:"summary,omitempty"`
	Pinned   bool      `json:"pinned,omitempty"`
}

// Chat kinds.
const (
	KindChat      = "chat"
	KindScheduled = "scheduled"
	KindAssist    = "assist"
)

// Message is one entry of a chat.
type Message struct {
	ID   string    `json:"id"`
	Role string    `json:"role"` // user, assistant, tool
	Time time.Time `json:"time"`
	// Run is the run that wrote it (the person's message: the run it
	// started).
	Run      string `json:"run,omitempty"`
	Content  string `json:"content,omitempty"`
	Thinking string `json:"thinking,omitempty"`
	// Status of an answer: running, done, stopped, failed, interrupted.
	Status string `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
	// Tool is the step of a "tool" message.
	Tool *Step `json:"tool,omitempty"`
	// Foreign: the answer was written after foreign content (tainted run).
	Foreign bool `json:"foreign,omitempty"`
}

// Step is one tool call of a run with what came of it.
type Step struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
	// State: done, failed, refused (rights or rules), asking (waiting for
	// the person), denied (the person said no), expired (no answer in
	// time).
	State   string `json:"state"`
	Result  string `json:"result,omitempty"`
	Summary string `json:"summary,omitempty"`
	// Approval is the id of the approval card while it waits.
	Approval string `json:"approval,omitempty"`
	// Foreign: the result is foreign content (it tainted the run).
	Foreign bool `json:"foreign,omitempty"`
}

// Summary is the summary of the older part of a long chat
// (docs/KYCE-AGENT-SPEC.md "Verdichtung langer Chats").
type Summary struct {
	Text string `json:"text,omitempty"`
	// Upto is the time of the newest summarised turn.
	Upto    time.Time `json:"upto,omitzero"`
	Turns   int       `json:"turns,omitempty"`
	Foreign bool      `json:"foreign,omitempty"`
	Failed  int       `json:"failed,omitempty"`
	Retry   time.Time `json:"retry,omitzero"`
	Error   string    `json:"error,omitempty"`
}

// Turn is a question of the person with the finished answer to it.
type Turn struct {
	Question, Answer string
	Time             time.Time
	Run              string
	Foreign          bool
}

// Turns are the finished turns of a chat, oldest first.
func (c *Chat) Turns() []Turn {
	var out []Turn
	open := map[string]int{}
	for _, m := range c.Messages {
		switch m.Role {
		case "user":
			out = append(out, Turn{Question: m.Content, Time: m.Time, Run: m.Run})
			open[m.Run] = len(out) - 1
		case "assistant":
			i, ok := open[m.Run]
			if !ok || m.Status != "done" || strings.TrimSpace(m.Content) == "" {
				continue
			}
			out[i].Answer, out[i].Foreign = m.Content, m.Foreign
			out[i].Time = m.Time
		}
	}
	done := out[:0]
	for _, t := range out {
		if strings.TrimSpace(t.Question) != "" && strings.TrimSpace(t.Answer) != "" {
			done = append(done, t)
		}
	}
	return done
}

// ChatInfo is a chat in the list, without its messages.
type ChatInfo struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Kind     string    `json:"kind"`
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated"`
	Messages int       `json:"messages"`
	Schedule string    `json:"schedule,omitempty"`
	Project  string    `json:"project,omitempty"`
	Pinned   bool      `json:"pinned,omitempty"`
	// Running: a run of the chat is going on (set by package api).
	Running bool `json:"running,omitempty"`
}

// Info is the chat in the list.
func (c *Chat) Info() ChatInfo {
	return ChatInfo{ID: c.ID, Title: c.Title, Kind: c.Kind, Created: c.Created, Updated: c.Updated, Messages: len(c.Messages), Schedule: c.Schedule, Project: c.Project, Pinned: c.Pinned}
}

var chatID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// ValidChatID tells whether s can name a chat or run.
func ValidChatID(s string) bool { return chatID.MatchString(s) }

// NewID makes the id of a chat, message or run.
func NewID() string { return newID() }

// TitleOf makes a chat's title from its first question.
func TitleOf(question string) string {
	t := strings.TrimSpace(spaces.ReplaceAllString(question, " "))
	if t == "" {
		return "Neuer Chat"
	}
	return cut(t, 80)
}

// MaxTitle is the longest title of a chat.
const MaxTitle = 120

// Limits of the store.
const (
	MaxChats    = 1000
	MaxMessages = 4000
	MaxQuestion = 32 << 10
)
