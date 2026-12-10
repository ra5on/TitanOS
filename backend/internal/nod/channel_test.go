package nod

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/minisign"
	"github.com/ra5on/TitanOS/backend/internal/minisign/minisigntest"
)

func channelManifest(version, min string) map[string]any {
	return map[string]any{
		"schema": 1, "kind": ManifestKind, "version": version, "tag": "nod-v" + version, "minTitanOS": min,
		"commit":    strings.Repeat("a", 40),
		"published": "2026-12-10T10:00:00Z",
		"images": map[string]string{
			"server":    "ghcr.io/ra5on/titanos-nod-server@sha256:" + strings.Repeat("4", 64),
			"browser":   "ghcr.io/ra5on/titanos-nod-browser@sha256:" + strings.Repeat("5", 64),
			"workspace": "ghcr.io/ra5on/titanos-nod-workspace@sha256:" + strings.Repeat("6", 64),
		},
	}
}

func keysOf(t *testing.T, s minisigntest.Signer) []minisign.PublicKey {
	t.Helper()
	k, err := minisign.ParsePublicKey(s.PublicFile())
	if err != nil {
		t.Fatal(err)
	}
	return []minisign.PublicKey{k}
}

// Only a manifest signed with an update key, for Nod, with TitanOS's own
// images pinned by digest, for this TitanOS and newer than the floor.
func TestChannelVerify(t *testing.T) {
	key, other := minisigntest.New(), minisigntest.New()
	keys := keysOf(t, key)
	good, _ := json.Marshal(channelManifest("0.10.11", "1.98.0"))
	if v, err := Verify(keys, good, []byte(key.Sign(good)), "1.98.0", "0.10.6"); err != nil || v.Version != "0.10.11" || !v.Ready() {
		t.Fatalf("good: %+v %v", v, err)
	}
	cases := map[string]struct {
		data, sig []byte
		titanos   string
		want      error
	}{
		"forged signature":   {good, []byte(other.Sign(good)), "1.98.0", ErrSignature},
		"no signature":       {good, nil, "1.98.0", ErrSignature},
		"changed after sign": {[]byte(strings.Replace(string(good), "0.10.11", "0.10.12", 2)), []byte(key.Sign(good)), "1.98.0", ErrSignature},
		"older TitanOS":      {good, []byte(key.Sign(good)), "1.97.0", ErrTitanOS},
	}
	for name, c := range cases {
		if _, err := Verify(keys, c.data, c.sig, c.titanos, "0.10.6"); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if _, err := Verify(keys, good, []byte(key.Sign(good)), "1.98.0", "0.10.11"); !errors.Is(err, ErrOlder) {
		t.Errorf("same version: %v", err)
	}
	if _, err := Verify(keys, good, []byte(key.Sign(good)), "1.98.0", "0.11.0"); !errors.Is(err, ErrOlder) {
		t.Errorf("downgrade: %v", err)
	}
	for name, change := range map[string]func(map[string]any){
		"TitanOS manifest": func(m map[string]any) { delete(m, "kind") },
		"foreign image": func(m map[string]any) {
			m["images"].(map[string]string)["server"] = "ghcr.io/someone/titanos-nod-server@sha256:" + strings.Repeat("4", 64)
		},
		"tag instead of digest": func(m map[string]any) {
			m["images"].(map[string]string)["browser"] = "ghcr.io/ra5on/titanos-nod-browser:latest"
		},
		"swapped images": func(m map[string]any) {
			im := m["images"].(map[string]string)
			im["server"], im["browser"] = im["browser"], im["server"]
		},
		"tag mismatch":   func(m map[string]any) { m["tag"] = "v1.98.0" },
		"bad minTitanOS": func(m map[string]any) { m["minTitanOS"] = "latest" },
	} {
		m := channelManifest("0.10.11", "1.98.0")
		change(m)
		data, _ := json.Marshal(m)
		if _, err := Verify(keys, data, []byte(key.Sign(data)), "1.98.0", "0.10.6"); !errors.Is(err, ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// From the channel to the stacks: a check finds the newer Nod, installing
// it copies the database first and brings the Nod to it; the choice
// survives a restart, and a forged manifest offers nothing.
func TestChannelInstallWithBackup(t *testing.T) {
	key := minisigntest.New()
	data, _ := json.Marshal(channelManifest("99.0.0", "1.98.0"))
	signature := key.Sign(data)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".minisig") {
			w.Write([]byte(signature))
			return
		}
		w.Write(data)
	}))
	defer srv.Close()

	tn := newTestNod(t)
	tn.m.Version = Version{} // the release's version.json, as on a NAS
	pinned := Pinned()
	tn.m.Channel = &Channel{URL: srv.URL + "/nod-manifest.json", TitanOS: "1.98.0", Keys: func() []minisign.PublicKey { return keysOf(t, key) }}
	if err := tn.m.Enable("bea", Model{Kind: "later"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "running", func() bool { s, _ := tn.state(); return s == "running" })
	if st := tn.m.ChannelStatus(); st.Current != pinned.Version || st.Available != "" || st.Auto {
		t.Fatalf("before the check: %+v", st)
	}
	st, err := tn.m.CheckChannel(t.Context())
	if err != nil || st.Available != "99.0.0" {
		t.Fatalf("check: %+v %v", st, err)
	}
	if err := tn.m.InstallChannel(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "updated", func() bool {
		s, _ := tn.m.Status(t.Context(), "bea", false)
		return s.State == "running" && s.Version == "99.0.0"
	})
	dumps, _ := filepath.Glob(filepath.Join(tn.dir(), "backups", "*-"+pinned.Version+".dump"))
	if len(dumps) != 1 {
		t.Errorf("database copy before the update: %v", dumps)
	}
	if st := tn.m.ChannelStatus(); st.Current != "99.0.0" || st.Available != "" {
		t.Errorf("after: %+v", st)
	}
	again := &Manager{Store: tn.m.Store}
	if err := again.Load(); err != nil || again.version().Version != "99.0.0" {
		t.Errorf("after a restart: %v %v", again.version().Version, err)
	}
	if err := tn.m.InstallChannel(); !errors.Is(err, ErrNoUpdate) {
		t.Errorf("twice: %v", err)
	}

	// A forged manifest: nothing offered, the error is shown.
	forged := minisigntest.New()
	signature = forged.Sign(data)
	fresh := &Manager{Store: tn.m.Store, Channel: tn.m.Channel}
	fresh.Load()
	fresh.chosen.Store(nil)
	st, err = fresh.CheckChannel(t.Context())
	if !errors.Is(err, ErrSignature) || st.Available != "" || st.Error == "" {
		t.Errorf("forged: %+v %v", st, err)
	}
	if err := fresh.InstallChannel(); !errors.Is(err, ErrNoUpdate) {
		t.Errorf("install after a forged manifest: %v", err)
	}
	// A manifest for a newer TitanOS: not offered.
	data, _ = json.Marshal(channelManifest("99.1.0", "2.5.0"))
	signature = key.Sign(data)
	if st, err := tn.m.CheckChannel(t.Context()); !errors.Is(err, ErrTitanOS) || st.Available != "" {
		t.Errorf("minimum version: %+v %v", st, err)
	}
	if err := tn.m.SetAuto(true); err != nil || !tn.m.ChannelStatus().Auto {
		t.Errorf("auto: %v", err)
	}
}
