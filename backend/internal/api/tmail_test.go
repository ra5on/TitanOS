package api

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/cluster"
	"github.com/ra5on/TitanOS/backend/internal/tmail"
	"github.com/ra5on/TitanOS/backend/internal/tmail/tmailtest"
)

// newMailServer is a test server with T-Mail against mail servers in the
// process, set up with the owner alex.
func newMailServer(t *testing.T, configure ...func(*Options)) (*testServer, *tmailtest.Servers, *tmail.Manager) {
	t.Helper()
	srv := tmailtest.Start(t)
	volume := t.TempDir()
	var m *tmail.Manager
	ts := newTestServerWith(t, func(o *Options) {
		users := o.Users
		m = tmail.New(o.Store)
		m.Account = func(name string) (tmail.Account, bool) {
			u, ok := users.Get(name)
			return tmail.Account{Name: u.Name, Created: u.Created, Disabled: u.Disabled, Admin: u.Role.CanAdminister()}, ok
		}
		m.RootCAs = srv.Pool
		m.Targets = func(netip.AddrPort) error { return nil }
		m.Volume = func(bool) (*os.Root, func(), error) {
			root, err := os.OpenRoot(volume)
			if err != nil {
				return nil, nil, err
			}
			return root, func() { root.Close() }, nil
		}
		if err := m.Load(); err != nil {
			t.Fatal(err)
		}
		o.Mail = m
		for _, option := range configure {
			option(o)
		}
	})
	ts.setup()
	return ts, srv, m
}

func mailInput(srv *tmailtest.Servers, password string) map[string]any {
	ih, ip, _ := net.SplitHostPort(srv.IMAPAddr)
	sh, sp, _ := net.SplitHostPort(srv.SMTPAddr)
	iport, _ := strconv.Atoi(ip)
	sport, _ := strconv.Atoi(sp)
	return map[string]any{"name": "Privat", "email": tmailtest.User, "user": tmailtest.User, "password": password,
		"imap": map[string]any{"host": ih, "port": iport, "security": "tls"}, "smtp": map[string]any{"host": sh, "port": sport, "security": "tls"}}
}

// grantMail gives an account T-Mail as the owner alex.
func (ts *testServer) grantMail(name string) {
	ts.t.Helper()
	if res, body := ts.request("PUT", "/api/v1/users/"+name+"/mail", map[string]bool{"enabled": true}); res.StatusCode != 200 || !strings.Contains(string(body), `"enabled":true`) {
		ts.t.Fatalf("grant %s: %d %s", name, res.StatusCode, body)
	}
}

func (ts *testServer) addMailbox(client *http.Client, srv *tmailtest.Servers) string {
	ts.t.Helper()
	res, body := ts.do(client, "POST", "/api/v1/mail/accounts", mailInput(srv, tmailtest.Password))
	if res.StatusCode != http.StatusCreated {
		ts.t.Fatalf("add mailbox: %d %s", res.StatusCode, body)
	}
	var view tmail.MailboxView
	json.Unmarshal(body, &view)
	return view.ID
}

// mailRoutes are the paths of every T-Mail route, with values for their
// parameters.
func mailRoutes(ts *testServer) [][2]string {
	var out [][2]string
	for _, pattern := range ts.server.patterns {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok || !(strings.HasPrefix(path, "/api/v1/mail/") || strings.HasSuffix(path, "/{name}/mail")) {
			continue
		}
		path = strings.NewReplacer("{id}", "x", "{name}", "alex").Replace(path)
		out = append(out, [2]string{method, path})
	}
	return out
}

func TestMailRights(t *testing.T) {
	ts, srv, _ := newMailServer(t)
	routes := mailRoutes(ts)
	if len(routes) < 25 {
		t.Fatalf("only %d mail routes", len(routes))
	}
	// Off by default, also for the owner.
	if _, body := ts.request("GET", "/api/v1/mail/access", nil); !strings.Contains(string(body), `"enabled":false`) {
		t.Fatalf("access: %s", body)
	}
	for _, rt := range routes {
		if strings.HasSuffix(rt[1], "/access") || strings.HasPrefix(rt[1], "/api/v1/users/") {
			continue
		}
		if res, body := ts.request(rt[0], rt[1], map[string]any{}); res.StatusCode != http.StatusForbidden || errorCode(t, body) != "mail_disabled" {
			t.Errorf("%s %s without the grant: %d %s", rt[0], rt[1], res.StatusCode, body)
		}
	}
	ts.grantMail("alex")
	id := ts.addMailbox(ts.client, srv)

	// A normal account: no grant, then its own mailboxes only.
	bob := ts.guest("bob")
	if res, body := ts.do(bob, "GET", "/api/v1/mail/accounts", nil); res.StatusCode != http.StatusForbidden || errorCode(t, body) != "mail_disabled" {
		t.Fatalf("bob without grant: %d %s", res.StatusCode, body)
	}
	if res, _ := ts.do(bob, "PUT", "/api/v1/users/bob/mail", map[string]bool{"enabled": true}); res.StatusCode != http.StatusForbidden {
		t.Fatalf("bob granted himself: %d", res.StatusCode)
	}
	ts.grantMail("bob")
	if _, body := ts.do(bob, "GET", "/api/v1/mail/accounts", nil); string(bytes.TrimSpace(body)) != "[]" {
		t.Fatalf("bob sees: %s", body)
	}
	for _, path := range []string{"/folders", "/messages?folder=INBOX", "/message?folder=INBOX&uid=1", "/part?folder=INBOX&uid=1&part=1"} {
		if res, body := ts.do(bob, "GET", "/api/v1/mail/accounts/"+id+path, nil); res.StatusCode != http.StatusNotFound || errorCode(t, body) != "mail_not_found" {
			t.Errorf("bob on alex's mailbox %s: %d %s", path, res.StatusCode, body)
		}
	}
	if res, _ := ts.do(bob, "DELETE", "/api/v1/mail/accounts/"+id, nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("bob deleted alex's mailbox: %d", res.StatusCode)
	}
	// An administrator does not manage the owner's grant.
	if _, err := ts.users.Create("carol", testPassword, auth.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	carol := ts.newClient()
	ts.do(carol, "POST", "/api/v1/login", credentials{Name: "carol", Password: testPassword})
	if res, _ := ts.do(carol, "PUT", "/api/v1/users/alex/mail", map[string]bool{"enabled": false}); res.StatusCode != http.StatusForbidden {
		t.Fatalf("admin changed the owner's grant: %d", res.StatusCode)
	}

	// Never in-process (MCP, the agent, Home Assistant), never a token,
	// never through another node.
	owner, _ := ts.users.Get("alex")
	token := ts.mcpToken("alex", "mcp", "system:read", "system:write", "files:read", "files:write", "docker:read", "docker:write", "vms:read", "vms:write")
	for _, rt := range routes {
		code, body := ts.server.internalAs(context.Background(), owner, rt[0], rt[1], map[string]any{})
		if code != http.StatusForbidden || !strings.Contains(body, "browser_session_required") {
			t.Errorf("%s %s in-process: %d %s", rt[0], rt[1], code, body)
		}
		req, _ := http.NewRequest(rt[0], ts.url+rt[1], strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden && res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s with a token: %d", rt[0], rt[1], res.StatusCode)
		}
		creq := httptest.NewRequest(rt[0], rt[1], strings.NewReader("{}"))
		creq = creq.WithContext(cluster.WithIdentity(creq.Context(), cluster.Identity{Node: "n2", User: "alex"}))
		rec := httptest.NewRecorder()
		ts.server.ServeHTTP(rec, creq)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "cluster_local_only") {
			t.Errorf("%s %s through the cluster: %d %s", rt[0], rt[1], rec.Code, rec.Body)
		}
	}
	// Taking the grant shuts T-Mail.
	if res, _ := ts.request("PUT", "/api/v1/users/bob/mail", map[string]bool{"enabled": false}); res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	if res, _ := ts.do(bob, "GET", "/api/v1/mail/accounts", nil); res.StatusCode != http.StatusForbidden {
		t.Fatalf("after the grant was taken: %d", res.StatusCode)
	}
}

// No token and no MCP client reaches mail (docs/TMAIL.md): no route of
// Mail is in publicRoutes, no tool of the catalog names it, and no file
// that makes tools mentions its paths. Since 1.13 the KI-Agent has mail
// tools of its own (owner 18 Nov 2026, Q27): only agent_mail.go uses the
// manager of Mail, never its routes, and no file reads the addresses
// Mail learned.
// mailProgramName is the program's name since 1.13 ("Mail", before
// "T-Mail") as a word of its own, not inside "E-Mail" or "e-mail".
var mailProgramName = regexp.MustCompile(`(^|[^-A-Za-z])Mail\b`)

func TestMailIsNoToolAndNoPublicRoute(t *testing.T) {
	for _, r := range publicRoutes {
		if strings.HasPrefix(r.Path, "/mail") || strings.HasSuffix(r.Path, "/mail") || strings.Contains(strings.ToLower(r.Tool), "mail") {
			t.Errorf("public route %s %s", r.Method, r.Path)
		}
	}
	ts := newTestServer(t)
	ts.setup()
	for _, role := range []auth.Role{auth.RoleOwner, auth.RoleAdmin, auth.RoleUser} {
		for _, tool := range ts.server.catalogTools(auth.User{Name: "alex", Role: role}) {
			if strings.Contains(strings.ToLower(tool.Name), "mail") || strings.Contains(tool.Description, "/mail") || strings.Contains(tool.Description, "T-Mail") || mailProgramName.MatchString(tool.Description) {
				t.Errorf("tool %s", tool.Name)
			}
		}
	}
	files, _ := filepath.Glob("*.go")
	pattern := regexp.MustCompile(`/api/v1/mail|"/mail/|tmail\.`)
	for _, f := range files {
		if !regexp.MustCompile(`^(catalog|mcp|agent|public_routes|tool_env)`).MatchString(f) || strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if pattern.Match(data) && f != "agent_mail.go" {
			t.Errorf("%s mentions T-Mail", f)
		}
		if f == "agent_mail.go" && regexp.MustCompile(`/api/v1/mail|"/mail/|callRoute\(`).Match(data) {
			t.Errorf("%s goes through the routes of Mail", f)
		}
		// 1.11: the address book T-Mail learns from sent mail stays
		// T-Mail's – no tool reads .titanos/mail/<account>/contacts.json.
		if regexp.MustCompile(`contacts\.json|\.Learned\(|contacts/suggestions|from-suggestion|pimDataArea\(\)`).Match(data) {
			t.Errorf("%s reaches T-Mail's learned addresses", f)
		}
	}
	// The tools of calendar and contacts build their store access without
	// T-Mail (pimDataArea has a mail field for the web suggestions).
	data, err := os.ReadFile("agent_pim.go")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`opts\.Mail|mail:|suggest|tmail`).Match(data) {
		t.Error("agent_pim.go touches T-Mail")
	}
}

const testMailHTML = `From: "Bob" <bob@example.net>
To: alice@example.org
Subject: Bild
Message-ID: <api-1@example.net>
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="o"

--o
Content-Type: multipart/related; boundary="r"

--r
Content-Type: text/html; charset=utf-8

<p onclick="x()">Hallo</p><script>alert(1)</script><img src="cid:pic@x"><img src="https://t.example/p.gif">
--r
Content-Type: image/png
Content-Transfer-Encoding: base64
Content-ID: <pic@x>

iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==
--r--

--o
Content-Type: text/html; name="evil.html"
Content-Disposition: attachment; filename="evil.html"

<script>alert(document.cookie)</script>
--o--
`

func TestMailReadSendAndFiles(t *testing.T) {
	ts, srv, _ := newMailServer(t)
	dir := ts.withShare()
	ts.grantMail("alex")
	id := ts.addMailbox(ts.client, srv)
	base := "/api/v1/mail/accounts/" + id
	srv.Deliver("INBOX", testMailHTML)

	// The event stream of the open program.
	events := make(chan string, 16)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.url+"/api/v1/mail/events", nil)
	stream, err := ts.client.Do(req)
	if err != nil || stream.StatusCode != 200 || stream.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("events: %v %v", stream, err)
	}
	go func() {
		defer stream.Body.Close()
		sc := bufio.NewScanner(stream.Body)
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "event: ") {
				events <- strings.TrimPrefix(sc.Text(), "event: ")
			}
		}
	}()

	_, body := ts.request("GET", "/api/v1/mail/accounts", nil)
	if strings.Contains(string(body), tmailtest.Password) || !strings.Contains(string(body), `"passwordSet":true`) {
		t.Fatalf("accounts: %s", body)
	}
	res, body := ts.request("GET", base+"/folders", nil)
	if res.StatusCode != 200 || !strings.Contains(string(body), `"role":"sent"`) {
		t.Fatalf("folders: %d %s", res.StatusCode, body)
	}
	res, body = ts.request("GET", base+"/messages?folder=INBOX&limit=10", nil)
	if res.StatusCode != 200 || !strings.Contains(string(body), `"total":1`) || !strings.Contains(string(body), `"attachments":true`) {
		t.Fatalf("messages: %d %s", res.StatusCode, body)
	}
	res, body = ts.request("GET", base+"/message?folder=INBOX&uid=1", nil)
	var msg tmail.Message
	json.Unmarshal(body, &msg)
	if res.StatusCode != 200 || strings.Contains(msg.HTML, "<script") || strings.Contains(msg.HTML, "onclick") || !strings.Contains(msg.HTML, "data:image/png;base64") || !msg.ExternalImages {
		t.Fatalf("message: %d %s", res.StatusCode, body)
	}
	var evil string
	for _, a := range msg.Attachments {
		if a.Name == "evil.html" {
			evil = a.Part
		}
	}
	// Attachments only as downloads, never run by the browser.
	res, body = ts.request("GET", base+"/part?folder=INBOX&uid=1&part="+evil, nil)
	h := res.Header
	if res.StatusCode != 200 || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment;") || h.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.HasPrefix(h.Get("Content-Security-Policy"), "sandbox") || h.Get("Content-Type") != "application/octet-stream" || !strings.Contains(string(body), "alert(document.cookie)") {
		t.Fatalf("part: %d %v %s", res.StatusCode, h, body)
	}
	res, body = ts.request("GET", base+"/cid?folder=INBOX&uid=1&cid=pic@x", nil)
	h = res.Header
	if res.StatusCode != 200 || h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(h.Get("Content-Security-Policy"), "sandbox") || !bytes.HasPrefix(body, []byte("\x89PNG")) {
		t.Fatalf("cid: %d %v", res.StatusCode, h)
	}
	if res, body := ts.request("GET", base+"/part?folder=INBOX&uid=99&part=1", nil); res.StatusCode != 404 || errorCode(t, body) != "mail_not_found" || res.Header.Get("Content-Disposition") != "" {
		t.Fatalf("missing part: %d %v %s", res.StatusCode, res.Header, body)
	}

	// Flags reach the open program.
	if res, body := ts.request("POST", base+"/flags", map[string]any{"folder": "INBOX", "uids": []int{1}, "add": []string{"flagged"}}); res.StatusCode != 204 {
		t.Fatalf("flags: %d %s", res.StatusCode, body)
	}
	select {
	case ev := <-events:
		if ev != "flags" {
			t.Fatalf("event %q", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no flags event")
	}

	// Saving an attachment into the files of the NAS, with the account's
	// rights; never over a file that is there.
	save := map[string]any{"folder": "INBOX", "uid": 1, "part": evil, "root": "share/Docs", "path": "evil.html"}
	if res, body := ts.request("POST", base+"/part/save", save); res.StatusCode != 200 {
		t.Fatalf("save: %d %s", res.StatusCode, body)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "evil.html")); err != nil || !strings.Contains(string(data), "alert") {
		t.Fatalf("saved: %q %v", data, err)
	}
	if res, _ := ts.request("POST", base+"/part/save", save); res.StatusCode < 400 {
		t.Fatalf("saved over a file: %d", res.StatusCode)
	}
	bob := ts.guest("bob")
	ts.grantMail("bob")
	bobID := ts.addMailbox(bob, srv)
	srv.Deliver("INBOX", testMailHTML)
	if res, body := ts.do(bob, "POST", "/api/v1/mail/accounts/"+bobID+"/part/save", map[string]any{"folder": "INBOX", "uid": 1, "part": evil, "root": "share/Docs", "path": "bob.html"}); res.StatusCode != 404 || errorCode(t, body) != "file_not_found" {
		t.Fatalf("bob saved into a share he has no right to: %d %s", res.StatusCode, body)
	}

	// Sending with an upload and a file of the NAS.
	if err := os.WriteFile(filepath.Join(dir, "plan.txt"), []byte("Der Plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	send := func(client *http.Client, mailbox string, nas string) (*http.Response, []byte) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		meta, _ := json.Marshal(map[string]any{"to": []any{"Bob <bob@example.net>", map[string]string{"name": "Carol", "addr": "carol@example.net"}}, "subject": "Mit Anhang", "text": "Siehe Anhang."})
		mw.WriteField("meta", string(meta))
		fw, _ := mw.CreateFormFile("file", "notiz.txt")
		fw.Write([]byte("hochgeladen"))
		mw.WriteField("nasFiles", nas)
		mw.Close()
		req, _ := http.NewRequest("POST", ts.url+"/api/v1/mail/accounts/"+mailbox+"/send", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out bytes.Buffer
		out.ReadFrom(res.Body)
		return res, out.Bytes()
	}
	res, body = send(ts.client, id, `[{"root":"share/Docs","path":"plan.txt"}]`)
	if res.StatusCode != 200 || !strings.Contains(string(body), `"sentCopy":true`) {
		t.Fatalf("send: %d %s", res.StatusCode, body)
	}
	sent := srv.Sent()
	if len(sent) != 1 || !strings.Contains(string(sent[0].Data), "notiz.txt") || !strings.Contains(string(sent[0].Data), "plan.txt") || strings.Join(sent[0].To, ",") != "bob@example.net,carol@example.net" {
		t.Fatalf("sent: %+v", sent)
	}
	if srv.Count("Sent") != 1 {
		t.Fatalf("copy in Sent: %d", srv.Count("Sent"))
	}
	if _, body := ts.request("GET", "/api/v1/mail/contacts?q=car", nil); !strings.Contains(string(body), "carol@example.net") {
		t.Fatalf("contacts: %s", body)
	}
	// Bob may not attach a file of a share he has no right to.
	if res, body := send(bob, bobID, `[{"root":"share/Docs","path":"plan.txt"}]`); res.StatusCode != 404 || errorCode(t, body) != "file_not_found" {
		t.Fatalf("bob attached alex's file: %d %s", res.StatusCode, body)
	}
	if len(srv.Sent()) != 1 {
		t.Fatal("bob's mail went out")
	}
	// A draft.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("meta", `{"to":["bob@example.net"],"subject":"Entwurf","text":"halb fertig"}`)
	mw.Close()
	dreq, _ := http.NewRequest("POST", ts.url+base+"/draft", &buf)
	dreq.Header.Set("Content-Type", mw.FormDataContentType())
	dres, err := ts.client.Do(dreq)
	if err != nil {
		t.Fatal(err)
	}
	dbody := new(bytes.Buffer)
	dbody.ReadFrom(dres.Body)
	dres.Body.Close()
	if dres.StatusCode != 200 || !regexp.MustCompile(`"uid":[1-9]`).Match(dbody.Bytes()) || srv.Count("Drafts") != 1 {
		t.Fatalf("draft: %d %s", dres.StatusCode, dbody)
	}
}

// Deleting an account takes T-Mail along, here and from another node; a
// new account of the same name inherits nothing.
func TestDeleteAccountTakesMail(t *testing.T) {
	ts, srv, m := newMailServer(t)
	bob := ts.guest("bob")
	ts.grantMail("bob")
	ts.addMailbox(bob, srv)
	file := filepath.Join(ts.store.Dir(), "tmail", "bob.json")
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	if res, _ := ts.request("DELETE", "/api/v1/users/bob", nil); res.StatusCode != http.StatusNoContent {
		t.Fatal(res.StatusCode)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("settings left: %v", err)
	}
	access, _ := os.ReadFile(filepath.Join(ts.store.Dir(), "tmail", "access.json"))
	if strings.Contains(string(access), "bob") {
		t.Fatalf("grant left: %s", access)
	}
	bob = ts.guest("bob")
	if _, body := ts.do(bob, "GET", "/api/v1/mail/access", nil); !strings.Contains(string(body), `"enabled":false`) {
		t.Fatalf("new bob: %s", body)
	}
	// Deleted by another node of the cluster.
	ts.grantMail("bob")
	ts.addMailbox(bob, srv)
	before, _ := ts.users.Get("bob")
	if _, _, err := ts.users.Forget("bob"); err != nil {
		t.Fatal(err)
	}
	ts.server.clusterArea().clusterApplied(before, true, auth.User{}, true)
	if _, err := os.Stat(file); !os.IsNotExist(err) || m.Granted("bob") {
		t.Fatalf("after the cluster deleted bob: %v", err)
	}
}

// Mail passwords never leave the NAS: not in the diagnostic bundle, not in
// the account the cluster passes on.
func TestMailPasswordsStayOnTheNAS(t *testing.T) {
	ts, srv, _ := newMailServer(t)
	ts.grantMail("alex")
	ts.addMailbox(ts.client, srv)
	data, _ := os.ReadFile(filepath.Join(ts.store.Dir(), "tmail", "alex.json"))
	var stored struct {
		Accounts []struct{ Password string } `json:"accounts"`
	}
	json.Unmarshal(data, &stored)
	sealed := stored.Accounts[0].Password
	if sealed == "" || strings.Contains(string(data), tmailtest.Password) {
		t.Fatalf("stored: %s", data)
	}
	// The cluster passes on the account record (auth.User), nothing of
	// T-Mail.
	user, _ := ts.users.Get("alex")
	record, _ := json.Marshal(user)
	for _, secret := range []string{tmailtest.Password, sealed, "tmail"} {
		if strings.Contains(string(record), secret) {
			t.Errorf("account record carries %q", secret)
		}
	}
	// The diagnostic bundle.
	res, body := ts.request("GET", "/api/v1/diagnostics/bundle", nil)
	if res.StatusCode != 200 {
		t.Fatalf("bundle: %d", res.StatusCode)
	}
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range archive.File {
		if strings.Contains(f.Name, "tmail") {
			t.Errorf("bundle has %s", f.Name)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, _ := io.ReadAll(r)
		r.Close()
		for _, secret := range []string{tmailtest.Password, sealed} {
			if bytes.Contains(content, []byte(secret)) {
				t.Errorf("%s carries the mail password", f.Name)
			}
		}
	}
}

func TestMailProviders(t *testing.T) {
	ts, _, _ := newMailServer(t)
	ts.grantMail("alex")
	_, body := ts.request("GET", "/api/v1/mail/providers?email=max@gmx.de", nil)
	var gmx map[string]any
	json.Unmarshal(body, &gmx)
	if gmx["known"] != true || gmx["id"] != "gmx" || gmx["appPassword"] != false || gmx["imap"].(map[string]any)["host"] != "imap.gmx.net" {
		t.Fatalf("gmx: %s", body)
	}
	_, body = ts.request("GET", "/api/v1/mail/providers?email=max@hotmail.com", nil)
	if !strings.Contains(string(body), `"supported":false`) || !strings.Contains(string(body), `"hint":"oauth_only"`) {
		t.Fatalf("hotmail: %s", body)
	}
	_, body = ts.request("GET", "/api/v1/mail/providers?email=me@own.example", nil)
	if !strings.Contains(string(body), `"known":false`) {
		t.Fatalf("unknown: %s", body)
	}
	if _, body = ts.request("GET", "/api/v1/mail/providers", nil); strings.Count(string(body), `"id":`) < 9 {
		t.Fatalf("list: %s", body)
	}
}

// Accounts of the role user only reach mail servers on the internet; the
// check of the settings is limited per account.
func TestMailUserConfinedAndCheckLimit(t *testing.T) {
	ts, srv, _ := newMailServer(t)
	bob := ts.guest("bob")
	ts.grantMail("bob")
	id := ts.addMailbox(bob, srv)
	res, body := ts.do(bob, "GET", "/api/v1/mail/accounts/"+id+"/folders", nil)
	if res.StatusCode != http.StatusBadRequest || errorCode(t, body) != "mail_host_forbidden" || !strings.Contains(string(body), "role user") {
		t.Fatalf("user to the home network: %d %s", res.StatusCode, body)
	}
	res, body = ts.do(bob, "POST", "/api/v1/mail/accounts/test", mailInput(srv, tmailtest.Password))
	if res.StatusCode != 200 || strings.Count(string(body), `"code":"mail_host_forbidden"`) != 2 {
		t.Fatalf("check: %d %s", res.StatusCode, body)
	}
	if srv.IMAPConns.Load() != 0 {
		t.Fatal("bob reached the server")
	}
	for i := 1; i < tmail.CheckLimit; i++ {
		ts.do(bob, "POST", "/api/v1/mail/accounts/test", mailInput(srv, tmailtest.Password))
	}
	res, body = ts.do(bob, "POST", "/api/v1/mail/accounts/test", mailInput(srv, tmailtest.Password))
	if res.StatusCode != http.StatusTooManyRequests || errorCode(t, body) != "mail_rate_limited" || res.Header.Get("Retry-After") == "" {
		t.Fatalf("check %d: %d %s", tmail.CheckLimit+1, res.StatusCode, body)
	}
	// The owner keeps reaching the server in the home network.
	ts.grantMail("alex")
	res, body = ts.request("POST", "/api/v1/mail/accounts/test", mailInput(srv, tmailtest.Password))
	if res.StatusCode != 200 || strings.Count(string(body), `"ok":true`) != 2 {
		t.Fatalf("owner: %d %s", res.StatusCode, body)
	}
}

// Security review of 1.05: for an account of the role user no answer
// tells why a connection failed (refused, no answer, no TLS, server text).
func TestMailVagueErrorsForUsers(t *testing.T) {
	ts, _, _ := newMailServer(t)
	ts.guest("bob")
	area := ts.server.tmailArea()
	for _, c := range []struct {
		user string
		err  error
		code string
	}{
		{"bob", tmail.ErrTLS, "mail_unreachable"}, {"bob", tmail.ErrTimeout, "mail_unreachable"},
		{"bob", fmt.Errorf("%w: 554 relay denied for 10.0.0.5", tmail.ErrSendFailed), "mail_send_failed"},
		{"bob", errors.Join(tmail.ErrSMTPUnconfirmed, fmt.Errorf("%w: lost 10.0.0.5", tmail.ErrSendFailed)), "mail_send_unconfirmed"},
		{"alex", tmail.ErrTLS, "mail_tls"}, {"alex", tmail.ErrTimeout, "mail_timeout"},
	} {
		user, _ := ts.users.Get(c.user)
		req := httptest.NewRequest("GET", "/api/v1/mail/accounts", nil)
		req = req.WithContext(context.WithValue(req.Context(), contextKey{}, user))
		rec := httptest.NewRecorder()
		area.mailError(rec, req, c.err)
		if code := errorCode(t, rec.Body.Bytes()); code != c.code {
			t.Errorf("%s %v: %s", c.user, c.err, code)
		}
		if c.user == "bob" && strings.Contains(rec.Body.String(), "10.0.0.5") {
			t.Errorf("server text for a user: %s", rec.Body)
		}
	}
}

// mailPost posts a mail (what: "send" or "draft") with an optional upload.
func (ts *testServer) mailPost(client *http.Client, mailbox, what, meta, upload string) (int, []byte) {
	ts.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("meta", meta)
	if upload != "" {
		fw, _ := mw.CreateFormFile("file", upload)
		fw.Write([]byte("Inhalt von " + upload))
	}
	mw.Close()
	req, _ := http.NewRequest("POST", ts.url+"/api/v1/mail/accounts/"+mailbox+"/"+what, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := client.Do(req)
	if err != nil {
		ts.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, body
}

// The connection breaks after the mail went out: the answer says that it
// may be sent, not that it was refused.
func TestMailSendUnconfirmed(t *testing.T) {
	ts, srv, _ := newMailServer(t)
	ts.grantMail("alex")
	id := ts.addMailbox(ts.client, srv)
	meta := `{"to":["bob@example.net"],"subject":"Angebot","text":"x"}`
	srv.RejectData.Store(true)
	if status, body := ts.mailPost(ts.client, id, "send", meta, ""); status != 502 || errorCode(t, body) != "mail_send_failed" || !strings.Contains(string(body), "fixture rejected") {
		t.Fatalf("refused: %d %s", status, body)
	}
	srv.RejectData.Store(false)
	srv.LoseDataReply.Store(true)
	status, body := ts.mailPost(ts.client, id, "send", meta, "")
	if status != 502 || errorCode(t, body) != "mail_send_unconfirmed" || !strings.Contains(string(body), "may have been sent") {
		t.Fatalf("answer lost: %d %s", status, body)
	}
	if len(srv.Sent()) != 1 {
		t.Fatalf("sent: %d", len(srv.Sent()))
	}
}

// senderChange is an account with two mailboxes on two servers, whose UIDs
// collide: each has a mail with the same Message-ID and an attachment of
// its own in the INBOX (UID 1), and b holds a draft (UID 1) of its own.
type senderChange struct {
	*testServer
	a, b       *tmailtest.Servers
	boxA, boxB string
}

func newSenderChange(t *testing.T) senderChange {
	t.Helper()
	ts, a, _ := newMailServer(t)
	b := tmailtest.Start(t)
	a.Pool.AddCert(b.Leaf)
	ts.grantMail("alex")
	mail := func(file string) string {
		return "From: bob@example.net\nMessage-ID: <frage@example.net>\nSubject: Frage\nMIME-Version: 1.0\nContent-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: text/plain\n\nx\n" +
			"--b\nContent-Type: text/plain\nContent-Disposition: attachment; filename=" + file + "\n\nInhalt\n--b--\n"
	}
	a.Deliver("INBOX", mail("plan.txt"))
	b.Deliver("INBOX", mail("geheim.txt"))
	b.Deliver("Drafts", "Subject: Anderer Entwurf\nMIME-Version: 1.0\nContent-Type: text/plain\n\nbleibt\n")
	return senderChange{ts, a, b, ts.addMailbox(ts.client, a), ts.addMailbox(ts.client, b)}
}

// draftInA saves a draft with an upload in a; its UID is the one b's own
// draft has.
func (c senderChange) draftInA() {
	c.t.Helper()
	status, body := c.mailPost(c.client, c.boxA, "draft", `{"subject":"E","text":"eins"}`, "anlage.txt")
	if status != 200 || !strings.Contains(string(body), `"uid":1,`) && !strings.Contains(string(body), `"uid":1}`) {
		c.t.Fatalf("draft in a: %d %s", status, body)
	}
}

// flags are the flags of the mail in the INBOX of a mailbox.
func (c senderChange) flags(box string) tmail.Flags {
	c.t.Helper()
	_, body := c.request("GET", "/api/v1/mail/accounts/"+box+"/messages?folder=INBOX", nil)
	var page tmail.Page
	if err := json.Unmarshal(body, &page); err != nil || len(page.Messages) != 1 {
		c.t.Fatalf("INBOX of %s: %v %s", box, err, body)
	}
	return page.Messages[0].Flags
}

// ownDraftOfB fails when b's own draft is gone.
func (c senderChange) ownDraftOfB() {
	c.t.Helper()
	if _, body := c.request("GET", "/api/v1/mail/accounts/"+c.boxB+"/message?folder=Drafts&uid=1", nil); !strings.Contains(string(body), "Anderer Entwurf") {
		c.t.Errorf("b's own draft is gone: %s", body)
	}
}

// The person changes the sender while writing: the draft, the mail
// answered or forwarded and their attachments stay those of the mailbox
// they lie in, never the ones with the same UID in the new one.
func TestMailSenderChanged(t *testing.T) {
	t.Run("draft moves", func(t *testing.T) {
		c := newSenderChange(t)
		c.draftInA()
		status, body := c.mailPost(c.client, c.boxB, "draft", `{"subject":"E","text":"zwei","oldDraft":{"account":"`+c.boxA+`","uid":1},"attachFrom":{}}`, "")
		if status != 200 || !strings.Contains(string(body), "anlage.txt") {
			t.Errorf("draft in b: %d %s", status, body)
		}
		if a, b := c.a.Count("Drafts"), c.b.Count("Drafts"); a != 0 || b != 2 {
			t.Errorf("drafts: a %d, b %d", a, b)
		}
		c.ownDraftOfB()
	})
	t.Run("send", func(t *testing.T) {
		c := newSenderChange(t)
		c.draftInA()
		meta := `{"to":["bob@example.net"],"subject":"E","text":"zwei","inReplyTo":"<frage@example.net>","oldDraft":{"account":"` + c.boxA + `","uid":1},` +
			`"attachFrom":{"parts":["*"]},"answers":{"account":"` + c.boxA + `","folder":"INBOX","uid":1}}`
		// Refused: the draft stays where it is.
		c.b.RejectData.Store(true)
		if status, body := c.mailPost(c.client, c.boxB, "send", meta, ""); status != 502 || c.a.Count("Drafts") != 1 || c.flags(c.boxA).Answered {
			t.Errorf("refused: %d %s, drafts in a %d", status, body, c.a.Count("Drafts"))
		}
		c.b.RejectData.Store(false)
		if status, body := c.mailPost(c.client, c.boxB, "send", meta, ""); status != 200 {
			t.Fatalf("send: %d %s", status, body)
		}
		if sent := c.b.Sent(); len(sent) != 1 || !strings.Contains(string(sent[0].Data), "anlage.txt") || len(c.a.Sent()) != 0 {
			t.Errorf("sent: %d from b, %d from a", len(sent), len(c.a.Sent()))
		}
		if a, b := c.a.Count("Drafts"), c.b.Count("Drafts"); a != 0 || b != 1 {
			t.Errorf("drafts: a %d, b %d", a, b)
		}
		if !c.flags(c.boxA).Answered || c.flags(c.boxB).Answered {
			t.Errorf("answered: a %v, b %v", c.flags(c.boxA).Answered, c.flags(c.boxB).Answered)
		}
		c.ownDraftOfB()
	})
	t.Run("forward", func(t *testing.T) {
		c := newSenderChange(t)
		status, body := c.mailPost(c.client, c.boxB, "send", `{"to":["bob@example.net"],"subject":"Fwd","text":"x",`+
			`"attachFrom":{"account":"`+c.boxA+`","folder":"INBOX","uid":1,"parts":["*"]},"forwards":{"account":"`+c.boxA+`","folder":"INBOX","uid":1}}`, "")
		if status != 200 {
			t.Fatalf("send: %d %s", status, body)
		}
		if data := string(c.b.Sent()[0].Data); !strings.Contains(data, "plan.txt") || strings.Contains(data, "geheim.txt") {
			t.Errorf("another mail's attachment went out:\n%s", data)
		}
		if !c.flags(c.boxA).Forwarded || c.flags(c.boxB).Forwarded {
			t.Errorf("forwarded: a %v, b %v", c.flags(c.boxA).Forwarded, c.flags(c.boxB).Forwarded)
		}
	})
	t.Run("mailbox of another account", func(t *testing.T) {
		c := newSenderChange(t)
		c.draftInA()
		bob := c.guest("bob")
		c.grantMail("bob")
		boxBob := c.addMailbox(bob, c.b)
		for _, ref := range []string{`"oldDraft":{"account":"%s","uid":1}`, `"attachFrom":{"account":"%s","folder":"INBOX","uid":1,"parts":["*"]}`,
			`"answers":{"account":"%s","folder":"INBOX","uid":1}`, `"forwards":{"account":"%s","folder":"INBOX","uid":1}`} {
			meta := `{"to":["bob@example.net"],"subject":"E","text":"x",` + fmt.Sprintf(ref, c.boxA) + `}`
			for _, what := range []string{"send", "draft"} {
				if status, body := c.mailPost(bob, boxBob, what, meta, ""); status != 404 || errorCode(t, body) != "mail_not_found" {
					t.Errorf("%s with %s: %d %s", what, ref, status, body)
				}
			}
		}
		if len(c.b.Sent()) != 0 || c.a.Count("Drafts") != 1 || c.b.Count("Drafts") != 1 || c.flags(c.boxA).Answered {
			t.Errorf("sent %d, drafts a %d, b %d", len(c.b.Sent()), c.a.Count("Drafts"), c.b.Count("Drafts"))
		}
	})
}

// Interface: the question before deleting an account counts its mailboxes.
func TestMailAccountsInAccountData(t *testing.T) {
	ts, srv, _ := newMailServer(t)
	bob := ts.guest("bob")
	ts.grantMail("bob")
	ts.addMailbox(bob, srv)
	ts.addMailbox(bob, srv)
	_, body := ts.request("GET", "/api/v1/users/bob/account-data", nil)
	if !strings.Contains(string(body), `"mailAccounts":2`) {
		t.Fatalf("account-data: %s", body)
	}
}

// Interface: a later save of a draft takes the attachments of the draft it
// replaces along without the files sent again.
func TestMailDraftKeepsItsAttachments(t *testing.T) {
	ts, srv, _ := newMailServer(t)
	ts.grantMail("alex")
	id := ts.addMailbox(ts.client, srv)
	post := func(meta string, file bool) map[string]any {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		mw.WriteField("meta", meta)
		if file {
			fw, _ := mw.CreateFormFile("file", "plan.txt")
			fw.Write([]byte("Der Plan"))
		}
		mw.Close()
		req, _ := http.NewRequest("POST", ts.url+"/api/v1/mail/accounts/"+id+"/draft", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		res, err := ts.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		json.NewDecoder(res.Body).Decode(&out)
		if res.StatusCode != 200 {
			t.Fatalf("draft: %d %v", res.StatusCode, out)
		}
		return out
	}
	first := post(`{"subject":"E","text":"eins"}`, true)
	if list, _ := first["attachments"].([]any); len(list) != 1 {
		t.Fatalf("first: %v", first)
	}
	uid := int(first["uid"].(float64))
	second := post(fmt.Sprintf(`{"subject":"E","text":"zwei","draftUid":%d,"attachFrom":{}}`, uid), false)
	list, _ := second["attachments"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["name"] != "plan.txt" || srv.Count("Drafts") != 1 {
		t.Fatalf("second: %v, drafts %d", second, srv.Count("Drafts"))
	}
}

// Security review N1: the limit of 100 parts counts after "*" is unfolded.
func TestMailAttachFromPartsCountedAfterUnfolding(t *testing.T) {
	ts, srv, _ := newMailServer(t)
	ts.grantMail("alex")
	id := ts.addMailbox(ts.client, srv)
	var b strings.Builder
	b.WriteString("From: bob@example.net\nSubject: viele\nMIME-Version: 1.0\nContent-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: text/plain\n\nx\n")
	for i := range 101 {
		fmt.Fprintf(&b, "--b\nContent-Type: application/octet-stream\nContent-Disposition: attachment; filename=f%d.bin\n\nx\n", i)
	}
	b.WriteString("--b--\n")
	srv.Deliver("INBOX", b.String())
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("meta", `{"subject":"Fw","text":"x","attachFrom":{"folder":"INBOX","uid":1,"parts":["*"]}}`)
	mw.Close()
	req, _ := http.NewRequest("POST", ts.url+"/api/v1/mail/accounts/"+id+"/draft", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := ts.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := new(bytes.Buffer)
	body.ReadFrom(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest || errorCode(t, body.Bytes()) != "mail_invalid" {
		t.Fatalf("101 parts by *: %d %s", res.StatusCode, body)
	}
}

// 1.06: a browser that stops reading a download lets go of the mailbox's
// connection after the write limit; until 1.05 titand wrote into it until
// TCP gave up, and every other request to that mailbox waited.
func TestMailStalledDownloadLetsGo(t *testing.T) {
	ts, srv, _ := newMailServer(t)
	ts.grantMail("alex")
	id := ts.addMailbox(ts.client, srv)
	base := "/api/v1/mail/accounts/" + id
	var mail strings.Builder
	mail.WriteString("From: bob@example.net\r\nTo: alice@example.org\r\nSubject: Groß\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nAnbei.\r\n" +
		"--b\r\nContent-Type: application/octet-stream; name=big.bin\r\nContent-Disposition: attachment; filename=big.bin\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n")
	line := strings.Repeat("QUFB", 19) + "\r\n" // 57 bytes a line
	for range (48 << 20) / 57 {                 // 48 MiB, beyond every socket buffer
		mail.WriteString(line)
	}
	mail.WriteString("--b--\r\n")
	srv.Deliver("INBOX", mail.String())
	partWriteLimit["part"] = time.Second
	t.Cleanup(func() { partWriteLimit["part"] = tmail.PartTimeout })

	// A browser that takes the head and then stops reading.
	stalled, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, _ := http.NewRequestWithContext(stalled, "GET", ts.url+base+"/part?folder=INBOX&uid=1&part=2", nil)
	res, err := ts.client.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("download: %v %v", res, err)
	}
	defer res.Body.Close()
	// The same mailbox answers again once the write limit has passed.
	ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	start := time.Now()
	req, _ = http.NewRequestWithContext(ctx, "GET", ts.url+base+"/folders", nil)
	folders, err := ts.client.Do(req)
	if err != nil {
		t.Fatalf("the mailbox did not answer while the download stalls: %v after %v", err, time.Since(start))
	}
	folders.Body.Close()
	if folders.StatusCode != 200 {
		t.Fatalf("folders: %d", folders.StatusCode)
	}
}

// TestMailShowsInTheMenuWithTheGrant: the program T-Mail appears only when
// /services/state says "mail" – up to 1.07 it never did, so the menu never
// showed T-Mail even with the grant.
func TestMailShowsInTheMenuWithTheGrant(t *testing.T) {
	ts, _, _ := newMailServer(t)
	state := func() map[string]bool {
		t.Helper()
		_, body := ts.request("GET", "/api/v1/services/state", nil)
		var out map[string]bool
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("state: %v %s", err, body)
		}
		return out
	}
	if on, ok := state()["mail"]; !ok || on {
		t.Fatalf("without the grant: mail=%v present=%v", on, ok)
	}
	ts.grantMail("alex")
	if !state()["mail"] {
		t.Fatal("with the grant: mail is not on")
	}
	ts.request("PUT", "/api/v1/users/alex/mail", map[string]bool{"enabled": false})
	if state()["mail"] {
		t.Fatal("after taking the grant back: mail is still on")
	}
}

// 1.12: the preview of an HTML mail is text without markup; the search
// over all folders and the archive through the API; days and empty
// searches are refused; another account's mailbox is not found.
func TestMailSearchArchiveAndPreview(t *testing.T) {
	ts, srv, _ := newMailServer(t)
	ts.grantMail("alex")
	id := ts.addMailbox(ts.client, srv)
	base := "/api/v1/mail/accounts/" + id
	srv.Deliver("INBOX", testMailHTML)
	srv.Deliver("Archiv", "From: bob@example.net\nSubject: Bild alt\nMessage-ID: <api-2@example.net>\n\n<b>kein HTML</b>\n")
	res, body := ts.request("GET", base+"/messages?folder=INBOX", nil)
	var page tmail.Page
	if res.StatusCode != 200 || json.Unmarshal(body, &page) != nil || len(page.Messages) != 1 {
		t.Fatalf("messages: %d %s", res.StatusCode, body)
	}
	if p := page.Messages[0].Preview; p == "" || strings.ContainsAny(p, "<>") || strings.Contains(p, "alert") {
		t.Fatalf("preview: %q", p)
	}
	res, body = ts.request("GET", base+"/search?q=bild", nil)
	var found tmail.SearchResult
	if res.StatusCode != 200 || json.Unmarshal(body, &found) != nil || len(found.Messages) != 2 || found.Total != 2 {
		t.Fatalf("search: %d %s", res.StatusCode, body)
	}
	folders := map[string]bool{}
	for _, h := range found.Messages {
		folders[h.Folder] = true
	}
	if !folders["INBOX"] || !folders["Archiv"] {
		t.Fatalf("folders of the hits: %v", folders)
	}
	for _, bad := range []string{"", "?q=bild&since=17.11.2026", "?since=2026-11-20&until=2026-11-01", "?q=" + strings.Repeat("a", 300)} {
		if res, body := ts.request("GET", base+"/search"+bad, nil); res.StatusCode != 400 || errorCode(t, body) != "mail_invalid" {
			t.Errorf("search %q: %d %s", bad, res.StatusCode, body)
		}
	}
	if res, body := ts.request("GET", base+"/messages?folder=INBOX&until=morgen", nil); res.StatusCode != 400 || errorCode(t, body) != "mail_invalid" {
		t.Errorf("messages with a bad day: %d %s", res.StatusCode, body)
	}
	res, body = ts.request("POST", base+"/archive", map[string]any{"folder": "INBOX", "uids": []int{1}})
	if res.StatusCode != 200 || !strings.Contains(string(body), `"to":"Archiv"`) || srv.Count("Archiv") != 2 {
		t.Fatalf("archive: %d %s", res.StatusCode, body)
	}
	// Bea has T-Mail but not alex's mailbox.
	ts.guest("bea")
	ts.grantMail("bea")
	bea := ts.newClient()
	ts.do(bea, "POST", "/api/v1/login", credentials{Name: "bea", Password: testPassword})
	for _, rt := range [][2]string{{"GET", base + "/search?q=bild"}, {"POST", base + "/archive"}} {
		var payload any
		if rt[0] == "POST" {
			payload = map[string]any{"folder": "Archiv", "uids": []int{1}}
		}
		if res, body := ts.do(bea, rt[0], rt[1], payload); res.StatusCode != 404 || errorCode(t, body) != "mail_not_found" {
			t.Errorf("bea %s %s: %d %s", rt[0], rt[1], res.StatusCode, body)
		}
	}
}
