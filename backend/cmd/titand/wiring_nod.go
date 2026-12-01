package main

import (
	"encoding/pem"
	"log/slog"

	"github.com/ra5on/TitanOS/backend/internal/appproxy"
	"github.com/ra5on/TitanOS/backend/internal/nod"
	command "github.com/ra5on/TitanOS/backend/internal/run"
)

// wireNod wires the Nods of single accounts (PLAN §149, docs/NOD.md):
// their stacks in Docker, their names in the app proxy for their account
// only, and the rule that only that account gets in.
func (w *titand) wireNod() error {
	if w.opts.dev {
		return nil // the development mode starts no containers
	}
	ctx := w.ctx
	m := &nod.Manager{
		Store:        w.store,
		Engine:       nod.CLI{},
		DockerRoot:   w.containers.DataRoot,
		DockerSocket: "/run/docker.sock",
		RuntimeRoot:  "/run/titanos/nod",
		Guard:        nod.HostGuard(command.Exec{}),
		Lookup: func(name string) (nod.Account, bool) {
			user, ok := w.users.Get(name)
			if !ok {
				return nod.Account{}, false
			}
			return nod.Account{Name: user.Name, UID: user.UID, Created: user.Created, Disabled: user.Disabled}, true
		},
		URL: w.routes.URL,
		Publish: func(list []nod.Published) {
			names := map[string]appproxy.Personal{}
			for _, p := range list {
				names[p.App] = appproxy.Personal{Port: p.Port, Bearer: p.Bearer, Owner: p.Owner}
			}
			w.routes.SetPersonal(names)
		},
		CA: func() []byte {
			if w.certs == nil {
				return nil
			}
			der, err := w.certs.CACertificate()
			if err != nil || len(der) == 0 {
				return nil
			}
			return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
		},
	}
	if err := m.Load(); err != nil {
		slog.Warn("Nod settings not readable from /config; Nods stay as they are until a start reads them", "err", err)
	}
	w.nods = m
	w.appRights.Owner = m.Owner
	// The Docker cleanup keeps the pinned images while any account has one.
	w.containers.KeepImages = keptImages(w.recorder, w.voices, m)
	w.background(func() { m.Run(ctx) })
	return nil
}
