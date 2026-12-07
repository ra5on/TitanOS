package api

// 1.83 (AP E-a, E.2/E.4/E.6): rights of runs without the person. A run of
// a task, a NAS message, a monitor rule or a continuation follows the
// person's level of each capability AND the level of its risk class in
// "Selbstständige Läufe" (Settings.Unattended), after foreign content also
// the level "Nach fremden Inhalten". Interactive chats are unchanged. The
// hard rules (Sensitive, MustApprove, personalExcluded, destroy, the
// secret filter) stay where they are and are not routed through here.

// personalClassRule marks web.free and change.free: rules for other
// capabilities, no capability of their own, hence no risk class.
const personalClassRule = "rule"

// ---------- foreign content by kind (E.4) ----------

// ---------- the level of one call ----------

// ---------- origin of arguments (E.6, a heuristic) ----------

// ---------- settings ----------
