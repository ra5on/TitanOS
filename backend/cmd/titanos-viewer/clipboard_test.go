package main

import (
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/viewer/proto"
)

// 2.02: the keys after which the agent answers with the clipboard.
func TestIsCopyKey(t *testing.T) {
	for _, c := range []struct {
		code string
		mods proto.Mods
		down bool
		want bool
	}{
		{"KeyC", proto.Mods{Ctrl: true}, true, true},
		{"KeyX", proto.Mods{Ctrl: true}, true, true},
		{"KeyC", proto.Mods{Meta: true}, true, true},
		{"Insert", proto.Mods{Ctrl: true}, true, true},
		{"KeyC", proto.Mods{Ctrl: true}, false, false},
		{"KeyC", proto.Mods{}, true, false},
		{"KeyC", proto.Mods{Ctrl: true, Alt: true}, true, false},
		{"KeyV", proto.Mods{Ctrl: true}, true, false},
		{"Insert", proto.Mods{Shift: true}, true, false},
	} {
		m := proto.ClientMsg{T: proto.MsgKey, Code: c.code, Mods: c.mods, Down: c.down}
		if got := isCopyKey(&m); got != c.want {
			t.Errorf("%s %+v down=%v: %v, want %v", c.code, c.mods, c.down, got, c.want)
		}
	}
}
