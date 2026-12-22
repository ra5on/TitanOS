package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/activity"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/catalog"
	"github.com/ra5on/TitanOS/backend/internal/docker"
	"github.com/ra5on/TitanOS/backend/internal/shares"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// fakeInstaller is Docker for installations: it keeps what it was given.
type fakeInstaller struct {
	status docker.Status
	data   []string
	err    func(env map[string]string) error

	name, compose string
	env           map[string]string
	created       int
}

func (f *fakeInstaller) Status(context.Context) docker.Status { return f.status }
func (f *fakeInstaller) HasAppData(name string) bool          { return slices.Contains(f.data, name) }
func (f *fakeInstaller) CreateApp(_ context.Context, name, compose string, env map[string]string) error {
	if f.err != nil {
		return f.err(env)
	}
	f.created++
	f.name, f.compose, f.env = name, compose, env
	return nil
}

const notesTemplate = `x-titanos:
  name: Notes
  category: productivity
  description: {de: Notizen im Browser, en: Notes in the browser}
  tips: {en: Read me}
  variables:
    ADMIN: {label: {en: Account}, required: true}
    DB_PASSWORD: {secret: generate, required: true}
    MAIL_TOKEN: {secret: true}
  paths: {/media: {suggest: share}}
  ports: {"80": {webui: true}}
services:
  web:
    image: example/notes:1
    environment: {ADMIN: "", DB_PASSWORD: "", MAIL_TOKEN: "", TZ: "", THEME: dark}
    ports: ["47811:80"]
    volumes: ["./data:/data", "./media:/media"]
`

// installServer is a server with templates in the official source and one of
// a foreign one, and Docker replaced.
func installServer(t *testing.T, templates map[string]string) (*testServer, *fakeInstaller) {
	t.Helper()
	archive := func(files map[string]string) []byte {
		var buf bytes.Buffer
		zipped := gzip.NewWriter(&buf)
		out := tar.NewWriter(zipped)
		for name, compose := range files {
			out.WriteHeader(&tar.Header{Name: "apps-HEAD/" + name + "/compose.yaml", Mode: 0o644, Size: int64(len(compose)), Typeflag: tar.TypeReg})
			out.Write([]byte(compose))
		}
		out.Close()
		zipped.Close()
		return buf.Bytes()
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/other") {
			w.Write(archive(map[string]string{"foreign": notesTemplate}))
			return
		}
		w.Write(archive(templates))
	}))
	t.Cleanup(srv.Close)
	ts := newTestServerWith(t, func(o *Options) {
		m := catalog.NewManager(o.Store)
		m.SetClient(srv.Client())
		m.SetOfficialURL(srv.URL + "/apps")
		m.Load()
		m.Refresh(context.Background())
		o.Catalog = m
	})
	fake := &fakeInstaller{status: docker.Status{Running: true, Settings: docker.Settings{Enabled: true, Volume: "tank"}}}
	ts.server.testInstaller = fake
	ts.setup()
	return ts, fake
}

func installPath(app string) string { return "/api/v1/apps/sources/titanos/apps/" + app + "/install" }

// The whole way over MCP: look, be refused without permission and without
// confirmation, install. No secret shows up anywhere but in .env.
func TestMCPInstallsAnApp(t *testing.T) {
	ts, fake := installServer(t, map[string]string{"notes": notesTemplate})
	log := activity.New(ts.store)
	ts.server.opts.Activity = log
	ts.withShare()
	ts.mcpOn()

	reader := ts.mcpToken("alex", "mcp", "system:read", "system:write", "docker:read")
	names := mcpToolNames(t, ts.mcp(reader, "2025-06-18", rpc(1, "tools/list", nil)))
	if !slices.Contains(names, "app_catalog") || !slices.Contains(names, "app_catalog_details") || slices.Contains(names, "app_install") {
		t.Fatalf("docker:read tools: %v", names)
	}
	noFiles := ts.mcpToken("alex", "mcp", "docker:read", "docker:write")
	token := ts.mcpToken("alex", "mcp", "docker:read", "docker:write", "files:write")
	text, isErr, _ := ts.mcpCall(token, "app_catalog", map[string]any{"query": "NOTIZEN browser"})
	if isErr || !strings.Contains(text, `"app":"notes"`) || !strings.Contains(text, `"installedAs":[]`) {
		t.Fatal(text)
	}
	text, isErr, _ = ts.mcpCall(token, "app_catalog_details", map[string]any{"app": "notes"})
	var details struct {
		TemplateHash                           string
		Installable                            bool
		Missing, GeneratedSecrets, BrowserOnly []string
	}
	if err := json.Unmarshal([]byte(text), &details); isErr || err != nil {
		t.Fatal(text)
	}
	if !details.Installable || !slices.Equal(details.Missing, []string{"ADMIN"}) || !slices.Equal(details.GeneratedSecrets, []string{"DB_PASSWORD"}) || !slices.Equal(details.BrowserOnly, []string{"MAIL_TOKEN"}) {
		t.Fatal(text)
	}

	args := map[string]any{"app": "notes", "templateHash": details.TemplateHash, "confirm": true, "values": []any{map[string]any{"name": "ADMIN", "value": "alex"}},
		"shares": []any{map[string]any{"path": "/media", "share": "Docs"}}, "ports": []any{map[string]any{"container": 80, "host": 47812}}}
	if text, isErr, _ := ts.mcpCall(token, "app_install", args); !isErr || !strings.Contains(text, "not allowed over MCP") {
		t.Fatalf("installed with the switch at on: %s", text)
	}
	ts.mcpAllow("app_install")
	delete(args, "confirm")
	if text, isErr, _ := ts.mcpCall(token, "app_install", args); !isErr || !strings.Contains(text, "confirm=true") || fake.created != 0 {
		t.Fatalf("installed without confirm: %s", text)
	}
	args["confirm"] = true
	if text, isErr, _ := ts.mcpCall(noFiles, "app_install", args); !isErr || !strings.Contains(text, "files:write") || fake.created != 0 {
		t.Fatalf("a share without the scope for files: %s", text)
	}
	answer, isErr, _ := ts.mcpCall(token, "app_install", args)
	if isErr || fake.created != 1 || fake.name != "notes" || !strings.Contains(answer, `"state":"running"`) {
		t.Fatalf("%d %s", fake.created, answer)
	}
	secret := fake.env["DB_PASSWORD"]
	if len(secret) != 32 || len(fake.env) != 1 {
		t.Fatalf("env: %d entries", len(fake.env))
	}
	for _, want := range []string{"${DB_PASSWORD}", `"47812:80"`, "/Docs:/media", "./data:/data"} {
		if !strings.Contains(fake.compose, want) {
			t.Errorf("%s missing in\n%s", want, fake.compose)
		}
	}
	entries, _ := json.Marshal(activityEntries(t, log))
	for where, text := range map[string]string{"compose": fake.compose, "answer": answer, "activity": string(entries)} {
		if strings.Contains(text, secret) {
			t.Errorf("secret in the %s", where)
		}
	}
	entry, ok := findActivity(activityEntries(t, log), "POST /api/v1/apps/sources/{source}/apps/{app}/install")
	if !ok || entry.Via != activity.ViaMCP || !entry.OK {
		t.Fatalf("activity: %+v %v", entry, ok)
	}

	fake.status.Jobs = map[string]docker.Job{"notes": {State: "failed", Code: "timeout", Output: "geheime Ausgabe"}}
	fake.status.Apps = []string{"notes"}
	if text, isErr, _ := ts.mcpCall(token, "app_catalog", map[string]any{}); isErr || !strings.Contains(text, `"installedAs":["notes"]`) {
		t.Fatal(text)
	}
}

// The plan describes one call, always dangerous, and starts nothing.
func TestAppInstallPlan(t *testing.T) {
	ts, fake := installServer(t, map[string]string{"notes": strings.Replace(notesTemplate, "ADMIN: {label: {en: Account}, required: true}", "", 1)})
	user, _ := ts.users.Get("alex")
	tools := ts.server.appCatalogTools(user)
	install := tools[slices.IndexFunc(tools, func(tool toolcatalog.Tool) bool { return tool.Name == "app_install" })]
	raw, _ := json.Marshal(map[string]any{"app": "notes", "templateHash": templateHashOf(t, ts, "notes"), "reason": "test"})
	action, err := install.Plan(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(action.Body)
	if action.Level != toolcatalog.LevelDanger || action.Method != "POST" || action.Path != installPath("notes") || fake.created != 0 || strings.Contains(string(body), "generated") {
		t.Fatalf("%+v %s", action, body)
	}
	for _, name := range []string{"app_install", "app_catalog", "app_catalog_details"} {
		if personalExcluded[name] == "" {
			t.Errorf("%s reaches Kyce", name)
		}
	}
	if !mcpDangerous["app_install"] {
		t.Error("app_install cannot be allowed on the MCP page")
	}
}

func templateHashOf(t *testing.T, ts *testServer, app string) string {
	t.Helper()
	compose, err := ts.server.opts.Catalog.Compose(catalog.BuiltinID, app)
	if err != nil {
		t.Fatal(err)
	}
	return templateHash(compose)
}

// The route holds every limit itself, whoever calls it.
func TestAppInstallRouteLimits(t *testing.T) {
	service := func(line string) string {
		return "x-titanos: {name: X}\nservices: {app: {image: x, " + line + "}}\n"
	}
	ts, fake := installServer(t, map[string]string{
		"notes": notesTemplate,
		"root":  service("privileged: true"), "host": service("network_mode: host"), "sock": service("volumes: ['/var/run/docker.sock:/s']"),
		"slash": service("volumes: ['/:/s']"), "caps": service("cap_add: [NET_ADMIN]"), "pid": service("pid: host"),
		"device": service("devices: ['/dev/does-not-exist:/dev/x']"),
		"person": "x-titanos: {variables: {ADMIN_PASSWORD: {secret: true, required: true}}}\nservices: {app: {image: x, environment: {ADMIN_PASSWORD: ''}}}\n",
		"each":   "x-titanos: {perAccount: true}\nservices: {app: {image: x}}\n",
		"open":   "x-titanos: {name: Open}\nservices: {app: {image: x, ports: ['47821:80']}}\n",
	})
	ts.withShare()
	if err := ts.server.opts.Catalog.Add(context.Background(), "other", strings.TrimSuffix(officialURL(ts), "/apps")+"/other/apps"); err != nil {
		t.Fatal(err)
	}
	admin := map[string]any{"values": []any{map[string]any{"name": "ADMIN", "value": "alex"}}}
	post := func(app string, body map[string]any) (int, string) {
		t.Helper()
		full := map[string]any{"name": app}
		if app != "each" && app != "missing" {
			full["templateHash"] = templateHashOf(t, ts, app)
		}
		for k, v := range body {
			full[k] = v
		}
		res, data := ts.request("POST", installPath(app), full)
		return res.StatusCode, string(data)
	}
	expect := func(app string, body map[string]any, status int, code string) {
		t.Helper()
		if got, data := post(app, body); got != status || !strings.Contains(data, `"`+code+`"`) {
			t.Errorf("%s %v: %d %s, want %d %s", app, body, got, data, status, code)
		}
	}
	for _, app := range []string{"root", "host", "sock", "slash", "caps", "pid", "device", "person"} {
		expect(app, nil, http.StatusUnprocessableEntity, "app_not_installable")
	}
	expect("each", nil, http.StatusConflict, "app_per_account")
	expect("missing", nil, http.StatusNotFound, "source_not_found")
	expect("notes", map[string]any{"templateHash": strings.Repeat("0", 64)}, http.StatusConflict, "app_template_changed")
	expect("notes", map[string]any{"templateHash": ""}, http.StatusConflict, "app_template_changed")
	expect("notes", nil, http.StatusBadRequest, "app_fields_invalid")
	expect("notes", map[string]any{"values": []any{map[string]any{"name": "MAIL_TOKEN", "value": "x"}}}, http.StatusBadRequest, "app_fields_invalid")
	expect("notes", map[string]any{"values": admin["values"], "shares": []any{map[string]any{"path": "/media", "share": "Nope"}}}, http.StatusBadRequest, "app_fields_invalid")
	expect("open", map[string]any{"name": "Open!"}, http.StatusBadRequest, "invalid_app_name")
	expect("open", map[string]any{"name": "titanos-nvr"}, http.StatusBadRequest, "invalid_app_name")
	expect("open", map[string]any{"ports": []any{map[string]any{"container": 80, "host": 70000}}}, http.StatusConflict, "app_port_in_use")

	foreign := ts.server.appStoreArea()
	sources, _ := foreign.catalog.Status()
	if res, data := ts.request("POST", "/api/v1/apps/sources/"+sources[1].ID+"/apps/foreign/install", map[string]any{"name": "foreign", "templateHash": templateHash(notesTemplate)}); res.StatusCode != http.StatusForbidden || !strings.Contains(string(data), "app_source_not_allowed") {
		t.Errorf("foreign source: %d %s", res.StatusCode, data)
	}

	// Taken names, ports and folders; nothing moves aside silently.
	fake.status.Containers = []docker.Container{{Name: "stack-web-1", App: "stack", Ports: []docker.Port{{Host: 47821, Container: 80, Protocol: "tcp"}}}}
	expect("open", nil, http.StatusConflict, "app_port_in_use")
	expect("open", map[string]any{"name": "stack"}, http.StatusConflict, "app_exists")
	if user, _ := ts.users.Get("alex"); true {
		if tpl, err := ts.server.appStoreArea().installTemplate(context.Background(), user, "titanos", "open", "open", func(string) string { return "" }); err != nil || *tpl.form.Ports[0].BlockedBy != "stack-web-1" || tpl.form.Ports[0].Host != "47822" {
			t.Errorf("shown port: %+v %v", tpl.form, err)
		}
	}
	fake.status.Containers = nil
	fake.status.Apps = []string{"open"}
	expect("open", nil, http.StatusConflict, "app_exists")
	fake.status.Apps, fake.data = nil, []string{"open"}
	expect("open", nil, http.StatusConflict, "app_data_exists")
	fake.data = nil
	fake.status.Running = false
	expect("open", nil, http.StatusConflict, "docker_not_running")
	fake.status.Running = true

	// What Compose says about the file is passed on without the secrets.
	var secret string
	fake.err = func(env map[string]string) error {
		secret = env["DB_PASSWORD"]
		return &docker.InvalidComposeError{Detail: "invalid value " + secret}
	}
	if status, data := post("notes", admin); status != http.StatusBadRequest || secret == "" || strings.Contains(data, secret) || !strings.Contains(data, "***") {
		t.Errorf("compose error: %d %s", status, data)
	}
	fake.err = nil

	// Only owners and administrators, and only a real login.
	ts.users.Create("gast", testPassword, auth.RoleUser)
	guest := ts.newClient()
	ts.do(guest, "POST", "/api/v1/login", credentials{Name: "gast", Password: testPassword})
	if res, _ := ts.do(guest, "POST", installPath("open"), map[string]any{"name": "open"}); res.StatusCode != http.StatusForbidden {
		t.Errorf("user: %d", res.StatusCode)
	}
	if scope := publicScope("POST", installPath("open")); scope != "" {
		t.Errorf("open to API tokens: %s", scope)
	}
	if fake.created != 0 {
		t.Fatalf("%d apps created", fake.created)
	}
	// A compose file or variables in the request have no effect.
	smuggled := map[string]any{"compose": "services: {evil: {image: evil}}", "env": map[string]any{"X": "evil"}}
	if status, data := post("open", smuggled); status != http.StatusAccepted || fake.created != 1 || strings.Contains(fake.compose, "evil") || len(fake.env) != 0 || !strings.Contains(data, fmt.Sprintf("%q", "47821")) {
		t.Fatalf("%d %s", status, data)
	}
}

func officialURL(ts *testServer) string {
	sources, _ := ts.server.opts.Catalog.Status()
	return sources[0].URL
}

// An account installs only with shares it may open, and write in where the
// app writes.
func TestAppInstallSharesOfTheAccount(t *testing.T) {
	ts, fake := installServer(t, map[string]string{"notes": notesTemplate})
	dir := ts.withShare()
	ts.users.Create("berta", testPassword, auth.RoleAdmin)
	berta := ts.newClient()
	ts.do(berta, "POST", "/api/v1/login", credentials{Name: "berta", Password: testPassword})
	body := map[string]any{"name": "notes", "templateHash": templateHashOf(t, ts, "notes"), "values": []any{map[string]any{"name": "ADMIN", "value": "b"}},
		"shares": []any{map[string]any{"path": "/media", "share": "Docs"}}}
	if res, data := ts.do(berta, "POST", installPath("notes"), body); res.StatusCode != http.StatusBadRequest || strings.Contains(string(data), "/mnt/") || fake.created != 0 {
		t.Fatalf("share of another account: %d %s", res.StatusCode, data)
	}

	// Reading is not enough where the app writes, and a folder per account
	// is not for apps.
	change := func(edit func(*shares.Share)) {
		t.Helper()
		share := ts.shares.List()[0]
		edit(&share)
		if err := ts.store.WriteJSON("shares/shares.json", []shares.Share{share}); err != nil {
			t.Fatal(err)
		}
		if err := ts.shares.Load(); err != nil {
			t.Fatal(err)
		}
	}
	change(func(s *shares.Share) { s.Access = map[string]string{"berta": shares.ReadOnly} })
	if res, data := ts.do(berta, "POST", installPath("notes"), body); res.StatusCode != http.StatusForbidden || fake.created != 0 {
		t.Fatalf("read-only share: %d %s", res.StatusCode, data)
	}
	change(func(s *shares.Share) { s.Access["berta"], s.PerUser = shares.ReadWrite, true })
	if err := os.MkdirAll(filepath.Join(dir, "berta"), 0o700); err != nil {
		t.Fatal(err)
	}
	if res, data := ts.do(berta, "POST", installPath("notes"), body); res.StatusCode != http.StatusBadRequest || fake.created != 0 {
		t.Fatalf("share per account: %d %s", res.StatusCode, data)
	}
	change(func(s *shares.Share) { s.PerUser = false })
	if res, data := ts.do(berta, "POST", installPath("notes"), body); res.StatusCode != http.StatusAccepted || fake.created != 1 {
		t.Fatalf("own share: %d %s", res.StatusCode, data)
	}
}

// docker_list tells how an installation goes, without what Compose printed.
func TestDockerListShowsSetups(t *testing.T) {
	ts, fake := installServer(t, map[string]string{"notes": notesTemplate})
	ts.mcpOn()
	token := ts.mcpToken("alex", "mcp", "docker:read")
	if text, isErr, _ := ts.mcpCall(token, "docker_list", map[string]any{}); isErr || !strings.Contains(text, `"appSetups":[]`) {
		t.Fatal(text)
	}
	fake.status.Jobs = map[string]docker.Job{
		"a": {State: "running", Output: "geheime Ausgabe"}, "b": {State: "done", Output: "geheime Ausgabe"},
		"c": {State: "failed", Code: "timeout", Output: "geheime Ausgabe"},
	}
	text, isErr, _ := ts.mcpCall(token, "docker_list", map[string]any{})
	if isErr || strings.Contains(text, "geheime") ||
		!strings.Contains(text, `"appSetups":[{"app":"a","state":"running"},{"app":"b","state":"done"},{"app":"c","state":"failed","code":"timeout"}]`) {
		t.Fatal(text)
	}
}
