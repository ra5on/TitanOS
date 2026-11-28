package viewer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/docker"
)

// 1.41 (§127-3): the label "https://[host]:3003" makes the view speak HTTPS
// even without an HTTPS name, and a port that answers TLS is found by itself.
func TestTargetSchemeFromLabelAndPort(t *testing.T) {
	bambu := []docker.AppEndpoint{{ID: "b", State: "running", NetworkMode: "bridge", WebUI: "https://[host]:3003",
		Ports: []docker.Port{{Host: 3002, Container: 3000, Protocol: "tcp"}, {Host: 3003, Container: 3001, Protocol: "tcp"}}}}
	got, err := pickTarget(bambu, 0)
	if err != nil || got.port != 3001 || !got.https {
		t.Fatalf("bambu: %+v %v", got, err)
	}
	plain := []docker.AppEndpoint{{ID: "p", State: "running", NetworkMode: "bridge", WebUI: "8580",
		Ports: []docker.Port{{Host: 8580, Container: 8080, Protocol: "tcp"}}}}
	if got, err := pickTarget(plain, 0); err != nil || got.https {
		t.Fatalf("plain: %+v %v", got, err)
	}
	tlsApp := httptest.NewTLSServer(http.NotFoundHandler())
	defer tlsApp.Close()
	if appKeyPin(context.Background(), strings.TrimPrefix(tlsApp.URL, "https://")) == "" {
		t.Fatal("a TLS port gives no key")
	}
	plainApp := httptest.NewServer(http.NotFoundHandler())
	defer plainApp.Close()
	if appKeyPin(context.Background(), strings.TrimPrefix(plainApp.URL, "http://")) != "" {
		t.Fatal("a plain port gives a key")
	}
}
