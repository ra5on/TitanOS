package kyceapp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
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

// The Kyce instances of the accounts (docs/KYCE-APP.md). An administrator
// installs Kyce for an account; titand does the rest:
//
//   - takes the image of the Kyce entry of the official App Center source,
//     pinned by digest, and pulls it by that digest;
//   - makes the instance's internal network and reads the host's address
//     in it (the only way to titand);
//   - writes the folders, the env file with a new token and the compose
//     file under <Docker volume>/.titanos/kyce/<account>/;
//   - starts the container, checks that it runs exactly that image and
//     publishes its name kyce-<id> in the app proxy, for that account only.
//
// On the stick lies only system/kyce-instances.json: who has an instance
// and who holds its emergency stop, written when a person changes that.
// Everything else (token hash, digest) lives in state.json next to the
// instance's data, root-owned and outside the container's mount.

const listFile = "system/kyce-instances.json"

// Who holds an instance's emergency stop.
const (
	ByAdmin  = "admin"
	ByPerson = "person"
)

// listed is one account's entry on the stick.
type listed struct {
	Created time.Time `json:"created"`
	// Stopped: who holds the emergency stop ("admin", "person"), "" none.
	Stopped string `json:"stopped,omitempty"`
}

type listFileData struct {
	Accounts map[string]listed `json:"accounts"`
}

// state is the private operational data of an instance (state.json).
type state struct {
	Account string    `json:"account"`
	Created time.Time `json:"created"`
	ID      string    `json:"id"`
	// Image is Repository@sha256:… as installed; it changes only when an
	// administrator installs again (an update).
	Image string `json:"image"`
	// TokenHash is the hex SHA-256 of the instance's token; "" revoked.
	TokenHash string `json:"tokenHash,omitempty"`
	// TokenImage is the image the token was issued for: a new digest
	// gets a new token.
	TokenImage string `json:"tokenImage,omitempty"`
	// ProxySecret is what the app proxy sends as Bearer with the owner's
	// pass, so that the instance's UI answers only through the proxy. It
	// opens nothing in titand.
	ProxySecret string `json:"proxySecret"`
	// Env is the env file without the token, as written with it; another
	// one (new address) needs a new token, because titand cannot write
	// the old one again.
	Env   string    `json:"env,omitempty"`
	Since time.Time `json:"since"`
}

// Account is what an instance needs of a TitanOS account.
type Account struct {
	Name     string
	Created  time.Time
	Disabled bool
}

// Published is an instance's name for the app proxy.
type Published struct {
	App, Owner, Bearer, Host string
	Port                     int
}

// Status is an instance as the pages show it.
type Status struct {
	Account string `json:"account"`
	App     string `json:"app"`
	// State: installing, updating, starting, running, stopped, locked,
	// removing, failed.
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// Stopped: who holds the emergency stop (admin, person), "" none.
	Stopped string `json:"stopped,omitempty"`
	Image   string `json:"image,omitempty"`
	// Update: the official source has another digest than installed.
	Update    bool   `json:"update"`
	URL       string `json:"url,omitempty"`
	MemoryMiB int    `json:"memoryMiB"`
}

// Manager keeps the instances.
type Manager struct {
	Store  *config.Store
	Engine Engine
	// DockerRoot is Docker's data folder on its volume ("" while Docker
	// does not run); the instances live next to it under .titanos/kyce.
	DockerRoot func() string
	// Account returns an account as it is now; false if it does not exist.
	Account func(name string) (Account, bool)
	// Image is the image of the Kyce entry of the official source (never
	// another source); false while that source is not fetched.
	Image func() (string, bool)
	// TitanURL is titand's web listener as an instance reaches it,
	// https://<name>[:port] with a name its certificate covers.
	TitanURL func() string
	// URL is the address of an app name in the app proxy ("" none).
	URL func(app string) string
	// ProxyOn tells whether the HTTPS names for apps are on; nil: on.
	ProxyOn func() bool
	// Publish hands the names of the running instances to the app proxy.
	Publish func([]Published)
	// Guard loads the host rule that keeps the instances to titand
	// (guard.go); nil in tests.
	Guard func(context.Context) error
	// MemAvailable is the RAM free for new work in bytes; nil: not checked.
	MemAvailable func() int64
	// DiskFree is the space free for root in bytes on the volume of a
	// path (0 unknown); nil: not checked.
	DiskFree func(path string) int64
	// CA is the TitanOS certificate authority (PEM), nil if there is none.
	CA func() []byte
	// MemoryMiB is each instance's memory limit (default 1024), UID the
	// user it runs as (default 1000).
	MemoryMiB, UID int

	mu     sync.Mutex
	loaded bool
	listed map[string]listed
	states map[string]*state
	runs   map[string]*run
	ctx    context.Context
}

// run is what runs for one account, in RAM.
type run struct {
	state, err string
	// addr is the container's address the proxy dials.
	addr string
	work context.CancelFunc
	done chan struct{}
	// failures counts the failed starts in a row, failedAt the last one.
	failures int
	failedAt time.Time
}

// Errors the API turns into answers.
var (
	ErrNotReady    = errors.New("kyce: no pinned Kyce image in the official App Center source")
	ErrNoDocker    = errors.New("kyce: Docker does not run")
	ErrNoProxy     = errors.New("kyce: the HTTPS names for apps are off")
	ErrNoAccount   = errors.New("kyce: unknown account")
	ErrLocked      = errors.New("kyce: the account is locked")
	ErrUnknown     = errors.New("kyce: no instance for this account")
	ErrBusy        = errors.New("kyce: busy")
	ErrMemory      = errors.New("kyce: not enough free memory")
	ErrDisk        = errors.New("kyce: not enough free disk space")
	ErrAdminStop   = errors.New("kyce: an administrator stopped the instance")
	ErrUnavailable = errors.New("kyce: list of instances unavailable")
)

func (m *Manager) memoryMiB() int {
	if m.MemoryMiB > 0 {
		return m.MemoryMiB
	}
	return 1024
}

func (m *Manager) uid() int {
	if m.UID > 0 {
		return m.UID
	}
	return 1000
}

// Load reads who has an instance; a missing file means nobody.
func (m *Manager) Load() error {
	var l listFileData
	err := m.Store.ReadJSON(listFile, &l)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		m.mu.Lock()
		m.init()
		m.mu.Unlock()
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	for name, e := range l.Accounts {
		if accountRE.MatchString(name) {
			m.listed[name] = e
		}
	}
	m.loaded = true
	return nil
}

// init makes the maps; m.mu is held.
func (m *Manager) init() {
	if m.listed == nil {
		m.listed = map[string]listed{}
		m.states = map[string]*state{}
		m.runs = map[string]*run{}
	}
}

// saveList writes the stick file; m.mu is held. config.Store writes
// nothing when the content is the same.
func (m *Manager) saveList() error {
	if !m.loaded {
		return ErrUnavailable
	}
	return m.Store.WriteJSON(listFile, listFileData{Accounts: m.listed})
}

// pinned is the image of the official source, if it is the Kyce image by
// digest.
func (m *Manager) pinned() (string, error) {
	if m.Image == nil {
		return "", ErrNotReady
	}
	image, ok := m.Image()
	if !ok || !Pinned(image) {
		return "", ErrNotReady
	}
	return image, nil
}

// root is .titanos/kyce on Docker's volume ("" while Docker does not run).
func (m *Manager) root() string {
	if m.DockerRoot == nil {
		return ""
	}
	r := m.DockerRoot()
	if r == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(r), "kyce")
}

func (m *Manager) dir(account string) string {
	root := m.root()
	if root == "" || !accountRE.MatchString(account) {
		return ""
	}
	return filepath.Join(root, account)
}

// privateDir makes a folder (mode, owner uid when titand runs as root)
// and refuses a link or anything else in its place.
func privateDir(path string, mode os.FileMode, uid int) error {
	if err := os.Mkdir(path, mode); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("kyce: %s is not a folder", path)
	}
	if err := os.Chmod(path, mode); err != nil {
		return err
	}
	if os.Geteuid() == 0 {
		return os.Lchown(path, uid, uid)
	}
	return nil
}

func writeFile(path string, data []byte, mode os.FileMode) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
		return os.Chmod(path, mode)
	}
	tmp := path + ".tmp"
	_ = os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// readState reads an instance's state.json; nil if there is none.
func readState(dir string) (*state, error) {
	data, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st state
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func writeState(dir string, st *state) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, "state.json"), append(data, '\n'), 0o600)
}

func (m *Manager) setState(account, st, err string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setStateLocked(account, st, err)
}

func (m *Manager) setStateLocked(account, st, err string) {
	m.init()
	r := m.runs[account]
	if r == nil {
		r = &run{}
		m.runs[account] = r
	}
	r.state, r.err = st, err
	switch st {
	case "failed":
		r.failures++
		r.failedAt = time.Now()
	case "running":
		r.failures = 0
	default:
		r.addr = ""
	}
}

// roomFor tells whether the NAS has the RAM for one more instance: its
// limit and 256 MiB besides.
func (m *Manager) roomFor() error {
	if m.MemAvailable == nil {
		return nil
	}
	need := int64(m.memoryMiB()+256) << 20
	if free := m.MemAvailable(); free > 0 && free < need {
		return ErrMemory
	}
	return nil
}

// DiskNeed is the free space a new instance needs on the Docker volume:
// the image if it is not there yet, the data of the instance and room to
// grow.
const DiskNeed = 2 << 30

// diskFor tells whether the Docker volume has the room for one more
// instance.
func (m *Manager) diskFor() error {
	if m.DiskFree == nil {
		return nil
	}
	if free := m.DiskFree(filepath.Dir(m.root())); free > 0 && free < DiskNeed {
		return ErrDisk
	}
	return nil
}

// Ready tells whether instances can be installed at all.
func (m *Manager) Ready() error {
	if _, err := m.pinned(); err != nil {
		return err
	}
	if m.root() == "" {
		return ErrNoDocker
	}
	if m.ProxyOn != nil && !m.ProxyOn() {
		return ErrNoProxy
	}
	return nil
}

// Install gives an account its instance, or brings an installed one to
// the digest of the official source now (an update: a new token too).
// The work goes on in the background.
func (m *Manager) Install(account string) error {
	image, err := m.pinned()
	if err != nil {
		return err
	}
	if err := m.Ready(); err != nil {
		return err
	}
	a, ok := m.Account(account)
	if !ok || !accountRE.MatchString(account) {
		return ErrNoAccount
	}
	if a.Disabled {
		return ErrLocked
	}
	if err := m.roomFor(); err != nil {
		return err
	}
	if err := m.diskFor(); err != nil {
		return err
	}
	m.mu.Lock()
	m.init()
	if r := m.runs[account]; r != nil && (r.work != nil || r.state == "removing") {
		m.mu.Unlock()
		return ErrBusy
	}
	l, exists := m.listed[account]
	if exists && !l.Created.Equal(a.Created) {
		// The instance of an earlier account of that name: Run removes it.
		m.mu.Unlock()
		return ErrBusy
	}
	if !exists {
		m.listed[account] = listed{Created: a.Created}
		if err := m.saveList(); err != nil {
			delete(m.listed, account)
			m.mu.Unlock()
			return err
		}
	}
	m.mu.Unlock()
	if exists {
		m.setState(account, "updating", "")
	} else {
		m.setState(account, "installing", "")
	}
	go m.do(account, func(ctx context.Context) { m.bring(ctx, account, image) })
	return nil
}

// Start lifts the emergency stop and starts the instance. A person cannot
// lift a stop of an administrator.
func (m *Manager) Start(account, by string) error {
	a, ok := m.Account(account)
	m.mu.Lock()
	m.init()
	l, exists := m.listed[account]
	if !exists {
		m.mu.Unlock()
		return ErrUnknown
	}
	if l.Stopped == ByAdmin && by != ByAdmin {
		m.mu.Unlock()
		return ErrAdminStop
	}
	if r := m.runs[account]; r != nil && (r.work != nil || r.state == "removing") {
		m.mu.Unlock()
		return ErrBusy
	}
	m.mu.Unlock()
	if !ok || !a.Created.Equal(l.Created) {
		return ErrNoAccount
	}
	if a.Disabled {
		return ErrLocked
	}
	if err := m.roomFor(); err != nil {
		return err
	}
	m.mu.Lock()
	l.Stopped = ""
	m.listed[account] = l
	err := m.saveList()
	m.mu.Unlock()
	if err != nil {
		return err
	}
	m.setState(account, "starting", "")
	go m.do(account, func(ctx context.Context) { m.bring(ctx, account, "") })
	return nil
}

// Stop holds the instance by its emergency stop: Lookup says stopped (the
// API refuses every call of its token) and the container stops. A stop of
// an administrator stays one when the person stops too.
func (m *Manager) Stop(account, by string) error {
	m.mu.Lock()
	m.init()
	l, exists := m.listed[account]
	if !exists {
		m.mu.Unlock()
		return ErrUnknown
	}
	if l.Stopped != ByAdmin {
		l.Stopped = by
	}
	m.listed[account] = l
	err := m.saveList()
	m.mu.Unlock()
	if err != nil {
		return err
	}
	m.cancelWork(account)
	m.publish()
	if !m.halt(account) {
		m.setState(account, "failed", "stop")
		return nil
	}
	m.setState(account, "stopped", "")
	return nil
}

// Remove takes an account's instance away with its data: the container
// and its network go, the token is revoked, the folder is deleted.
func (m *Manager) Remove(account string) error {
	if m.root() == "" {
		// Its container would come back by itself with Docker, unmanaged
		// (as docker_remove_needs_engine for apps). A deleted account's
		// instance stays listed; Run removes it once Docker runs.
		return ErrNoDocker
	}
	m.mu.Lock()
	m.init()
	if _, ok := m.listed[account]; !ok {
		m.mu.Unlock()
		return ErrUnknown
	}
	if r := m.runs[account]; r != nil && r.state == "removing" {
		m.mu.Unlock()
		return ErrBusy
	}
	m.setStateLocked(account, "removing", "")
	m.mu.Unlock()
	go m.remove(account)
	return nil
}

// Forget takes the instance of an account that is deleted.
func (m *Manager) Forget(account string) {
	_ = m.Remove(account)
}

// remove is Remove's work.
func (m *Manager) remove(account string) {
	m.cancelWork(account)
	ctx := m.context()
	m.mu.Lock()
	l := m.listed[account]
	st := m.states[account]
	if st != nil {
		// Revoked at once, before anything else.
		st.TokenHash = ""
	}
	m.mu.Unlock()
	m.publish()
	id := ID(account, l.Created)
	if st != nil && st.ID != "" {
		id = st.ID
	}
	failed := func(err error) {
		slog.Warn("kyce: instance not removed", "account", account, "err", err)
		m.setState(account, "failed", "remove")
	}
	if dir := m.dir(account); dir != "" {
		file := filepath.Join(dir, "compose.json")
		if _, err := os.Stat(file); err == nil {
			if _, err := m.Engine.Compose(ctx, Project(id), file, "down", "--remove-orphans", "--timeout", "20"); err != nil {
				failed(err)
				return
			}
		}
		if err := m.Engine.RemoveNetwork(ctx, Network(id), id); err != nil {
			failed(err)
			return
		}
		if err := purge(m.root(), dir); err != nil {
			failed(err)
			return
		}
	} else {
		// Docker went away meanwhile: Run tries again once it runs.
		failed(ErrNoDocker)
		return
	}
	m.mu.Lock()
	delete(m.listed, account)
	delete(m.states, account)
	delete(m.runs, account)
	err := m.saveList()
	m.mu.Unlock()
	if err != nil {
		slog.Warn("kyce: list of instances not saved", "err", err)
	}
	m.publish()
}

// purge removes an instance's folder, which must be right below root.
func purge(root, dir string) error {
	if root == "" || filepath.Dir(dir) != root || !accountRE.MatchString(filepath.Base(dir)) {
		return fmt.Errorf("kyce: refusing to remove %s", dir)
	}
	return os.RemoveAll(dir)
}

// do runs fn as the account's work: one at a time, cancelled by
// cancelWork. false: other work goes on.
func (m *Manager) do(account string, fn func(ctx context.Context)) bool {
	m.mu.Lock()
	m.init()
	r := m.runs[account]
	if r == nil {
		r = &run{}
		m.runs[account] = r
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
		if cur := m.runs[account]; cur != nil && cur.done == done {
			cur.work, cur.done = nil, nil
		}
		m.mu.Unlock()
		close(done)
	}()
	fn(ctx)
	return true
}

// cancelWork stops the account's work and waits until it gave up.
func (m *Manager) cancelWork(account string) {
	m.mu.Lock()
	var done chan struct{}
	if r := m.runs[account]; r != nil && r.work != nil {
		r.work()
		done = r.done
	}
	m.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Minute):
			slog.Warn("kyce: work did not stop in time", "account", account)
		}
	}
}

func (m *Manager) context() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ctxLocked()
}

func (m *Manager) ctxLocked() context.Context {
	if m.ctx == nil {
		return context.Background()
	}
	return m.ctx
}

// wanted tells whether the account's instance is still listed for that
// account and not stopped.
func (m *Manager) wanted(account string, created time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.listed[account]
	return ok && l.Created.Equal(created) && l.Stopped == ""
}

// titanHost splits titand's address into the name for the container.
func titanHost(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Path != "" && u.Path != "/" {
		return "", false
	}
	return strings.ToLower(u.Hostname()), hostRE.MatchString(strings.ToLower(u.Hostname()))
}

// loadState reads the state of an instance, or starts one; a state of an
// earlier account of the same name is never taken over.
func (m *Manager) loadState(dir, account string, created time.Time) (*state, error) {
	st, err := readState(dir)
	if err != nil {
		return nil, err
	}
	id := ID(account, created)
	if st == nil || st.Account != account || !st.Created.Equal(created) || st.ID != id {
		st = &state{Account: account, Created: created, ID: id, ProxySecret: secret(32), Since: time.Now().UTC()}
	}
	if st.ProxySecret == "" {
		st.ProxySecret = secret(32)
	}
	return st, nil
}

// bring makes an account's instance run as stored; image is a new digest
// to install ("" keeps the installed one). Each step first looks whether
// the instance is still wanted.
func (m *Manager) bring(ctx context.Context, account, image string) {
	a, ok := m.Account(account)
	if !ok || a.Disabled {
		return
	}
	gone := func() bool { return ctx.Err() != nil || !m.wanted(account, a.Created) }
	if gone() {
		return
	}
	fail := func(step string, err error) {
		if gone() {
			return
		}
		slog.Warn("kyce: instance could not start", "account", account, "step", step, "err", err)
		m.setState(account, "failed", step)
	}
	root, dir := m.root(), m.dir(account)
	if dir == "" {
		fail("docker", ErrNoDocker)
		return
	}
	if err := os.MkdirAll(filepath.Dir(root), 0o755); err != nil {
		fail("files", err)
		return
	}
	data := filepath.Join(dir, "data")
	for _, d := range []struct {
		path string
		mode os.FileMode
		uid  int
	}{{root, 0o700, 0}, {dir, 0o700, 0}, {data, 0o700, m.uid()}} {
		if err := privateDir(d.path, d.mode, d.uid); err != nil {
			fail("files", err)
			return
		}
	}
	st, err := m.loadState(dir, account, a.Created)
	if err != nil {
		fail("files", err)
		return
	}
	if image != "" {
		st.Image = image
	}
	if st.Image == "" {
		// Listed, but its state is not on this volume: the digest of the
		// official source, once it is fetched.
		if st.Image, err = m.pinned(); err != nil {
			fail("image", err)
			return
		}
	}
	if !Pinned(st.Image) {
		fail("image", ErrNotReady)
		return
	}
	if !m.Engine.HasImage(ctx, st.Image) {
		if err := m.Engine.Pull(ctx, st.Image); err != nil {
			fail("pull", err)
			return
		}
	}
	if gone() {
		return
	}
	m.setState(account, "starting", "")
	gateway, err := m.Engine.Network(ctx, Network(st.ID), Bridge(st.ID), st.ID)
	if err != nil {
		fail("network", err)
		return
	}
	titan := ""
	if m.TitanURL != nil {
		titan = m.TitanURL()
	}
	host, ok := titanHost(titan)
	if !ok {
		fail("titan", fmt.Errorf("no address of titand: %q", titan))
		return
	}
	// Its own address Kyce learns from each request: the proxy keeps the
	// Host the browser asked for. It is not written here, because the
	// proxy knows the name only once the instance is published.
	env := "KYCE_TITAN_URL=" + titan + "\n" + "KYCE_PROXY_SECRET=" + st.ProxySecret + "\n"
	envFile := filepath.Join(dir, "kyce.env")
	_, envErr := os.Stat(envFile)
	var token string
	if st.TokenHash == "" || st.TokenImage != st.Image || st.Env != env || envErr != nil {
		token, st.TokenHash = newToken()
		st.TokenImage, st.Env = st.Image, env
	}
	// The hash first: a token in a file is never one titand does not know.
	if err := writeState(dir, st); err != nil {
		fail("files", err)
		return
	}
	m.mu.Lock()
	m.states[account] = st
	m.mu.Unlock()
	if token != "" {
		if err := writeFile(envFile, []byte(env+"KYCE_TOKEN="+token+"\n"), 0o600); err != nil {
			fail("files", err)
			return
		}
	}
	spec := Spec{ID: st.ID, Image: st.Image, DataDir: data, EnvFile: envFile, TitanHost: host, Gateway: gateway,
		MemoryMiB: m.memoryMiB(), UID: m.uid()}
	var ca []byte
	if m.CA != nil {
		ca = m.CA()
	}
	if len(ca) == 0 {
		fail("files", errors.New("the certificate authority of TitanOS is not ready"))
		return
	}
	spec.CAFile = filepath.Join(dir, "ca.pem")
	if err := writeFile(spec.CAFile, ca, 0o644); err != nil {
		fail("files", err)
		return
	}
	compose, err := Render(spec)
	if err != nil {
		fail("files", err)
		return
	}
	file := filepath.Join(dir, "compose.json")
	if err := writeFile(file, []byte(compose), 0o600); err != nil {
		fail("files", err)
		return
	}
	if m.Guard != nil {
		// No instance without its rule.
		if err := m.Guard(ctx); err != nil {
			fail("guard", err)
			return
		}
	}
	if gone() {
		return
	}
	if c, err := m.Engine.Container(ctx, ContainerName(st.ID), Network(st.ID)); err != nil || !c.Running {
		if err := m.roomFor(); err != nil {
			fail("memory", err)
			return
		}
	}
	if _, err := m.Engine.Compose(ctx, Project(st.ID), file, "up", "--detach", "--remove-orphans"); err != nil {
		fail("start", err)
		return
	}
	addr, err := m.verify(ctx, st)
	if err != nil {
		// Not the pinned image: it keeps no token and does not run.
		m.revoke(account)
		_, _ = m.Engine.Compose(m.context(), Project(st.ID), file, "stop", "--timeout", "20")
		fail("image", err)
		return
	}
	if gone() {
		return
	}
	m.mu.Lock()
	m.setStateLocked(account, "running", "")
	m.runs[account].addr = addr
	m.mu.Unlock()
	m.publish()
}

// verify checks the running container: it runs exactly the pinned image
// and has an address in its network. It returns that address.
func (m *Manager) verify(ctx context.Context, st *state) (string, error) {
	c, err := m.Engine.Container(ctx, ContainerName(st.ID), Network(st.ID))
	if err != nil {
		return "", err
	}
	if !c.Running {
		return "", errors.New("container does not run")
	}
	want, err := m.Engine.ImageID(ctx, st.Image)
	if err != nil {
		return "", err
	}
	if want == "" || c.Image != want {
		return "", fmt.Errorf("container runs %s, not %s", c.Image, st.Image)
	}
	a, err := netip.ParseAddr(c.Address)
	if err != nil || !a.Is4() || !a.IsPrivate() {
		return "", fmt.Errorf("no address in its network: %q", c.Address)
	}
	return c.Address, nil
}

// revoke ends an instance's token, in RAM at once and in its state.
func (m *Manager) revoke(account string) {
	m.mu.Lock()
	st := m.states[account]
	if st == nil || st.TokenHash == "" {
		m.mu.Unlock()
		return
	}
	st.TokenHash, st.Env = "", ""
	cp := *st
	m.mu.Unlock()
	if dir := m.dir(account); dir != "" {
		if err := writeState(dir, &cp); err != nil {
			slog.Warn("kyce: revoked token not saved", "account", account, "err", err)
		}
		// The plain token goes too; the next start writes a new one.
		_ = os.Remove(filepath.Join(dir, "kyce.env"))
	}
}

// halt stops an instance's container, its data kept.
func (m *Manager) halt(account string) bool {
	dir := m.dir(account)
	m.mu.Lock()
	l, ok := m.listed[account]
	m.mu.Unlock()
	if !ok || dir == "" {
		return true
	}
	file := filepath.Join(dir, "compose.json")
	if _, err := os.Stat(file); err != nil {
		return true
	}
	if _, err := m.Engine.Compose(m.context(), Project(ID(account, l.Created)), file, "stop", "--timeout", "20"); err != nil {
		slog.Warn("kyce: could not stop", "account", account, "err", err)
		return false
	}
	return true
}

// Endpoint is how titand itself reaches the running instance of an
// account (Home Assistant's questions): its address in the instance's
// network and the secret the proxy sends. ok is false unless it runs.
func (m *Manager) Endpoint(account string) (base, secret string, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, listed := m.listed[account]
	r, st := m.runs[account], m.states[account]
	if !listed || l.Stopped != "" || r == nil || r.state != "running" || r.addr == "" || st == nil || st.ProxySecret == "" {
		return "", "", false
	}
	return "http://" + net.JoinHostPort(r.addr, strconv.Itoa(UIPort)), st.ProxySecret, true
}

// publish hands the names of the running instances to the app proxy.
func (m *Manager) publish() {
	if m.Publish == nil {
		return
	}
	m.mu.Lock()
	var out []Published
	for account, l := range m.listed {
		r, st := m.runs[account], m.states[account]
		if l.Stopped != "" || r == nil || r.state != "running" || r.addr == "" || st == nil || st.ProxySecret == "" {
			continue
		}
		out = append(out, Published{App: App(st.ID), Owner: account, Bearer: st.ProxySecret, Host: r.addr, Port: UIPort})
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].App < out[j].App })
	m.Publish(out)
}

// Lookup gives the account of an instance's token (api.KyceInstances):
// the hash of the token is compared in constant time with every
// instance's, and a locked, deleted or newly made account gives nothing.
func (m *Manager) Lookup(token string) (account string, created time.Time, stopped bool, ok bool) {
	if token == "" || len(token) > 256 {
		return "", time.Time{}, false, false
	}
	sum := sha256.Sum256([]byte(token))
	m.mu.Lock()
	var found string
	for name, st := range m.states {
		// No early end: the time does not tell which instance matched.
		if sameHash(sum[:], st.TokenHash) {
			found = name
		}
	}
	var l listed
	var st state
	listedOK := false
	if found != "" {
		l, listedOK = m.listed[found]
		st = *m.states[found]
	}
	m.mu.Unlock()
	if !listedOK || !l.Created.Equal(st.Created) {
		return "", time.Time{}, false, false
	}
	a, exists := m.Account(found)
	if !exists || a.Disabled || !a.Created.Equal(st.Created) {
		return "", time.Time{}, false, false
	}
	return found, st.Created, l.Stopped != "", true
}

// Run starts the listed instances and keeps them while ctx lasts; Docker
// may start later than titand. Each minute it compares them with the
// accounts (deleted: removed with data; locked: token revoked, stopped)
// and with Docker, and tries failed ones again after a pause. Every 15
// seconds it loads the host rule again while an instance runs.
func (m *Manager) Run(ctx context.Context) {
	m.mu.Lock()
	m.init()
	m.ctx = ctx
	m.mu.Unlock()
	go m.guardLoop(ctx, 15*time.Second)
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

// retryAfter is the pause before a failed instance is tried again: one
// minute, doubled with each failure in a row, at most an hour.
func retryAfter(failures int) time.Duration {
	d := time.Minute
	for i := 1; i < failures && d < time.Hour; i++ {
		d *= 2
	}
	return min(d, time.Hour)
}

// tick is one round of Run.
func (m *Manager) tick(ctx context.Context) {
	if m.root() == "" {
		return
	}
	m.mu.Lock()
	m.init()
	var todo, gone, locked, stop, check []string
	for account, l := range m.listed {
		a, ok := m.Account(account)
		r := m.runs[account]
		same := ok && a.Created.Equal(l.Created)
		st := m.states[account]
		switch {
		case r != nil && r.state == "removing":
			continue
		case r != nil && r.state == "failed" && r.err == "remove":
			if time.Since(r.failedAt) >= retryAfter(r.failures) {
				gone = append(gone, account)
			}
		case !same:
			gone = append(gone, account)
		case a.Disabled:
			if r == nil || r.state != "locked" || st != nil && st.TokenHash != "" {
				locked = append(locked, account)
			}
		case r != nil && r.work != nil:
			continue
		case l.Stopped != "":
			if r == nil || r.state != "stopped" {
				stop = append(stop, account)
			}
		case r != nil && r.state == "running":
			check = append(check, account)
		case r != nil && r.state == "failed":
			if time.Since(r.failedAt) >= retryAfter(r.failures) {
				todo = append(todo, account)
			}
		default:
			todo = append(todo, account)
		}
	}
	m.mu.Unlock()
	for _, account := range gone {
		m.setState(account, "", "")
		_ = m.Remove(account)
	}
	for _, account := range locked {
		m.lock(account)
	}
	for _, account := range stop {
		m.loadStateFor(account)
		if m.halt(account) {
			m.setState(account, "stopped", "")
		}
	}
	for _, account := range check {
		if m.stale(ctx, account) {
			todo = append(todo, account)
		}
	}
	for _, account := range todo {
		m.setState(account, "starting", "")
		go m.do(account, func(ctx context.Context) { m.bring(ctx, account, "") })
	}
}

// loadStateFor reads the state of a stopped instance once, so that Lookup
// can answer "stopped" for its token after titand's start.
func (m *Manager) loadStateFor(account string) {
	m.mu.Lock()
	_, have := m.states[account]
	l := m.listed[account]
	m.mu.Unlock()
	dir := m.dir(account)
	if have || dir == "" {
		return
	}
	st, err := readState(dir)
	if err != nil || st == nil || st.Account != account || !st.Created.Equal(l.Created) {
		return
	}
	m.mu.Lock()
	if _, have := m.states[account]; !have {
		m.states[account] = st
	}
	m.mu.Unlock()
}

// lock handles a locked account: work stops, the token is revoked, the
// container stops. Unlocked, Run starts it again with a new token.
func (m *Manager) lock(account string) {
	m.cancelWork(account)
	m.loadStateFor(account)
	m.revoke(account)
	m.setState(account, "locked", "")
	m.publish()
	m.halt(account)
}

// stale tells whether an instance shown as running needs bringing up
// again: its container does not run, or not the pinned image.
func (m *Manager) stale(ctx context.Context, account string) bool {
	m.mu.Lock()
	st := m.states[account]
	m.mu.Unlock()
	if st == nil {
		return true
	}
	if _, err := m.verify(ctx, st); err != nil {
		slog.Info("kyce: instance not as expected, starting it again", "account", account, "err", err)
		return true
	}
	return false
}

// guardLoop loads the host rule again and again while an instance runs;
// when it cannot be loaded, the instances stop until it can.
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
		for account, r := range m.runs {
			if r.state == "running" || r.state == "starting" {
				on = append(on, account)
			}
		}
		m.mu.Unlock()
		if len(on) == 0 {
			continue
		}
		if err := m.Guard(ctx); err != nil {
			slog.Error("kyce: host rule not loaded, stopping the instances", "err", err)
			for _, account := range on {
				m.cancelWork(account)
				m.halt(account)
				m.setState(account, "failed", "guard")
			}
			m.publish()
		}
	}
}

// List shows every instance, for administrators.
func (m *Manager) List() []Status {
	m.mu.Lock()
	m.init()
	accounts := make([]string, 0, len(m.listed))
	for a := range m.listed {
		accounts = append(accounts, a)
	}
	m.mu.Unlock()
	slices.Sort(accounts)
	out := []Status{}
	for _, a := range accounts {
		if s, ok := m.Status(a); ok {
			out = append(out, s)
		}
	}
	return out
}

// Status shows one account's instance.
func (m *Manager) Status(account string) (Status, bool) {
	m.mu.Lock()
	m.init()
	l, ok := m.listed[account]
	var r run
	if p := m.runs[account]; p != nil {
		r = *p
	}
	var image string
	if st := m.states[account]; st != nil {
		image = st.Image
	}
	m.mu.Unlock()
	if !ok {
		return Status{}, false
	}
	id := ID(account, l.Created)
	s := Status{Account: account, App: App(id), State: r.state, Error: r.err, Stopped: l.Stopped, Image: image, MemoryMiB: m.memoryMiB()}
	if s.State == "" {
		s.State = "starting"
		if m.root() == "" {
			s.State = "stopped"
		}
	}
	if l.Stopped != "" && s.State != "removing" {
		s.State = "stopped"
	}
	if pinned, err := m.pinned(); err == nil && image != "" && pinned != image {
		s.Update = true
	}
	if s.State == "running" && m.URL != nil {
		s.URL = m.URL(s.App)
	}
	return s, true
}

// Owner names the account of an instance's app name
// (appaccess.Manager.Owner): ok for every valid kyce-<id>, with no owner
// when no instance has it.
func (m *Manager) Owner(app string) (string, bool) {
	id, ok := strings.CutPrefix(app, "kyce-")
	if !ok || !ValidID(id) {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for account, l := range m.listed {
		if ID(account, l.Created) == id {
			return account, true
		}
	}
	return "", true
}

// Has tells whether an account has an instance.
func (m *Manager) Has(account string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.listed[account]
	return ok
}

// KeptImages are the digests the Docker cleanup leaves: those installed.
func (m *Manager) KeptImages() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, st := range m.states {
		if _, digest, ok := strings.Cut(st.Image, "@"); ok && !seen[digest] {
			seen[digest] = true
			out = append(out, digest)
		}
	}
	return out
}
