package api

import (
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// 1.98: an account whose Kyce rights were saved without shares gets {} and
// never null (the account page of the web UI failed on null).
func TestKyceSharesNeverNull(t *testing.T) {
	ts := newTestServer(t)
	u, err := ts.users.Create("kim", testPassword, auth.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	if err := ts.server.kyceAppSave(func(v *kyceAppSettings) {
		if v.Accounts == nil {
			v.Accounts = map[string]kyceAccountRights{}
		}
		v.Accounts[u.Name] = kyceAccountRights{Created: u.Created}
	}); err != nil {
		t.Fatal(err)
	}
	if got := ts.server.kyceSharesFor(u); got == nil {
		t.Fatal("shares nil")
	}
}
