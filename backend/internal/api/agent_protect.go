package api

import "github.com/ra5on/TitanOS/backend/internal/protect"

// The settings of the group „Schutz“ (PLAN 54-S) as the old Agent kept them;
// 1.92 runs none of it.

type agentGuard struct {
	Enabled bool   `json:"enabled,omitempty"`
	Mode    string `json:"mode,omitempty"`
	// Thresholds per share and device within WindowSec (0: value ab Werk).
	Known     int `json:"known,omitempty"`
	Renames   int `json:"renames,omitempty"`
	Rewrites  int `json:"rewrites,omitempty"`
	Notes     int `json:"notes,omitempty"`
	WindowSec int `json:"windowSec,omitempty"`
	QuietSec  int `json:"quietSec,omitempty"`
	// Exclude are shares that are not watched (e.g. a backup target).
	Exclude []string `json:"exclude,omitempty"`
	// NoPreSnapshots switches off the hourly snapshot taken while a Btrfs
	// volume is written to anyway (the point to go back to).
	NoPreSnapshots bool `json:"noPreSnapshots,omitempty"`
}

type agentHandbook struct {
	Enabled bool `json:"enabled,omitempty"`
	// Probes adds the results of the backup restore probes (off ab Werk).
	Probes bool `json:"probes,omitempty"`
	// WithContacts adds Contacts (off ab Werk).
	WithContacts bool              `json:"withContacts,omitempty"`
	Contacts     []protect.Contact `json:"contacts,omitempty"`
}

type agentEmergency struct {
	Enabled bool             `json:"enabled,omitempty"`
	Persons []protect.Person `json:"persons,omitempty"`
	// Code lets an owner print a one-time code per person that grants at
	// once (off ab Werk).
	Code bool `json:"code,omitempty"`
}
