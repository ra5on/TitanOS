package api

// The volume of the KI-Agent (PLAN 58). Everything the agent keeps lives
// on one volume: the private part below .titanos/agent (chats with
// thoughts and steps, memory, approvals, schedules, attachments) and the
// share KI-Agent (chats as Markdown, projects, documents, skills, notes,
// the sandbox's work folder). It is chosen when the agent is switched on
// and can be moved later: titand copies everything, checks the copy,
// switches over and only then removes the old files. Until the switch the
// old volume stays the valid one; while it moves, the agent is paused.
