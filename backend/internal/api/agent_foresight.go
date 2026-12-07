package api

// Gruppe „Vorausschau“ (PLAN 54-V): Was-wäre-wenn and Hardware-Berater,
// for the whole NAS, owners and administrators only, both off by default.
//
//	Was-wäre-wenn    computes on a model of the NAS built from what titand
//	                 holds in RAM (storage status, cached SMART values,
//	                 cached backup states); changes nothing, wakes nothing.
//	Hardware-Berater judges the SMART history and samples of memory, CPU,
//	                 volumes and graphics card, nightly (agent_foresight_advisor.go).

// agentWhatIf: the switch of Was-wäre-wenn.
type agentWhatIf struct {
	Enabled bool `json:"enabled,omitempty"`
}

// agentAdvisor are the settings of the Hardware-Berater. Predict and
// Bottlenecks are on unless switched off (nil is on, so an agent.json
// without them means the owner's answer); Prices needs the web search and
// the monthly report a notification channel, both off by default.
type agentAdvisor struct {
	Enabled     bool  `json:"enabled,omitempty"`
	Predict     *bool `json:"predict,omitempty"`
	Bottlenecks *bool `json:"bottlenecks,omitempty"`
	Prices      bool  `json:"prices,omitempty"`
	Monthly     bool  `json:"monthly,omitempty"`
	// At is the time of the nightly run, HH:MM; empty is 03:30, the
	// agent's own default thinking time.
	At string `json:"at,omitempty"`
}
