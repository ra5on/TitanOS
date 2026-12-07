package api

import (
	"testing"
)

// 1.92: Home Assistant asked the old Agent with a key and an account; Kyce
// takes both over once, so Home Assistant needs no new key.
func TestKyceAdoptsOldAssist(t *testing.T) {
	ts := newTestServerWith(t, func(o *Options) {
		if err := o.Store.Write(oldAgentSettings, []byte(`{"homeassistant":{"assist":true,"assistAs":"alex","assistKey":"old-key"}}`)); err != nil {
			t.Fatal(err)
		}
	})
	v := ts.server.kyceApp()
	if v.Assist != "alex" || v.AssistKey != "old-key" {
		t.Fatalf("not taken over: %+v", v)
	}
	var saved kyceAppSettings
	if err := ts.store.ReadJSON(kyceAppFile, &saved); err != nil || saved.AssistKey != "old-key" {
		t.Fatalf("not written: %v %+v", err, saved)
	}
}

// Without Assist switched on in the old settings nothing is taken over.
func TestKyceAdoptsNoOldAssistWhenOff(t *testing.T) {
	ts := newTestServerWith(t, func(o *Options) {
		if err := o.Store.Write(oldAgentSettings, []byte(`{"homeassistant":{"assist":false,"assistAs":"alex","assistKey":"old-key"}}`)); err != nil {
			t.Fatal(err)
		}
	})
	if v := ts.server.kyceApp(); v.Assist != "" || v.AssistKey != "" {
		t.Fatalf("taken over: %+v", v)
	}
}
