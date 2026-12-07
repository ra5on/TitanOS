package main

import (
	"encoding/pem"
	"log/slog"
	"strconv"
	"sync"

	"github.com/ra5on/TitanOS/backend/internal/api"
	"github.com/ra5on/TitanOS/backend/internal/appproxy"
	"github.com/ra5on/TitanOS/backend/internal/kyceapp"
	command "github.com/ra5on/TitanOS/backend/internal/run"
)

// wireKyce wires the Kyce instances of the accounts (docs/KYCE-APP.md):
// their containers in Docker, their names in the app proxy for their
// account only, the host rule that keeps them to titand, and the image
// only from the Kyce entry of the official App Center source. Nod stays
// as it is; both publish their names through publishPersonal.
func (w *titand) wireKyce() error {
	if w.opts.dev {
		return nil // the development mode starts no containers
	}
	ctx := w.ctx
	port := webPorts(w.opts).HTTPS
	m := &kyceapp.Manager{
		Store:      w.store,
		Engine:     kyceapp.CLI{},
		DockerRoot: w.containers.DataRoot,
		Account: func(name string) (kyceapp.Account, bool) {
			user, ok := w.users.Get(name)
			if !ok {
				return kyceapp.Account{}, false
			}
			return kyceapp.Account{Name: user.Name, Created: user.Created, Disabled: user.Disabled}, true
		},
		Image: func() (string, bool) { return w.appCatalog.PerAccountImage("kyce") },
		// The name the web certificate covers (<hostname>.local, tlscert),
		// pointed at the host's address in the instance's network.
		// A name only the instances use: titand serves the TitanOS
		// authority's certificate for it (main.go), which the instance
		// trusts, whatever certificate the web UI uses otherwise.
		TitanURL: func() string {
			u := "https://" + kyceapp.TitanName
			if port != 0 && port != 443 {
				u += ":" + strconv.Itoa(port)
			}
			return u
		},
		URL:     w.routes.URL,
		ProxyOn: func() bool { return !w.routes.Settings().Off },
		Publish: func(list []kyceapp.Published) {
			names := map[string]appproxy.Personal{}
			for _, p := range list {
				names[p.App] = appproxy.Personal{Port: p.Port, Host: p.Host, Bearer: p.Bearer, Owner: p.Owner, Strict: true}
			}
			w.publishPersonal("kyce", names)
		},
		Guard:        kyceapp.HostGuard(command.Exec{}, port),
		MemAvailable: memAvailable,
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
		slog.Warn("list of Kyce instances not readable from /config; instances stay as they are until a start reads it", "err", err)
	}
	w.kyce = m
	// kyce-<id> belongs to its account alone; every other personal name
	// (Nod) asks what was there before.
	before := w.appRights.Owner
	w.appRights.Owner = func(app string) (string, bool) {
		if owner, ok := m.Owner(app); ok {
			return owner, true
		}
		if before != nil {
			return before(app)
		}
		return "", false
	}
	var nods imageKeeper
	if w.nods != nil {
		nods = w.nods
	}
	w.containers.KeepImages = keptImages(w.recorder, w.voices, nods, m)
	w.background(func() { m.Run(ctx) })
	return nil
}

// personalNames are the names of single accounts of Nod and Kyce: the
// app proxy takes one map, so each publishes its part here and the proxy
// always gets both.
type personalNames struct {
	mu    sync.Mutex
	parts map[string]map[string]appproxy.Personal
}

func (w *titand) publishPersonal(part string, names map[string]appproxy.Personal) {
	p := &w.personal
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.parts == nil {
		p.parts = map[string]map[string]appproxy.Personal{}
	}
	p.parts[part] = names
	all := map[string]appproxy.Personal{}
	for _, names := range p.parts {
		for app, n := range names {
			all[app] = n
		}
	}
	w.routes.SetPersonal(all)
}

// kyceInstances and kyceManage hand the manager to the API, nil without
// one (no typed nil in an interface).
func (w *titand) kyceInstances() api.KyceInstances {
	if w.kyce == nil {
		return nil
	}
	return w.kyce
}

func (w *titand) kyceManage() api.KyceManager {
	if w.kyce == nil {
		return nil
	}
	return w.kyce
}
