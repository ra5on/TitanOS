package agent

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"time"
)

// A run takes the chat as it is, asks the model, makes the calls it wants
// and asks again, until the model answers without a call, a call waits for
// the person, the step or time limit is reached or the person stops it.
// Every step is saved at once, so a chat never claims more than happened;
// a run that titand did not finish (restart, update) is marked interrupted
// at start.
//
// What makes it an agent rather than a question-answer loop (PLAN 55):
// the context is kept within the model's window by summarising older parts
// (context.go), the model keeps a plan (plan_update), errors of Ollama and
// broken calls are retried or handed back, repeated calls are caught, at a
// limit the agent reports where it stands, a change is checked before the
// answer, tools come by area (tools_load) and a subtask runs on a fresh
// context (task_delegate).

// Prepared is a call that was checked and planned but not run.
type Prepared struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
	// Plan is what runs on approval, exactly; tools without a plan run
	// again with the same arguments.
	Plan      json.RawMessage `json:"plan,omitempty"`
	Level     string          `json:"level,omitempty"`
	Summary   string          `json:"summary,omitempty"`
	Area      string          `json:"area,omitempty"`
	Mode      string          `json:"mode"`
	Untrusted bool            `json:"untrusted,omitempty"`
	// Kind is read, create, change or agent (policy.go).
	Kind string `json:"kind,omitempty"`
	// Draft: the right of the action is "Nur Vorschläge" (1.13): the tool
	// makes a draft and writes nothing. Set by Prepare only, never from the
	// arguments; such a call never waits for approval.
	Draft bool `json:"draft,omitempty"`
	// Why the step asks although its rights would let it run (1.15,
	// 115-3): "pim" after mail, calendar or contacts were read, "outside"
	// after other outside content. Shown on the card in words.
	Why string `json:"why,omitempty"`
}

// Outcome is what a call returned.
type Outcome struct {
	Text    string
	Sources []Source
	Files   []FileRef
	// Note is shown as its own line ("memory": something remembered).
	Note, NoteText string
	// Choices end the turn with a question and buttons.
	Choices []string
	// Question is the text that goes with the choices.
	Question string
	// Draft is what a tool made instead of writing (1.13): the page shows
	// a card "Öffnen und bearbeiten".
	Draft *Draft
}

// Toolbox is what package api hands in: the tools of the account with the
// policy applied.
type Toolbox interface {
	Specs(chat *Chat) []ToolSpec
	Prepare(ctx context.Context, chat *Chat, name string, args json.RawMessage) (Prepared, error)
	Execute(ctx context.Context, chat *Chat, p Prepared) (Outcome, error)
}

// Event goes to the open pages of a chat while it runs.
type Event struct {
	Type string `json:"type"`
	// thinking/content: a streamed piece; entry: a saved line; state:
	// the chat state; approval: the pending step; step: a call starts;
	// reset: forget what streamed in (the round is asked again); plan:
	// the plan changed.
	Text  string     `json:"text,omitempty"`
	Entry *Entry     `json:"entry,omitempty"`
	State string     `json:"state,omitempty"`
	Error string     `json:"error,omitempty"`
	Wait  *Pending   `json:"pending,omitempty"`
	Step  *Entry     `json:"step,omitempty"`
	Plan  []PlanStep `json:"plan,omitempty"`
}

// Runner runs one chat.
type Runner struct {
	Ollama    *Ollama
	Model     string
	Think     any
	Context   int
	KeepAlive string
	MaxSteps  int
	// MaxTime ends a run after this long with a report (0: no limit).
	MaxTime time.Duration
	// Window is the context length the model really has (num_ctx, or what
	// Ollama loaded it with); 0 is unknown and keeps the whole chat.
	Window int
	// Probe finds the window when it is not known yet (what Ollama loaded
	// the model with); asked until it answers.
	Probe func(context.Context) int
	// LazyTools offers the core tools and tools_load instead of all.
	LazyTools bool
	// Delegate offers task_delegate (never inside a subtask).
	Delegate bool
	// System is the system prompt for this run (prompt.go).
	System string
	Tools  Toolbox
	Emit   func(Event)
	Save   func(*Chat) error
	// Now replaces the clock in tests.
	Now func() time.Time
	// Retry is the wait before a new try (tests make it short).
	Retry time.Duration
}

// MaxResultText is how much of a tool result goes back to the model.
const MaxResultText = 12000

// MaxStoredResult is how much of a tool result the chat keeps (PLAN 59): the
// model sees at most MaxResultText of it anyway, and a chat with several
// listings of megabytes grew past what the store reads back.
const MaxStoredResult = 64 << 10

// Pager is a Toolbox that can say which tools take an offset for their
// next page; the note of a cut list names an offset only for those.
type Pager interface {
	Paged(name string) bool
}

// ErrBusy is a chat that already runs.
var ErrBusy = errors.New("agent: chat is running")

// skippedWaiting is the result of the calls of a round that were not made
// because an earlier call of the same round waits for the person.
const skippedWaiting = "Not run: an earlier step of this round waits for the person. Call again later if still needed."

// TakeSkipped cuts the entries of the calls that were not made off the end
// of a waiting chat and returns them. Whoever answers the waiting step
// adds its result (or the note of the "no") first and these after it: the
// model gets the results in the order of its calls. With two calls of the
// same tool it otherwise took "not run" for the result of the first and
// the real result for the second (0.99).
func (c *Chat) TakeSkipped() []Entry {
	at := len(c.Entries)
	for at > 0 && c.Entries[at-1].Role == "tool" && c.Entries[at-1].Result == skippedWaiting {
		at--
	}
	skipped := slices.Clone(c.Entries[at:])
	c.Entries = c.Entries[:at:at]
	return skipped
}

// editedNote is what the model reads for a step the person took into a
// program's editor (1.13).
const editedNote = "The person opened this step in the program to edit and finish it there themselves; it did not run. Do not repeat it."

// DeclineToEdit answers a waiting step with "no" because the person takes
// it into the program's editor ("Öffnen und bearbeiten", 1.13): the note
// of the "no" (id noteID) carries the draft, before the calls of the round
// that were not made. The caller saves the chat before anything else, so
// that the program finds the draft at once, and then runs it on.
func (c *Chat) DeclineToEdit(id, noteID string, d *Draft, at time.Time) error {
	p := c.Pending
	if p == nil || p.ID != id || d == nil {
		return ErrNotFound
	}
	skipped := c.TakeSkipped()
	c.Pending = nil
	c.Entries = append(c.Entries, Entry{ID: noteID, At: at, Role: "note", Note: "declined", Tool: p.Tool, Summary: p.Summary, Draft: d, Content: editedNote})
	c.Entries = append(c.Entries, skipped...)
	c.Updated = at
	return nil
}

// claimDone are words that say a change has happened (German and
// English); claimNot are the words around them that say it has not or
// will only happen.
var (
	claimDone = regexp.MustCompile(`(?i)\b(gelöscht|verschoben|gesendet|versendet|verschickt|abgeschickt|eingetragen|angelegt|gespeichert|erledigt|entfernt|deleted|moved|sent|saved|created|removed)\b`)
	claimNot  = regexp.MustCompile(`(?i)\b(nicht|noch nicht|kein|keine|erst|sobald|wenn|wird|werden|würde|kannst|vorschlag|entwurf|karte|not|yet|once|when|will|would|draft|suggestion|card)\b`)
)

// claimSoon is a promise that a change happens right now ("wird gleich
// eingetragen"). 1.83: "wird"/"werden" no longer excuse it – only a real
// negation or condition does (claimSoonNot), as an answer without a tool
// call that says so passed for done before.
var (
	claimSoon    = regexp.MustCompile(`(?i)\b(?:wird|werden)\s+(?:gleich|jetzt|sofort|sogleich)\s+(?:eingetragen|angelegt|gesetzt|erinnert)\b`)
	claimSoonNot = regexp.MustCompile(`(?i)\b(nicht|noch nicht|kein|keine|erst|sobald|wenn|würde|kannst|not|yet|once|when|would)\b`)
)

// ClaimsDone reports whether an answer says a change happened in a
// sentence that does not also say it has not (yet): "Die Mail wurde
// gelöscht." counts, "Sobald du bestätigst, wird sie gelöscht." does not.
func ClaimsDone(text string) bool {
	for _, sentence := range regexp.MustCompile(`[.!?\n]+`).Split(text, -1) {
		if claimDone.MatchString(sentence) && !claimNot.MatchString(sentence) {
			return true
		}
		if claimSoon.MatchString(sentence) && !claimSoonNot.MatchString(sentence) {
			return true
		}
	}
	return false
}
