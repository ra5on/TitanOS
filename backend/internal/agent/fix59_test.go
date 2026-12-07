package agent

import (
	"context"
	"encoding/json"
)

// askRead is a read of outside content that needs an approval.
type askRead struct{ fakeTools }

func (a *askRead) Prepare(ctx context.Context, chat *Chat, name string, args json.RawMessage) (Prepared, error) {
	if name == "readask" {
		return Prepared{Tool: name, Args: args, Mode: ModeAsk, Untrusted: true, Summary: "read"}, nil
	}
	return a.fakeTools.Prepare(ctx, chat, name, args)
}
