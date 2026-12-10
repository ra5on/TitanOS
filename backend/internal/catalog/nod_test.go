package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

// 1.99: nod/nod.json of the built-in source is Nod's description; one in a
// source the administrator added, a nested one or one in a single compose
// file never counts, and it is never an app.
func TestNodDescription(t *testing.T) {
	const official = `{"schema":1,"kind":"titanos-nod","version":"0.10.13"}`
	srv, _ := officialServer(t, map[string]string{
		"TitanOS-Apps-abc/beispiel/compose.yaml": withMeta,
		"TitanOS-Apps-abc/nod/nod.json":          official,
		"TitanOS-Apps-abc/nod/README.md":         "Nod",
	})
	m := NewManager(config.Open(t.TempDir()))
	m.SetOfficialURL(srv.URL + "/ra5on/TitanOS-Apps")
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.NodDescription(); ok {
		t.Fatal("a description before the first fetch")
	}
	m.RefreshOfficial(context.Background())
	got, ok := m.NodDescription()
	if !ok || string(got) != official {
		t.Fatalf("description %q %v", got, ok)
	}
	if _, apps := m.Status(); len(apps) != 1 || apps[0].ID != "beispiel" {
		t.Errorf("apps: %+v", apps)
	}

	// A source of the administrator's own with a Nod of its own.
	own := map[string]string{
		"mine-HEAD/whoami/compose.yaml": plain,
		"mine-HEAD/nod/nod.json":        `{"schema":1,"kind":"titanos-nod","version":"9.9.9"}`,
		"mine-HEAD/nod/compose.yaml":    plain,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /forge/mine/archive/HEAD.tar.gz", func(w http.ResponseWriter, r *http.Request) { w.Write(tarball(own)) })
	other := httptest.NewServer(mux)
	defer other.Close()
	if err := m.Add(context.Background(), "Mine", other.URL+"/forge/mine"); err != nil {
		t.Fatal(err)
	}
	m.Refresh(context.Background())
	if got, ok := m.NodDescription(); !ok || string(got) != official {
		t.Fatalf("the own source changed the description: %q", got)
	}

	// Without one in the official source there is none, whatever others hold.
	for name, files := range map[string]map[string]string{
		"missing": {"TitanOS-Apps-abc/beispiel/compose.yaml": withMeta},
		"nested":  {"TitanOS-Apps-abc/beispiel/compose.yaml": withMeta, "TitanOS-Apps-abc/x/nod/nod.json": official},
	} {
		srv, _ := officialServer(t, files)
		m := NewManager(config.Open(t.TempDir()))
		m.SetOfficialURL(srv.URL + "/ra5on/TitanOS-Apps")
		m.Load()
		m.Refresh(context.Background())
		if _, ok := m.NodDescription(); ok {
			t.Errorf("%s: a description", name)
		}
	}
	if !isNodDescription("nod/nod.json") || !isNodDescription("TitanOS-Apps-1/nod/nod.json") || isNodDescription("a/b/nod/nod.json") || isNodDescription("nod/nod.json.bak") {
		t.Error("isNodDescription")
	}
}
