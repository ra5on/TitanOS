package api

// Gruppe „Dokumente und Fristen“ (PLAN 54-D): Dokumenten-Gedächtnis,
// Fristenwächter, Papierkram-Autopilot. Every part is off by default:
// owners and administrators switch it on for the NAS (agentDocsNAS), then
// every account switches it on for itself and chooses its folders, its
// deadline mode and its mailbox (agentDocsMine, agentPaperMine).
//
//	agent_docs_index.go     reading the folders at night, the index, search
//	agent_docs_deadline.go  deadlines as suggestions or reminders
//	agent_docs_paper.go     the inbox folder, the mailbox, filing, overview
//
// The index and the paperwork log live in .titanos/docs/<account> on the
// agent's volume (root, 0700), never on the stick and never in RAM only.

// agentDocsNAS: whether the functions are there at all.
type agentDocsNAS struct {
	Enabled   bool `json:"enabled,omitempty"`
	Deadlines bool `json:"deadlines,omitempty"`
	Paper     bool `json:"paper,omitempty"`
	// At is when the folders are read each night (default 03:00).
	At string `json:"at,omitempty"`
}
