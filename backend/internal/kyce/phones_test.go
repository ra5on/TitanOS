package kyce

import (
	"errors"
	"strings"
	"testing"
)

func TestOfflinePhoneLatestDraft(t *testing.T) {
	s := testStore(t)
	pair := func(name string) (string, string) {
		t.Helper()
		r, e := s.PhoneRequest(PhoneCommand{Op: "pair", Name: name}, "", true)
		if e != nil {
			t.Fatal(e)
		}
		key := phoneRandom(32)
		_, e = s.PhoneRequest(PhoneCommand{Op: "claim", Device: r.Device.ID, Secret: key}, r.Code, false)
		if e != nil {
			t.Fatal(e)
		}
		return r.Device.ID, key
	}
	one, key := pair("Eins")
	two, other := pair("Zwei")
	cmd := PhoneCommand{Op: "save", Device: one, RequestID: phoneRandom(16), Number: "+49305550123", Text: "Erste Fassung"}
	r, e := s.PhoneRequest(cmd, "", true)
	if e != nil {
		t.Fatal(e)
	}
	again, err := s.PhoneRequest(cmd, "", true)
	if err != nil || len(again.Device.Drafts) != 1 || again.Device.Drafts[0].ID != cmd.RequestID {
		t.Fatal("Wiederholung hat zweiten Entwurf erzeugt", err)
	}
	d := r.Device.Drafts[0]
	cmd.ID = d.ID
	cmd.Revision = 1
	cmd.Text = "Aktuelle Fassung"
	if _, e = s.PhoneRequest(cmd, "", true); e != nil {
		t.Fatal(e)
	}
	if _, e = s.PhoneRequest(cmd, "", true); !errors.Is(e, ErrPhoneConflict) {
		t.Fatal(e)
	}
	if r, e = s.PhoneRequest(PhoneCommand{Op: "poll", Device: two}, other, false); e != nil || len(r.Device.Drafts) != 0 {
		t.Fatal(e)
	}
	if _, e = s.PhoneRequest(PhoneCommand{Op: "poll", Device: one}, other, false); !errors.Is(e, ErrPhoneAuth) {
		t.Fatal(e)
	}
	s = NewStore(s.open) // Neustart mit demselben Datenvolume.
	open := PhoneCommand{Op: "open", Device: one, ID: d.ID, Revision: 1}
	if _, e = s.PhoneRequest(open, key, false); !errors.Is(e, ErrPhoneConflict) {
		t.Fatal(e)
	}
	open.Revision = 2
	r, e = s.PhoneRequest(open, key, false)
	if e != nil || !r.Device.Drafts[0].Opened || r.Device.Drafts[0].Text != cmd.Text {
		t.Fatal(e)
	}
	if _, e = s.PhoneRequest(PhoneCommand{Op: "revoke", Device: one}, "", true); e != nil {
		t.Fatal(e)
	}
	if _, e = s.PhoneRequest(open, key, false); !errors.Is(e, ErrPhoneAuth) {
		t.Fatal(e)
	}
	if _, e = s.PhoneRequest(PhoneCommand{Op: "pair", Name: strings.Repeat("x", 90)}, "", true); e == nil {
		t.Fatal("Name zu lang")
	}
}
