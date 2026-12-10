package nod

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

// The Nods of the accounts (PLAN §149, owner 01.12.2026: "in der
// Benutzerverwaltung … User XYZ bekommt ein Nod und dann wird es
// automatisch für den installiert und freigegeben"). An administrator
// switches Nod on for an account; titand does the rest:
//
//   - pulls the pinned images (version.json) by digest;
//   - writes the account's compose file, secrets and folders under
//     <Docker volume>/.titanos/nod/<id>;
//   - answers the runtime gate of that Nod (gate.go) on its socket;
//   - starts the stack and waits until Nod answers;
//   - gives it its model (Ollama of this NAS, an address, or none: the
//     account chooses a provider in Nod) and TitanOS's MCP with a token of
//     the account, once;
//   - publishes its name in the app proxy, for that account only.
//
// /config/nod/settings.json holds who has a Nod and its secrets; it is
// written only when that changes. Everything that runs is in RAM.

const settingsFile = "nod/settings.json"

// Model is how a Nod gets its model.
type Model struct {
	// Kind: "ollama" (an Ollama app of this NAS), "url" (a server with the
	// OpenAI API, e.g. Ollama in the home network) or "later" (the
	// account adds a provider in Nod itself).
	Kind  string `json:"kind"`
	URL   string `json:"url,omitempty"`
	Model string `json:"model,omitempty"`
}

// Entry is one account's Nod as stored.
type Entry struct {
	User    string    `json:"user"`
	UID     int       `json:"uid"`
	Created time.Time `json:"created"`
	ID      string    `json:"id"`
	Port    int       `json:"port"`
	// Secrets: Nod's access token, its vault key, the database password.
	Token  string `json:"token"`
	Vault  string `json:"vault"`
	DBPass string `json:"dbPass"`
	Model  Model  `json:"model"`
	// MCPToken is the ID of the account's API token Nod uses for MCP.
	MCPToken    string `json:"mcpToken,omitempty"`
	Provisioned bool   `json:"provisioned,omitempty"`
	// Off: switched off with its data kept; switching on again goes on
	// with the same Nod, its secrets and its token.
	Off     bool      `json:"off,omitempty"`
	Version string    `json:"version,omitempty"`
	Since   time.Time `json:"since"`
	// Desktop is the access of Nod's desktop app (2.01, desktop.go); nil:
	// off. Older titand ignore it and drop it when they write: then off.
	Desktop *Desktop `json:"desktop,omitempty"`
}

type settings struct {
	Accounts map[string]Entry `json:"accounts"`
	// Channel: the newest Nod chosen or brought to (store.go; the name
	// and shape of 1.98, which reads it after a fallback).
	Channel channelSaved `json:"channel,omitzero"`
}

// Account is what a Nod needs of a TitanOS account.
type Account struct {
	Name     string
	UID      int
	Created  time.Time
	Disabled bool
}

// Published is a Nod's name for the app proxy.
type Published struct {
	App, Owner, Bearer string
	Port               int
	// Desktop is the desktop app's key ("" off, desktop.go).
	Desktop string
}

// Status is a Nod as the pages show it.
type Status struct {
	User string `json:"user"`
	App  string `json:"app"`
	// State: installing, starting, running, stopped, updating, removing,
	// failed.
	State   string `json:"state"`
	Error   string `json:"error,omitempty"`
	Version string `json:"version"`
	// Update: a newer Nod came with this TitanOS release.
	Update bool   `json:"update"`
	Model  Model  `json:"model"`
	URL    string `json:"url,omitempty"`
	Memory int64  `json:"memory,omitempty"`
}

// Manager keeps the Nods.
type Manager struct {
	Store  *config.Store
	Engine Engine
	// DockerRoot is Docker's data folder on its volume ("" while Docker
	// does not run); the Nods live next to it.
	DockerRoot func() string
	// DockerSocket is the engine's socket for the runtime gates.
	DockerSocket string
	// RuntimeRoot holds the gates' sockets (/run/titanos/nod).
	RuntimeRoot string
	Lookup      func(name string) (Account, bool)
	// URL is the address of an app name in the app proxy ("" none yet).
	URL func(app string) string
	// Publish hands the names of the running Nods to the app proxy.
	Publish func([]Published)
	// Token makes an API token with the scope mcp for an account; Revoke
	// takes one back.
	Token  func(user string) (id, plain string, err error)
	Revoke func(user, id string)
	// TokenValid tells whether a token still works (a new password ends
	// the account's tokens); nil: always.
	TokenValid func(user, id string) bool
	// Guard loads the rule that keeps the browsers out of the home network
	// (guard.go); nil in tests.
	Guard func(context.Context) error
	// MemAvailable is the RAM free for new work in bytes, DiskFree the free
	// room in the folder of a path; nil: not checked (tests).
	MemAvailable func() int64
	DiskFree     func(path string) int64
	// CA is the TitanOS certificate authority (PEM), nil if there is none.
	CA func() []byte
	// Version is the pinned Nod; Pinned() if zero.
	Version Version
	// Catalog offers newer Nods than the pinned one from the App Store
	// (2.01, store.go); nil: none.
	Catalog *Catalog

	mu      sync.Mutex
	loaded  bool
	entries map[string]Entry
	state   map[string]*run
	ctx     context.Context

	// The channel: what the settings keep, the Nod chosen (read without
	// m.mu by version), and the last check.
	channel   channelSaved
	chosen    atomic.Pointer[Version]
	available *Version
	checked   time.Time
	checkErr  string
}

// run is what runs for one account, in RAM.
type run struct {
	state, err string
	gate       context.CancelFunc
	// work is the setup, start or update going on (1.80): switching off
	// or deleting the account cancels it and waits for done.
	work context.CancelFunc
	done chan struct{}
	// failures counts the failed starts in a row, failedAt the last one;
	// Run tries again after a growing pause.
	failures int
	failedAt time.Time
	// purge: a failed removal took the data too, so its retry does.
	purge bool
	// ollama: the stack is in the network of the Ollama app.
	ollama bool
}

// Errors the API turns into answers.
var (
	ErrNotReady    = errors.New("nod: no pinned images in this release")
	ErrNoDocker    = errors.New("nod: Docker does not run")
	ErrNoProxy     = errors.New("nod: the HTTPS names for apps are off")
	ErrBusy        = errors.New("nod: busy")
	ErrUnknown     = errors.New("nod: no Nod for this account")
	ErrExists      = errors.New("nod: the account has a Nod")
	ErrModel       = errors.New("nod: invalid model setting")
	ErrNoAccount   = errors.New("nod: unknown account")
	ErrUnavailable = errors.New("nod: settings unavailable")
	// ErrMemory and ErrDisk: the NAS has not enough free RAM or room on
	// Docker's volume for one more Nod (1.80).
	ErrMemory = errors.New("nod: not enough free memory")
	ErrDisk   = errors.New("nod: not enough free space on Docker's volume")
)

// version is the Nod the stacks are brought to: the one of a test, the one
// chosen over the channel while it is newer than the release's, otherwise
// the release's (version.json is the floor).
func (m *Manager) version() Version {
	if m.Version.Tag != "" {
		return m.Version
	}
	pinned := Pinned()
	if c := m.chosen.Load(); c != nil && c.Ready() && compareVersions(c.Version, pinned.Version) > 0 {
		return *c
	}
	return pinned
}

// What one more Nod needs before it is switched on (1.80): RAM free for it
// at rest with some room (docs/NOD.md: about 0.5 GB at rest), and room on
// Docker's volume for its data, plus the images when they are not there
// yet (about 7 GB).
const (
	needMemory = 1 << 30
	needData   = 2 << 30
	needImages = 8 << 30
)

// roomFor tells whether the NAS has the RAM and disk for one more Nod.
func (m *Manager) roomFor() error {
	if m.MemAvailable != nil {
		if free := m.MemAvailable(); free > 0 && free < needMemory {
			return ErrMemory
		}
	}
	if m.DiskFree != nil {
		need := int64(needData)
		ctx := m.context()
		for _, ref := range m.version().All() {
			if !m.Engine.HasImage(ctx, ref) {
				need += needImages
				break
			}
		}
		if free := m.DiskFree(filepath.Dir(m.DockerRoot())); free >= 0 && free < need {
			return ErrDisk
		}
	}
	return nil
}

// runningChecker is the part of an Engine that knows whether a container
// runs; Run compares with it what it believes (CLI has it).
type runningChecker interface {
	Running(ctx context.Context, container string) (bool, error)
}

// Load reads who has a Nod; a missing file means nobody.
func (m *Manager) Load() error {
	var s settings
	err := m.Store.ReadJSON(settingsFile, &s)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = s.Accounts
	m.channel = s.Channel
	m.chosen.Store(s.Channel.Chosen)
	if m.entries == nil {
		m.entries = map[string]Entry{}
	}
	m.state = map[string]*run{}
	m.loaded = err == nil || errors.Is(err, os.ErrNotExist)
	return nil
}

// save writes the entries; m.mu is held.
func (m *Manager) save() error {
	if !m.loaded {
		return ErrUnavailable
	}
	return m.Store.WriteJSON(settingsFile, settings{Accounts: m.entries, Channel: m.channel})
}

func secret(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// dir is the folder of a Nod ("" while Docker does not run).
func (m *Manager) dir(id string) string {
	root := m.DockerRoot()
	if root == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(root), "nod", id)
}

func (m *Manager) setState(user, state, err string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.state[user]
	if r == nil {
		r = &run{}
		m.state[user] = r
	}
	r.state, r.err = state, err
	switch state {
	case "failed":
		r.failures++
		r.failedAt = time.Now()
	case "running":
		r.failures = 0
	}
}

// freePort finds a port on 127.0.0.1 no Nod uses; m.mu is held.
func (m *Manager) freePort() (int, error) {
	used := map[int]bool{}
	for _, e := range m.entries {
		used[e.Port] = true
	}
	for port := 47310; port < 47999; port++ {
		if used[port] {
			continue
		}
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			continue
		}
		l.Close()
		return port, nil
	}
	return 0, errors.New("nod: no free port")
}

func checkModel(model Model) error {
	switch model.Kind {
	case "ollama", "later":
	case "url":
		if !strings.HasPrefix(model.URL, "http://") && !strings.HasPrefix(model.URL, "https://") || len(model.URL) > 300 || strings.ContainsAny(model.URL, " \n\"'") {
			return ErrModel
		}
	default:
		return ErrModel
	}
	if len(model.Model) > 200 || strings.ContainsAny(model.Model, " \n\"'") {
		return ErrModel
	}
	return nil
}

// Enable gives an account its Nod; the work goes on in the background.
func (m *Manager) Enable(user string, model Model) error {
	if !m.version().Ready() {
		return ErrNotReady
	}
	if err := checkModel(model); err != nil {
		return err
	}
	if m.DockerRoot() == "" {
		return ErrNoDocker
	}
	account, ok := m.Lookup(user)
	if !ok || account.Disabled {
		return ErrNoAccount
	}
	if err := m.roomFor(); err != nil {
		return err
	}
	m.mu.Lock()
	if old, exists := m.entries[user]; exists {
		if !old.Off || old.ID != ID(user, account.UID, account.Created) {
			m.mu.Unlock()
			return ErrExists
		}
		// The same Nod with its data, secrets and token; the model it had.
		old.Off = false
		m.entries[user] = old
		if err := m.save(); err != nil {
			old.Off = true
			m.entries[user] = old
			m.mu.Unlock()
			return err
		}
		m.mu.Unlock()
		m.setState(user, "starting", "")
		m.start(user, true)
		return nil
	}
	port, err := m.freePort()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	vault := make([]byte, 32)
	_, _ = rand.Read(vault)
	e := Entry{User: user, UID: account.UID, Created: account.Created, ID: ID(user, account.UID, account.Created), Port: port,
		Token: secret(48), Vault: base64.StdEncoding.EncodeToString(vault), DBPass: hex.EncodeToString([]byte(secret(18))),
		Model: model, Since: time.Now().UTC()}
	m.entries[user] = e
	if err := m.save(); err != nil {
		delete(m.entries, user)
		m.mu.Unlock()
		return err
	}
	m.mu.Unlock()
	m.setState(user, "installing", "")
	m.start(user, true)
	return nil
}

// start brings an account's Nod up in the background, unless something
// already works on it.
func (m *Manager) start(user string, wait bool) {
	go m.do(user, func(ctx context.Context) { m.bring(ctx, user, wait, false) })
}

// do runs fn as the account's work: one at a time, and cancelled by
// cancelWork (switching off, deleting the account, locking it). false: other
// work goes on.
func (m *Manager) do(user string, fn func(ctx context.Context)) bool {
	m.mu.Lock()
	r := m.state[user]
	if r == nil {
		r = &run{}
		m.state[user] = r
	}
	if r.work != nil {
		m.mu.Unlock()
		return false
	}
	ctx, cancel := context.WithCancel(m.ctxLocked())
	done := make(chan struct{})
	r.work, r.done = cancel, done
	m.mu.Unlock()
	defer func() {
		cancel()
		m.mu.Lock()
		if cur := m.state[user]; cur != nil && cur.done == done {
			cur.work, cur.done = nil, nil
		}
		m.mu.Unlock()
		close(done)
	}()
	fn(ctx)
	return true
}

// cancelWork stops the account's work and waits until it gave up.
func (m *Manager) cancelWork(user string) {
	m.mu.Lock()
	var done chan struct{}
	if r := m.state[user]; r != nil && r.work != nil {
		r.work()
		done = r.done
	}
	m.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Minute):
			slog.Warn("nod: setup did not stop in time", "user", user)
		}
	}
}

// current tells whether the stored Nod of an account is still e and on.
func (m *Manager) current(user string, e Entry) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.entries[user]
	return ok && cur.ID == e.ID && !cur.Off
}

// bring makes an account's Nod run as stored: images, files, gate, stack,
// first setup, name. Each step first looks whether the Nod is still wanted
// (1.80: switched off or deleted meanwhile, the setup stops and leaves
// nothing behind; Disable takes away what was started).
//
// A Nod on an older version gets the version of this release only after a
// copy of its database (copied: Update made it just before); without the
// copy it does not start (1.80: before, a restart of titand after a release
// with a newer Nod took it over without a copy).
func (m *Manager) bring(ctx context.Context, user string, wait, copied bool) {
	e, ok := m.entry(user)
	if !ok || e.Off {
		return
	}
	gone := func() bool { return ctx.Err() != nil || !m.current(user, e) }
	fail := func(step string, err error) {
		if gone() {
			return
		}
		slog.Warn("nod: could not start", "user", user, "step", step, "err", err)
		m.setState(user, "failed", step)
	}
	if account, ok := m.Lookup(user); !ok || account.Disabled {
		return
	}
	v := m.version()
	if e.Version != "" && e.Version != v.Version && !copied {
		if err := m.backup(ctx, e); err != nil {
			fail("backup", err)
			return
		}
	}
	for _, ref := range v.All() {
		if gone() {
			return
		}
		if !m.Engine.HasImage(ctx, ref) {
			if err := m.Engine.Pull(ctx, ref); err != nil {
				fail("pull", err)
				return
			}
		}
	}
	if gone() {
		return
	}
	m.setState(user, "starting", "")
	// The name comes first: write asks the proxy for it (the public
	// address of Nod), and the proxy knows only published names.
	m.publish()
	file, ollama, err := m.write(e)
	if err != nil {
		fail("files", err)
		return
	}
	if gone() {
		return
	}
	if err := m.startGate(e); err != nil {
		fail("gate", err)
		return
	}
	if m.Guard != nil {
		// No browser without its rule: a Nod that cannot have it waits.
		if err := m.Guard(ctx); err != nil {
			fail("guard", err)
			return
		}
	}
	if gone() {
		return
	}
	args := []string{"up", "--detach", "--remove-orphans"}
	if wait {
		args = append(args, "--wait", "--wait-timeout", "300")
	}
	if _, err := m.Engine.Compose(ctx, Project(e.ID), file, args...); err != nil {
		fail("start", err)
		return
	}
	c := client{port: e.Port, host: m.host(e), token: e.Token}
	if err := c.healthy(ctx, 5*time.Minute); err != nil {
		fail("start", err)
		return
	}
	if gone() {
		return
	}
	switch {
	case !e.Provisioned:
		if err := m.provision(ctx, e, c); err != nil {
			fail("setup", err)
			return
		}
	case e.MCPToken == "":
		// Switched off, its token revoked (1.80): on again with a new one.
		if err := m.provision(ctx, mcpOnly(e), c); err != nil {
			fail("token", err)
			return
		}
	}
	m.mu.Lock()
	if cur, ok := m.entries[user]; ok && cur.ID == e.ID && cur.Version != v.Version {
		cur.Version = v.Version
		m.entries[user] = cur
		_ = m.save()
	}
	// 2.01: kept as chosen, so that an older TitanOS keeps it too.
	m.remember(v)
	if r := m.state[user]; r != nil {
		r.ollama = ollama
	}
	m.mu.Unlock()
	if gone() {
		return
	}
	m.setState(user, "running", "")
}

// mcpOnly is a Nod for provision that gets only TitanOS's MCP anew, not
// its model.
func mcpOnly(e Entry) Entry {
	return Entry{User: e.User, ID: e.ID, Port: e.Port, Token: e.Token, MCPToken: e.MCPToken, Model: Model{Kind: "later"}}
}

// provision gives a new Nod its model and TitanOS's MCP, once.
func (m *Manager) provision(ctx context.Context, e Entry, c client) error {
	switch e.Model.Kind {
	case "ollama":
		_, host, ok := m.Engine.Ollama(ctx)
		if !ok {
			return errors.New("no Ollama app")
		}
		if err := c.addModel(ctx, "http://"+host+":11434", e.Model.Model); err != nil {
			return err
		}
	case "url":
		if err := c.addModel(ctx, e.Model.URL, e.Model.Model); err != nil {
			return err
		}
	}
	id, plain, err := m.Token(e.User)
	if err != nil {
		return err
	}
	if err := c.connectMCP(ctx, "https://"+m.host(e)+MCPPath, plain, e.User); err != nil {
		m.Revoke(e.User, id)
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.entries[e.User]
	if !ok || cur.ID != e.ID {
		m.Revoke(e.User, id)
		return ErrUnknown
	}
	if cur.MCPToken != "" && cur.MCPToken != id {
		m.Revoke(e.User, cur.MCPToken)
	}
	cur.MCPToken, cur.Provisioned = id, true
	m.entries[e.User] = cur
	return m.save()
}

// host is the name of a Nod in the app proxy.
func (m *Manager) host(e Entry) string {
	u := m.URL(App(e.ID))
	u = strings.TrimPrefix(u, "https://")
	u, _, _ = strings.Cut(u, "/")
	return u
}

// write puts the folders, secrets and compose file of a Nod in place and
// returns the file.
// ollama tells whether the stack joins the network of the Ollama app
// (false while that does not run yet; Run joins it later).
func (m *Manager) write(e Entry) (file string, ollama bool, err error) {
	dir := m.dir(e.ID)
	if dir == "" {
		return "", false, ErrNoDocker
	}
	host := m.host(e)
	if host == "" {
		return "", false, ErrNoProxy
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return "", false, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, err
	}
	// Nod's server, browser and workspace run as UID 1000 (node); the
	// database's entrypoint takes its folder over itself.
	for _, sub := range []string{"server", "workspace", "tools", "browser"} {
		p := filepath.Join(dir, sub)
		if err := os.MkdirAll(p, 0o700); err != nil {
			return "", false, err
		}
		if os.Geteuid() == 0 {
			if err := os.Chown(p, 1000, 1000); err != nil {
				return "", false, err
			}
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "postgres"), 0o700); err != nil {
		return "", false, err
	}
	env := strings.Join([]string{
		"NOD_AUTH_TOKEN=" + e.Token, "NOD_VAULT_KEY=" + e.Vault, "POSTGRES_PASSWORD=" + e.DBPass,
		"DATABASE_URL=postgresql://nod:" + e.DBPass + "@postgres:5432/nod", "",
	}, "\n")
	envFile := filepath.Join(dir, "nod.env")
	if err := writeFile(envFile, []byte(env)); err != nil {
		return "", false, err
	}
	spec := Spec{ID: e.ID, Version: m.version(), Port: e.Port, PublicURL: "https://" + host, Dir: dir, EnvFile: envFile,
		RuntimeDir: m.runtimeDir(e.ID), local: m.Version.Tag != "" && !m.Version.Ready()}
	if ca := m.caPEM(); len(ca) > 0 {
		spec.CAFile = filepath.Join(dir, "ca.pem")
		if err := writeFile(spec.CAFile, ca); err != nil {
			return "", false, err
		}
		if os.Geteuid() == 0 {
			_ = os.Chmod(spec.CAFile, 0o644)
		}
	}
	if e.Model.Kind == "ollama" {
		if network, _, ok := m.Engine.Ollama(m.context()); ok {
			spec.Ollama, ollama = network, true
		}
	}
	compose, err := Render(spec)
	if err != nil {
		return "", false, err
	}
	file = filepath.Join(dir, "compose.json")
	return file, ollama, writeFile(file, []byte(compose))
}

func (m *Manager) caPEM() []byte {
	if m.CA == nil {
		return nil
	}
	return m.CA()
}

func writeFile(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
		return nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (m *Manager) runtimeDir(id string) string { return filepath.Join(m.RuntimeRoot, id) }

// startGate answers the runtime gate of a Nod on its socket.
func (m *Manager) startGate(e Entry) error {
	m.mu.Lock()
	r := m.state[e.User]
	if r != nil && r.gate != nil {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()
	dir := m.runtimeDir(e.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	sock := filepath.Join(dir, "docker.sock")
	_ = os.Remove(sock)
	l, err := net.Listen("unix", sock)
	if err != nil {
		return err
	}
	if os.Geteuid() == 0 {
		// Only Nod's server (UID 1000 in its container) may connect.
		_ = os.Chown(dir, 1000, 1000)
		_ = os.Chown(sock, 1000, 1000)
	}
	_ = os.Chmod(sock, 0o600)
	ctx, cancel := context.WithCancel(m.context())
	go func() {
		if err := NewGate(m.DockerSocket, e.ID).Serve(ctx, l); err != nil {
			slog.Warn("nod: runtime gate stopped", "id", e.ID, "err", err)
		}
	}()
	m.mu.Lock()
	r = m.state[e.User]
	if r == nil {
		r = &run{}
		m.state[e.User] = r
	}
	r.gate = cancel
	m.mu.Unlock()
	return nil
}

func (m *Manager) stopGate(user string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.state[user]; r != nil && r.gate != nil {
		r.gate()
		r.gate = nil
	}
}

// publish hands the names of the stored Nods to the app proxy.
func (m *Manager) publish() {
	if m.Publish == nil {
		return
	}
	m.mu.Lock()
	var out []Published
	for user, e := range m.entries {
		r := m.state[user]
		leaving := r != nil && (r.state == "removing" || r.state == "failed" && r.err == "remove")
		if !e.Off && !leaving {
			p := Published{App: App(e.ID), Owner: user, Bearer: e.Token, Port: e.Port}
			if e.Desktop != nil {
				p.Desktop = e.Desktop.Key
			}
			out = append(out, p)
		}
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].App < out[j].App })
	m.Publish(out)
}

func (m *Manager) entry(user string) (Entry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[user]
	return e, ok
}

func (m *Manager) context() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ctxLocked()
}

// ctxLocked is the manager's context; m.mu is held.
func (m *Manager) ctxLocked() context.Context {
	if m.ctx == nil {
		return context.Background()
	}
	return m.ctx
}

// Disable takes an account's Nod away: the setup still going on stops, the
// stack stops and goes, the token is revoked (also when the data stay,
// 1.80: a Nod that is off keeps no way into the NAS); with purge its data
// go too.
func (m *Manager) Disable(user string, purge bool) error {
	e, ok := m.entry(user)
	if !ok || e.Off && !purge {
		return ErrUnknown
	}
	m.mu.Lock()
	if r := m.state[user]; r != nil && r.state == "removing" {
		m.mu.Unlock()
		return ErrBusy
	}
	m.mu.Unlock()
	m.setState(user, "removing", "")
	go m.remove(user, e, purge)
	return nil
}

// remove is Disable's work.
func (m *Manager) remove(user string, e Entry, purge bool) {
	m.cancelWork(user)
	ctx := m.context()
	failed := func() {
		m.setState(user, "failed", "remove")
		m.mu.Lock()
		if r := m.state[user]; r != nil {
			r.purge = purge
		}
		m.mu.Unlock()
	}
	// The name goes first (publish leaves out what is being removed):
	// nothing reaches the Nod while it stops.
	m.publish()
	if dir := m.dir(e.ID); dir != "" {
		file := filepath.Join(dir, "compose.json")
		if _, err := os.Stat(file); err == nil {
			if _, err := m.Engine.Compose(ctx, Project(e.ID), file, "down", "--remove-orphans", "--timeout", "20"); err != nil {
				slog.Warn("nod: could not stop", "user", user, "err", err)
				failed()
				return
			}
		}
		if purge {
			if err := m.purge(dir); err != nil {
				slog.Warn("nod: data not removed", "user", user, "err", err)
			}
		}
	}
	m.stopGate(user)
	_ = os.RemoveAll(m.runtimeDir(e.ID))
	m.mu.Lock()
	cur, ok := m.entries[user]
	if cur.MCPToken != "" && m.Revoke != nil {
		m.Revoke(user, cur.MCPToken)
	}
	if ok && !purge && cur.ID == e.ID {
		// The data stay, and with them what opens them; the token and
		// the desktop app's key do not (2.01).
		cur.Off, cur.MCPToken, cur.Desktop = true, "", nil
		m.entries[user] = cur
	} else {
		delete(m.entries, user)
	}
	delete(m.state, user)
	err := m.save()
	m.mu.Unlock()
	if err != nil {
		slog.Warn("nod: settings not saved", "err", err)
	}
	m.publish()
}

// Retry starts a failed Nod again at once (the button "Erneut versuchen";
// Run also tries again by itself after a pause).
func (m *Manager) Retry(user string) error {
	e, ok := m.entry(user)
	m.mu.Lock()
	r := m.state[user]
	if !ok || e.Off && (r == nil || r.err != "remove") {
		m.mu.Unlock()
		return ErrUnknown
	}
	if r == nil || r.state != "failed" || r.work != nil {
		m.mu.Unlock()
		return ErrBusy
	}
	removing, purge := r.err == "remove", r.purge
	m.mu.Unlock()
	if removing {
		m.setState(user, "", "")
		return m.Disable(user, purge)
	}
	if account, ok := m.Lookup(user); !ok || account.Disabled {
		return ErrNoAccount
	}
	m.setState(user, "starting", "")
	m.start(user, true)
	return nil
}

// retryAfter is the pause before Run tries a failed Nod again: one minute,
// doubled with each failure in a row, at most an hour.
func retryAfter(failures int) time.Duration {
	d := time.Minute
	for i := 1; i < failures && d < time.Hour; i++ {
		d *= 2
	}
	return min(d, time.Hour)
}

// purge removes a Nod's folder; the database's files belong to its own
// user, which root may remove.
func (m *Manager) purge(dir string) error {
	if !strings.Contains(dir, string(filepath.Separator)+"nod"+string(filepath.Separator)) {
		return fmt.Errorf("nod: refusing to remove %s", dir)
	}
	return os.RemoveAll(dir)
}

// Run starts the stored Nods and keeps their gates and names while ctx
// lasts; Docker may start later than titand. Each minute it also tries
// failed Nods again after a pause, compares the running ones with Docker,
// joins them to Ollama once that runs, and every 15 seconds it loads the
// rule that keeps the browsers out of the home network again (1.80).
func (m *Manager) Run(ctx context.Context) {
	m.mu.Lock()
	m.ctx = ctx
	m.mu.Unlock()
	go m.guardLoop(ctx, 15*time.Second)
	go m.channelLoop(ctx)
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		m.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// tick is one round of Run.
func (m *Manager) tick(ctx context.Context) {
	if m.DockerRoot() == "" || !m.version().Ready() {
		return
	}
	m.mu.Lock()
	var todo, gone, locked, renew, check, removeAgain []string
	purgeAgain := map[string]bool{}
	for user, e := range m.entries {
		account, ok := m.Lookup(user)
		r := m.state[user]
		same := ok && account.Created.Equal(e.Created) && account.UID == e.UID
		switch {
		case r != nil && r.state == "failed" && r.err == "remove":
			if time.Since(r.failedAt) >= retryAfter(r.failures) {
				removeAgain = append(removeAgain, user)
				purgeAgain[user] = r.purge || !same
			}
		case !same:
			if r == nil || r.state != "removing" {
				gone = append(gone, user)
			}
		case e.Off:
			continue
		case account.Disabled:
			if r != nil && (r.work != nil || r.state == "running" || r.state == "failed") {
				locked = append(locked, user)
			}
		case r != nil && r.work != nil:
			continue
		case r != nil && r.state == "running" && e.MCPToken != "" && m.TokenValid != nil && !m.TokenValid(user, e.MCPToken):
			renew = append(renew, user)
		case r != nil && r.state == "running":
			check = append(check, user)
		case r != nil && r.state == "failed":
			if time.Since(r.failedAt) >= retryAfter(r.failures) {
				todo = append(todo, user)
			}
		case r == nil || r.state == "" || r.state == "locked":
			todo = append(todo, user)
		}
	}
	m.mu.Unlock()
	for _, user := range gone {
		m.Forget(user)
	}
	for _, user := range removeAgain {
		m.setState(user, "", "")
		_ = m.Disable(user, purgeAgain[user])
	}
	for _, user := range locked {
		m.stop(user)
	}
	for _, user := range renew {
		go m.renew(user)
	}
	for _, user := range check {
		if m.stale(ctx, user) {
			todo = append(todo, user)
		}
	}
	for _, user := range todo {
		m.setState(user, "starting", "")
		m.start(user, false)
	}
}

// stale tells whether a Nod shown as running needs bringing up again: its
// server container does not run in Docker (stopped by hand, crashed for
// good, gone after Docker's restart), or it waits for an Ollama app that
// runs now.
func (m *Manager) stale(ctx context.Context, user string) bool {
	e, ok := m.entry(user)
	if !ok || e.Off {
		return false
	}
	if checker, ok := m.Engine.(runningChecker); ok {
		if up, err := checker.Running(ctx, Server(e.ID)); err == nil && !up {
			slog.Info("nod: server does not run in Docker, starting it again", "user", user)
			return true
		}
	}
	if e.Model.Kind == "ollama" {
		m.mu.Lock()
		joined := m.state[user] != nil && m.state[user].ollama
		m.mu.Unlock()
		if !joined {
			if _, _, found := m.Engine.Ollama(ctx); found {
				slog.Info("nod: Ollama runs now, joining its network", "user", user)
				return true
			}
		}
	}
	return false
}

// guardLoop loads the browsers' rule again and again while a Nod is on: a
// ruleset flushed by hand or by another tool must not let a browser into
// the home network. When the rule cannot be loaded, the Nods stop until it
// can (their retry loads it first).
func (m *Manager) guardLoop(ctx context.Context, every time.Duration) {
	if m.Guard == nil {
		return
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		var on []string
		m.mu.Lock()
		for user, e := range m.entries {
			if r := m.state[user]; !e.Off && r != nil && (r.state == "running" || r.state == "starting" || r.state == "updating") {
				on = append(on, user)
			}
		}
		m.mu.Unlock()
		if len(on) == 0 {
			continue
		}
		if err := m.Guard(ctx); err != nil {
			slog.Error("nod: browser rule not loaded, stopping the Nods", "err", err)
			for _, user := range on {
				m.cancelWork(user)
				m.halt(user)
				m.setState(user, "failed", "guard")
			}
		}
	}
}

// List shows every Nod, for administrators.
func (m *Manager) List(ctx context.Context, memory bool) []Status {
	m.mu.Lock()
	users := make([]string, 0, len(m.entries))
	for user := range m.entries {
		users = append(users, user)
	}
	m.mu.Unlock()
	slices.Sort(users)
	out := []Status{}
	for _, user := range users {
		if s, ok := m.Status(ctx, user, memory); ok {
			out = append(out, s)
		}
	}
	return out
}

// Status shows one account's Nod.
func (m *Manager) Status(ctx context.Context, user string, memory bool) (Status, bool) {
	m.mu.Lock()
	e, ok := m.entries[user]
	var r run
	if p := m.state[user]; p != nil {
		r = *p
	}
	m.mu.Unlock()
	// A Nod that is off shows only while its removal failed.
	if !ok || e.Off && !(r.state == "failed" && r.err == "remove") {
		return Status{}, false
	}
	v := m.version()
	s := Status{User: user, App: App(e.ID), State: r.state, Error: r.err, Version: e.Version, Model: e.Model}
	if s.State == "" {
		// Not brought up by this titand yet: after its start Run does
		// that as soon as Docker runs (1.80: "stopped" closed the windows).
		s.State = "stopped"
		if m.DockerRoot() != "" && v.Ready() {
			s.State = "starting"
		}
	}
	if s.Version == "" {
		s.Version = v.Version
	}
	s.Update = e.Version != "" && e.Version != v.Version && v.Ready()
	// 1.80: the name is known in every state but removal, so the dock and
	// the phone keep the Nod and show its state instead of losing it.
	if s.State != "removing" {
		s.URL = m.URL(App(e.ID))
	}
	if s.State == "running" {
		if memory {
			s.Memory = m.Engine.Memory(ctx, e.ID)
		}
	}
	return s, true
}

// Owner names the account of a Nod's app name (appaccess.Manager.Owner).
func (m *Manager) Owner(app string) (string, bool) {
	id, ok := strings.CutPrefix(app, "nod-")
	if !ok || !ValidID(id) {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for user, e := range m.entries {
		if e.ID == id {
			return user, true
		}
	}
	// An app name of a Nod that is gone belongs to nobody.
	return "", true
}

// ServerPort is the port of Nod's server inside its container.
const ServerPort = 4310

// View is what the remote view needs to show a Nod (1.72, viewer.Personal):
// its server container, the port inside, its public name and its token.
type View struct {
	Owner, Container, Host, Bearer string
	Port                           int
	// Running: the Nod runs and has its name; the rest is empty otherwise.
	Running bool
}

// View finds the Nod of an app name; false for any other name and for a
// Nod that is off.
func (m *Manager) View(app string) (View, bool) {
	id, ok := strings.CutPrefix(app, "nod-")
	if !ok || !ValidID(id) {
		return View{}, false
	}
	m.mu.Lock()
	var (
		user  string
		e     Entry
		found bool
	)
	for u, x := range m.entries {
		if x.ID == id {
			user, e, found = u, x, true
			break
		}
	}
	running := found && m.state[user] != nil && m.state[user].state == "running"
	m.mu.Unlock()
	if !found || e.Off {
		return View{}, false
	}
	host := m.host(e)
	if !running || e.Token == "" || host == "" {
		return View{Owner: user}, true
	}
	return View{Owner: user, Container: Server(e.ID), Host: host, Bearer: e.Token, Port: ServerPort, Running: true}, true
}

// Update brings every Nod to the version of this release: a copy of each
// database first, then the stack with the new images. A Nod whose copy
// fails stays on its version and keeps running (1.80: before, it was
// "failed" for good).
func (m *Manager) Update() error {
	v := m.version()
	if !v.Ready() {
		return ErrNotReady
	}
	m.mu.Lock()
	var users []string
	before := map[string]string{}
	for user, e := range m.entries {
		r := m.state[user]
		if r != nil && (r.work != nil || r.state == "installing" || r.state == "updating" || r.state == "removing") {
			m.mu.Unlock()
			return ErrBusy
		}
		if e.Version != v.Version && !e.Off {
			users = append(users, user)
			if r != nil {
				before[user] = r.state
			}
		}
	}
	m.mu.Unlock()
	sort.Strings(users)
	for _, user := range users {
		m.setState(user, "updating", "")
	}
	go func() {
		for _, user := range users {
			ran := m.do(user, func(ctx context.Context) {
				e, ok := m.entry(user)
				if !ok || e.Off {
					return
				}
				if err := m.backup(ctx, e); err != nil {
					if ctx.Err() != nil {
						return
					}
					slog.Warn("nod: no copy of the database, not updated", "user", user, "err", err)
					state := before[user]
					if state == "" || state == "updating" {
						state = "running"
					}
					m.setState(user, state, "backup")
					return
				}
				m.bring(ctx, user, true, true)
			})
			if !ran {
				// Other work came first (a retry): it brings the Nod up.
				slog.Info("nod: not updated now, busy", "user", user)
			}
		}
	}()
	return nil
}

// backup writes a copy of a Nod's database next to its data (the last
// three are kept); Nod's update rebuilds the database and has no way back.
func (m *Manager) backup(ctx context.Context, e Entry) error {
	dir := m.dir(e.ID)
	if dir == "" {
		return ErrNoDocker
	}
	out, err := m.Engine.Exec(ctx, Postgres(e.ID), "pg_dump", "--username", "nod", "--dbname", "nod", "--format", "custom")
	if err != nil {
		return err
	}
	if len(out) == 0 {
		return errors.New("empty copy")
	}
	backups := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backups, 0o700); err != nil {
		return err
	}
	name := time.Now().UTC().Format("20060102-150405") + "-" + e.Version + ".dump"
	if err := writeFile(filepath.Join(backups, name), out); err != nil {
		return err
	}
	files, _ := filepath.Glob(filepath.Join(backups, "*.dump"))
	sort.Strings(files)
	for len(files) > 3 {
		_ = os.Remove(files[0])
		files = files[1:]
	}
	return nil
}

// renew gives a running Nod a new MCP token (the old one ended with a
// new password of the account).
func (m *Manager) renew(user string) {
	e, ok := m.entry(user)
	if !ok || e.Off {
		return
	}
	slog.Info("nod: new MCP token", "user", user)
	if err := m.provision(m.context(), mcpOnly(e), client{port: e.Port, host: m.host(e), token: e.Token}); err != nil {
		// Nod itself still runs; Run tries again next minute.
		slog.Warn("nod: new MCP token not given", "user", user, "err", err)
		m.setState(user, "running", "token")
	}
}

// stop halts a locked account's Nod (its schedules too); it starts again
// when the account is unlocked. A setup going on stops first.
func (m *Manager) stop(user string) {
	m.cancelWork(user)
	if !m.halt(user) {
		return
	}
	m.setState(user, "locked", "")
}

// halt stops a Nod's stack, its data and name kept.
func (m *Manager) halt(user string) bool {
	e, ok := m.entry(user)
	dir := m.dir(e.ID)
	if !ok || dir == "" {
		return false
	}
	file := filepath.Join(dir, "compose.json")
	if _, err := os.Stat(file); err != nil {
		return true
	}
	if _, err := m.Engine.Compose(m.context(), Project(e.ID), file, "stop", "--timeout", "20"); err != nil {
		slog.Warn("nod: could not stop", "user", user, "err", err)
		return false
	}
	return true
}

// Forget takes the Nod of an account that is deleted, with its data.
func (m *Manager) Forget(user string) {
	if _, ok := m.entry(user); ok {
		_ = m.Disable(user, true)
	}
}

// Has tells whether an account has a Nod.
func (m *Manager) Has(user string) bool {
	e, ok := m.entry(user)
	return ok && !e.Off
}

// TokenID is the ID of the API token the account's Nod uses for MCP ("" none).
func (m *Manager) TokenID(user string) string {
	e, ok := m.entry(user)
	if !ok || e.Off {
		return ""
	}
	return e.MCPToken
}

// KeptImages are the digests the Docker cleanup leaves while any account
// has a Nod.
func (m *Manager) KeptImages() []string {
	m.mu.Lock()
	n := len(m.entries)
	m.mu.Unlock()
	if n == 0 {
		return nil
	}
	var out []string
	for _, ref := range m.version().All() {
		if _, digest, ok := strings.Cut(ref, "@"); ok {
			out = append(out, digest)
		}
	}
	return out
}

// Pinned is the Nod this titand runs.
func (m *Manager) Pinned() Version { return m.version() }

// Ready tells whether this release can give Nods at all: pinned images
// and Docker running.
func (m *Manager) Ready() error {
	if !m.version().Ready() {
		return ErrNotReady
	}
	if m.DockerRoot() == "" {
		return ErrNoDocker
	}
	return nil
}
