package appaccess

import "testing"

// PLAN §149: a personal app (Nod) belongs to its account alone – not even
// the owner or an administrator of the NAS gets in, the gate is always on,
// and the pass names the account.
func TestPersonalApp(t *testing.T) {
	f := newFixture(t)
	f.m.Owner = func(app string) (string, bool) {
		if app == "nod-anna" {
			return "anna", true
		}
		return "", false
	}
	if !f.m.Allows("anna", "nod-anna") {
		t.Error("the account may use its own Nod")
	}
	if f.m.Allows("alex", "nod-anna") || f.m.Allows("leon", "nod-anna") {
		t.Error("nobody else may, administrators included")
	}
	if err := f.m.Set(Settings{NewApps: NewAppsEveryone, Apps: map[string]App{"nod-anna": {Users: []string{"leon"}, NoGate: true}}}); err != nil {
		t.Fatal(err)
	}
	if f.m.Allows("leon", "nod-anna") || !f.m.Gated("nod-anna") {
		t.Error("ticks and the gate switch do not apply to a personal app")
	}
	token, _ := f.m.EnterToken("anna", "nod-anna", "s-anna")
	cookie, _, ok := f.m.Enter(token, "nod-anna")
	if !ok {
		t.Fatal("anna's window token refused")
	}
	if user, ok := f.m.AdmitUser(cookie, "nod-anna"); !ok || user != "anna" {
		t.Errorf("AdmitUser = %q %v", user, ok)
	}
	alexToken, _ := f.m.EnterToken("alex", "nod-anna", "s-alex")
	if _, _, ok := f.m.Enter(alexToken, "nod-anna"); ok {
		t.Error("an administrator's token entered anna's Nod")
	}
	f.accounts["anna"] = Account{Name: "anna", Disabled: true}
	if _, ok := f.m.AdmitUser(cookie, "nod-anna"); ok {
		t.Error("a locked account keeps its pass")
	}
	if !f.m.Allows("alex", "immich") {
		t.Error("other apps are unchanged")
	}
}
