package appproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

// 1.41 (§127-3): an app whose port answers HTTPS (Bambu Studio, Selkies) is
// reached over HTTPS although its route names no scheme; a plain HTTP app
// stays HTTP.
func TestRouteFindsHTTPSPort(t *testing.T) {
	m, _ := newTestManager(t)
	tlsApp := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "selkies")
	}))
	t.Cleanup(tlsApp.Close)
	u, _ := url.Parse(tlsApp.URL)
	tlsPort, _ := strconv.Atoi(u.Port())
	plainPort := upstreamPort(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "plain") })
	if err := m.SetRoute("bambu-lab", Route{Enabled: true, Name: "bambu-lab", Port: tlsPort}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetRoute("searxng", Route{Enabled: true, Name: "searxng", Port: plainPort}); err != nil {
		t.Fatal(err)
	}
	h := m.Handler(http.NotFoundHandler())
	for host, want := range map[string]string{"bambu-lab.nas.local": "selkies", "searxng.nas.local": "plain"} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = host
		req.RemoteAddr = "192.168.1.5:5000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 || rec.Body.String() != want {
			t.Errorf("%s: %d %q, want %q", host, rec.Code, rec.Body.String(), want)
		}
	}
}

func TestSpeaksTLSUnknownWhileDown(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.Listener.Addr().String()
	srv.Close()
	if tlsPort, known := speaksTLS(addr); tlsPort || known {
		t.Fatalf("closed port: tls=%v known=%v", tlsPort, known)
	}
}
