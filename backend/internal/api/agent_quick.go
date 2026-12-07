package api

import (
	"context"
)

// Quick commands of the KI-Agent (0.95): what agent.ParseQuick read from a
// message becomes one step here – a service of Home Assistant for exactly
// the device that was named, or a reminder. The step runs through the
// toolbox of the account, so the released devices, the rules per device
// and the rights decide as they do for the model; nothing here knows more
// than the model's tools would.

// personsWordsKey marks the context of a quick command: its steps come
// from the person's own message, read by ParseQuick, never from the model.
type personsWordsKey struct{}

// personsWords reports a step of a quick command (a reminder the person
// typed: "Erinnere mich in 20 Minuten an die Pizza"). It plans without a
// card and without the marks of the chat also in a chat that read outside
// content (A-1): the text is the person's.
func personsWords(ctx context.Context) bool {
	v, _ := ctx.Value(personsWordsKey{}).(bool)
	return v
}
