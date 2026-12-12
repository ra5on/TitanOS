package api

import (
	"encoding/json"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalPhoneEmulatorFixture(t *testing.T) {
	dir := os.Getenv("KYCE_HANDOFF_FIXTURE")
	if dir == "" {
		t.Skip("nur manuelle Emulatorabnahme")
	}
	ts, _ := kyceTestServer(t, &fakeKyceModel{})
	upstream, _ := url.Parse(ts.url)
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	bridge := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/kyce-phone/sync" {
			http.NotFound(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	bridge.Listener.Close()
	var err error
	bridge.Listener, err = net.Listen("tcp", "127.0.0.1:19440")
	if err != nil {
		t.Fatal(err)
	}
	bridge.StartTLS()
	defer bridge.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: bridge.Certificate().Raw})
	if err = os.WriteFile(filepath.Join(dir, "fixture.pem"), cert, 0600); err != nil {
		t.Fatal(err)
	}
	fixture, _ := json.Marshal(map[string]any{"url": ts.url, "cookies": ts.client.Jar.Cookies(upstream)})
	if err = os.WriteFile(filepath.Join(dir, "browser.json"), fixture, 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1800; i++ {
		if _, e := os.Stat(filepath.Join(dir, "done")); e == nil {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatal("Fixture-Zeitlimit")
}
