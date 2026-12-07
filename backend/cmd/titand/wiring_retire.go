package main

import (
	"github.com/ra5on/TitanOS/backend/internal/retire"
	command "github.com/ra5on/TitanOS/backend/internal/run"
)

// startRetire takes away what removed features left on the NAS, a week
// after this release is confirmed (package retire); never in the
// development mode, which changes no disks.
func (w *titand) startRetire() {
	if w.opts.dev || w.updates == nil {
		return
	}
	r := &retire.Runner{
		Store: w.store,
		Settled: func() bool {
			status := w.updates.Status()
			return !status.Unconfirmed && status.Pending == nil && !status.App.Trial
		},
		Steps: []retire.Step{
			retire.Nod(w.store, command.Exec{}, w.containers.DataRoot, w.handler.RevokeToken),
			retire.Agent(w.store, func() ([]string, int) {
				mounted := w.volumes.Mounted()
				points := make([]string, 0, len(mounted))
				for _, v := range mounted {
					points = append(points, w.volumes.MountPoint(v))
				}
				return points, len(w.volumes.Names()) - len(mounted)
			}),
		},
	}
	ctx := w.ctx
	w.background(func() { r.Run(ctx) })
}
