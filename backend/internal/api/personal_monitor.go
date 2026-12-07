package api

// 1.83 (AP G): monitoring rules of the personal Agent. An owner or
// administrator keeps rules (thresholds, states, SMART trends, RAID,
// containers, log patterns) in the account file; titand evaluates them
// every minute in RAM (personal_monitor_eval.go), alarms by push and, on
// request, lets the Agent analyse the cause in a run without the person.
// Users never get the rules, the routes or the tools.

// ---------- templates (G.4) ----------

// ---------- changes (routes and the Agent's tools) ----------

// ---------- routes ----------

// ---------- the Agent's tools ----------

const (
	personalMonitorRead   = "nas.monitor.read"
	personalMonitorChange = "nas.monitor.change"
)
