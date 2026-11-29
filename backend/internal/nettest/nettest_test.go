package nettest

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHost(t *testing.T) {
	good := map[string]string{
		"example.org":       "example.org",
		" Example.ORG. ":    "example.org",
		"192.168.1.1":       "192.168.1.1",
		"2001:db8::1":       "2001:db8::1",
		"[2001:db8::1]":     "2001:db8::1",
		"münchen.de":        "xn--mnchen-3ya.de",
		"nas":               "nas",
		"my-host.fritz.box": "my-host.fritz.box",
		"::ffff:192.0.2.1":  "192.0.2.1",
		"deadbeef":          "deadbeef",
	}
	for in, want := range good {
		if got, err := Host(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "-c 100 x", "--help", "a b", "x;rm", "$(id)", "x/y", "http://example.org", "0.0.0.0", "::", "224.0.0.1", "255.255.255.255",
		"fe80::1%eth0", "1.2.3", "300.1.1.1", "0x7f000001", "017700000001", "2130706433", "x.0x7f", "192.168.1.255", "::ffff:255.255.255.255", "::ffff:224.0.0.1", "-x.org", "x-.org", strings.Repeat("a", 64) + ".org", strings.Repeat("a.", 130) + "org", "a..b", "ex_ample.org"} {
		if got, err := Host(bad); err == nil {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}

func TestPublic(t *testing.T) {
	for _, a := range []string{"1.1.1.1", "93.184.215.14", "2606:4700::1111", "::ffff:8.8.8.8"} {
		if !Public(netip.MustParseAddr(a)) {
			t.Errorf("%s not public", a)
		}
	}
	for _, a := range []string{"192.168.1.1", "10.0.0.1", "172.16.0.1", "127.0.0.1", "169.254.1.1", "100.64.0.1", "100.100.100.100", "fd7a:115c:a1e0::1", "fe80::1", "::1", "::ffff:192.168.1.1"} {
		if Public(netip.MustParseAddr(a)) {
			t.Errorf("%s public", a)
		}
	}
}

func TestParsePing(t *testing.T) {
	out := "PING 1.1.1.1 (1.1.1.1) 56(84) bytes of data.\n\n--- 1.1.1.1 ping statistics ---\n4 packets transmitted, 3 received, 25% packet loss, time 1503ms\nrtt min/avg/max/mdev = 11.812/12.301/13.104/0.512 ms\n"
	p, err := parsePing(out)
	if err != nil || p.Sent != 4 || p.Received != 3 || p.Loss != 25 || p.MinMs != 11.81 || p.AvgMs != 12.3 || p.MaxMs != 13.1 || !p.Reachable {
		t.Fatalf("%+v %v", p, err)
	}
	none := "--- 10.9.9.9 ping statistics ---\n4 packets transmitted, 0 received, 100% packet loss, time 3055ms\n"
	if p, err := parsePing(none); err != nil || p.Received != 0 || p.Loss != 100 || p.Reachable {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := parsePing("ping: socket: Operation not permitted"); err == nil {
		t.Fatal("no summary accepted")
	}
}

// The loopback answers on every machine that can ping at all; a machine
// without any way to ping skips.
func TestRunLoopback(t *testing.T) {
	p, err := Run(t.Context(), "127.0.0.1")
	if err != nil {
		t.Skip("no ping here:", err)
	}
	if !p.Reachable || p.Sent != PingCount || p.Received != PingCount || p.Address != "127.0.0.1" || p.Method == "" {
		t.Fatalf("%+v", p)
	}
	if _, err := Run(t.Context(), "-f 127.0.0.1"); err == nil {
		t.Fatal("option accepted")
	}
}

type fakeServer struct {
	down, up, pings atomic.Int64
	slow            time.Duration
}

func (f *fakeServer) cloudflare() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/__down", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "identity" || r.Header.Get("Cookie") != "" || r.URL.Query().Has("measId") {
			http.Error(w, "unexpected request", 400)
			return
		}
		n, _ := strconv.ParseInt(r.URL.Query().Get("bytes"), 10, 64)
		if n == 0 {
			f.pings.Add(1)
		}
		w.Header().Set("Server-Timing", "cfRequestDuration;dur=0.5")
		w.Header().Set("Cf-Ray", "8f00aa11bb22cc33-FRA")
		w.Header().Set("Cf-Meta-Ip", "203.0.113.7")
		time.Sleep(f.slow)
		f.down.Add(n)
		_, _ = io.CopyN(w, zero{}, n)
	})
	mux.HandleFunc("/__up", func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		time.Sleep(f.slow)
		f.up.Add(n)
	})
	return mux
}

type zero struct{}

func (zero) Read(p []byte) (int, error) { clear(p); return len(p), nil }

var small = Plan{Pings: 4, Downloads: []int64{100_000, 400_000}, Uploads: []int64{100_000, 300_000}, Total: 20 * time.Second}

func TestMeasureCloudflare(t *testing.T) {
	f := &fakeServer{}
	srv := httptest.NewServer(f.cloudflare())
	defer srv.Close()
	ep := cloudflare(srv.URL)
	res, err := measureWith(t.Context(), ep, small)
	if err != nil {
		t.Fatal(err)
	}
	if res.Server != "cloudflare" || res.Location != "FRA" || res.DownloadMbps <= 0 || res.UploadMbps <= 0 || res.Partial {
		t.Fatalf("%+v", res)
	}
	if res.DownloadBytes != 500_000 || res.UploadBytes != 400_000 || f.down.Load() != 500_000 || f.up.Load() != 400_000 {
		t.Fatalf("bytes: %+v down %d up %d", res, f.down.Load(), f.up.Load())
	}
	if f.pings.Load() != 5 {
		t.Fatalf("pings %d", f.pings.Load())
	}
}

// A slow line stops after the first size that takes long, and the whole
// test never runs longer than its time.
func TestMeasureBounded(t *testing.T) {
	f := &fakeServer{slow: 30 * time.Millisecond}
	srv := httptest.NewServer(f.cloudflare())
	defer srv.Close()
	plan := small
	plan.Long = time.Millisecond
	res, err := measureWith(t.Context(), cloudflare(srv.URL), plan)
	if err != nil || res.DownloadBytes != 100_000 || res.UploadBytes != 100_000 {
		t.Fatalf("%+v %v", res, err)
	}
	f.slow = 300 * time.Millisecond
	plan = small
	plan.Total = 800 * time.Millisecond
	start := time.Now()
	res, _ = measureWith(t.Context(), cloudflare(srv.URL), plan)
	if time.Since(start) > 3*time.Second || !res.Partial && res.UploadMbps > 0 && res.DownloadBytes == 500_000 {
		t.Fatalf("not bounded: %+v after %s", res, time.Since(start))
	}
}

func TestMeasureBusy(t *testing.T) {
	speedMu.Lock()
	defer speedMu.Unlock()
	if _, err := Measure(t.Context(), nil, "", small); err != ErrBusy {
		t.Fatal(err)
	}
}

func TestMeasureLibreSpeed(t *testing.T) {
	for _, layout := range []string{"/speed/backend/empty.php", "/speed/empty"} {
		var down, up atomic.Int64
		mux := http.NewServeMux()
		garbage := strings.Replace(layout, "empty", "garbage", 1)
		mux.HandleFunc(layout, func(w http.ResponseWriter, r *http.Request) {
			n, _ := io.Copy(io.Discard, r.Body)
			up.Add(n)
		})
		mux.HandleFunc(garbage, func(w http.ResponseWriter, r *http.Request) {
			ck, _ := strconv.ParseInt(r.URL.Query().Get("ckSize"), 10, 64)
			down.Add(ck << 20)
			_, _ = io.CopyN(w, zero{}, ck<<20)
		})
		srv := httptest.NewServer(mux)
		plan := Plan{Pings: 3, Downloads: []int64{1 << 20, 2 << 20}, Uploads: []int64{100_000}, Total: 20 * time.Second}
		res, err := Measure(t.Context(), srv.Client(), srv.URL+"/speed/", plan)
		srv.Close()
		if err != nil || res.Server != "own" || res.Name != strings.TrimPrefix(srv.URL, "http://") || res.DownloadBytes != 3<<20 || res.UploadBytes != 100_000 || down.Load() != 3<<20 || up.Load() != 100_000 {
			t.Fatalf("%s: %+v %v", layout, res, err)
		}
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := Measure(t.Context(), srv.Client(), srv.URL, small); err == nil || !strings.Contains(err.Error(), "no LibreSpeed") {
		t.Fatal(err)
	}
}

func TestFromHost(t *testing.T) {
	a := netip.MustParseAddr("192.0.2.1")
	if !fromHost(&net.UDPAddr{IP: net.ParseIP("192.0.2.1")}, a) || !fromHost(&net.IPAddr{IP: net.ParseIP("::ffff:192.0.2.1")}, a) {
		t.Fatal("own reply refused")
	}
	if fromHost(&net.IPAddr{IP: net.ParseIP("192.0.2.2")}, a) || fromHost(nil, a) {
		t.Fatal("reply of another host accepted")
	}
}

// An upload the server refuses still counts what went out.
func TestUploadCountsSent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.CopyN(io.Discard, r.Body, 50_000)
		http.Error(w, "too large", http.StatusRequestEntityTooLarge)
	}))
	defer srv.Close()
	m := &meter{client: srv.Client()}
	_, moved, err := m.phase(t.Context(), small, []int64{300_000}, 0, func(n int64) (*http.Request, error) {
		r, err := http.NewRequest(http.MethodPost, srv.URL, &filler{left: n})
		if err == nil {
			r.ContentLength = n
		}
		return r, err
	})
	if err == nil || moved < 50_000 || moved > 300_000 {
		t.Fatalf("moved %d, %v", moved, err)
	}
}

func TestFiller(t *testing.T) {
	b, _ := io.ReadAll(&filler{left: 200_000})
	if len(b) != 200_000 || strings.Count(string(b[:4096]), "\x00") > 64 {
		t.Fatal(len(b))
	}
}

// One real run against Cloudflare with small sizes and a real ping, only
// with TITANOS_REAL_NET=1 (never in CI).
func TestRealNetwork(t *testing.T) {
	if os.Getenv("TITANOS_REAL_NET") != "1" {
		t.Skip("set TITANOS_REAL_NET=1")
	}
	p, err := Run(t.Context(), "one.one.one.one")
	t.Logf("ping: %+v %v", p, err)
	res, err := Measure(context.Background(), nil, "", Plan{Pings: 5, Downloads: []int64{1_000_000, 5_000_000}, Uploads: []int64{1_000_000, 2_000_000}, Total: 30 * time.Second})
	t.Logf("speed: %+v %v", res, err)
	if err != nil || res.DownloadMbps <= 0 || res.UploadMbps <= 0 {
		t.Fatal("real speed test failed")
	}
}

func measureWith(ctx context.Context, ep endpoints, plan Plan) (Speed, error) {
	return measure(ctx, nil, "", ep, plan)
}
