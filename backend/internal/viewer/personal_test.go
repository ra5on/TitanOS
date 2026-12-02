package viewer

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// 1.72: an account's Nod in the remote view (Personal): the browser opens
// its public name, the agent gets the server on the view's network and
// the token; nobody else's Nod, never with an image of an earlier release.
func TestPersonalAppView(t *testing.T) {
	nod := Personal{Owner: "anna", Container: "titanos-nod-ab12-server", Port: 4310, Host: "nod-ab12.titan.local", Bearer: "token-0123456789abcdef", Running: true}
	setup := func(p Personal) (*fakeEngine, *Manager) {
		engine := newFakeEngine()
		m := testManager(t, engine)
		m.Policy = func(origin string) ([]byte, error) { return []byte("origin=" + origin), nil }
		m.Personal = func(app string) (Personal, bool) { return p, app == "nod-ab12" }
		return engine, m
	}
	engine, m := setup(nod)
	lease, err := m.Open(t.Context(), "anna", "nod-ab12")
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close(false)
	spec := engine.created[0]
	if !engine.attached[spec.Name+"|titanos-nod-ab12-server"] {
		t.Fatalf("Nod's server not on the view's network: %v", engine.attached)
	}
	policy, err := os.ReadFile(spec.Policy)
	if err != nil || string(policy) != "origin=https://nod-ab12.titan.local" {
		t.Fatalf("policy %q %v", policy, err)
	}
	env := strings.Join(spec.Env, "\n")
	for _, want := range []string{"VIEWER_URL=https://nod-ab12.titan.local/", "VIEWER_UPSTREAM=http://172.30.0.2:4310", "VIEWER_UPSTREAM_BEARER=token-0123456789abcdef"} {
		if !strings.Contains(env, want) {
			t.Errorf("env lacks %s:\n%s", want, env)
		}
	}
	if strings.Contains(env, "VIEWER_TRUST_KEY") {
		t.Error("the agent pins its own key, not titand")
	}

	// Another account never gets the Nod (nor its token).
	engine, m = setup(nod)
	if _, err := m.Open(t.Context(), "ben", "nod-ab12"); !errors.Is(err, ErrNoWebUI) || len(engine.created) != 0 {
		t.Fatalf("other account: %v, created %d", err, len(engine.created))
	}
	// A Nod that does not run says so.
	stopped := Personal{Owner: "anna"}
	_, m = setup(stopped)
	if _, err := m.Open(t.Context(), "anna", "nod-ab12"); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("stopped: %v", err)
	}
	// A name a host rule could misread is refused.
	bad := nod
	bad.Host = "nod-ab12.titan.local,MAP * 10.0.0.1"
	_, m = setup(bad)
	if _, err := m.Open(t.Context(), "anna", "nod-ab12"); !errors.Is(err, ErrNoWebUI) {
		t.Fatalf("bad host: %v", err)
	}
	// Only the image of this release knows the agent's proxy.
	const older = "sha256:" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	engine, m = setup(nod)
	m.mu.Lock()
	m.image = imageState{spare: older, status: ImageStatus{State: "error"}, checked: time.Now()}
	m.mu.Unlock()
	engine.images[older] = older
	if _, err := m.Open(t.Context(), "anna", "nod-ab12"); !errors.Is(err, ErrImageNotReady) || len(engine.created) != 0 {
		t.Fatalf("older image: %v, created %d", err, len(engine.created))
	}
	// Other apps go on as before.
	if _, err := m.Open(t.Context(), "anna", "immich"); err != nil {
		t.Fatalf("immich: %v", err)
	}
}
