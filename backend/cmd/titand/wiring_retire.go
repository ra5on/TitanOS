package main

import (
	"time"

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
	// 1.94: the Kyce containers of 1.92/1.93 stop at once (Kyce is built
	// in again); their data stays for a way back until the step kyceapp.
	ctx := w.ctx
	w.background(func() {
		for range 10 {
			if err := retire.StopKyceApp(ctx, command.Exec{}); err == nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Minute):
			}
		}
	})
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
			retire.KyceApp(w.store, command.Exec{}, command.Exec{}, w.containers.DataRoot),
		},
	}
	w.background(func() { r.Run(ctx) })
}
