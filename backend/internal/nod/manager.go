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
}

type settings struct {
	Accounts map[string]Entry `json:"accounts"`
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
	// CA is the TitanOS certificate authority (PEM), nil if there is none.
	CA func() []byte
	// Version is the pinned Nod; Pinned() if zero.
	Version Version

	mu      sync.Mutex
	loaded  bool
	entries map[string]Entry
	state   map[string]*run
	ctx     context.Context
}

// run is what runs for one account, in RAM.
type run struct {
	state, err string
	gate       context.CancelFunc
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
)

func (m *Manager) version() Version {
	if m.Version.Tag != "" {
		return m.Version
	}
	return Pinned()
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
	return m.Store.WriteJSON(settingsFile, settings{Accounts: m.entries})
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
		go m.bring(user, true)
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
	go m.bring(user, true)
	return nil
}

// bring makes an account's Nod run as stored: images, files, gate, stack,
// first setup, name.
func (m *Manager) bring(user string, wait bool) {
	ctx := m.context()
	e, ok := m.entry(user)
	if !ok {
		return
	}
	fail := func(step string, err error) {
		slog.Warn("nod: could not start", "user", user, "step", step, "err", err)
		m.setState(user, "failed", step)
	}
	v := m.version()
	for _, ref := range v.All() {
		if !m.Engine.HasImage(ctx, ref) {
			if err := m.Engine.Pull(ctx, ref); err != nil {
				fail("pull", err)
				return
			}
		}
	}
	m.setState(user, "starting", "")
	// The name comes first: write asks the proxy for it (the public
	// address of Nod), and the proxy knows only published names.
	m.publish()
	file, err := m.write(e)
	if err != nil {
		fail("files", err)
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
	if !e.Provisioned {
		if err := m.provision(ctx, e, c); err != nil {
			fail("setup", err)
			return
		}
	}
	m.mu.Lock()
	if cur, ok := m.entries[user]; ok && cur.ID == e.ID && cur.Version != v.Version {
		cur.Version = v.Version
		m.entries[user] = cur
		_ = m.save()
	}
	m.mu.Unlock()
	m.setState(user, "running", "")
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
func (m *Manager) write(e Entry) (string, error) {
	dir := m.dir(e.ID)
	if dir == "" {
		return "", ErrNoDocker
	}
	host := m.host(e)
	if host == "" {
		return "", ErrNoProxy
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// Nod's server, browser and workspace run as UID 1000 (node); the
	// database's entrypoint takes its folder over itself.
	for _, sub := range []string{"server", "workspace", "tools", "browser"} {
		p := filepath.Join(dir, sub)
		if err := os.MkdirAll(p, 0o700); err != nil {
			return "", err
		}
		if os.Geteuid() == 0 {
			if err := os.Chown(p, 1000, 1000); err != nil {
				return "", err
			}
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "postgres"), 0o700); err != nil {
		return "", err
	}
	env := strings.Join([]string{
		"NOD_AUTH_TOKEN=" + e.Token, "NOD_VAULT_KEY=" + e.Vault, "POSTGRES_PASSWORD=" + e.DBPass,
		"DATABASE_URL=postgresql://nod:" + e.DBPass + "@postgres:5432/nod", "",
	}, "\n")
	envFile := filepath.Join(dir, "nod.env")
	if err := writeFile(envFile, []byte(env)); err != nil {
		return "", err
	}
	spec := Spec{ID: e.ID, Version: m.version(), Port: e.Port, PublicURL: "https://" + host, Dir: dir, EnvFile: envFile,
		RuntimeDir: m.runtimeDir(e.ID), local: m.Version.Tag != "" && !m.Version.Ready()}
	if ca := m.caPEM(); len(ca) > 0 {
		spec.CAFile = filepath.Join(dir, "ca.pem")
		if err := writeFile(spec.CAFile, ca); err != nil {
			return "", err
		}
		if os.Geteuid() == 0 {
			_ = os.Chmod(spec.CAFile, 0o644)
		}
	}
	if e.Model.Kind == "ollama" {
		if network, _, ok := m.Engine.Ollama(m.context()); ok {
			spec.Ollama = network
		}
	}
	compose, err := Render(spec)
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, "compose.json")
	return file, writeFile(file, []byte(compose))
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
		if !e.Off {
			out = append(out, Published{App: App(e.ID), Owner: user, Bearer: e.Token, Port: e.Port})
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
	if m.ctx == nil {
		return context.Background()
	}
	return m.ctx
}

// Disable takes an account's Nod away: the stack stops and goes, the
// token is revoked; with purge its data goes too.
func (m *Manager) Disable(user string, purge bool) error {
	e, ok := m.entry(user)
	if !ok || e.Off && !purge {
		return ErrUnknown
	}
	m.setState(user, "removing", "")
	go func() {
		ctx := m.context()
		if dir := m.dir(e.ID); dir != "" {
			file := filepath.Join(dir, "compose.json")
			if _, err := os.Stat(file); err == nil {
				if _, err := m.Engine.Compose(ctx, Project(e.ID), file, "down", "--remove-orphans", "--timeout", "20"); err != nil {
					slog.Warn("nod: could not stop", "user", user, "err", err)
					m.setState(user, "failed", "remove")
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
		if ok && !purge && cur.ID == e.ID {
			// The data stay, and with them what opens them.
			cur.Off = true
			m.entries[user] = cur
		} else {
			if cur.MCPToken != "" && m.Revoke != nil {
				m.Revoke(user, cur.MCPToken)
			}
			delete(m.entries, user)
		}
		delete(m.state, user)
		err := m.save()
		m.mu.Unlock()
		if err != nil {
			slog.Warn("nod: settings not saved", "err", err)
		}
		m.publish()
	}()
	return nil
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
// lasts; Docker may start later than titand.
func (m *Manager) Run(ctx context.Context) {
	m.mu.Lock()
	m.ctx = ctx
	m.mu.Unlock()
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if m.DockerRoot() != "" && m.version().Ready() {
			m.mu.Lock()
			var todo, gone, locked, renew []string
			for user, e := range m.entries {
				account, ok := m.Lookup(user)
				r := m.state[user]
				switch {
				case e.Off && ok && account.Created.Equal(e.Created) && account.UID == e.UID:
					continue
				case r != nil && r.state == "running" && e.MCPToken != "" && m.TokenValid != nil && !m.TokenValid(user, e.MCPToken):
					renew = append(renew, user)
				case !ok || !account.Created.Equal(e.Created) || account.UID != e.UID:
					gone = append(gone, user)
				case account.Disabled:
					if r != nil && r.state == "running" {
						locked = append(locked, user)
					}
				case r == nil || r.state == "" || r.state == "locked":
					todo = append(todo, user)
				}
			}
			m.mu.Unlock()
			for _, user := range gone {
				m.Forget(user)
			}
			for _, user := range locked {
				m.stop(user)
			}
			for _, user := range renew {
				go m.renew(user)
			}
			for _, user := range todo {
				m.setState(user, "starting", "")
				go m.bring(user, false)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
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
	if !ok || e.Off {
		return Status{}, false
	}
	v := m.version()
	s := Status{User: user, App: App(e.ID), State: r.state, Error: r.err, Version: e.Version, Model: e.Model}
	if s.State == "" {
		s.State = "stopped"
	}
	if s.Version == "" {
		s.Version = v.Version
	}
	s.Update = e.Version != "" && e.Version != v.Version && v.Ready()
	if s.State == "running" {
		s.URL = m.URL(App(e.ID))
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
// database first, then the stack with the new images.
func (m *Manager) Update() error {
	v := m.version()
	if !v.Ready() {
		return ErrNotReady
	}
	m.mu.Lock()
	var users []string
	for user, e := range m.entries {
		if e.Version != v.Version {
			users = append(users, user)
		}
		if r := m.state[user]; r != nil && (r.state == "installing" || r.state == "updating" || r.state == "removing") {
			m.mu.Unlock()
			return ErrBusy
		}
	}
	m.mu.Unlock()
	for _, user := range users {
		m.setState(user, "updating", "")
	}
	go func() {
		for _, user := range users {
			e, ok := m.entry(user)
			if !ok {
				continue
			}
			if err := m.backup(m.context(), e); err != nil {
				slog.Warn("nod: no copy of the database, not updated", "user", user, "err", err)
				m.setState(user, "failed", "backup")
				continue
			}
			m.bring(user, true)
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
	if err := m.provision(m.context(), Entry{User: e.User, ID: e.ID, Port: e.Port, Token: e.Token, MCPToken: e.MCPToken, Model: Model{Kind: "later"}},
		client{port: e.Port, host: m.host(e), token: e.Token}); err != nil {
		slog.Warn("nod: new MCP token not given", "user", user, "err", err)
		m.setState(user, "failed", "setup")
	}
}

// stop halts a locked account's Nod (its schedules too); it starts again
// when the account is unlocked.
func (m *Manager) stop(user string) {
	e, ok := m.entry(user)
	dir := m.dir(e.ID)
	if !ok || dir == "" {
		return
	}
	if _, err := m.Engine.Compose(m.context(), Project(e.ID), filepath.Join(dir, "compose.json"), "stop", "--timeout", "20"); err != nil {
		slog.Warn("nod: could not stop", "user", user, "err", err)
		return
	}
	m.setState(user, "", "")
	m.mu.Lock()
	if r := m.state[user]; r != nil {
		r.state = "locked"
	}
	m.mu.Unlock()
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
