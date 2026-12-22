package auth

import (
	"testing"
	"time"
)

// An account of the cluster keeps the data of a local namesake (Since) only
// when it took its place by joining; one made anew inherits nothing.
func TestImportBindsTheDataOfThisNAS(t *testing.T) {
	users := newTestUsers(t)
	if _, err := users.Create("bea", "a long password", RoleUser); err != nil {
		t.Fatal(err)
	}
	mine, _ := users.Get("bea")
	const prefs = "users/bea/prefs.json"
	write := func() {
		t.Helper()
		if err := users.store.WriteJSON(prefs, map[string]int{"a": 1}); err != nil {
			t.Fatal(err)
		}
	}
	kept := func() bool {
		var v map[string]int
		return users.store.ReadJSON(prefs, &v) == nil
	}
	take := func(u User, namesake bool) User {
		t.Helper()
		if _, existed, err := users.Import(u, namesake); err != nil || !existed {
			t.Fatal(existed, err)
		}
		got, _ := users.Get("bea")
		return got
	}
	write()
	theirs := mine
	theirs.Created = mine.Created.Add(-time.Hour)
	theirs.LocalSince = mine.Created.Add(-24 * time.Hour) // another NAS's, never taken
	for _, namesake := range []bool{true, false} {        // joining, then a later change
		if got := take(theirs, namesake); !got.Created.Equal(theirs.Created) || !got.Since().Equal(mine.Created) || !kept() {
			t.Fatalf("namesake %v: created %v, since %v, files kept %v", namesake, got.Created, got.Since(), kept())
		}
	}
	reload := NewUsers(users.store)
	if err := reload.Load(); err != nil {
		t.Fatal(err)
	}
	if got, _ := reload.Get("bea"); !got.Since().Equal(mine.Created) {
		t.Fatalf("after a restart: %v", got.Since())
	}
	theirs.Created = mine.Created.Add(time.Hour)
	if got := take(theirs, false); !got.Since().Equal(theirs.Created) || kept() {
		t.Fatalf("made anew: since %v, files kept %v", got.Since(), kept())
	}
}
