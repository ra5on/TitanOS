package main

import (
	"context"
	"errors"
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
	ctx := w.ctx
	// What runs in containers and is gone from titand stops at once: Nod
	// (2.06) and the Kyce containers of 1.92/1.93 (1.94: Kyce is built in
	// again). Their data stays for a way back until their steps below.
	w.background(func() {
		w.stopRetired(ctx, func(ctx context.Context) error {
			return errors.Join(retire.StopNod(ctx, command.Exec{}, command.Exec{}), retire.StopKyceApp(ctx, command.Exec{}))
		})
	})
	r := &retire.Runner{
		Store: w.store,
		Settled: func() bool {
			status := w.updates.Status()
			return !status.Unconfirmed && status.Pending == nil && !status.App.Trial
		},
		Steps: []retire.Step{
			retire.Agent(w.store, func() ([]string, int) {
				mounted := w.volumes.Mounted()
				points := make([]string, 0, len(mounted))
				for _, v := range mounted {
					points = append(points, w.volumes.MountPoint(v))
				}
				return points, len(w.volumes.Names()) - len(mounted)
			}),
			retire.KyceApp(w.store, command.Exec{}, command.Exec{}, w.containers.DataRoot),
			retire.Nod(w.store, command.Exec{}, command.Exec{}, w.containers.DataRoot, w.handler.RetireNod),
		},
		// 1.92–1.97 have a step of their own that takes Nod away at once;
		// after a fall-back it must not come before the week is over.
		Kept: []string{"nod"},
	}
	w.background(func() { r.Run(ctx) })
}

// stopRetired calls stop once Docker runs, and again until it
// worked. Docker may start long after titand (its volume unlocked by
// hand), and would then start the containers with it.
func (w *titand) stopRetired(ctx context.Context, stop func(context.Context) error) {
	for {
		if w.containers.DataRoot() != "" && stop(ctx) == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(stopRetiredEvery):
		}
	}
}

// stopRetiredEvery is how often stopRetired looks again.
const stopRetiredEvery = 20 * time.Second
