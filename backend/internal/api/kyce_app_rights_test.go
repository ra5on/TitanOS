package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// The ceilings of the Kyce app per account (docs/KYCE-APP.md): defaults,
// role limits, saving, models of the NAS and of one account.
func TestKyceAppRights(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	if res, body := ts.request("POST", "/api/v1/users", map[string]string{"name": "gast", "password": testPassword, "role": "user"}); res.StatusCode != http.StatusCreated {
		t.Fatalf("user: %d %s", res.StatusCode, body)
	}
	gast, _ := ts.server.opts.Users.Get("gast")

	view := func(account string) kyceAccountView {
		t.Helper()
		res, body := ts.request("GET", "/api/v1/kyce-app/accounts/"+account, nil)
		if res.StatusCode != 200 {
			t.Fatalf("view %s: %d %s", account, res.StatusCode, body)
		}
		var v kyceAccountView
		if err := json.Unmarshal(body, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := view("gast")
	if v.Areas["mail"] != kyceRead || v.Areas["nas.view"] != kyceNever || v.Areas["home"] != kyceNever {
		t.Fatalf("defaults: %+v", v.Areas)
	}
	if !ts.server.kyceAllows(gast, "mail.search", false) || ts.server.kyceAllows(gast, "mail.new", true) {
		t.Fatal("read allowed, write not by default")
	}
	if !ts.server.kyceAllows(gast, "web.search", false) || !ts.server.kyceAllows(gast, "web.weather", false) || !ts.server.kyceAllows(gast, "docs.read", false) {
		t.Fatal("search, weather and the manual through the NAS")
	}

	// A user never gets the NAS, also when asked for.
	if res, body := ts.request("PUT", "/api/v1/kyce-app/accounts/gast", map[string]any{"areas": map[string]string{"nas.view": "read"}}); res.StatusCode != 400 {
		t.Fatalf("NAS for a user: %d %s", res.StatusCode, body)
	}
	// Read only has no write; notify has no write at all.
	if res, _ := ts.request("PUT", "/api/v1/kyce-app/accounts/gast", map[string]any{"areas": map[string]string{"notify": "write"}}); res.StatusCode != 400 {
		t.Fatal("notify write accepted")
	}
	if res, body := ts.request("PUT", "/api/v1/kyce-app/accounts/gast", map[string]any{"areas": map[string]string{"mail": "write", "files": "never"}}); res.StatusCode != 200 {
		t.Fatalf("save: %d %s", res.StatusCode, body)
	}
	if !ts.server.kyceAllows(gast, "mail.new", true) || ts.server.kyceAllows(gast, "nas.files.read", false) {
		t.Fatal("saved ceilings not applied")
	}
	if !ts.server.kyceAllows(gast, "calendar.search", false) {
		t.Fatal("areas not named keep their default")
	}

	// Models: the NAS's, an account's own.
	if res, body := ts.request("PUT", "/api/v1/kyce-app/settings", map[string]any{"models": map[string]any{"text": map[string]any{"name": "gemma4:e4b-it-q8_0", "context": 32768, "think": "low"}}}); res.StatusCode != 200 {
		t.Fatalf("models: %d %s", res.StatusCode, body)
	}
	if m := ts.server.kyceModelsFor(gast); m.Text.Name != "gemma4:e4b-it-q8_0" || m.Text.Context != 32768 {
		t.Fatalf("NAS models: %+v", m)
	}
	if res, _ := ts.request("PUT", "/api/v1/kyce-app/settings", map[string]any{"models": map[string]any{"text": map[string]any{"name": "x", "think": "huge"}}}); res.StatusCode != 400 {
		t.Fatal("invalid thinking level accepted")
	}
	if res, body := ts.request("PUT", "/api/v1/kyce-app/accounts/gast", map[string]any{"areas": map[string]string{}, "models": map[string]any{"text": map[string]any{"name": "gpt-oss:20b"}}}); res.StatusCode != 200 {
		t.Fatalf("own models: %d %s", res.StatusCode, body)
	}
	if v := view("gast"); !v.Own || v.Models.Text.Name != "gpt-oss:20b" || v.Areas["mail"] != kyceRead {
		t.Fatalf("own models view: %+v", v)
	}

	// Rights die with the account: a new account of the same name starts fresh.
	ts.request("DELETE", "/api/v1/users/gast", nil)
	ts.request("POST", "/api/v1/users", map[string]string{"name": "gast", "password": testPassword, "role": "user"})
	if v := view("gast"); v.Own || v.Areas["mail"] != kyceRead {
		t.Fatalf("new account kept rights: %+v", v)
	}

	// Users do not reach the routes.
	res, _ := ts.request("GET", "/api/v1/kyce-app/accounts/nobody", nil)
	if res.StatusCode != 404 {
		t.Fatalf("missing account: %d", res.StatusCode)
	}
}

func TestKyceChoicesPerAction(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	owner, _ := ts.server.opts.Users.Get("alex")
	ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{"mail": "write"}})
	s := ts.server
	// Ab Werk: reading and changing auto, sending and deleting ask.
	for action, want := range map[string]string{kyceActRead: "auto", kyceActWrite: "auto", kyceActSend: "ask", kyceActDelete: "ask"} {
		if got := s.kyceChoice(owner, "mail", action); got != want {
			t.Errorf("mail %s: %s, want %s", action, got, want)
		}
	}
	// The administrator switches sending off; the area stays changeable.
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{"mail": "write", "mail:send": "never"}}); res.StatusCode != 200 {
		t.Fatalf("deny send: %d %s", res.StatusCode, b)
	}
	if s.kyceChoice(owner, "mail", kyceActSend) != "never" || s.kyceChoice(owner, "mail", kyceActWrite) != "auto" {
		t.Fatal("per-action ceiling")
	}
	for _, bad := range []map[string]string{{"mail:read": "never"}, {"mail:send": "write"}, {"files:send": "never"}} {
		if res, _ := ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": bad}); res.StatusCode != 400 {
			t.Errorf("accepted %v: %d", bad, res.StatusCode)
		}
	}
	// Reading at never: nothing else either.
	ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{"mail": "write"}})
	s.kyceAppSave(func(v *kyceAppSettings) {
		a := v.Accounts[owner.Name]
		a.Person = map[string]string{"mail:read": "never"}
		v.Accounts[owner.Name] = a
	})
	if s.kyceChoice(owner, "mail", kyceActWrite) != "never" {
		t.Fatal("writing without reading")
	}
}

// Mails and messages are counted apart, per account and day.
func TestKyceDailyLimits(t *testing.T) {
	s := &Server{}
	u, other := auth.User{Name: "alex"}, auth.User{Name: "kim"}
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	for i := 0; i < kyceMailDaily; i++ {
		if !s.kyceDailyAllowed(u, "mail", kyceMailDaily, now) {
			t.Fatalf("mail %d refused", i)
		}
	}
	if s.kyceDailyAllowed(u, "mail", kyceMailDaily, now) {
		t.Fatal("over the mail limit")
	}
	if !s.kyceNotifyAllowed(u, now) || !s.kyceDailyAllowed(other, "mail", kyceMailDaily, now) || !s.kyceDailyAllowed(u, "mail", kyceMailDaily, now.Add(24*time.Hour)) {
		t.Fatal("limits leak into each other")
	}
}
