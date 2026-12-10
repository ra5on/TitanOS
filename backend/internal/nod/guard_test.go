package nod

import (
	"strings"
	"testing"
)

func TestGuardScript(t *testing.T) {
	s := guardScript()
	for _, want := range []string{
		"delete table inet titanos_nod",
		`iifname "tnb*" ct state established,related accept`,
		`iifname "tnb*" drop`,
		`iifname "tnb*" ip daddr { 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16, 100.64.0.0/10, 127.0.0.0/8 } drop`,
		"hook forward priority -10",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("guard lacks %q:\n%s", want, s)
		}
	}
	if len(BrowserBridge("a1b2c3d4e5")) > 15 || !strings.HasPrefix(BrowserBridge("a1b2c3d4e5"), browserPrefix) {
		t.Error("bridge name")
	}
}
