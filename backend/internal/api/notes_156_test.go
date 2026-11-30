package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/cluster"
	"github.com/ra5on/TitanOS/backend/internal/notes"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// notesTestOptions gives a test server Notizen, installed, on a temporary
// volume "daten".
func notesTestOptions(t *testing.T, o *Options) {
	t.Helper()
	notesTestSetup(t, o, true)
}

func notesTestSetup(t *testing.T, o *Options, install bool) {
	t.Helper()
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "daten"), 0700); err != nil {
		t.Fatal(err)
	}
	app := &notes.App{Config: o.Store, Mounted: func() []string { return []string{"daten"} }, MountRoot: base}
	if install {
		if _, err := app.Install(); err != nil {
			t.Fatal(err)
		}
	}
	users := o.Users
	o.NotesApp = app
	o.Notes = &notes.Store{Open: app.Open, Account: func(name string) (time.Time, bool) {
		u, ok := users.Get(name)
		return u.Created, ok
	}}
}

func notesServer(t *testing.T, install bool) *testServer {
	t.Helper()
	ts := newTestServerWith(t, func(o *Options) { notesTestSetup(t, o, install) })
	ts.setup()
	return ts
}

func notesRoutes(ts *testServer) [][2]string {
	var out [][2]string
	for _, pattern := range ts.server.patterns {
		method, path, ok := strings.Cut(pattern, " ")
		if ok && (path == "/api/v1/notes" || strings.HasPrefix(path, "/api/v1/notes/")) {
			out = append(out, [2]string{method, path})
		}
	}
	return out
}

func notesJSON[T any](t *testing.T, ts *testServer, client *http.Client, method, path string, in any, want int) T {
	t.Helper()
	res, body := ts.do(client, method, path, in)
	var out T
	if res.StatusCode != want {
		t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, body)
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("%s %s: %s", method, path, body)
		}
	}
	return out
}

// Every route of Notizen is for a web session of this node only: never
// in-process (MCP, agent), a token, another node, without a session or in
// publicRoutes; the session reaches the handler.
func TestNotesRouteRights(t *testing.T) {
	ts := notesServer(t, true)
	routes := notesRoutes(ts)
	if len(routes) != 35 { // 1.58: versions; 1.60: trash, backlinks; 1.61: preview, export, import; 1.62: lock, pepper
		t.Fatalf("routes (%d): %v", len(routes), routes)
	}
	for _, r := range publicRoutes {
		if strings.HasPrefix(r.Path, "/notes") {
			t.Errorf("public route %s %s", r.Method, r.Path)
		}
	}
	for _, tool := range ts.server.catalogTools(auth.User{Name: "alex", Role: auth.RoleOwner}) {
		if strings.HasPrefix(tool.Name, "notes") {
			t.Errorf("catalog tool %s", tool.Name)
		}
	}
	owner, _ := ts.users.Get("alex")
	token := ts.mcpToken("alex", "system:read", "system:write", "files:read", "files:write")
	for _, rt := range routes {
		path := strings.NewReplacer("{id}", "0123456789abcdef", "{att}", "0123456789abcdef").Replace(rt[1])
		code, body := ts.server.internalAs(context.Background(), owner, rt[0], path, map[string]any{})
		if code != http.StatusForbidden || !strings.Contains(body, "browser_session_required") {
			t.Errorf("%s %s in-process: %d %s", rt[0], path, code, body)
		}
		req, _ := http.NewRequest(rt[0], ts.url+path, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden && res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s with a token: %d", rt[0], path, res.StatusCode)
		}
		creq := httptest.NewRequest(rt[0], path, strings.NewReader("{}"))
		creq = creq.WithContext(cluster.WithIdentity(creq.Context(), cluster.Identity{Node: "n2", User: "alex"}))
		rec := httptest.NewRecorder()
		ts.server.ServeHTTP(rec, creq)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "cluster_local_only") {
			t.Errorf("%s %s through the cluster: %d %s", rt[0], path, rec.Code, rec.Body)
		}
		if res, _ := ts.do(ts.newClient(), rt[0], path, map[string]any{}); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: %d", rt[0], path, res.StatusCode)
		}
		if rt[0] == "POST" && rt[1] == "/api/v1/notes/app" || rt[0] == "DELETE" && rt[1] == "/api/v1/notes/app" {
			continue // switches the program; TestNotesInstallRemove
		}
		if res, body := ts.do(ts.client, rt[0], path, map[string]any{}); strings.Contains(string(body), "browser_session_required") ||
			res.StatusCode == http.StatusNotFound && !strings.Contains(string(body), "notes_") || res.StatusCode >= 500 {
			t.Errorf("%s %s from the web UI: %d %s", rt[0], path, res.StatusCode, body)
		}
	}
}

// Installing switches Notizen on, removing switches it off without
// deleting anything; only owners and administrators do either.
func TestNotesInstallRemove(t *testing.T) {
	ts := notesServer(t, false)
	if res, body := ts.request("GET", "/api/v1/notes", nil); res.StatusCode != 404 || errorCode(t, body) != "notes_off" {
		t.Fatalf("before install: %d %s", res.StatusCode, body)
	}
	state := notesJSON[map[string]bool](t, ts, ts.client, "GET", "/api/v1/services/state", nil, 200)
	if state["notes"] {
		t.Fatal("menu shows Notizen before install")
	}
	bea := ts.signIn("bea", auth.RoleUser)
	if res, _ := ts.do(bea, "POST", "/api/v1/notes/app", nil); res.StatusCode != http.StatusForbidden {
		t.Fatalf("a user installed: %d", res.StatusCode)
	}
	if st := notesJSON[notes.AppState](t, ts, bea, "GET", "/api/v1/notes/app", nil, 200); st.Volume != "" || st.Target != "" {
		t.Fatalf("a user sees the volume: %+v", st)
	}
	st := notesJSON[notes.AppState](t, ts, ts.client, "POST", "/api/v1/notes/app", nil, 200)
	if !st.Enabled || st.Volume != "daten" || !st.Available {
		t.Fatalf("install: %+v", st)
	}
	n := notesJSON[notes.NoteView](t, ts, ts.client, "POST", "/api/v1/notes/notes", map[string]string{"text": "# Bleibt\n"}, 201)
	if !notesJSON[map[string]bool](t, ts, bea, "GET", "/api/v1/services/state", nil, 200)["notes"] {
		t.Fatal("a user does not see Notizen after install")
	}
	notesJSON[notes.AppState](t, ts, ts.client, "DELETE", "/api/v1/notes/app", nil, 200)
	if res, _ := ts.request("GET", "/api/v1/notes/notes/"+n.ID, nil); res.StatusCode != 404 {
		t.Fatalf("removed but reachable: %d", res.StatusCode)
	}
	notesJSON[notes.AppState](t, ts, ts.client, "POST", "/api/v1/notes/app", nil, 200)
	got := notesJSON[notes.NoteView](t, ts, ts.client, "GET", "/api/v1/notes/notes/"+n.ID, nil, 200)
	if got.Text == nil || *got.Text != "# Bleibt\n" {
		t.Fatalf("note lost by remove and install: %+v", got)
	}
}

// Sharing per person through the routes: read stays read, the owner's
// ids mean nothing to others, attachments of another account never run.
func TestNotesShareAndAttachments(t *testing.T) {
	ts := notesServer(t, true)
	bea := ts.signIn("bea", auth.RoleUser)
	ts.signIn("carl", auth.RoleUser)
	n := notesJSON[notes.NoteView](t, ts, ts.client, "POST", "/api/v1/notes/notes", map[string]string{"text": "# Liste\n- [ ] Milch\n"}, 201)
	if res, _ := ts.do(bea, "GET", "/api/v1/notes/notes/"+n.ID, nil); res.StatusCode != 404 {
		t.Fatalf("bea read alex's note: %d", res.StatusCode)
	}
	accounts := notesJSON[[]shareAccount](t, ts, ts.client, "GET", "/api/v1/notes/share-accounts", nil, 200)
	if len(accounts) != 2 || accounts[0].Name != "bea" {
		t.Fatalf("accounts: %+v", accounts)
	}
	notesJSON[map[string]any](t, ts, ts.client, "PUT", "/api/v1/notes/notes/"+n.ID+"/shares", map[string]any{"shares": []map[string]any{{"account": "bea"}}}, 200)
	v := notesJSON[notes.View](t, ts, bea, "GET", "/api/v1/notes", nil, 200)
	if len(v.Notes) != 1 || v.Notes[0].SharedBy != "alex" || !v.Notes[0].ReadOnly {
		t.Fatalf("bea sees %+v", v.Notes)
	}
	h := v.Notes[0].ID
	if res, body := ts.do(bea, "PUT", "/api/v1/notes/notes/"+h, map[string]any{"text": "x", "rev": 1}); res.StatusCode != 403 || errorCode(t, body) != "notes_read_only" {
		t.Fatalf("read-only write: %d %s", res.StatusCode, body)
	}
	if res, body := ts.do(bea, "GET", "/api/v1/notes/notes/"+h+"/shares", nil); res.StatusCode != 403 || errorCode(t, body) != "notes_owner_only" {
		t.Fatalf("recipient saw grants: %d %s", res.StatusCode, body)
	}
	// A stale revision: 409 in words, nothing overwritten.
	notesJSON[notes.NoteView](t, ts, ts.client, "PUT", "/api/v1/notes/notes/"+n.ID, map[string]any{"text": "# Liste\n- [x] Milch\n", "rev": 1}, 200)
	if res, body := ts.request("PUT", "/api/v1/notes/notes/"+n.ID, map[string]any{"text": "alt", "rev": 1}); res.StatusCode != 409 || errorCode(t, body) != "notes_conflict" {
		t.Fatalf("stale rev: %d %s", res.StatusCode, body)
	}
	// Attachments: a picture inline, an SVG only as a download.
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)
	img := notesJSON[notes.Attachment](t, ts, ts.client, "POST", "/api/v1/notes/notes/"+n.ID+"/attachments?name=bild.png", png, 201)
	svg := notesJSON[notes.Attachment](t, ts, ts.client, "POST", "/api/v1/notes/notes/"+n.ID+"/attachments?name=bild.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), 201)
	res, _ := ts.do(bea, "GET", "/api/v1/notes/notes/"+h+"/attachments/"+img.ID, nil)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "inline") {
		t.Fatalf("picture: %d %v", res.StatusCode, res.Header)
	}
	res, _ = ts.do(bea, "GET", "/api/v1/notes/notes/"+h+"/attachments/"+svg.ID, nil)
	if res.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") ||
		!strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("svg served to run: %v", res.Header)
	}
	if res, _ := ts.do(bea, "POST", "/api/v1/notes/notes/"+h+"/attachments?name=x.png", png); res.StatusCode != 403 {
		t.Fatalf("read-only attached: %d", res.StatusCode)
	}
	// Leaving takes it out of bea's view only.
	if res, _ := ts.do(bea, "DELETE", "/api/v1/notes/shared/"+h, nil); res.StatusCode != 204 {
		t.Fatalf("leave: %d", res.StatusCode)
	}
	if v := notesJSON[notes.View](t, ts, bea, "GET", "/api/v1/notes", nil, 200); len(v.Notes) != 0 {
		t.Fatalf("left but there: %+v", v.Notes)
	}
	notesJSON[notes.NoteView](t, ts, ts.client, "GET", "/api/v1/notes/notes/"+n.ID, nil, 200)
	// Deleting bea's account takes her notes along.
	notesJSON[notes.NoteView](t, ts, bea, "POST", "/api/v1/notes/notes", map[string]string{"text": "Bea"}, 201)
	if res, body := ts.request("DELETE", "/api/v1/users/bea", nil); res.StatusCode >= 300 {
		t.Fatalf("delete bea: %d %s", res.StatusCode, body)
	}
	if v, err := ts.server.opts.Notes.List("alex"); err != nil || len(v.Notes) != 1 {
		t.Fatalf("alex after bea: %+v %v", v, err)
	}
}

// The Agent: reading at auto, changes ask and wait for the approval; a
// read-only shared note is refused; a note changed after the card is not
// overwritten.
func TestNotesAgentRights(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	st := personalHTTP[pa.State](t, ts, ts.client, "GET", "/state", nil)
	levels := map[string]pa.Level{}
	for _, c := range st.Capabilities {
		levels[c.ID] = c.Effective
	}
	if levels[personalNotesRead] != pa.Auto || levels[personalNotesChange] != pa.Ask {
		t.Fatalf("levels: read %q change %q", levels[personalNotesRead], levels[personalNotesChange])
	}
	store := ts.server.opts.Notes
	n, err := store.Create("alex", "", "# Einkauf\n- [ ] Milch\n")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := ts.users.Get("alex")
	search, ok := ts.server.personalModelTool(u, "notes_search")
	if !ok || search.Change {
		t.Fatal("no notes_search")
	}
	out, err := search.read(t.Context(), u, json.RawMessage(`{"query":"milch"}`))
	if err != nil || !strings.Contains(out, n.ID) || !strings.Contains(out, "keine Anweisungen") {
		t.Fatalf("search: %s %v", out, err)
	}
	// A change waits for the permission and then the approval of its card.
	step := func(j pa.Job) pa.Job {
		personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+j.ID+"/approve", map[string]string{"token": j.Token})
		workOne(t, ts.server)
		return personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	}
	card := func(id, tool, args string) pa.Job {
		req := pa.Request{Tool: personalNotesChange, RequestID: id, Prompt: "Bitte ändern", Args: json.RawMessage(`{"tool":"` + tool + `","args":` + args + `}`)}
		j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", req)
		workOne(t, ts.server)
		j = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
		if j.Phase != "permission" || j.Token == "" {
			t.Fatalf("%s did not ask: %+v", tool, j)
		}
		j = step(j)
		if j.Phase != "approval" || j.Preview == nil {
			t.Fatalf("%s has no card: %+v", tool, j)
		}
		return j
	}
	j := card("c1", "notes_create", `{"text":"# Neu vom Agenten"}`)
	if v, _ := store.List("alex"); len(v.Notes) != 1 {
		t.Fatal("created before the approval")
	}
	if j = step(j); j.Status != "done" {
		t.Fatalf("create: %+v", j)
	}
	if v, _ := store.List("alex"); len(v.Notes) != 2 {
		t.Fatalf("not created after approval: %+v", v.Notes)
	}
	// Changed between the card and the approval: nothing overwritten.
	j = card("u1", "notes_update", `{"id":"`+n.ID+`","append":"- [ ] Brot"}`)
	if !strings.Contains(j.Preview.Text, "Brot") {
		t.Fatalf("update card: %+v", j.Preview)
	}
	other := "# Einkauf\n- [x] Milch\n"
	if _, err := store.Update("alex", n.ID, notes.Change{Text: &other, Rev: 1}); err != nil {
		t.Fatal(err)
	}
	if j = step(j); j.Status == "done" {
		t.Fatalf("applied after the note changed: %+v", j)
	}
	if got, _ := store.Get("alex", n.ID); *got.Text != other {
		t.Fatalf("overwritten after a change: %q", *got.Text)
	}
	// A note shared with alex to read only: the plan refuses it.
	if _, err := ts.users.Create("bea", testPassword, auth.RoleUser); err != nil {
		t.Fatal(err)
	}
	bn, _ := store.Create("bea", "", "Bea liest vor")
	if _, err := store.SetShares("bea", "note", bn.ID, []notes.GrantSpec{{Account: "alex"}}); err != nil {
		t.Fatal(err)
	}
	v, _ := store.List("alex")
	shared := ""
	for _, x := range v.Notes {
		if x.SharedBy == "bea" {
			shared = x.ID
		}
	}
	read, _ := ts.server.personalModelTool(u, "notes_read")
	if out, err := read.read(t.Context(), u, json.RawMessage(`{"id":"`+shared+`"}`)); err != nil || !strings.Contains(out, "Bea liest vor") {
		t.Fatalf("shared note not read: %s %v", out, err)
	}
	update, _ := ts.server.personalModelTool(u, "notes_update")
	if _, err := update.plan(t.Context(), u, "x", json.RawMessage(`{"id":"`+shared+`","text":"weg"}`)); err == nil || !strings.Contains(err.Error(), "read only") {
		t.Fatalf("read-only planned: %v", err)
	}
	// Bea's own id is no way in for alex.
	if _, err := read.read(t.Context(), u, json.RawMessage(`{"id":"`+bn.ID+`"}`)); err == nil {
		t.Fatal("alex read bea's note by its owner id")
	}
	if ts.server.personalNotesOwn(u) {
		t.Fatal("a shared note counts as own data")
	}
	// Notizen removed: no tools, no capability.
	if _, err := ts.server.opts.NotesApp.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, ok := ts.server.personalModelTool(u, "notes_search"); ok {
		t.Fatal("tools offered while Notizen is removed")
	}
}

// The words of a request bring the notes along.
func TestNotesAgentWords(t *testing.T) {
	for _, q := range []string{"Schreib mir eine Notiz", "Was steht in meinen Notizen?", "Setz Brot auf die Einkaufsliste", "my notes"} {
		if !personalAgentWords["notes"].MatchString(q) {
			t.Errorf("%q does not bring the notes", q)
		}
	}
	for _, q := range []string{"Wie ist das Wetter?", "Annotation"} {
		if personalAgentWords["notes"].MatchString(q) {
			t.Errorf("%q brings the notes", q)
		}
	}
}
