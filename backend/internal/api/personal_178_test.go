package api

import (
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.78 (owner 03.12.2026): every right is set in the Agent; an
// administrator decides per account only whether its Agent may work on
// TitanOS itself and use an external provider.
func TestPersonalRightsByRoleAndSwitch(t *testing.T) {
	ts := personalFixture(t)
	s := ts.server
	ts.users.Create("adam", testPassword, auth.RoleAdmin)
	ts.users.Create("bea", testPassword, auth.RoleUser)
	capOf := func(name, id string) pa.Capability {
		t.Helper()
		u, _ := ts.users.Get(name)
		c, err := s.personalEffective(u, id)
		if err != nil {
			t.Fatal(name, id, err)
		}
		return c
	}
	// Owner and administrator work on TitanOS; changes ask, reads do not.
	for _, name := range []string{"alex", "adam"} {
		if c := capOf(name, "nas.docker.change"); c.Ceiling != pa.Auto || c.Effective != pa.Ask {
			t.Fatalf("%s docker change: %+v", name, c)
		}
		if c := capOf(name, "nas.system.read"); c.Effective != pa.Auto {
			t.Fatalf("%s system read: %+v", name, c)
		}
	}
	// A user: own files yes, TitanOS no – until an administrator allows it,
	// and then only what the role allows (Docker stays closed).
	if c := capOf("bea", "nas.files.change"); c.Ceiling != pa.Auto || c.Effective != pa.Ask {
		t.Fatalf("user files: %+v", c)
	}
	if c := capOf("bea", "nas.system.read"); c.Effective != pa.Never || c.Reason != "admin" {
		t.Fatalf("user system read without the switch: %+v", c)
	}
	out := personalHTTP[map[string]any](t, ts, ts.client, "PUT", "/limits/bea", map[string]any{"nas": true})
	if out["nas"] != true || out["admin"] != false {
		t.Fatalf("switch: %v", out)
	}
	if c := capOf("bea", "nas.system.read"); c.Effective != pa.Auto {
		t.Fatalf("user system read with the switch: %+v", c)
	}
	if c := capOf("bea", "nas.docker.change"); c.Effective != pa.Never {
		t.Fatalf("the switch gave a user more than the role: %+v", c)
	}
	// Switched off for an administrator: no TitanOS tool, own data stays.
	personalHTTP[map[string]any](t, ts, ts.client, "PUT", "/limits/adam", map[string]any{"nas": false})
	if c := capOf("adam", "nas.docker.read"); c.Effective != pa.Never || c.Reason != "admin" {
		t.Fatalf("admin switched off: %+v", c)
	}
	if c := capOf("adam", "nas.files.read"); c.Effective != pa.Auto {
		t.Fatalf("admin files: %+v", c)
	}
	// An administrator made a user loses TitanOS at once.
	ts.users.Create("cara", testPassword, auth.RoleAdmin)
	if c := capOf("cara", "nas.vms.read"); c.Effective != pa.Auto {
		t.Fatal(c)
	}
	if _, err := ts.users.SetRole("cara", auth.RoleUser); err != nil {
		t.Fatal(err)
	}
	if c := capOf("cara", "nas.vms.read"); c.Effective != pa.Never {
		t.Fatalf("demoted: %+v", c)
	}
	// Only the owner changes the owner.
	other := ts.signIn("ada", auth.RoleAdmin)
	if res, _ := ts.do(other, "PUT", personalBase+"/limits/alex", map[string]any{"nas": false}); res.StatusCode != 403 {
		t.Fatalf("admin changed the owner: %d", res.StatusCode)
	}
}

func TestPersonalReadDefaultsAndGuards(t *testing.T) {
	for id, want := range map[string]pa.Level{
		"calendar.read": pa.Auto, "contacts.read": pa.Auto, "mail.inbox": pa.Auto, "files.read": pa.Auto, "office.inspect": pa.Auto,
		// Never by the shape of a tool: watching, recording, the cloud and the
		// guards keep asking.
		"mail.watch": pa.Ask, "speech.transcribe": pa.Ask, "chat.cloud": pa.Ask, "mail.send": pa.Ask, "calendar.create": pa.Ask,
	} {
		if got := personalPreferred(personalTool{ID: id}); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	ts := personalFixture(t)
	s := ts.server
	alex, _ := ts.users.Get("alex")
	cloud := s.personal.tools["chat.cloud"]
	for _, c := range []struct {
		a    personalAccount
		want pa.Level
	}{
		{personalAccount{}, pa.Never},
		{personalAccount{Limits: map[string]pa.Level{"chat.cloud": pa.Ask}}, pa.Auto}, // allowed before 1.78
		{personalAccount{Limits: map[string]pa.Level{"chat.cloud": pa.Ask}, Cloud: new(bool)}, pa.Never},
	} {
		if got := personalCeiling(cloud, &c.a, alex); got != c.want {
			t.Fatalf("cloud ceiling %+v: %s", c.a, got)
		}
	}
	// Old ceilings per tool are not read any more.
	a := personalAccount{Limits: map[string]pa.Level{"calendar.read": pa.Never}}
	if got := personalCeiling(personalTool{ID: "calendar.read"}, &a, alex); got != pa.Auto {
		t.Fatal(got)
	}
	// "web.free" and "change.free" keep asking.
	for _, id := range []string{"web.free", "change.free"} {
		u, _ := ts.users.Get("alex")
		if c, err := s.personalEffective(u, id); err != nil || c.Effective != pa.Ask {
			t.Fatalf("%s: %+v %v", id, c, err)
		}
	}
}

// Switching TitanOS off for an account takes back what waits for it.
func TestPersonalNASSwitchRevokesWaitingWork(t *testing.T) {
	ts := personalFixture(t)
	s := ts.server
	ts.users.Create("adam", testPassword, auth.RoleAdmin)
	adam, _ := ts.users.Get("adam")
	if err := s.personalTxn(adam, true, func(a *personalAccount) error {
		a.Jobs = append(a.Jobs, pa.Job{ID: "j-nas", Status: "planned", Phase: "approval"})
		a.Plans["j-nas"] = &personalPlan{Steps: []string{"nas.docker.change"}, Approval: "granted"}
		a.Jobs = append(a.Jobs, pa.Job{ID: "j-own", Status: "planned", Phase: "approval"})
		a.Plans["j-own"] = &personalPlan{Steps: []string{"calendar.create"}, Approval: "granted"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	personalHTTP[map[string]any](t, ts, ts.client, "PUT", "/limits/adam", map[string]any{"nas": false})
	if err := s.personalTxn(adam, false, func(a *personalAccount) error {
		if p := a.Plans["j-nas"]; p.Approval != "" || !p.Ask {
			t.Fatalf("TitanOS work kept its approval: %+v", p)
		}
		if p := a.Plans["j-own"]; p.Approval != "granted" {
			t.Fatalf("own data lost its approval: %+v", p)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
