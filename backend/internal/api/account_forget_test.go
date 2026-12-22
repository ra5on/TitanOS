package api

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
	"github.com/ra5on/TitanOS/backend/internal/webpush"
)

func pushSubscription(t *testing.T, id string) webpush.Subscription {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s := webpush.Subscription{Endpoint: "https://web.push.apple.com/" + id}
	s.Keys.P256dh = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	s.Keys.Auth = base64.RawURLEncoding.EncodeToString(make([]byte, 16))
	return s
}

// What is kept by the name of an account goes with it, whichever way it
// goes: a new account of the same name would inherit it (its messages on a
// stranger's phone, the copies of what Kyce deleted, its place as the
// account Home Assistant asks).
func TestForgetAccountEveryWay(t *testing.T) {
	ts, _, _, _ := pimServer(t)
	s := ts.server
	s.kyce.trash = t.TempDir()
	keep := func(name string) (left func() []string) {
		t.Helper()
		if _, err := s.opts.WebPush.Subscribe(name, "iPhone", pushSubscription(t, name)); err != nil {
			t.Fatal(err)
		}
		dir, ok := s.kyceTrashDir(name)
		if !ok {
			t.Fatal("no trash folder")
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := s.kyceAppSave(func(v *kyceAppSettings) { v.Assist = name }); err != nil {
			t.Fatal(err)
		}
		settings := filepath.Join(ts.store.Dir(), "users", name, "desktop.json")
		if err := os.WriteFile(settings, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		return func() (left []string) {
			if len(s.opts.WebPush.Devices(name)) > 0 {
				left = append(left, "push devices")
			}
			if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
				left = append(left, "Kyce trash")
			}
			if s.kyceApp().Assist == name {
				left = append(left, "Home Assistant's account")
			}
			if _, err := os.Stat(settings); !errors.Is(err, fs.ErrNotExist) {
				left = append(left, "settings")
			}
			return left
		}
	}
	anew := func(name string) auth.User {
		u, _ := ts.users.Get(name)
		u.Created = u.Created.Add(time.Minute)
		return u
	}

	ts.guest("bea")
	left := keep("bea")
	if res, _ := ts.request("DELETE", "/api/v1/users/bea", nil); res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d", res.StatusCode)
	}
	if l := left(); l != nil {
		t.Errorf("deleted here: %v left", l)
	}

	// Left behind where the deletion could not reach it.
	if _, err := s.opts.WebPush.Subscribe("cleo", "iPhone", pushSubscription(t, "cleo")); err != nil {
		t.Fatal(err)
	}
	if res, _ := ts.request("POST", "/api/v1/users", map[string]any{"name": "cleo", "password": testPassword, "role": "user"}); res.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d", res.StatusCode)
	}
	if n := len(s.opts.WebPush.Devices("cleo")); n != 0 {
		t.Errorf("made here: %d push devices of the earlier account", n)
	}

	left = keep("cleo")
	before, _, err := ts.users.Forget("cleo")
	if err != nil {
		t.Fatal(err)
	}
	s.clusterArea().clusterApplied(before, true, auth.User{}, true)
	if l := left(); l != nil {
		t.Errorf("deleted elsewhere: %v left", l)
	}

	ts.guest("dina")
	left = keep("dina")
	before, _, err = ts.users.Import(anew("dina"), false)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := ts.users.Get("dina")
	s.clusterArea().clusterApplied(before, true, after, false)
	if l := left(); l != nil {
		t.Errorf("made anew elsewhere: %v left", l)
	}
}

// Joining a cluster replaces the login of an account of the same name; the
// calendar, the notes and the mail this NAS has of it stay with it, as its
// files do.
func TestJoiningKeepsTheDataOfANamesake(t *testing.T) {
	ts, pim, _, _ := pimServer(t)
	bea := ts.guest("bea")
	if _, err := pim.Put(pimstore.Calendar, "bea", pimstore.DefaultCalendar, "a.ics", pimEvent("a"), pimstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	device := ts.newDevice(bea, "iPhone")
	theirs, _ := ts.users.Get("bea")
	theirs.Created = theirs.Created.Add(-time.Hour)
	theirs.PasswordHash += "x"
	for _, step := range []string{"joined", "changed later"} {
		before, existed, err := ts.users.Import(theirs, step == "joined")
		if err != nil {
			t.Fatal(err)
		}
		after, _ := ts.users.Get("bea")
		ts.server.clusterArea().clusterApplied(before, existed, after, false)
		if events, _, err := pim.Counts("bea"); err != nil || events != 1 {
			t.Fatalf("%s: %d events, %v", step, events, err)
		}
		theirs.Role = auth.RoleAdmin
	}
	if res, _ := ts.do(bea, "GET", "/api/v1/account/sessions", nil); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("the login of the replaced account holds: %d", res.StatusCode)
	}
	if _, err := ts.calAuth("bea", device.Password); err == nil {
		t.Fatal("a device password of the replaced account holds")
	}
	// Made anew in the cluster afterwards: nothing is left.
	theirs.Created = theirs.Created.Add(2 * time.Hour)
	before, existed, err := ts.users.Import(theirs, false)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := ts.users.Get("bea")
	ts.server.clusterArea().clusterApplied(before, existed, after, false)
	if events, _, err := pim.Counts("bea"); err != nil || events != 0 {
		t.Fatalf("made anew: %d events, %v", events, err)
	}
}
