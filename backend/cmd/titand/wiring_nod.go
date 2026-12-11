package main

import (
	"bufio"
	"context"
	"encoding/pem"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/ra5on/TitanOS/backend/internal/appproxy"
	"github.com/ra5on/TitanOS/backend/internal/nod"
	command "github.com/ra5on/TitanOS/backend/internal/run"
	"github.com/ra5on/TitanOS/backend/internal/version"
)

// wireNod wires the Nods of single accounts (PLAN §149, docs/NOD.md):
// their stacks in Docker, their names in the app proxy for their account
// only, and the rule that only that account gets in.
func (w *titand) wireNod() error {
	if w.opts.dev {
		return nil // the development mode starts no containers
	}
	ctx := w.ctx
	w.wireNodDesktop()
	m := &nod.Manager{
		Store:        w.store,
		Engine:       nod.CLI{},
		DockerRoot:   w.containers.DataRoot,
		DockerSocket: "/run/docker.sock",
		RuntimeRoot:  "/run/titanos/nod",
		Guard:        nod.HostGuard(command.Exec{}),
		// 1.80: switching on checks the free RAM and room on Docker's volume.
		MemAvailable: memAvailable,
		DiskFree: func(path string) int64 {
			var st syscall.Statfs_t
			if syscall.Statfs(path, &st) != nil {
				return -1
			}
			return int64(st.Bavail) * int64(st.Bsize)
		},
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
				names[p.App] = appproxy.Personal{Port: p.Port, Bearer: p.Bearer, Owner: p.Owner, DesktopKey: p.Desktop}
			}
			w.routes.SetPersonal(names)
			// 2.02: the port of the desktop app is open only while an
			// account has its desktop access on.
			w.nodDesktop.Set(w.routes.DesktopOn())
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
	// 2.01: newer Nods from the App Store (docs/NOD.md "Nod aus dem App
	// Store"): nod/nod.json of the built-in source only.
	m.Catalog = &nod.Catalog{TitanOS: version.Version,
		Read: func() ([]byte, bool) {
			if w.appCatalog == nil {
				return nil, false
			}
			return w.appCatalog.NodDescription()
		},
		Refresh: func(ctx context.Context) {
			if w.appCatalog != nil {
				w.appCatalog.RefreshOfficial(ctx)
			}
		}}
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

// memAvailable is MemAvailable of /proc/meminfo in bytes, 0 if unknown.
func memAvailable() int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		if rest, ok := strings.CutPrefix(scan.Text(), "MemAvailable:"); ok {
			kb, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(rest), " kB"), 10, 64)
			if err != nil {
				return 0
			}
			return kb << 10
		}
	}
	return 0
}
