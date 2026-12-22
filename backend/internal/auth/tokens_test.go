package auth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

func TestPersonalTokensHashRestartAndRevoke(t *testing.T) {
	dir := t.TempDir()
	// Tokens exist only next to accounts: the stick has its users folder.
	os.Mkdir(filepath.Join(dir, "users"), 0o700)
	store := config.Open(dir)
	tokens := NewTokens(store)
	user := User{Name: "alex", Role: RoleOwner, Created: time.Now().UTC()}
	for i := 0; i < 20; i++ {
		token, plain, err := tokens.Create(user, "Monitoring", nil)
		if err != nil {
			t.Fatal(err)
		}
		if token.Hash != "" || len(token.Scopes) != 1 || token.Scopes[0] != "system:read" {
			t.Fatal(token)
		}
		raw, _ := store.Read(tokenFile)
		if strings.Contains(string(raw), plain) {
			t.Fatal("plaintext token persisted")
		}
		restarted := NewTokens(store)
		if _, ok := restarted.Lookup(plain); !ok {
			t.Fatal("token lost at restart")
		}
		if _, ok := restarted.Lookup(plain + "x"); ok {
			t.Fatal("wrong secret accepted")
		}
		if err := restarted.Revoke(user.Name, token.ID); err != nil {
			t.Fatal(err)
		}
		if _, ok := restarted.Lookup(plain); ok {
			t.Fatal("revoked token accepted")
		}
		if _, ok := NewTokens(store).Lookup(plain); ok {
			t.Fatal("revocation lost")
		}
		tokens = NewTokens(store)
	}
	if _, _, err := tokens.Create(User{Name: "user", Role: RoleUser}, "admin", []string{"docker:write"}); err == nil {
		t.Fatal("user minted administrative scope")
	}
	if err := store.Write(tokenFile, []byte("broken")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NewTokens(store).Create(user, "new", nil); err == nil {
		t.Fatal("corrupt token inventory overwritten")
	}
}

// Tokens of a deleted account do not belong to a new account of the same
// name: not listed, not counted toward the limit, cleared with the next
// token of the new account, and removed with the account (RemoveUser).
func TestTokensOfAnEarlierAccountDoNotCount(t *testing.T) {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "users"), 0o700)
	store := config.Open(dir)
	tokens := NewTokens(store)
	old := User{Name: "alex", Role: RoleOwner, Created: time.Now().UTC().Add(-time.Hour), PasswordHash: "old"}
	for range 32 {
		if _, _, err := tokens.Create(old, "old", nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := tokens.Create(old, "one too many", nil); err == nil {
		t.Fatal("limit of 32 not kept")
	}
	again := User{Name: "alex", Role: RoleOwner, Created: time.Now().UTC(), PasswordHash: "new"}
	if list := tokens.List(again); len(list) != 0 {
		t.Fatalf("tokens of the earlier account listed: %d", len(list))
	}
	if _, _, err := tokens.Create(again, "new", nil); err != nil {
		t.Fatalf("earlier tokens counted: %v", err)
	}
	restarted := NewTokens(store)
	if n := len(restarted.tokens); n != 1 {
		t.Fatalf("%d tokens kept on the stick, want only the new one", n)
	}
	if err := restarted.RemoveUser("alex"); err != nil {
		t.Fatal(err)
	}
	if n := len(NewTokens(store).tokens); n != 0 {
		t.Fatalf("%d tokens left after removing the account", n)
	}
	if err := restarted.RemoveUser("nobody"); err != nil {
		t.Fatal(err)
	}
}

// 2.07: the tokens of the accounts' Nods open nothing any more, are not
// listed and take no place, but stay on the stick for a fall-back until
// RevokeRetired; the other tokens stay as they are.
func TestTokensOfNodAreRetired(t *testing.T) {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "users"), 0o700)
	store := config.Open(dir)
	tokens := NewTokens(store)
	user := User{Name: "alex", Role: RoleOwner, Created: time.Now().UTC()}
	plain := map[string]string{}
	for _, name := range []string{"own", "nod-198", "nod-180"} {
		_, secret, err := tokens.Create(user, name, []string{"mcp", "system:write"})
		if err != nil {
			t.Fatal(err)
		}
		plain[name] = secret
	}
	var stored []APIToken
	if err := store.ReadJSON(tokenFile, &stored); err != nil {
		t.Fatal(err)
	}
	for i := range stored {
		switch stored[i].Name {
		case "nod-198":
			stored[i].MCPOnly, stored[i].Agent = true, "nod"
		case "nod-180":
			stored[i].MCPOnly = true
		}
	}
	if err := store.WriteJSON(tokenFile, stored); err != nil {
		t.Fatal(err)
	}
	tokens = NewTokens(store)
	for name, secret := range plain {
		if _, ok := tokens.Lookup(secret); ok != (name == "own") {
			t.Errorf("%s: accepted %v", name, ok)
		}
	}
	if list := tokens.List(user); len(list) != 1 || list[0].Name != "own" {
		t.Errorf("listed: %+v", list)
	}
	// Another token made meanwhile keeps them, with their mark.
	if _, _, err := tokens.Create(user, "later", nil); err != nil {
		t.Fatal(err)
	}
	raw, _ := store.Read(tokenFile)
	if !strings.Contains(string(raw), "nod-198") || !strings.Contains(string(raw), `"agent": "nod"`) && !strings.Contains(string(raw), `"agent":"nod"`) {
		t.Errorf("lost for a fall-back: %s", raw)
	}
	if err := tokens.RevokeRetired(); err != nil {
		t.Fatal(err)
	}
	if raw, _ := store.Read(tokenFile); strings.Contains(string(raw), "nod-1") {
		t.Errorf("still stored: %s", raw)
	}
	if _, ok := NewTokens(store).Lookup(plain["own"]); !ok || len(tokens.List(user)) != 2 {
		t.Error("another token went too")
	}
}
