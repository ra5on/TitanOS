package docker

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// sharedImage is an engine on which two apps use example/web:latest and
// "photos" was updated: the tag points to the new image, and Docker lists
// the container of "files" with the bare ID of the old one. "fixed" was
// created from an ID, "digest" from a digest.
type sharedImage struct {
	mu       sync.Mutex
	inspects []string
	broken   bool   // containers cannot be inspected
	oldDigs  string // RepoDigests of the old image
}

func (e *sharedImage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	const container = `{"Id":"%s","Names":["/%s"],"Image":"%s","ImageID":"%s","State":"running","Labels":{"com.docker.compose.project":"%s","com.docker.compose.service":"web"}}`
	oldID, newID, digest := "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64), "example/db@sha256:"+strings.Repeat("d", 64)
	created := map[string]string{"c-photos": "example/web:latest", "c-files": "example/web:latest", "c-fixed": strings.Repeat("a", 12), "c-digest": digest}
	id := strings.TrimSuffix(strings.TrimPrefix(path, "containers/"), "/json")
	switch {
	case path == "version":
		fmt.Fprint(w, `{"Version":"26.1.5"}`)
	case path == "containers/json":
		fmt.Fprintf(w, "["+strings.Join([]string{container, container, container, container}, ",")+"]",
			"c-photos", "photos", "example/web:latest", newID, "photos",
			"c-files", "files", oldID, oldID, "files",
			"c-fixed", "fixed", oldID, oldID, "fixed",
			"c-digest", "digest", oldID, oldID, "digest")
	case created[id] != "":
		e.inspects = append(e.inspects, id)
		if e.broken {
			http.Error(w, `{"message":"broken"}`, http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(w, `{"Config":{"Image":"%s"},"Image":"%s"}`, created[id], oldID)
	case path == "images/"+oldID+"/json":
		fmt.Fprintf(w, `{"RepoDigests":[%s]}`, e.oldDigs)
	case path == "images/"+newID+"/json":
		fmt.Fprint(w, `{"RepoDigests":["example/web@sha256:new"]}`)
	case path == "distribution/example/web:latest/json":
		fmt.Fprint(w, `{"Descriptor":{"digest":"sha256:new"}}`)
	default:
		http.Error(w, `{"message":"unexpected `+path+`"}`, http.StatusNotFound)
	}
}

func newSharedImage(t *testing.T) (*Manager, *sharedImage) {
	t.Helper()
	m, _, _ := newTestManager(t)
	engine := &sharedImage{oldDigs: `"example/web@sha256:old"`}
	server := httptest.NewServer(engine)
	t.Cleanup(server.Close)
	m.api = &client{http: &http.Client{Transport: rewriteTransport{server.URL}}}
	m.applied = "/somewhere"
	for _, app := range []string{"photos", "files", "fixed", "digest"} {
		if err := m.store.Write("apps/"+app+"/compose.yaml", []byte("services: {}")); err != nil {
			t.Fatal(err)
		}
	}
	return m, engine
}

func updateStates(m *Manager) map[string]string {
	states := map[string]string{}
	for _, c := range m.Status(context.Background()).Containers {
		states[c.App] = strings.TrimSpace(c.UpdateState + " " + c.UpdateError)
	}
	return states
}

// Updating one app does not end the updates of the others with the same
// image.
func TestUpdateHintsOfAppsSharingAnImage(t *testing.T) {
	ctx := context.Background()
	m, engine := newSharedImage(t)
	if err := m.CheckUpdates(ctx); err != nil {
		t.Fatal(err)
	}
	states := updateStates(m)
	for app, want := range map[string]string{"photos": "current", "files": "available", "fixed": "pinned", "digest": "pinned"} {
		if states[app] != want {
			t.Errorf("%s: %q, want %q", app, states[app], want)
		}
	}
	if apps := m.AppsWithUpdates(ctx); !slices.Equal(apps, []string{"files"}) {
		t.Errorf("apps with updates: %v", apps)
	}
	for _, c := range m.Status(ctx).Containers {
		if c.App == "files" && c.Image != "example/web:latest" {
			t.Errorf("shown image: %q", c.Image)
		}
	}
	// Only the containers listed by ID were inspected, each of them once.
	slices.Sort(engine.inspects)
	if !slices.Equal(engine.inspects, []string{"c-digest", "c-files", "c-fixed"}) {
		t.Errorf("inspected: %v", engine.inspects)
	}
}

// What is wrong with the old local image is not held against the app that
// already runs the new one.
func TestLocalImageProblemStaysWithItsImage(t *testing.T) {
	m, engine := newSharedImage(t)
	engine.oldDigs = ""
	if err := m.CheckUpdates(context.Background()); err != nil {
		t.Fatal(err)
	}
	states := updateStates(m)
	if states["photos"] != "current" || !strings.HasPrefix(states["files"], "failed local image") || states["fixed"] != "pinned" {
		t.Errorf("states: %v", states)
	}
}

// The way back needs the name, too: without a tag "up" would start the new
// image again.
func TestRollbackOfAnAppSharingAnImage(t *testing.T) {
	ctx := context.Background()
	m, _ := newSharedImage(t)
	runner := &fakeRunner{}
	m.runner = runner
	u := m.realUpdater()
	u.pullUp = func(context.Context, string, bool) error { return nil }
	before, err := u.snapshot(ctx, "files")
	if err != nil {
		t.Fatal(err)
	}
	if back := u.rollback(ctx, "files", before); back != "" {
		t.Fatal(back)
	}
	want := "docker image tag sha256:" + strings.Repeat("a", 64) + " example/web:latest"
	if !slices.Equal(runner.commands, []string{want}) {
		t.Errorf("tagged back: %v", runner.commands)
	}
	// One created from an ID stays as it is.
	runner.commands = nil
	if before, err = u.snapshot(ctx, "fixed"); err != nil {
		t.Fatal(err)
	}
	if back := u.rollback(ctx, "fixed", before); back != "" || len(runner.commands) != 0 {
		t.Errorf("fixed image tagged: %q %v", back, runner.commands)
	}
}

// Without the name there is no way back, so the update does not start.
func TestUpdateNeedsTheNamesForTheWayBack(t *testing.T) {
	m, engine := newSharedImage(t)
	engine.broken = true
	u := m.realUpdater()
	started := false
	u.pullUp = func(context.Context, string, bool) error { started = true; return nil }
	if result := u.run(context.Background(), "files"); result.Outcome != "failed" || started {
		t.Errorf("%+v, started %v", result, started)
	}
	// The page still shows the container, and asks again next time.
	if states := updateStates(m); states["files"] != "pinned" {
		t.Errorf("states: %v", states)
	}
	engine.mu.Lock()
	engine.broken = false
	engine.mu.Unlock()
	if states := updateStates(m); states["files"] != "not_checked" {
		t.Errorf("after the engine recovered: %v", states)
	}
}
