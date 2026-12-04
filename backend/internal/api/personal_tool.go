package api

import (
	"context"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// Prepare is read-only and deterministic for side effects. Apply receives the exact, freshly
// rebuilt preview that was approved. It revalidates resource permissions on the native operation.
type personalTool struct {
	// EffectKey binds idempotency to a native object across different submissions.
	EffectKey      func(auth.User, pa.Request, pa.Preview) string
	SourceKinds    []string
	ID, Title, App string
	// Class (1.83, AP E.2) is the risk class: read, own_low, own_change or
	// critical; empty here is filled from personalCapClasses at start.
	Class     string
	Sensitive bool
	// Answer marks a tool with Apply whose result is an answer, not an
	// action (chat.cloud): no tick at its end (1.50).
	Answer  bool
	Default pa.Level // shipped ceiling, otherwise never; personal default ask or never
	// Preferred is the personal level while the account chose none; empty
	// is ask (1.45: reading for the model may start at auto).
	Preferred pa.Level
	// Describe words what a waiting read will look at, for its permission
	// card; nil shows the prompt (1.45).
	Describe func(pa.Request) string
	// MustApprove forces the approval of one concrete preview whatever the
	// level says (1.45: a whole series, a dangerous call of the catalog).
	MustApprove func(pa.Preview) bool
	Available   func(auth.User) error
	Check       func(context.Context, auth.User, pa.Request) error
	Prepare     func(context.Context, auth.User, pa.Request) (pa.Preview, error)
	Apply       func(context.Context, auth.User, pa.Request, pa.Preview) (pa.Result, error)
}

// Registered by package init only. Each factory binds native handlers of one Server.
var personalToolFactories []func(*Server) []personalTool

func registerPersonalTools(f func(*Server) []personalTool) {
	personalToolFactories = append(personalToolFactories, f)
}
