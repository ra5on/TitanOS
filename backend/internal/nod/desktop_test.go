package nod

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

// 2.01: the desktop access of an account's Nod: off by default, a key the
// desktop app takes, renewed and switched off in TitanOS, stored, handed
// to the app proxy, and never in what administrators see.
func TestDesktopAccess(t *testing.T) {
	accounts := map[string]Account{"bea": {Name: "bea", UID: 1003}, "lea": {Name: "lea", UID: 1004}}
	var published []Published
	m := &Manager{
		Store:      config.Open(t.TempDir()),
		Engine:     &fakeEngine{},
		Lookup:     func(name string) (Account, bool) { a, ok := accounts[name]; return a, ok },
		URL:        func(app string) string { return "https://" + app + ".titan.local:8443" },
		Publish:    func(p []Published) { published = p },
		DockerRoot: func() string { return "" },
	}
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	m.entries["bea"] = Entry{User: "bea", ID: "a1b2c3d4e5", Port: 47310, Token: "nod-token-of-bea", Since: time.Now()}
	m.entries["lea"] = Entry{User: "lea", ID: "f1f2f3f4f5", Port: 47311, Token: "nod-token-of-lea", Off: true}

	if d := m.Desktop("bea"); !d.Nod || d.Enabled || d.Key != "" || d.Address != "https://nod-a1b2c3d4e5.titan.local:8443" || d.Host != "nod-a1b2c3d4e5.titan.local" {
		t.Fatalf("off by default: %+v", d)
	}
	if _, err := m.RenewDesktop("bea"); err != ErrDesktopOff {
		t.Errorf("renew while off: %v", err)
	}
	if _, err := m.SetDesktop("lea", true); err != ErrUnknown {
		t.Errorf("a Nod that is off: %v", err)
	}
	if _, err := m.SetDesktop("nobody", true); err != ErrNoAccount {
		t.Errorf("unknown account: %v", err)
	}
	d, err := m.SetDesktop("bea", true)
	if err != nil {
		t.Fatal(err)
	}
	// Nod's desktop app takes only this (desktop/main/settings.mjs, serverToken).
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{43,}$`).MatchString(d.Key) || !d.Enabled {
		t.Fatalf("key %q", d.Key)
	}
	if len(published) != 1 || published[0].Desktop != d.Key || published[0].Bearer != "nod-token-of-bea" {
		t.Fatalf("published %+v", published)
	}
	// Switching on again keeps the key.
	if again, _ := m.SetDesktop("bea", true); again.Key != d.Key {
		t.Error("switching on again made a new key")
	}
	// Stored for a restart.
	other := &Manager{Store: m.Store, Lookup: m.Lookup, URL: m.URL}
	other.Load()
	if got := other.Desktop("bea"); got.Key != d.Key {
		t.Errorf("not stored: %+v", got)
	}
	// Administrators' views never hold the key.
	m.state = map[string]*run{"bea": {state: "running"}}
	for _, v := range []any{m.List(t.Context(), false), func() Status { s, _ := m.Status(t.Context(), "bea", false); return s }()} {
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), d.Key) {
			t.Errorf("key in %s", raw)
		}
	}
	// Renew: a new key, the old one gone from the proxy.
	r, err := m.RenewDesktop("bea")
	if err != nil || r.Key == d.Key || published[0].Desktop != r.Key {
		t.Fatalf("renew: %v %+v %+v", err, r, published)
	}
	// Off: no key, nothing for the proxy.
	if off, err := m.SetDesktop("bea", false); err != nil || off.Enabled || off.Key != "" || published[0].Desktop != "" {
		t.Fatalf("off: %v %+v %+v", err, off, published)
	}
	// A locked account changes nothing.
	m.SetDesktop("bea", true)
	accounts["bea"] = Account{Name: "bea", UID: 1003, Disabled: true}
	if _, err := m.RenewDesktop("bea"); err != ErrNoAccount {
		t.Errorf("locked: %v", err)
	}
}
