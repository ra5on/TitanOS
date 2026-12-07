package agent

import (
	"encoding/json"
)

// Quick commands (0.95, owner 15 Nov 2026): a message that says in so many
// words what to switch – "Wohnzimmerlicht an", "Stehlampe auf 40 Prozent",
// "Ist der Fernseher an?", "Erinnere mich in 10 Minuten an die Pizza" –
// needs no model. TitanOS reads it itself and runs the one step through
// the same tools and rights as the model would; whatever it cannot read
// for certain goes to the model as before.

// Quick intents.
const (
	QuickOn     = "on"
	QuickOff    = "off"
	QuickLevel  = "level" // brightness in percent
	QuickOpen   = "open"
	QuickClose  = "close"
	QuickState  = "state"
	QuickRemind = "remind"
	QuickScene  = "scene" // activate a scene
	QuickTemp   = "temp"  // target temperature, Value in tenths of a degree
)

// QuickIntent is what a message asks for, as far as words can tell. Name
// is the device as the person called it; whether such a device exists is
// decided later.
type QuickIntent struct {
	Kind string
	Name string
	// Value: percent for QuickLevel, minutes for QuickRemind.
	Value int
	// Text of a reminder.
	Text string
	// English: the message was English (the answer follows it).
	English bool
}

// QuickStep is the one step of a quick command and what to say after it.
type QuickStep struct {
	Tool string
	Args json.RawMessage
	// Say makes the answer from the result of the step; "" hands the
	// message to the model after all (the step stays in the chat).
	Say func(result string) string
}
