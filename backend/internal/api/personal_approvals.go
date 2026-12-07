package api

// personalRunApproval is an approval of the run's chain as an answer sees
// it when it begins (personalRunCtx).
type personalRunApproval struct {
	ID, Ref, Key, State, RunID string
}

// ---------- routes ----------
