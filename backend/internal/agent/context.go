package agent

// Keeping the work within the model (PLAN 55): a small local model has a
// small window, and Ollama cuts a too long request at the front, where the
// rules are. So the runner measures, summarises older parts in time, keeps
// a plan, offers tools by area and runs subtasks on a fresh context.

// PlanStep is one point of the plan the agent keeps for a task.
type PlanStep struct {
	Text string `json:"text"`
	Done bool   `json:"done,omitempty"`
}

// Explainer is a toolbox that can say why an area has no tools for the
// account right now (a service switched off, no right, nothing connected;
// 1.10). The model reads it with tools_load instead of guessing.
type Explainer interface {
	Missing() map[string]string
}
