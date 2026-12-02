package proto

import "testing"

func TestValidHost(t *testing.T) {
	for _, h := range []string{"nod-ab12.titan.local", "nod-ab12.titan.local:8443", "nod-x.nas.example.de"} {
		if !ValidHost(h) {
			t.Errorf("%q refused", h)
		}
	}
	for _, h := range []string{"", "nod", "NOD.titan.local", "nod.titan.local:0", "nod.titan.local:65536", "nod.titan.local:08443",
		"nod.titan.local,MAP * evil", "nod .titan.local", "*.titan.local", "-nod.titan.local", "nod.titan.local:", "[::1]:443", "1.2.3.4:x", "172.20.0.3", "172.20.0.3:4310"} {
		if ValidHost(h) {
			t.Errorf("%q accepted", h)
		}
	}
}
