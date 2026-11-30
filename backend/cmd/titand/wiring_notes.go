package main

import (
	"time"

	"github.com/ra5on/TitanOS/backend/internal/notes"
)

// wireNotes wires Notizen (1.56, docs/NOTIZEN.md): the switch of the
// App-Center with the volume chosen once by the rule of the web apps, and
// the store on that volume. In development mode the notes lie in a
// temporary folder, never on a data volume.
func (w *titand) wireNotes() error {
	w.notesApp = &notes.App{Config: w.store, Mounted: w.volumes.Mounted, Configured: w.volumes.Names,
		Choose: w.webApps.Volume, MountRoot: "/mnt", Dev: w.opts.dev}
	w.notes = &notes.Store{Open: w.notesApp.Open, Account: func(name string) (time.Time, bool) {
		u, ok := w.users.Get(name)
		return u.Created, ok
	}}
	return nil
}
