// Package backuptarget lets this NAS take in the backups of other TitanOS.
//
// A backup job on the other NAS uses its "rest" destination: restic talks to
// the small server in this package, which stores what restic sends in a folder
// of its own for that NAS. The data is encrypted by the sending NAS with the
// password of its job; this side cannot read it.
//
// The server only listens on the Tailscale addresses of this NAS, never in the
// home network or the internet. Each sending NAS has its own name and a long
// random token (kept only as a hash) and reaches nothing but its own folder.
package backuptarget

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
	"github.com/ra5on/TitanOS/backend/internal/naming"
	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

const (
	settingsFile = "backup/target.json"
	// DefaultPort is where the server listens, on the Tailscale addresses.
	DefaultPort = 8750
	targetDir   = ".titanos/backup-target"
	maxSources  = 20
	maxBlob     = 1 << 30
	// stallLimit is how long a request may go without a byte moving before
	// its connection is closed. There is no limit on the whole request: a
	// pack of up to 1 GiB over a slow uplink takes as long as it takes.
	stallLimit = 2 * time.Minute
	// CodePrefix starts a pairing code.
	CodePrefix = "titanos-backup:"
)

var (
	ErrNotLoaded = errors.New("backuptarget: settings not loaded from /config")
	ErrInvalid   = errors.New("backuptarget: invalid request")
	ErrExists    = errors.New("backuptarget: this name is used already")
	ErrNotFound  = errors.New("backuptarget: no such source")
	ErrTooMany   = errors.New("backuptarget: too many sources")
	ErrNoNetwork = errors.New("backuptarget: Tailscale is not connected")
	ErrDisabled  = errors.New("backuptarget: not available in development mode")
	// ErrVolumeMissing, ErrDeleteData and ErrRemoving are answers of Remove.
	ErrVolumeMissing = errors.New("backuptarget: the volume with the backups is not mounted")
	ErrDeleteData    = errors.New("backuptarget: the backups could not be deleted completely")
	ErrRemoving      = errors.New("backuptarget: the source is being removed already")

	blobForm      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	repoTypes     = []string{"data", "index", "keys", "locks", "snapshots"}
	repoTypesForm = regexp.MustCompile(`^(data|index|keys|locks|snapshots)$`)
)

// Source is a NAS that may send its backups here.
type Source struct {
	Name string `json:"name"`
	// Hash is the SHA-256 of the token; the token itself is shown once.
	Hash    string    `json:"hash"`
	Created time.Time `json:"created"`
}

// Settings is /config/backup/target.json.
type Settings struct {
	Enabled bool `json:"enabled"`
	// Volume is where the backups of the others are kept.
	Volume  string   `json:"volume"`
	Port    int      `json:"port,omitempty"`
	Sources []Source `json:"sources"`
}

// SourceView is a source as the web UI sees it.
type SourceView struct {
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
	// Bytes is what the source stores here; Last is when it last wrote.
	Bytes uint64     `json:"bytes"`
	Last  *time.Time `json:"last"`
}

// View is what the web UI shows.
type View struct {
	Enabled bool         `json:"enabled"`
	Volume  string       `json:"volume"`
	Port    int          `json:"port"`
	Sources []SourceView `json:"sources"`
	// Listening is where the server answers right now.
	Listening []string `json:"listening"`
	// Problem is why it does not: no volume, no Tailscale.
	Problem string `json:"problem"`
}

// Manager keeps the settings and runs the server.
type Manager struct {
	store *config.Store
	// Disabled refuses to serve: in development mode there is no Tailscale.
	Disabled bool
	// Addresses returns the Tailscale addresses of this NAS; Host the name
	// others reach it by (empty if unknown).
	Addresses func() []string
	Host      func() string
	// Mounted returns the volumes that are mounted.
	Mounted func() []string
	// Replicas answers /<name>/_replica/… for Btrfs replication (package
	// replication); rest is the path after "_replica/".
	Replicas  func(w http.ResponseWriter, r *http.Request, source, volume, rest string)
	mountRoot string

	mu        sync.Mutex
	loaded    bool
	settings  Settings
	servers   map[string]*http.Server
	problem   string
	statCache map[string]stat
	// removing holds the sources whose data is being deleted.
	removing map[string]bool
	// stall replaces stallLimit in tests.
	stall time.Duration
}

type stat struct {
	at    time.Time
	bytes uint64
	last  time.Time
}

// NewManager returns a manager for the real system.
func NewManager(store *config.Store) *Manager {
	return &Manager{store: store, mountRoot: "/mnt", servers: map[string]*http.Server{}, statCache: map[string]stat{}, removing: map[string]bool{}}
}

// Load reads the settings from /config.
func (m *Manager) Load() error {
	settings := Settings{Sources: []Source{}}
	err := m.store.ReadJSON(settingsFile, &settings)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings, m.loaded = settings, true
	return nil
}

func (m *Manager) save(settings Settings) error {
	return m.store.WriteJSON(settingsFile, settings)
}

func (m *Manager) port() int {
	if m.settings.Port > 0 {
		return m.settings.Port
	}
	return DefaultPort
}

// repoDir is the folder of a source.
func (m *Manager) repoDir(volume, name string) string {
	return filepath.Join(m.mountRoot, volume, targetDir, name)
}

// Configure switches the server on or off and picks the volume.
func (m *Manager) Configure(enabled bool, volume string, mounted []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.loaded {
		return ErrNotLoaded
	}
	if enabled && (!naming.ValidVolume(volume) || !slices.Contains(mounted, volume)) {
		return fmt.Errorf("%w: volume", ErrInvalid)
	}
	next := m.settings
	next.Enabled = enabled
	if volume != "" {
		next.Volume = volume
	}
	if err := m.save(next); err != nil {
		return err
	}
	m.settings = next
	return nil
}

// Pair adds a source and returns the code the other NAS is given. The code
// holds the address, the name and the token; it is shown once.
func (m *Manager) Pair(name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	host := ""
	if m.Host != nil {
		host = m.Host()
	}
	if host == "" && m.Addresses != nil {
		for _, address := range m.Addresses() {
			if ip := net.ParseIP(address); ip != nil && ip.To4() != nil {
				host = address
				break
			}
		}
	}
	if host == "" && m.loaded {
		return "", ErrNoNetwork
	}
	token, err := m.addSourceLocked(name)
	if err != nil {
		return "", err
	}
	payload, _ := json.Marshal(map[string]any{"v": 1, "url": fmt.Sprintf("http://%s/%s", net.JoinHostPort(host, strconv.Itoa(m.port())), name), "user": name, "password": token})
	return CodePrefix + base64.RawURLEncoding.EncodeToString(payload), nil
}

// ErrNotEnabled says that this NAS takes no backups of others.
var ErrNotEnabled = errors.New("backuptarget: taking backups of other NAS is off")

// PairToken adds a source for another node of the cluster and returns its
// token. The cluster carries the requests (see package cluster), so no
// address of this NAS is needed; taking backups has to be on.
func (m *Manager) PairToken(name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loaded && (!m.settings.Enabled || m.settings.Volume == "") {
		return "", ErrNotEnabled
	}
	return m.addSourceLocked(name)
}

// addSourceLocked adds a source with a new token; m.mu is held.
func (m *Manager) addSourceLocked(name string) (string, error) {
	if !m.loaded {
		return "", ErrNotLoaded
	}
	if !naming.ValidBackup(name) {
		return "", fmt.Errorf("%w: name", ErrInvalid)
	}
	if len(m.settings.Sources) >= maxSources {
		return "", ErrTooMany
	}
	if slices.ContainsFunc(m.settings.Sources, func(s Source) bool { return strings.EqualFold(s.Name, name) }) {
		return "", ErrExists
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw)
	next := m.settings
	next.Sources = append(slices.Clone(m.settings.Sources), Source{Name: name, Hash: hashToken(token), Created: time.Now().UTC().Truncate(time.Second)})
	if err := m.save(next); err != nil {
		return "", err
	}
	m.settings = next
	return token, nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Remove forgets a source. Its backups stay unless deleteData is set; then
// the source is only forgotten once they are gone, so that it can be tried
// again.
func (m *Manager) Remove(name string, deleteData bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.loaded {
		return ErrNotLoaded
	}
	known := func(s Source) bool { return s.Name == name }
	if !slices.ContainsFunc(m.settings.Sources, known) {
		return ErrNotFound
	}
	if m.removing[name] {
		return ErrRemoving
	}
	if volume := m.settings.Volume; deleteData && volume != "" {
		// A large repository takes minutes: authorize refuses this source
		// meanwhile and the others do not wait for the lock.
		m.removing[name] = true
		m.mu.Unlock()
		err := m.deleteData(volume, name)
		m.mu.Lock()
		delete(m.removing, name)
		delete(m.statCache, name)
		if err != nil {
			return err
		}
	}
	next := m.settings
	next.Sources = slices.DeleteFunc(slices.Clone(m.settings.Sources), known)
	if err := m.save(next); err != nil {
		return err
	}
	m.settings = next
	delete(m.statCache, name)
	return nil
}

// deleteData removes what a source stores on the volume, which has to be
// mounted: below an empty mount point nothing would be found and the
// backups would stay without anyone knowing.
func (m *Manager) deleteData(volume, name string) error {
	if !naming.ValidBackup(name) {
		return fmt.Errorf("%w: name", ErrInvalid)
	}
	mounted := []string{volume}
	if m.Mounted != nil {
		mounted = m.Mounted()
	}
	root, err := volumedata.OpenVolume(m.mountRoot, volume, mounted)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrVolumeMissing, err)
	}
	defer root.Close()
	if err := removeAll(root, filepath.Join(targetDir, name)); err != nil {
		return fmt.Errorf("%w: %w", ErrDeleteData, err)
	}
	return nil
}

// removeAll deletes a repository; a variable so that tests can hold it.
var removeAll = (*os.Root).RemoveAll

// View returns the settings with what each source stores.
func (m *Manager) View() View {
	m.mu.Lock()
	view := View{Enabled: m.settings.Enabled, Volume: m.settings.Volume, Port: m.port(), Sources: []SourceView{}, Listening: []string{}, Problem: m.problem}
	for address := range m.servers {
		view.Listening = append(view.Listening, address)
	}
	slices.Sort(view.Listening)
	stats := map[string]stat{}
	var stale []string
	for _, source := range m.settings.Sources {
		view.Sources = append(view.Sources, SourceView{Name: source.Name, Created: source.Created})
		if cached, ok := m.statCache[source.Name]; ok && time.Since(cached.at) < time.Minute {
			stats[source.Name] = cached
		} else {
			stale = append(stale, source.Name)
		}
	}
	m.mu.Unlock()
	if view.Volume == "" {
		return view
	}
	// Walking a repository of a few hundred thousand packs takes a while;
	// the server does not wait for it (authorize takes the same lock).
	for _, name := range stale {
		st := measure(m.repoDir(view.Volume, name))
		stats[name] = st
		m.mu.Lock()
		if m.settings.Volume == view.Volume && slices.ContainsFunc(m.settings.Sources, func(s Source) bool { return s.Name == name }) {
			m.statCache[name] = st
		}
		m.mu.Unlock()
	}
	for i, item := range view.Sources {
		st := stats[item.Name]
		view.Sources[i].Bytes = st.bytes
		if !st.last.IsZero() {
			last := st.last
			view.Sources[i].Last = &last
		}
	}
	return view
}

// measure adds up what the repository in dir stores. The caller keeps the
// result for a minute.
func measure(dir string) stat {
	st := stat{at: time.Now()}
	_ = walkDir(dir, func(path string, entry fs.DirEntry, err error) error { // the callback collects what it can; unreadable entries are skipped
		if err != nil || entry.IsDir() {
			return nil
		}
		if info, err := entry.Info(); err == nil {
			st.bytes += uint64(info.Size())
			if info.ModTime().After(st.last) {
				st.last = info.ModTime()
			}
		}
		return nil
	})
	return st
}

// walkDir walks a repository; a variable so that tests can hold it.
var walkDir = filepath.WalkDir

// authorize returns the source a request belongs to, or "".
func (m *Manager) authorize(r *http.Request) (name, volume string) {
	user, token, ok := r.BasicAuth()
	m.mu.Lock()
	defer m.mu.Unlock()
	if !ok || !m.settings.Enabled || m.settings.Volume == "" {
		return "", ""
	}
	sum := hashToken(token)
	for _, source := range m.settings.Sources {
		// Both are compared in full so that timing tells nothing.
		matchName := subtle.ConstantTimeCompare([]byte(source.Name), []byte(user))
		matchToken := subtle.ConstantTimeCompare([]byte(source.Hash), []byte(sum))
		if matchName&matchToken == 1 && !m.removing[source.Name] {
			return source.Name, m.settings.Volume
		}
	}
	return "", ""
}

// Run keeps the server listening on the Tailscale addresses while it is on,
// until ctx is done.
func (m *Manager) Run(ctx context.Context) {
	if m.Disabled {
		return
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		m.reconcile()
		select {
		case <-ctx.Done():
			m.stop(nil)
			return
		case <-ticker.C:
		}
	}
}

func (m *Manager) reconcile() {
	m.mu.Lock()
	settings, loaded := m.settings, m.loaded
	m.mu.Unlock()
	if !loaded {
		_ = m.Load() // Load keeps its own state; a failure shows up as not loaded
		return
	}
	var want []string
	problem := ""
	switch {
	case !settings.Enabled:
	case settings.Volume == "" || m.Mounted != nil && !slices.Contains(m.Mounted(), settings.Volume):
		problem = "volume"
	default:
		for _, address := range m.addresses() {
			want = append(want, net.JoinHostPort(address, strconv.Itoa(m.port())))
		}
		if len(want) == 0 {
			problem = "tailscale"
		}
	}
	m.mu.Lock()
	m.problem = problem
	m.mu.Unlock()
	m.stop(want)
	for _, address := range want {
		m.mu.Lock()
		_, running := m.servers[address]
		m.mu.Unlock()
		if running {
			continue
		}
		listener, err := net.Listen("tcp", address)
		if err != nil {
			slog.Warn("backup target cannot listen", "address", address, "err", err)
			continue
		}
		server := &http.Server{Handler: m.Handler(), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute}
		m.mu.Lock()
		m.servers[address] = server
		m.mu.Unlock()
		go func() { _ = server.Serve(listener) }() // ends with Close; the error then says only that
		slog.Info("backup target listening", "address", address)
	}
}

func (m *Manager) addresses() []string {
	if m.Addresses == nil {
		return nil
	}
	var out []string
	for _, address := range m.Addresses() {
		// Only Tailscale's own addresses: 100.64.0.0/10 and fd7a:115c:a1e0::/48.
		if ip := net.ParseIP(address); ip != nil && (ip.To4() != nil && ip.To4()[0] == 100 && ip.To4()[1]&0xc0 == 64 || strings.HasPrefix(strings.ToLower(address), "fd7a:115c:a1e0:")) {
			out = append(out, address)
		}
	}
	return out
}

// stop closes the servers that should not run any more (all if keep is nil).
func (m *Manager) stop(keep []string) {
	m.mu.Lock()
	var gone []*http.Server
	for address, server := range m.servers {
		if !slices.Contains(keep, address) {
			gone = append(gone, server)
			delete(m.servers, address)
		}
	}
	m.mu.Unlock()
	for _, server := range gone {
		_ = server.Close() // cleanup, best effort: nothing more can be done if it fails
	}
}

// Handler speaks the REST protocol of restic (version 2) for one folder per
// source: /<name>/config, /<name>/<type>/, /<name>/<type>/<id>.
func (m *Manager) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, volume := m.authorize(r)
		trimmed := strings.Trim(r.URL.Path, "/")
		first, rest, _ := strings.Cut(trimmed, "/")
		if name == "" || first != name {
			// The same answer for a wrong name, a wrong token and someone else's folder.
			w.Header().Set("WWW-Authenticate", `Basic realm="TitanOS backup"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if after, ok := strings.CutPrefix(rest, "_replica"); ok && (after == "" || after[0] == '/') && m.Replicas != nil {
			m.Replicas(w, r, name, volume, strings.TrimPrefix(after, "/"))
			return
		}
		// Each request pins the mounted volume. One that went away since the
		// last look of reconcile is refused; nothing lands in the RAM below.
		mounted := []string{volume}
		if m.Mounted != nil {
			mounted = m.Mounted()
		}
		root, err := volumedata.OpenVolume(m.mountRoot, volume, mounted)
		if err != nil {
			slog.Warn("backup target volume unavailable", "volume", volume, "err", err)
			http.Error(w, "storage unavailable", http.StatusServiceUnavailable)
			return
		}
		defer root.Close()
		dir := filepath.Join(targetDir, name)
		if err := root.MkdirAll(dir, 0o700); err != nil {
			fail(w, err)
			return
		}
		repo, err := root.OpenRoot(dir)
		if err != nil {
			fail(w, err)
			return
		}
		defer repo.Close()
		m.serveRepo(w, r, repo, rest)
	})
}

func (m *Manager) serveRepo(w http.ResponseWriter, r *http.Request, repo *os.Root, rest string) {
	switch {
	case rest == "" && r.Method == http.MethodPost && r.URL.Query().Get("create") == "true":
		for _, sub := range repoTypes {
			if err := repo.MkdirAll(sub, 0o700); err != nil {
				fail(w, err)
				return
			}
		}
		for i := range 256 {
			_ = repo.MkdirAll(filepath.Join("data", fmt.Sprintf("%02x", i)), 0o700) // a runtime or state file only; without it the default applies
		}
	case rest == "config":
		m.serveFile(w, r, repo, "config", true)
	default:
		kind, id, _ := strings.Cut(rest, "/")
		if !repoTypesForm.MatchString(kind) {
			http.NotFound(w, r)
			return
		}
		if id == "" {
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			m.list(w, r, repo, kind)
			return
		}
		if !blobForm.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		path := filepath.Join(kind, id)
		if kind == "data" {
			path = filepath.Join("data", id[:2], id)
		}
		m.serveFile(w, r, repo, path, false)
	}
}

// list answers the content of one type, as names or (version 2) with sizes.
func (m *Manager) list(w http.ResponseWriter, r *http.Request, repo *os.Root, kind string) {
	type item struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	items := []item{}
	// A folder that is not there holds nothing. One that cannot be read is
	// an error, never an empty list: a sender would take it for a
	// repository without snapshots, index or packs and upload or prune
	// accordingly.
	readDir := func(folder string) ([]fs.DirEntry, error) {
		entries, err := fs.ReadDir(repo.FS(), folder)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return entries, err
	}
	collect := func(folder string) error {
		entries, err := readDir(folder)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !blobForm.MatchString(entry.Name()) {
				continue
			}
			info, err := entry.Info()
			if errors.Is(err, fs.ErrNotExist) {
				continue // removed meanwhile
			}
			if err != nil {
				return err
			}
			if info.Mode().IsRegular() {
				items = append(items, item{entry.Name(), info.Size()})
			}
		}
		return nil
	}
	var err error
	if kind == "data" {
		var subs []fs.DirEntry
		subs, err = readDir("data")
		for _, sub := range subs {
			if err == nil && sub.IsDir() {
				err = collect(filepath.Join("data", sub.Name()))
			}
		}
	} else {
		err = collect(kind)
	}
	if err != nil {
		slog.Warn("backup target: cannot list a repository folder", "kind", kind, "err", err)
		http.Error(w, "cannot list", http.StatusInternalServerError)
		return
	}
	if strings.Contains(r.Header.Get("Accept"), "application/vnd.x.restic.rest.v2") {
		w.Header().Set("Content-Type", "application/vnd.x.restic.rest.v2")
		json.NewEncoder(w).Encode(items)
		return
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	w.Header().Set("Content-Type", "application/vnd.x.restic.rest.v1")
	json.NewEncoder(w).Encode(names)
}

// serveFile handles HEAD, GET, POST and DELETE of one file. A file is
// written under a hidden name and linked to its name when it is whole; one
// that exists is never overwritten, also not by two uploads at once.
func (m *Manager) serveFile(w http.ResponseWriter, r *http.Request, repo *os.Root, path string, isConfig bool) {
	// The deadlines moved on below stay on the connection; the next request
	// on it must not inherit them.
	rc := http.NewResponseController(w)
	defer func() {
		_ = rc.SetReadDeadline(time.Time{})  // see stallingReader
		_ = rc.SetWriteDeadline(time.Time{}) // see stallingWriter
	}()
	switch r.Method {
	case http.MethodHead, http.MethodGet:
		file, err := repo.Open(path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(stallingWriter{w, rc, m.stallLimit()}, r, "", time.Time{}, file)
	case http.MethodPost:
		if err := repo.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			fail(w, err)
			return
		}
		if _, err := repo.Lstat(path); err == nil {
			http.Error(w, "already exists", http.StatusForbidden)
			return
		}
		raw := make([]byte, 6)
		rand.Read(raw)
		temp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+"."+hex.EncodeToString(raw)+".part")
		out, err := repo.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			fail(w, err)
			return
		}
		defer repo.Remove(temp)
		hash := sha256.New()
		body := stallingReader{r.Body, rc, m.stallLimit()}
		_, err = io.Copy(io.MultiWriter(out, hash), io.LimitReader(body, maxBlob+1))
		if err != nil {
			// The rest of the body is not read: the connection ends with
			// the answer instead of the server waiting to drain it.
			w.Header().Set("Connection", "close")
		}
		if err == nil {
			err = out.Sync()
		}
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			if info, statErr := repo.Stat(temp); statErr == nil && info.Size() > maxBlob {
				err = errors.New("blob too large")
			}
		}
		// Every file but the config is named after the SHA-256 of its
		// content (rest-server checks the same): one that arrived changed
		// is not stored under a name that promises otherwise.
		if err == nil && !isConfig && hex.EncodeToString(hash.Sum(nil)) != filepath.Base(path) {
			http.Error(w, "content does not match its name", http.StatusBadRequest)
			return
		}
		if err == nil {
			// A link fails if the name exists; a rename would replace it.
			if err = repo.Link(temp, path); errors.Is(err, fs.ErrExist) {
				http.Error(w, "already exists", http.StatusForbidden)
				return
			}
		}
		if err == nil {
			// The name itself has to survive a power cut too: restic
			// takes the answer as "stored".
			if dir, openErr := repo.Open(filepath.Dir(path)); openErr != nil {
				err = openErr
			} else {
				err = dir.Sync()
				dir.Close()
			}
		}
		if err != nil {
			fail(w, err)
			return
		}
	case http.MethodDelete:
		if isConfig {
			http.Error(w, "the repository stays", http.StatusForbidden)
			return
		}
		if err := repo.Remove(path); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				http.NotFound(w, r)
				return
			}
			fail(w, err)
			return
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (m *Manager) stallLimit() time.Duration {
	if m.stall > 0 {
		return m.stall
	}
	return stallLimit
}

// stallingReader moves the read deadline of the connection on with every
// read: a sender that stops in the middle of an upload is cut off after the
// limit instead of holding the request, its part file and the pinned
// volume open for ever.
type stallingReader struct {
	io.Reader
	rc    *http.ResponseController
	limit time.Duration
}

func (s stallingReader) Read(p []byte) (int, error) {
	_ = s.rc.SetReadDeadline(time.Now().Add(s.limit)) // without deadlines (tests over other transports) it just reads
	return s.Reader.Read(p)
}

// stallingWriter does the same for a download: a receiver that stops
// reading is cut off after the limit.
type stallingWriter struct {
	http.ResponseWriter
	rc    *http.ResponseController
	limit time.Duration
}

func (s stallingWriter) Write(p []byte) (int, error) {
	_ = s.rc.SetWriteDeadline(time.Now().Add(s.limit)) // as above
	return s.ResponseWriter.Write(p)
}

func fail(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	if errors.Is(err, os.ErrPermission) {
		status = http.StatusForbidden
	}
	slog.Warn("backup target", "err", err)
	http.Error(w, "storage error", status)
}
