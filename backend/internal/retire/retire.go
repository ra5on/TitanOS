// Package retire takes away what a removed feature of TitanOS left on the
// NAS (1.92: Nod, the old KI-Agent and the Kyce mirror; docs/KYCE-APP.md),
// once and only after the release that removed it has proved itself.
//
// A fall-back to the release before must still find everything: the work
// waits until the running system and its app are confirmed and then a
// further week (Grace), in which "Zurück zur vorigen Version" stays a way
// back with the data. /config/system/retired.json notes when this release
// was first seen and which steps are done; it is written twice per step at
// most, never in a loop.
package retire

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"slices"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

// Grace is how long a settled release waits before it takes anything away.
const Grace = 7 * 24 * time.Hour

const stateFile = "system/retired.json"

// Step is the work for one removed feature. Do must be idempotent: a
// restart in the middle runs it again from the start. An error leaves the
// step open for the next hour.
type Step struct {
	Name string
	Do   func(ctx context.Context) error
}

// Runner does the steps.
type Runner struct {
	Store *config.Store
	Steps []Step
	// Settled reports whether the running system and app are confirmed
	// (no system or app update on trial or pending).
	Settled func() bool
	// Now is time.Now unless a test sets it.
	Now func() time.Time
	// Every is how often Run looks again (an hour unless a test sets it).
	Every time.Duration

	// st is the state as read once from the stick, then kept in RAM: the
	// hourly look reads no /config.
	st     state
	loaded bool
}

type state struct {
	// Settled is when this release was first seen settled.
	Settled time.Time `json:"settled"`
	Done    []string  `json:"done,omitempty"`
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Run looks once at the start and then every hour until all steps are
// done or ctx ends.
func (r *Runner) Run(ctx context.Context) {
	every := r.Every
	if every <= 0 {
		every = time.Hour
	}
	for {
		if r.Once(ctx) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// Once does what is due now and reports whether nothing is left.
func (r *Runner) Once(ctx context.Context) bool {
	if !r.loaded {
		var st state
		if err := r.Store.ReadJSON(stateFile, &st); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("retire: state not readable; nothing is taken away", "err", err)
			return false
		}
		r.st, r.loaded = st, true
	}
	s := &r.st
	open := false
	for _, step := range r.Steps {
		if !slices.Contains(s.Done, step.Name) {
			open = true
		}
	}
	if !open {
		return true
	}
	if r.Settled == nil || !r.Settled() {
		return false
	}
	now := r.now()
	if s.Settled.IsZero() {
		s.Settled = now
		if err := r.Store.WriteJSON(stateFile, s); err != nil {
			slog.Warn("retire: state not saved", "err", err)
		}
		return false
	}
	if now.Sub(s.Settled) < Grace {
		return false
	}
	left := false
	for _, step := range r.Steps {
		if slices.Contains(s.Done, step.Name) {
			continue
		}
		if err := step.Do(ctx); err != nil {
			slog.Warn("retire: step not finished; again in an hour", "step", step.Name, "err", err)
			left = true
			continue
		}
		slog.Info("retire: removed what was left", "step", step.Name)
		s.Done = append(s.Done, step.Name)
		if err := r.Store.WriteJSON(stateFile, s); err != nil {
			slog.Warn("retire: state not saved", "err", err)
		}
	}
	return !left
}
