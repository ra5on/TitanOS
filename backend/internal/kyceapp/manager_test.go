package kyceapp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

const (
	digestA = Repository + "@sha256:" + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	digestB = Repository + "@sha256:" + "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// fakeEngine stands in for Docker; it never starts anything.
type fakeEngine struct {
	mu      sync.Mutex
	calls   []string
	running map[string]bool
	// images: the image each project's compose file named at its last up.
	images map[string]string
	// wrongImage: the container runs another image than pinned.
	wrongImage bool
}

func (f *fakeEngine) log(s string) {
	f.mu.Lock()
	f.calls = append(f.calls, s)
	f.mu.Unlock()
}

func (f *fakeEngine) called(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *fakeEngine) HasImage(context.Context, string) bool { return false }
func (f *fakeEngine) Pull(_ context.Context, ref string) error {
	f.log("pull " + ref)
	return nil
}
func (f *fakeEngine) ImageID(_ context.Context, ref string) (string, error) {
	return "sha256:id-of-" + ref, nil
}
func (f *fakeEngine) Compose(_ context.Context, project, file string, args ...string) ([]byte, error) {
	f.log("compose " + project + " " + args[0])
	data, _ := os.ReadFile(file)
	var doc struct {
		Services map[string]struct {
			Image string `json:"image"`
		} `json:"services"`
	}
	_ = json.Unmarshal(data, &doc)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.running == nil {
		f.running = map[string]bool{}
		f.images = map[string]string{}
	}
	switch args[0] {
	case "up":
		f.running[project] = true
		f.images[project] = doc.Services["kyce"].Image
	case "stop", "down":
		f.running[project] = false
	}
	return nil, nil
}
func (f *fakeEngine) Network(_ context.Context, name, bridge, id string) (string, error) {
	f.log("network " + name + " " + bridge)
	return "172.30.0.1", nil
}
func (f *fakeEngine) RemoveNetwork(_ context.Context, name, id string) error {
	f.log("rmnet " + name)
	return nil
}
func (f *fakeEngine) Container(_ context.Context, name, network string) (Container, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.running[name] {
		return Container{}, nil
	}
	image := "sha256:id-of-" + f.images[name]
	if f.wrongImage {
		image = "sha256:something-else"
	}
	return Container{Exists: true, Running: true, Image: image, Address: "172.30.0.2"}, nil
}

type fixture struct {
	m        *Manager
	engine   *fakeEngine
	store    *config.Store
	root     string
	image    string
	accounts map[string]Account
	amu      sync.Mutex
	pub      []Published
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{engine: &fakeEngine{}, image: digestA, root: t.TempDir(), store: config.Open(t.TempDir())}
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	f.accounts = map[string]Account{"anna": {Name: "anna", Created: created}, "ben": {Name: "ben", Created: created}}
	docker := filepath.Join(f.root, ".titanos", "docker")
	f.m = &Manager{
		Store: f.store, Engine: f.engine,
		DockerRoot: func() string { return docker },
		Account: func(name string) (Account, bool) {
			f.amu.Lock()
			defer f.amu.Unlock()
			a, ok := f.accounts[name]
			return a, ok
		},
		Image:    func() (string, bool) { return f.image, f.image != "" },
		TitanURL: func() string { return "https://nas.local" },
		URL:      func(app string) string { return "https://" + app + ".nas.local" },
		Publish:  func(p []Published) { f.amu.Lock(); f.pub = p; f.amu.Unlock() },
		CA:       func() []byte { return []byte("-----BEGIN CERTIFICATE-----\n") },
	}
	if err := f.m.Load(); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) setAccount(a Account) {
	f.amu.Lock()
	f.accounts[a.Name] = a
	f.amu.Unlock()
}

func (f *fixture) dir(account string) string {
	return filepath.Join(f.root, ".titanos", "kyce", account)
}

// wait waits until the account's instance is in state (and idle).
func (f *fixture) wait(t *testing.T, account, want string) Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s, ok := f.m.Status(account)
		f.m.mu.Lock()
		idle := f.m.runs[account] == nil || f.m.runs[account].work == nil
		f.m.mu.Unlock()
		if ok && s.State == want && idle {
			return s
		}
		if want == "gone" && !ok {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	s, _ := f.m.Status(account)
	t.Fatalf("%s: state %+v, want %s", account, s, want)
	return s
}

// token is the plain token in the instance's env file.
func (f *fixture) token(t *testing.T, account string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir(account), "kyce.env"))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "KYCE_TOKEN="); ok {
			return v
		}
	}
	t.Fatal("no token in the env file")
	return ""
}

func TestKyceToken(t *testing.T) {
	plain, hash := newToken()
	other, _ := newToken()
	if len(plain) != 43 || plain == other {
		t.Fatalf("token %q (%d), other %q", plain, len(plain), other)
	}
	if hash != hashToken(plain) || strings.Contains(hash, plain) || len(hash) != 64 {
		t.Fatalf("hash %q", hash)
	}
	sum := []byte{}
	for i := 0; i < len(hash); i += 2 {
		var b byte
		for _, c := range hash[i : i+2] {
			b <<= 4
			if c >= 'a' {
				b |= byte(c-'a') + 10
			} else {
				b |= byte(c - '0')
			}
		}
		sum = append(sum, b)
	}
	if !sameHash(sum, hash) || sameHash(sum, hashToken(other)) || sameHash(sum, "zz") || sameHash(sum, "") {
		t.Error("sameHash")
	}
}

func TestKyceRender(t *testing.T) {
	spec := Spec{ID: "0123456789", Image: digestA, DataDir: "/mnt/a/.titanos/kyce/anna/data", EnvFile: "/mnt/a/.titanos/kyce/anna/kyce.env",
		CAFile: "/mnt/a/.titanos/kyce/anna/ca.pem", TitanHost: "nas.local", Gateway: "172.30.0.1", MemoryMiB: 1024, UID: 1000}
	out, err := Render(spec)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Name     string `json:"name"`
		Services map[string]map[string]any
		Networks map[string]map[string]any
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	s := doc.Services["kyce"]
	if doc.Name != "titanos-kyce-0123456789" || len(doc.Services) != 1 || s["image"] != digestA || s["pull_policy"] != "never" || s["user"] != "1000:1000" {
		t.Fatalf("compose: %s", out)
	}
	for _, key := range []string{"ports", "privileged", "network_mode", "cap_add", "devices"} {
		if _, ok := s[key]; ok {
			t.Errorf("compose has %s", key)
		}
	}
	if s["read_only"] != true || s["mem_limit"] != "1024m" || s["memswap_limit"] != "1024m" || !strings.Contains(out, `"ALL"`) || !strings.Contains(out, "no-new-privileges:true") {
		t.Errorf("not hardened: %s", out)
	}
	if hosts := s["extra_hosts"].([]any); len(hosts) != 1 || hosts[0] != "nas.local:172.30.0.1" {
		t.Errorf("extra_hosts %v", hosts)
	}
	if vols := s["volumes"].([]any); len(vols) != 2 || vols[0] != spec.DataDir+":/data" || vols[1] != spec.CAFile+":/etc/titanos/ca.pem:ro" {
		t.Errorf("volumes %v", vols)
	}
	if n := doc.Networks["kyce"]; n["external"] != true || n["name"] != "titanos-kyce-0123456789" {
		t.Errorf("network %v", n)
	}
	if strings.Contains(out, "docker.sock") || strings.Contains(out, "host-gateway") {
		t.Errorf("compose: %s", out)
	}
	bad := map[string]func(*Spec){
		"tag":           func(s *Spec) { s.Image = Repository + ":latest" },
		"other repo":    func(s *Spec) { s.Image = "ghcr.io/evil/kyce-server@sha256:" + strings.Repeat("a", 64) },
		"short digest":  func(s *Spec) { s.Image = Repository + "@sha256:abc" },
		"root":          func(s *Spec) { s.UID = 0 },
		"env in data":   func(s *Spec) { s.EnvFile = spec.DataDir + "/kyce.env" },
		"public gw":     func(s *Spec) { s.Gateway = "8.8.8.8" },
		"bad host":      func(s *Spec) { s.TitanHost = "nas.local:8443" },
		"relative path": func(s *Spec) { s.DataDir = "data" },
		"low memory":    func(s *Spec) { s.MemoryMiB = 16 },
	}
	for name, change := range bad {
		s := spec
		change(&s)
		if _, err := Render(s); err == nil {
			t.Errorf("%s rendered", name)
		}
	}
}

func TestKyceGuardScript(t *testing.T) {
	s := guardScript(443)
	for _, want := range []string{"table inet titanos_kyce", `iifname "tky*" tcp dport 443 accept`, `iifname "tky*" drop`, `oifname "tky*" drop`, "ct state established,related accept"} {
		if !strings.Contains(s, want) {
			t.Errorf("rule lacks %q:\n%s", want, s)
		}
	}
}

// TestKyceInstallAndLookup: installing pins the digest of the official
// source, keeps only the token's hash in titand's state, puts the plain
// token into a root-only env file outside the container's mount, and
// Lookup answers for that token only.
func TestKyceInstallAndLookup(t *testing.T) {
	f := newFixture(t)
	if err := f.m.Install("anna"); err != nil {
		t.Fatal(err)
	}
	f.wait(t, "anna", "running")
	token := f.token(t, "anna")
	dir := f.dir("anna")
	stateData, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if strings.Contains(string(stateData), token) || !strings.Contains(string(stateData), hashToken(token)) || !strings.Contains(string(stateData), digestA) {
		t.Fatalf("state.json: %s", stateData)
	}
	for _, name := range []string{"kyce.env", "state.json", "compose.json"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", name, info.Mode(), err)
		}
	}
	env, _ := os.ReadFile(filepath.Join(dir, "kyce.env"))
	if !strings.Contains(string(env), "KYCE_TITAN_URL=https://nas.local\n") {
		t.Errorf("env: %s", env)
	}
	compose, _ := os.ReadFile(filepath.Join(dir, "compose.json"))
	if !strings.Contains(string(compose), digestA) || !strings.Contains(string(compose), "nas.local:172.30.0.1") {
		t.Errorf("compose: %s", compose)
	}
	// On the stick only the list of accounts.
	var list listFileData
	if err := f.store.ReadJSON(listFile, &list); err != nil || len(list.Accounts) != 1 || list.Accounts["anna"].Stopped != "" {
		t.Fatalf("stick: %+v %v", list, err)
	}
	stick, _ := os.ReadFile(filepath.Join(f.store.Dir(), listFile))
	if strings.Contains(string(stick), token) || strings.Contains(string(stick), hashToken(token)) {
		t.Errorf("token on the stick: %s", stick)
	}
	account, created, stopped, ok := f.m.Lookup(token)
	if !ok || account != "anna" || stopped || !created.Equal(f.accounts["anna"].Created) {
		t.Fatalf("Lookup = %q %v %v %v", account, created, stopped, ok)
	}
	for _, wrong := range []string{"", "x", token + "x", hashToken(token), strings.ToUpper(token)} {
		if _, _, _, ok := f.m.Lookup(wrong); ok {
			t.Errorf("Lookup(%q) ok", wrong)
		}
	}
	// The proxy gets the container's address and the proxy secret, never the token.
	f.amu.Lock()
	pub := f.pub
	f.amu.Unlock()
	if len(pub) != 1 || pub[0].Owner != "anna" || pub[0].Host != "172.30.0.2" || pub[0].Port != UIPort || pub[0].Bearer == token || pub[0].Bearer == "" {
		t.Fatalf("published %+v", pub)
	}
	if owner, ok := f.m.Owner(pub[0].App); !ok || owner != "anna" {
		t.Errorf("Owner = %q %v", owner, ok)
	}
	if owner, ok := f.m.Owner("kyce-ffffffffff"); !ok || owner != "" {
		t.Errorf("unknown instance name: %q %v", owner, ok)
	}
	if _, ok := f.m.Owner("nod-ffffffffff"); ok {
		t.Error("a Nod name is a Kyce name")
	}
	// A restart of titand: Lookup works from the volume's state.
	f2 := &Manager{Store: f.store, Engine: f.engine, DockerRoot: f.m.DockerRoot, Account: f.m.Account, Image: f.m.Image, TitanURL: f.m.TitanURL}
	_ = f2.Load()
	f2.tick(context.Background())
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, _, _, ok := f2.Lookup(f.token(t, "anna")); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, _, _, ok := f2.Lookup(f.token(t, "anna")); !ok {
		t.Error("no Lookup after a restart")
	}
}

// TestKyceDigestPinning: only Repository@sha256 from the official source
// is taken; a new digest is an update with a new token.
func TestKyceDigestPinning(t *testing.T) {
	f := newFixture(t)
	for _, image := range []string{"", Repository + ":latest", "ghcr.io/evil/kyce-server@sha256:" + strings.Repeat("a", 64), "docker.io/library/alpine@sha256:" + strings.Repeat("a", 64)} {
		f.image = image
		if err := f.m.Install("anna"); !errors.Is(err, ErrNotReady) {
			t.Errorf("image %q: %v", image, err)
		}
	}
	if f.m.Has("anna") || f.engine.called("pull") != 0 {
		t.Fatal("installed without a pinned image")
	}
	f.image = digestA
	if err := f.m.Install("anna"); err != nil {
		t.Fatal(err)
	}
	f.wait(t, "anna", "running")
	old := f.token(t, "anna")
	// Starting again with the same digest keeps the token.
	if err := f.m.Start("anna", ByAdmin); err != nil {
		t.Fatal(err)
	}
	f.wait(t, "anna", "running")
	if f.token(t, "anna") != old {
		t.Error("a new token without a new digest")
	}
	// A new digest in the catalog: shown as update, nothing changes alone.
	f.image = digestB
	if s, _ := f.m.Status("anna"); !s.Update || s.Image != digestA {
		t.Errorf("status %+v", s)
	}
	// The catalog not fetched (boot without network) is no change.
	f.image = ""
	f.m.tick(context.Background())
	if f.token(t, "anna") != old {
		t.Error("token changed while the catalog was empty")
	}
	f.image = digestB
	if err := f.m.Install("anna"); err != nil {
		t.Fatal(err)
	}
	// The update runs B with a new token; the old one ends.
	if s := f.wait(t, "anna", "running"); s.Image != digestB || s.Update {
		t.Errorf("status %+v", s)
	}
	fresh := f.token(t, "anna")
	if fresh == old {
		t.Fatal("same token for a new digest")
	}
	if _, _, _, ok := f.m.Lookup(old); ok {
		t.Error("old token works after the digest changed")
	}
	if _, _, _, ok := f.m.Lookup(fresh); !ok {
		t.Error("new token does not work")
	}
	compose, _ := os.ReadFile(filepath.Join(f.dir("anna"), "compose.json"))
	if !strings.Contains(string(compose), digestB) || f.engine.called("pull "+digestB) != 1 {
		t.Errorf("not pinned to B: %s", compose)
	}
}

// TestKyceTokenStableWithoutPublishedName: the proxy knows the instance's
// name only after it is published; the token must not depend on that, nor
// change with a restart of titand.
func TestKyceTokenStableWithoutPublishedName(t *testing.T) {
	f := newFixture(t)
	f.m.URL = func(app string) string {
		f.amu.Lock()
		defer f.amu.Unlock()
		for _, p := range f.pub {
			if p.App == app {
				return "https://" + app + ".nas.local"
			}
		}
		return ""
	}
	if err := f.m.Install("anna"); err != nil {
		t.Fatal(err)
	}
	f.wait(t, "anna", "running")
	token := f.token(t, "anna")
	// Brought up again while published (as after a crash of the container).
	if err := f.m.Start("anna", ByAdmin); err != nil {
		t.Fatal(err)
	}
	f.wait(t, "anna", "running")
	if f.token(t, "anna") != token {
		t.Error("token changed while the name was published")
	}
	// A restart of titand: nothing published yet.
	f2 := &Manager{Store: f.store, Engine: f.engine, DockerRoot: f.m.DockerRoot, Account: f.m.Account, Image: f.m.Image,
		TitanURL: f.m.TitanURL, URL: func(string) string { return "" }}
	_ = f2.Load()
	f2.tick(context.Background())
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if s, _ := f2.Status("anna"); s.State == "running" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if f.token(t, "anna") != token {
		t.Error("token changed with a restart")
	}
	env, _ := os.ReadFile(filepath.Join(f.dir("anna"), "kyce.env"))
	if strings.Contains(string(env), "PUBLIC_URL") {
		t.Errorf("env: %s", env)
	}
}

// TestKyceRemoveNeedsDocker: without Docker an instance is not removed
// (its container would come back unmanaged); a deleted account's instance
// stays listed until Docker runs, then Run removes it.
func TestKyceRemoveNeedsDocker(t *testing.T) {
	f := newFixture(t)
	if err := f.m.Install("anna"); err != nil {
		t.Fatal(err)
	}
	f.wait(t, "anna", "running")
	token := f.token(t, "anna")
	docker := f.m.DockerRoot
	f.m.DockerRoot = func() string { return "" }
	if err := f.m.Remove("anna"); !errors.Is(err, ErrNoDocker) {
		t.Fatalf("remove without Docker: %v", err)
	}
	f.amu.Lock()
	delete(f.accounts, "anna")
	f.amu.Unlock()
	f.m.Forget("anna")
	if !f.m.Has("anna") {
		t.Fatal("forgotten while Docker is off")
	}
	if _, _, _, ok := f.m.Lookup(token); ok {
		t.Error("Lookup for a deleted account")
	}
	f.m.DockerRoot = docker
	f.m.tick(context.Background())
	f.wait(t, "anna", "gone")
	if _, err := os.Stat(f.dir("anna")); !os.IsNotExist(err) {
		t.Error("data kept")
	}
}

// TestKyceWrongImage: a container that does not run the pinned image keeps
// no token and is stopped.
func TestKyceWrongImage(t *testing.T) {
	f := newFixture(t)
	f.engine.wrongImage = true
	if err := f.m.Install("anna"); err != nil {
		t.Fatal(err)
	}
	s := f.wait(t, "anna", "failed")
	if s.Error != "image" {
		t.Fatalf("status %+v", s)
	}
	if _, err := os.Stat(filepath.Join(f.dir("anna"), "kyce.env")); !os.IsNotExist(err) {
		t.Error("the env file with the token stayed")
	}
	f.m.mu.Lock()
	hash := f.m.states["anna"].TokenHash
	f.m.mu.Unlock()
	if hash != "" || f.engine.called("compose titanos-kyce-"+ID("anna", f.accounts["anna"].Created)+" stop") != 1 {
		t.Errorf("hash %q, calls %v", hash, f.engine.calls)
	}
	if len(f.pub) != 0 {
		t.Errorf("published %+v", f.pub)
	}
}

// TestKyceStopped: the emergency stop makes Lookup say stopped, stops the
// container and survives a restart; a person cannot lift an
// administrator's stop.
func TestKyceStopped(t *testing.T) {
	f := newFixture(t)
	if err := f.m.Install("anna"); err != nil {
		t.Fatal(err)
	}
	f.wait(t, "anna", "running")
	token := f.token(t, "anna")
	project := Project(ID("anna", f.accounts["anna"].Created))
	if err := f.m.Stop("anna", ByPerson); err != nil {
		t.Fatal(err)
	}
	if _, _, stopped, ok := f.m.Lookup(token); !ok || !stopped {
		t.Fatalf("Lookup after stop: stopped %v ok %v", stopped, ok)
	}
	if f.engine.called("compose "+project+" stop") != 1 || len(f.pub) != 0 {
		t.Fatalf("calls %v, published %v", f.engine.calls, f.pub)
	}
	if s, _ := f.m.Status("anna"); s.State != "stopped" || s.Stopped != ByPerson {
		t.Errorf("status %+v", s)
	}
	// The person lifts their own stop.
	if err := f.m.Start("anna", ByPerson); err != nil {
		t.Fatal(err)
	}
	f.wait(t, "anna", "running")
	// An administrator's stop stays one, also when the person stops too.
	if err := f.m.Stop("anna", ByAdmin); err != nil {
		t.Fatal(err)
	}
	_ = f.m.Stop("anna", ByPerson)
	if err := f.m.Start("anna", ByPerson); !errors.Is(err, ErrAdminStop) {
		t.Errorf("person lifted the admin's stop: %v", err)
	}
	var list listFileData
	_ = f.store.ReadJSON(listFile, &list)
	if list.Accounts["anna"].Stopped != ByAdmin {
		t.Errorf("stick: %+v", list)
	}
	// After a restart of titand the stop holds: tick stops, never starts.
	f2 := &Manager{Store: f.store, Engine: f.engine, DockerRoot: f.m.DockerRoot, Account: f.m.Account, Image: f.m.Image, TitanURL: f.m.TitanURL}
	_ = f2.Load()
	ups := f.engine.called("compose " + project + " up")
	f2.tick(context.Background())
	if _, _, stopped, ok := f2.Lookup(f.token(t, "anna")); !ok || !stopped {
		t.Errorf("after restart: stopped %v ok %v", stopped, ok)
	}
	time.Sleep(50 * time.Millisecond)
	if f.engine.called("compose "+project+" up") != ups {
		t.Error("a stopped instance was started")
	}
	if err := f.m.Start("anna", ByAdmin); err != nil {
		t.Fatal(err)
	}
	f.wait(t, "anna", "running")
	if _, _, stopped, ok := f.m.Lookup(token); !ok || stopped {
		t.Errorf("after admin start: stopped %v ok %v", stopped, ok)
	}
}

// TestKyceRevokeOnLock: a locked account's token stops working at once;
// the next round revokes it on the volume and stops the container; after
// unlocking, the instance gets a new token.
func TestKyceRevokeOnLock(t *testing.T) {
	f := newFixture(t)
	if err := f.m.Install("anna"); err != nil {
		t.Fatal(err)
	}
	f.wait(t, "anna", "running")
	token := f.token(t, "anna")
	a := f.accounts["anna"]
	a.Disabled = true
	f.setAccount(a)
	if _, _, _, ok := f.m.Lookup(token); ok {
		t.Fatal("Lookup of a locked account")
	}
	f.m.tick(context.Background())
	f.wait(t, "anna", "locked")
	stateData, _ := os.ReadFile(filepath.Join(f.dir("anna"), "state.json"))
	if strings.Contains(string(stateData), hashToken(token)) {
		t.Error("hash kept after lock")
	}
	if _, err := os.Stat(filepath.Join(f.dir("anna"), "kyce.env")); !os.IsNotExist(err) {
		t.Error("env file kept after lock")
	}
	if f.engine.called("compose "+Project(ID("anna", a.Created))+" stop") != 1 || len(f.pub) != 0 {
		t.Errorf("calls %v, published %v", f.engine.calls, f.pub)
	}
	if err := f.m.Start("anna", ByAdmin); !errors.Is(err, ErrLocked) {
		t.Errorf("start while locked: %v", err)
	}
	a.Disabled = false
	f.setAccount(a)
	if _, _, _, ok := f.m.Lookup(token); ok {
		t.Error("old token works after unlock")
	}
	f.m.tick(context.Background())
	f.wait(t, "anna", "running")
	if fresh := f.token(t, "anna"); fresh == token {
		t.Error("same token after unlock")
	} else if _, _, _, ok := f.m.Lookup(fresh); !ok {
		t.Error("new token does not work")
	}
}

// TestKyceRemoveAndDeletedAccount: removing takes container, network,
// token and data; an account deleted or made anew loses its instance.
func TestKyceRemoveAndDeletedAccount(t *testing.T) {
	f := newFixture(t)
	for _, a := range []string{"anna", "ben"} {
		if err := f.m.Install(a); err != nil {
			t.Fatal(err)
		}
		f.wait(t, a, "running")
	}
	annaToken, benToken := f.token(t, "anna"), f.token(t, "ben")
	if err := f.m.Remove("anna"); err != nil {
		t.Fatal(err)
	}
	f.wait(t, "anna", "gone")
	if _, err := os.Stat(f.dir("anna")); !os.IsNotExist(err) {
		t.Error("data kept")
	}
	if _, _, _, ok := f.m.Lookup(annaToken); ok || f.engine.called("rmnet") != 1 {
		t.Errorf("after remove: lookup %v, calls %v", ok, f.engine.calls)
	}
	// Ben, deleted and made anew with the same name.
	f.setAccount(Account{Name: "ben", Created: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)})
	if _, _, _, ok := f.m.Lookup(benToken); ok {
		t.Error("the new ben got the old ben's instance")
	}
	f.m.tick(context.Background())
	f.wait(t, "ben", "gone")
	if _, err := os.Stat(f.dir("ben")); !os.IsNotExist(err) {
		t.Error("old ben's data kept")
	}
	var list listFileData
	if err := f.store.ReadJSON(listFile, &list); err != nil || len(list.Accounts) != 0 {
		t.Errorf("stick: %+v %v", list, err)
	}
	if err := f.m.Remove("anna"); !errors.Is(err, ErrUnknown) {
		t.Errorf("remove again: %v", err)
	}
}

func TestKyceInstallChecks(t *testing.T) {
	f := newFixture(t)
	f.m.MemAvailable = func() int64 { return 512 << 20 }
	if err := f.m.Install("anna"); !errors.Is(err, ErrMemory) {
		t.Errorf("little RAM: %v", err)
	}
	f.m.MemAvailable = nil
	f.m.DiskFree = func(string) int64 { return 1 << 30 }
	if err := f.m.Install("anna"); !errors.Is(err, ErrDisk) {
		t.Errorf("little disk: %v", err)
	}
	f.m.DiskFree = func(string) int64 { return 0 }
	if err := f.m.diskFor(); err != nil {
		t.Errorf("unknown free space refused: %v", err)
	}
	f.m.DiskFree = nil
	f.m.ProxyOn = func() bool { return false }
	if err := f.m.Install("anna"); !errors.Is(err, ErrNoProxy) {
		t.Errorf("proxy off: %v", err)
	}
	f.m.ProxyOn = nil
	if err := f.m.Install("nobody"); !errors.Is(err, ErrNoAccount) {
		t.Errorf("unknown account: %v", err)
	}
	f.setAccount(Account{Name: "carl", Created: time.Now(), Disabled: true})
	if err := f.m.Install("carl"); !errors.Is(err, ErrLocked) {
		t.Errorf("locked: %v", err)
	}
	docker := f.m.DockerRoot
	f.m.DockerRoot = func() string { return "" }
	if err := f.m.Install("anna"); !errors.Is(err, ErrNoDocker) {
		t.Errorf("no Docker: %v", err)
	}
	f.m.DockerRoot = docker
	if f.m.Has("anna") {
		t.Error("listed after refusals")
	}
}
