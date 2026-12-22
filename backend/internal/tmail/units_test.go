package tmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
)

// nested builds a structure n levels deep.
func nested(n int) imap.BodyStructure {
	var bs imap.BodyStructure = &imap.BodyStructureSinglePart{Type: "text", Subtype: "plain", Encoding: "7bit", Size: 10}
	for range n {
		bs = &imap.BodyStructureMultiPart{Subtype: "mixed", Children: []imap.BodyStructure{bs}}
	}
	return bs
}

func TestMIMELimits(t *testing.T) {
	if p := walkStructure(nested(MaxDepth - 1)); p.truncated || p.text == nil {
		t.Fatalf("depth %d: %+v", MaxDepth-1, p)
	}
	if p := walkStructure(nested(100)); !p.truncated || p.text != nil {
		t.Fatalf("depth 100: %+v", p)
	}
	wide := &imap.BodyStructureMultiPart{Subtype: "mixed"}
	for i := range 5000 {
		wide.Children = append(wide.Children, &imap.BodyStructureSinglePart{Type: "application", Subtype: "octet-stream", Encoding: "base64", Size: 4,
			Extended: &imap.BodyStructureSinglePartExt{Disposition: &imap.BodyStructureDisposition{Value: "attachment", Params: map[string]string{"filename": fmt.Sprint(i)}}}})
	}
	p := walkStructure(wide)
	if !p.truncated || len(p.attachments) >= MaxParts || p.parts > MaxParts {
		t.Fatalf("5000 parts: truncated %v, %d attachments", p.truncated, len(p.attachments))
	}
	// A text larger than the limit is cut, never read whole.
	long := strings.Repeat("ä", MaxText)
	text, cut := decodeText(partInfo{encoding: "8bit", params: map[string]string{"charset": "utf-8"}}, []byte(long), false, MaxText)
	if !cut || len(text) > MaxText || !strings.HasPrefix(long, text) {
		t.Fatalf("long text: cut %v, %d bytes", cut, len(text))
	}
	if got := encodedLimit(partInfo{encoding: "base64"}, MaxText); got < MaxText*4/3 || got > MaxText*2 {
		t.Fatalf("encoded limit %d", got)
	}
	// Names of attachments cannot carry paths or control characters.
	for in, want := range map[string]string{"../../etc/passwd": "passwd", "a\x00b\r\n.pdf": "a_b__.pdf", "": "attachment", `C:\x\y.doc`: "y.doc"} {
		if got := safeFileName(in); got != want {
			t.Errorf("safeFileName(%q) = %q, want %q", in, got, want)
		}
	}
	if _, ok := parsePart("1.2.3"); !ok {
		t.Error("1.2.3")
	}
	for _, bad := range []string{"", "0", "1..2", "1.2.", "HEADER", "1.MIME", "1.2.3.4.5.6.7.8.9.10.11"} {
		if _, ok := parsePart(bad); ok {
			t.Errorf("part %q accepted", bad)
		}
	}
}

// A hostile mail through the whole way: deep nesting and many parts are
// cut off, the head and the list still come.
func TestHostileMailIsShownWithinLimits(t *testing.T) {
	e := newEnv(t)
	id := e.addMailbox()
	var b strings.Builder
	b.WriteString("From: x@example.net\nSubject: deep\nMIME-Version: 1.0\nContent-Type: multipart/mixed; boundary=b0\n\n")
	for i := range 30 {
		fmt.Fprintf(&b, "--b%d\nContent-Type: multipart/mixed; boundary=b%d\n\n", i, i+1)
	}
	b.WriteString("--b30\nContent-Type: text/plain\n\ntief\n--b30--\n")
	for i := 29; i >= 0; i-- {
		fmt.Fprintf(&b, "--b%d--\n", i)
	}
	e.deliver("INBOX", b.String())
	b.Reset()
	b.WriteString("From: x@example.net\nSubject: wide\nMIME-Version: 1.0\nContent-Type: multipart/mixed; boundary=w\n\n--w\nContent-Type: text/plain\n\nbreit\n")
	for i := range 400 {
		fmt.Fprintf(&b, "--w\nContent-Type: application/octet-stream\nContent-Disposition: attachment; filename=f%d.bin\n\nx\n", i)
	}
	b.WriteString("--w--\n")
	e.deliver("INBOX", b.String())
	deep, err := e.m.Read(t.Context(), "alex", id, "INBOX", 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if !deep.Truncated || deep.Text != "" || deep.Subject != "deep" {
		t.Fatalf("deep: truncated %v, text %q", deep.Truncated, deep.Text)
	}
	wide, err := e.m.Read(t.Context(), "alex", id, "INBOX", 2, false)
	if err != nil {
		t.Fatal(err)
	}
	if !wide.Truncated || len(wide.Attachments) >= MaxParts || !strings.Contains(wide.Text, "breit") {
		t.Fatalf("wide: truncated %v, %d attachments, text %q", wide.Truncated, len(wide.Attachments), wide.Text)
	}
}

func TestSanitizeHTML(t *testing.T) {
	doc, external := SanitizeHTML(`<p>x</p><a href="JaVaScRiPt:alert(1)" onmouseover="x()">a</a><a href="mailto:bob@example.net">m</a>`+
		`<img src="http://plain.example/x.png"><img src="data:image/png;base64,AAAA"><img src="cid:missing"><object data="x"></object>`+
		`<table background="https://t.example/bg.png" bgcolor="#fff"><tr><td style="width:10px;behavior:url(x.htc)">c</td></tr></table>`, nil, true)
	for _, bad := range []string{"javascript", "JaVaScRiPt", "onmouseover", "plain.example", "data:image/png;base64,AAAA", "<object", "background=", "behavior", "x.htc"} {
		if strings.Contains(doc, bad) {
			t.Errorf("%q left in %s", bad, doc)
		}
	}
	if !external || !strings.Contains(doc, `href="mailto:bob@example.net"`) || !strings.Contains(doc, `bgcolor="#fff"`) || !strings.Contains(doc, "width: 10px") {
		t.Errorf("cleaned: %s", doc)
	}
	if !strings.HasPrefix(doc, "<!doctype html>") || !strings.Contains(doc, "Content-Security-Policy") {
		t.Errorf("document: %s", doc)
	}
}

func TestForbiddenTargets(t *testing.T) {
	own := []netip.Addr{netip.MustParseAddr("192.168.1.10"), netip.MustParseAddr("fd00::10")}
	ports := []int{443, 80, 8750}
	for _, target := range []string{"127.0.0.1:993", "127.8.9.1:993", "[::1]:993", "169.254.169.254:80", "[fe80::1]:993", "0.0.0.0:993",
		"224.0.0.1:993", "192.168.1.10:443", "192.168.1.10:80", "[fd00::10]:8750", "[::ffff:127.0.0.1]:993"} {
		if err := CheckTarget(netip.MustParseAddrPort(target), own, ports); !errors.Is(err, ErrHostForbidden) {
			t.Errorf("%s allowed", target)
		}
	}
	for _, target := range []string{"192.168.1.10:993", "192.168.1.20:443", "10.0.0.5:143", "203.0.113.7:993", "[2001:db8::1]:465"} {
		if err := CheckTarget(netip.MustParseAddrPort(target), own, ports); err != nil {
			t.Errorf("%s refused: %v", target, err)
		}
	}
	// The real dialer refuses loopback, also behind a name.
	e := newEnv(t)
	e.m.Targets = nil
	for _, host := range []string{"127.0.0.1", "localhost"} {
		in := e.input(testPassword)
		in.IMAP.Host = host
		view, err := e.m.AddMailbox("alex", in)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.m.Folders(t.Context(), "alex", view.ID); !errors.Is(err, ErrHostForbidden) {
			t.Errorf("%s: %v", host, err)
		}
	}
	if e.srv.IMAPConns.Load() != 0 {
		t.Fatal("a refused target was reached")
	}
	if _, err := e.m.AddMailbox("alex", MailboxInput{Email: testUser, IMAP: Server{Host: "https://x.example/"}, SMTP: Server{Host: "x.example"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("host with scheme: %v", err)
	}
}

// Passwords lie on the stick only encrypted and never come back.
func TestPasswordsEncrypted(t *testing.T) {
	e := newEnv(t)
	id := e.addMailbox()
	views, _ := json.Marshal(e.m.Mailboxes("alex"))
	if strings.Contains(string(views), testPassword) || !strings.Contains(string(views), `"passwordSet":true`) {
		t.Fatalf("view: %s", views)
	}
	walk := func() map[string][]byte {
		files := map[string][]byte{}
		_ = filepath.Walk(e.store.Dir(), func(path string, info os.FileInfo, err error) error {
			if err == nil && info.Mode().IsRegular() {
				data, _ := os.ReadFile(path)
				files[path] = data
				if strings.Contains(string(data), testPassword) {
					t.Errorf("plain password in %s", path)
				}
			}
			return nil
		})
		return files
	}
	before := walk()
	info, err := os.Stat(filepath.Join(e.store.Dir(), keyFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", info, err)
	}
	// A save without a password writes the same ciphertext.
	in := e.input("")
	in.Name = "Privat"
	if _, err := e.m.UpdateMailbox("alex", id, in); err != nil {
		t.Fatal(err)
	}
	after := walk()
	if string(before[filepath.Join(e.store.Dir(), userPath("alex"))]) != string(after[filepath.Join(e.store.Dir(), userPath("alex"))]) {
		t.Fatal("an unchanged password was written again")
	}
	// The ciphertext belongs to its mailbox: copied to another, it does
	// not open.
	other, err := e.m.AddMailbox("alex", e.input(""))
	if err != nil {
		t.Fatal(err)
	}
	e.m.mu.Lock()
	f := e.m.users["alex"]
	sealed := f.Mailboxes[0].Password
	f.Mailboxes[1].Password = sealed
	e.m.mu.Unlock()
	mb, _ := e.m.mailbox("alex", other.ID)
	if _, err := e.m.password("alex", mb); err == nil {
		t.Fatal("a password opened in another mailbox")
	}
	// A new start reads them back.
	fresh := e.newManager()
	mb, _ = fresh.mailbox("alex", id)
	if pw, err := fresh.password("alex", mb); err != nil || pw != testPassword {
		t.Fatalf("after a start: %q %v", pw, err)
	}
}

func TestGrantIsOffAndBelongsToTheAccount(t *testing.T) {
	e := newEnv(t)
	e.accounts["bob"] = Account{Name: "bob", Created: time.Now().Add(-time.Hour)}
	if e.m.Allowed("bob") {
		t.Fatal("grant on for a new account")
	}
	if _, err := e.m.AddMailbox("bob", e.input(testPassword)); !errors.Is(err, ErrDisabled) {
		t.Fatalf("without grant: %v", err)
	}
	if err := e.m.SetAllowed("bob", true); err != nil || !e.m.Allowed("bob") {
		t.Fatal(err)
	}
	// Locked: no T-Mail.
	e.accounts["bob"] = Account{Name: "bob", Created: e.accounts["bob"].Created, Disabled: true}
	if e.m.Allowed("bob") || !e.m.Granted("bob") {
		t.Fatal("locked account")
	}
	// An account made later under the name does not inherit the grant,
	// also when the deletion could not be noted.
	e.accounts["bob"] = Account{Name: "bob", Created: time.Now().Add(time.Minute)}
	if e.m.Allowed("bob") || e.m.Granted("bob") {
		t.Fatal("grant inherited")
	}
}

func TestForgetUser(t *testing.T) {
	e := newEnv(t)
	id := e.addMailbox()
	if _, err := e.m.Send(t.Context(), "alex", id, Outgoing{To: []Address{{Addr: "bob@example.net"}}, Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.volume, "alex", contactsFileName)); err != nil {
		t.Fatalf("address book not on the volume: %v", err)
	}
	events, _ := e.m.Subscribe("alex")
	if err := e.m.ForgetUser("alex"); err != nil {
		t.Fatal(err)
	}
	if _, open := <-events; open {
		t.Fatal("event stream still open")
	}
	for _, path := range []string{filepath.Join(e.store.Dir(), userPath("alex")), filepath.Join(e.volume, "alex")} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left: %v", path, err)
		}
	}
	data, _ := os.ReadFile(filepath.Join(e.store.Dir(), accessFile))
	if strings.Contains(string(data), "alex") {
		t.Errorf("grant left: %s", data)
	}
	if e.m.Allowed("alex") || len(e.m.Mailboxes("alex")) != 0 || len(e.m.Contacts("alex", "")) != 0 {
		t.Fatal("something of the account is left")
	}
}

// Settings of an earlier account of the same name are not shown to a new
// one, even when the deletion could not remove them.
func TestStaleSettingsNotInherited(t *testing.T) {
	e := newEnv(t)
	e.addMailbox()
	e.accounts["alex"] = Account{Name: "alex", Created: time.Now().Add(time.Hour)}
	fresh := e.newManager()
	if got := fresh.Mailboxes("alex"); len(got) != 0 {
		t.Fatalf("inherited: %+v", got)
	}
}

func TestProviders(t *testing.T) {
	for _, c := range []struct {
		email, id   string
		supported   bool
		appPassword bool
	}{{"max@gmx.de", "gmx", true, false}, {"max@web.de", "webde", true, false}, {"max@t-online.de", "tonline", true, true},
		{"max@icloud.com", "icloud", true, true}, {"max@gmail.com", "gmail", true, true}, {"max@hotmail.com", "outlook", false, false},
		{"max@posteo.de", "posteo", true, false}, {"max@mailbox.org", "mailboxorg", true, false}, {"max@ionos.de", "ionos", true, false}} {
		p, ok := ProviderFor(c.email)
		if !ok || p.ID != c.id || p.Supported != c.supported || p.AppPassword != c.appPassword {
			t.Errorf("%s: %+v %v", c.email, p, ok)
		}
	}
	if _, ok := ProviderFor("me@my-own-domain.example"); ok {
		t.Error("unknown domain suggested")
	}
}

func TestSettingsValidation(t *testing.T) {
	e := newEnv(t)
	id := e.addMailbox()
	for _, s := range []Settings{
		{Rules: []Rule{{Account: "nope", Enabled: true, When: RuleWhen{From: "x"}, Then: RuleThen{Flag: true}}}},
		{Rules: []Rule{{Account: id, Enabled: true, Then: RuleThen{Flag: true}}}},
		{Rules: []Rule{{Account: id, Enabled: true, When: RuleWhen{From: "x"}}}},
		{Signatures: []SignatureView{{Name: ""}}},
	} {
		if _, err := e.m.SetSettings("alex", s); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", s, err)
		}
	}
	got, err := e.m.SetSettings("alex", Settings{Rules: []Rule{{Account: id, Enabled: true, When: RuleWhen{Subject: "x"}, Then: RuleThen{MoveTo: "A"}}}})
	if err != nil || len(got.Rules) != 1 || got.Rules[0].ID == "" || got.PushContent {
		t.Fatalf("%+v %v", got, err)
	}
	// Removing the mailbox takes its rules along.
	if err := e.m.RemoveMailbox("alex", id); err != nil {
		t.Fatal(err)
	}
	if got := e.m.Settings("alex"); len(got.Rules) != 0 {
		t.Fatalf("rules left: %+v", got.Rules)
	}
}

func TestCheckSettings(t *testing.T) {
	e := newEnv(t)
	id := e.addMailbox()
	res, err := e.m.CheckSettings(t.Context(), "alex", "", e.input(testPassword))
	if err != nil || !res.IMAP.OK || !res.SMTP.OK {
		t.Fatalf("check: %+v %v", res, err)
	}
	res, err = e.m.CheckSettings(t.Context(), "alex", "", e.input("wrong"))
	if err != nil || res.IMAP.OK || res.IMAP.Code != "mail_auth_failed" || res.SMTP.Code != "mail_auth_failed" {
		t.Fatalf("wrong password: %+v %v", res, err)
	}
	// The stored password, never for another host.
	if res, err := e.m.CheckSettings(t.Context(), "alex", id, e.input("")); err != nil || !res.IMAP.OK {
		t.Fatalf("stored: %+v %v", res, err)
	}
	other := e.input("")
	other.SMTP.Host = "203.0.113.9"
	if _, err := e.m.CheckSettings(t.Context(), "alex", id, other); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("stored password for another host: %v", err)
	}
	if _, err := e.m.UpdateMailbox("alex", id, other); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("host changed without password: %v", err)
	}
}

// The default of a signature in every form the first contract allowed.
func TestSignatureDefaultForms(t *testing.T) {
	e := newEnv(t)
	id := e.addMailbox()
	for _, form := range []string{`["` + id + `"]`, `"` + id + `"`, `{"accountId":"` + id + `"}`, `{"` + id + `":true}`} {
		var s Settings
		if err := json.Unmarshal([]byte(`{"signatures":[{"name":"S","text":"x","default":`+form+`}]}`), &s); err != nil {
			t.Fatalf("%s: %v", form, err)
		}
		got, err := e.m.SetSettings("alex", s)
		if err != nil || len(got.Signatures) != 1 || len(got.Signatures[0].Default) != 1 || got.Signatures[0].Default[0] != id {
			t.Fatalf("%s: %+v %v", form, got, err)
		}
	}
	out, _ := json.Marshal(e.m.Settings("alex"))
	if !strings.Contains(string(out), `"default":["`+id+`"]`) {
		t.Fatalf("written as: %s", out)
	}
}

// Accounts of the role user reach only mail servers on the internet;
// owners and administrators also the home network (owner 17.11.2026).
func TestConfinedTargets(t *testing.T) {
	own := []netip.Addr{netip.MustParseAddr("192.168.1.10")}
	for _, target := range []string{"192.168.1.20:993", "10.0.0.5:143", "172.16.3.4:465", "100.100.1.2:993", "[fd00::5]:993", "127.0.0.1:993", "169.254.1.1:993"} {
		if err := CheckTargetFor(netip.MustParseAddrPort(target), own, nil, true); !errors.Is(err, ErrConfined) && !errors.Is(err, ErrHostForbidden) {
			t.Errorf("user reached %s", target)
		}
	}
	for _, target := range []string{"192.168.1.20:993", "10.0.0.5:143", "[fd00::5]:993"} {
		if err := CheckTargetFor(netip.MustParseAddrPort(target), own, nil, false); err != nil {
			t.Errorf("administrator refused %s: %v", target, err)
		}
	}
	for _, target := range []string{"8.8.8.8:993", "[2a00:1450::1]:465"} {
		if err := CheckTargetFor(netip.MustParseAddrPort(target), own, nil, true); err != nil {
			t.Errorf("user refused %s: %v", target, err)
		}
	}

	// Through the dialer: the test servers are on loopback, which only the
	// administrator alex reaches (the hook of the tests stands behind the
	// check of the role).
	e := newEnv(t)
	e.accounts["bob"] = Account{Name: "bob", Created: time.Now().Add(-time.Hour)}
	if err := e.m.SetAllowed("bob", true); err != nil {
		t.Fatal(err)
	}
	in := e.input(testPassword)
	in.Notify = true
	view, err := e.m.AddMailbox("bob", in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Folders(t.Context(), "bob", view.ID); !errors.Is(err, ErrConfined) || Code(err) != "mail_host_forbidden" {
		t.Fatalf("user to the home network: %v", err)
	}
	if _, err := e.m.Send(t.Context(), "bob", view.ID, Outgoing{To: []Address{{Addr: "x@example.net"}}, Text: "x"}); !errors.Is(err, ErrConfined) {
		t.Fatalf("user sends to the home network: %v", err)
	}
	res, err := e.m.CheckSettings(t.Context(), "bob", "", in)
	if err != nil || res.IMAP.Code != "mail_host_forbidden" || res.SMTP.Code != "mail_host_forbidden" {
		t.Fatalf("check: %+v %v", res, err)
	}
	if n := e.srv.IMAPConns.Load(); n != 0 || len(e.srv.Sent()) != 0 {
		t.Fatalf("a user's connection reached the home network: %d", n)
	}
	// The stored mailbox stays, its connection is refused.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go e.m.Run(ctx)
	waitFor(t, "refused watcher", func() bool {
		st := e.m.Mailboxes("bob")[0].Status
		return st.State == StateUnreachable && st.Code == "mail_host_forbidden"
	})
	if len(e.m.Mailboxes("bob")) != 1 || e.srv.IMAPConns.Load() != 0 {
		t.Fatal("mailbox removed or reached")
	}
	// The administrator reaches the same server.
	if _, err := e.m.CheckSettings(t.Context(), "alex", "", e.input(testPassword)); err != nil {
		t.Fatal(err)
	}
	if e.srv.IMAPConns.Load() == 0 {
		t.Fatal("administrator did not reach the home network")
	}
}

// The causes of a failed check are not told apart for confined accounts.
func TestVagueCodes(t *testing.T) {
	for _, err := range []error{ErrTimeout, ErrTLS, ErrUnreachable, fmt.Errorf("%w: connection refused", ErrUnreachable), errors.New("unexpected greeting")} {
		if got := vagueCode(err); got != "mail_unreachable" {
			t.Errorf("%v: %s", err, got)
		}
	}
	if vagueCode(ErrAuthFailed) != "mail_auth_failed" || vagueCode(ErrConfined) != "mail_host_forbidden" {
		t.Error("login or role told apart")
	}
}

func TestCheckRateLimit(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	in := e.input(testPassword)
	for i := range CheckLimit {
		if _, err := e.m.CheckSettings(t.Context(), "alex", "", in); err != nil {
			t.Fatalf("check %d: %v", i+1, err)
		}
	}
	if _, err := e.m.CheckSettings(t.Context(), "alex", "", in); !errors.Is(err, ErrRateLimited) || Code(err) != "mail_rate_limited" {
		t.Fatalf("check %d: %v", CheckLimit+1, err)
	}
	now = now.Add(61 * time.Second)
	if _, err := e.m.CheckSettings(t.Context(), "alex", "", in); err != nil {
		t.Fatalf("after a minute: %v", err)
	}
}

func TestReadableText(t *testing.T) {
	for name, c := range map[string][2]string{
		"paragraphs and lines": {"<p>Hallo\n  <b>du</b>,</p>\n<p>eins<br>zwei</p><div>drei</div><div><br></div><div>vier</div>", "Hallo du,\n\neins\nzwei\n\ndrei\n\nvier"},
		"quotes":               {"<div>Ja.</div><blockquote>Kommst du?<blockquote>Wann?</blockquote></blockquote><p>Gruß</p>", "Ja.\n\n> Kommst du?\n\n>> Wann?\n\nGruß"},
		"table":                {"<table><tr><td>Summe</td><td>12&nbsp;€</td></tr><tr><th>Datum</th><td>heute</td></tr></table>", "Summe 12 €\nDatum heute"},
		"list":                 {"<ul><li>eins</li><li><p>zwei</p></li><li></li></ul>Ende", "- eins\n\n- zwei\n\nEnde"},
		"pre":                  {"<pre>a\n  b <b>c</b> <i>d</i>\n</pre>x", "a\n  b c d\n\nx"},
		"not shown":            {`<div style="color:red;display:none">Vorschau</div><style>p{}</style><script>alert(1)</script>Text` + "\u200b\u00ad", "Text"},
		"warning of titand":    {`<a href="https://evil.example/x">www.sparkasse.de</a> weiter`, "www.sparkasse.de weiter"},
		"pictures only":        {`<div><img src="https://a.example/x.png" alt="Logo"></div>`, ""},
	} {
		doc, _ := SanitizeHTML(c[0], nil, false)
		if got := readableText(doc); got != c[1] {
			t.Errorf("%s: %q, want %q", name, got, c[1])
		}
	}
	// Quotes in quotes do not blow the text up.
	deep := strings.Repeat("<blockquote>", 200) + strings.Repeat("x<br>", 1000)
	if got := readableText(deep); len(got) > 10*1000 || !strings.HasPrefix(got, ">>>>> x\n") {
		t.Errorf("deep quotes: %d bytes, %.20q", len(got), got)
	}
}
