package nod

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func storeDescription(version, min string) map[string]any {
	return map[string]any{
		"schema": 1, "kind": DescriptionKind, "version": version, "tag": "nod-v" + version, "minTitanOS": min,
		"commit":    strings.Repeat("a", 40),
		"published": "2026-12-10T10:00:00Z",
		"postgres":  PostgresImage,
		"icon":      "https://raw.githubusercontent.com/ra5on/TitanOS-Apps/main/nod/icon.png",
		"images": map[string]string{
			"server":    "ghcr.io/ra5on/titanos-nod-server@sha256:" + strings.Repeat("4", 64),
			"browser":   "ghcr.io/ra5on/titanos-nod-browser@sha256:" + strings.Repeat("5", 64),
			"workspace": "ghcr.io/ra5on/titanos-nod-workspace@sha256:" + strings.Repeat("6", 64),
		},
		// A field this TitanOS does not know yet is no reason to refuse.
		"inventory": map[string]any{"debian": 962, "packages": "nod/packages"},
	}
}

// Only a description of Nod with TitanOS's own images pinned by digest,
// the pinned database, for this TitanOS and newer than the floor.
func TestStoreVerify(t *testing.T) {
	good, _ := json.Marshal(storeDescription("0.10.14", "1.99.0"))
	if v, err := Verify(good, "1.99.0", "0.10.13"); err != nil || v.Version != "0.10.14" || !v.Ready() || v.Tag != "nod-v0.10.14" {
		t.Fatalf("good: %+v %v", v, err)
	}
	if _, err := Verify(good, "1.98.0", "0.10.13"); !errors.Is(err, ErrTitanOS) {
		t.Errorf("minTitanOS above the running version: %v", err)
	}
	if _, err := Verify(good, "1.99.0", "0.10.14"); !errors.Is(err, ErrOlder) {
		t.Errorf("same version: %v", err)
	}
	if _, err := Verify(good, "1.99.0", "0.11.0"); !errors.Is(err, ErrOlder) {
		t.Errorf("downgrade: %v", err)
	}
	for name, change := range map[string]func(map[string]any){
		"no kind":  func(m map[string]any) { delete(m, "kind") },
		"schema 2": func(m map[string]any) { m["schema"] = 2 },
		"foreign registry": func(m map[string]any) {
			m["images"].(map[string]string)["server"] = "docker.io/ra5on/titanos-nod-server@sha256:" + strings.Repeat("4", 64)
		},
		"foreign owner": func(m map[string]any) {
			m["images"].(map[string]string)["server"] = "ghcr.io/someone/titanos-nod-server@sha256:" + strings.Repeat("4", 64)
		},
		"other repository": func(m map[string]any) {
			m["images"].(map[string]string)["workspace"] = "ghcr.io/ra5on/kyce-server@sha256:" + strings.Repeat("6", 64)
		},
		"tag instead of digest": func(m map[string]any) {
			m["images"].(map[string]string)["browser"] = "ghcr.io/ra5on/titanos-nod-browser:latest"
		},
		"short digest": func(m map[string]any) {
			m["images"].(map[string]string)["browser"] = "ghcr.io/ra5on/titanos-nod-browser@sha256:" + strings.Repeat("5", 63)
		},
		"tag and digest": func(m map[string]any) {
			m["images"].(map[string]string)["browser"] = "ghcr.io/ra5on/titanos-nod-browser:1@sha256:" + strings.Repeat("5", 64)
		},
		"swapped images": func(m map[string]any) {
			im := m["images"].(map[string]string)
			im["server"], im["browser"] = im["browser"], im["server"]
		},
		"other database": func(m map[string]any) {
			m["postgres"] = "postgres:18-alpine@sha256:" + strings.Repeat("7", 64)
		},
		"tag mismatch":   func(m map[string]any) { m["tag"] = "v1.99.0" },
		"v in version":   func(m map[string]any) { m["version"], m["tag"] = "v0.10.14", "nod-vv0.10.14" },
		"bad minTitanOS": func(m map[string]any) { m["minTitanOS"] = "latest" },
		"no commit":      func(m map[string]any) { delete(m, "commit") },
		"icon over http": func(m map[string]any) { m["icon"] = "http://example.org/nod.png" },
	} {
		m := storeDescription("0.10.14", "1.99.0")
		change(m)
		data, _ := json.Marshal(m)
		if _, err := Verify(data, "1.99.0", "0.10.13"); !errors.Is(err, ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, data := range map[string]string{"empty": "", "not JSON": "services: {}", "two objects": string(good) + string(good)} {
		if _, err := Verify([]byte(data), "1.99.0", "0.10.13"); !errors.Is(err, ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// From the App Store to the stacks: a check finds the newer Nod, installing
// it copies the database first and brings the Nod to it; the choice
// survives a restart and is what 1.98 reads after a fallback. Without a
// description (no network, App Store not loaded) the Nod of version.json
// keeps running and nothing is offered.
func TestStoreInstallWithBackup(t *testing.T) {
	var description []byte
	refreshed := 0
	tn := newTestNod(t)
	tn.m.Version = Version{} // the release's version.json, as on a NAS
	pinned := Pinned()
	tn.m.Catalog = &Catalog{TitanOS: "1.99.0",
		Read:    func() ([]byte, bool) { return description, description != nil },
		Refresh: func(context.Context) { refreshed++ },
	}
	if err := tn.m.Enable("bea", Model{Kind: "later"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "running", func() bool { s, _ := tn.state(); return s == "running" })

	// No description yet: the pinned Nod runs, nothing offered.
	st, err := tn.m.CheckChannel(t.Context(), true)
	if !errors.Is(err, ErrNoDescription) || st.Available != "" || st.Current != pinned.Version {
		t.Fatalf("without the App Store: %+v %v", st, err)
	}
	if err := tn.m.InstallChannel(); !errors.Is(err, ErrNoUpdate) {
		t.Errorf("install without a description: %v", err)
	}
	if s, _ := tn.m.Status(t.Context(), "bea", false); s.Version != pinned.Version || s.State != "running" {
		t.Errorf("without the App Store: %+v", s)
	}

	// A description for a newer TitanOS: not offered.
	description, _ = json.Marshal(storeDescription("99.0.0", "2.5.0"))
	if st, err := tn.m.CheckChannel(t.Context(), false); !errors.Is(err, ErrTitanOS) || st.Available != "" || st.Error == "" {
		t.Errorf("minimum version: %+v %v", st, err)
	}
	// One with a foreign image: not offered.
	bad := storeDescription("99.0.0", "1.99.0")
	bad["images"].(map[string]string)["server"] = "ghcr.io/evil/titanos-nod-server@sha256:" + strings.Repeat("4", 64)
	description, _ = json.Marshal(bad)
	if st, err := tn.m.CheckChannel(t.Context(), false); !errors.Is(err, ErrManifest) || st.Available != "" {
		t.Errorf("foreign image: %+v %v", st, err)
	}

	description, _ = json.Marshal(storeDescription("99.0.0", "1.99.0"))
	st, err = tn.m.CheckChannel(t.Context(), true)
	if err != nil || st.Available != "99.0.0" || refreshed != 2 {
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
	// titand starts exactly the digests of the description.
	compose, _ := os.ReadFile(filepath.Join(tn.dir(), "compose.json"))
	if !strings.Contains(string(compose), "ghcr.io/ra5on/titanos-nod-server@sha256:"+strings.Repeat("4", 64)) {
		t.Errorf("compose file without the description's server image")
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
	// What 1.98 reads of the file (its struct, field for field).
	var old struct {
		Channel struct {
			Chosen *struct {
				Version string `json:"version"`
				Tag     string `json:"tag"`
				Images  struct {
					Server, Browser, Workspace string
				} `json:"images"`
			} `json:"chosen,omitempty"`
		} `json:"channel"`
	}
	if err := tn.m.Store.ReadJSON(settingsFile, &old); err != nil || old.Channel.Chosen == nil || old.Channel.Chosen.Version != "99.0.0" ||
		old.Channel.Chosen.Images.Server != "ghcr.io/ra5on/titanos-nod-server@sha256:"+strings.Repeat("4", 64) {
		t.Errorf("for 1.98: %+v %v", old.Channel.Chosen, err)
	}
	if err := tn.m.SetAuto(true); err != nil || !tn.m.ChannelStatus().Auto {
		t.Errorf("auto: %v", err)
	}
}
