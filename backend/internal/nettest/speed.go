package nettest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Cloudflare is the speed test of TitanOS by default (owner 29.11.2026:
// "Beides wählbar" – Cloudflare, or the person's own server).
const Cloudflare = "https://speed.cloudflare.com"

// SpeedTime bounds one speed test from the first request to the last byte.
const SpeedTime = 45 * time.Second

// ErrBusy is a speed test while another one runs on the NAS.
var ErrBusy = errors.New("a speed test is running on the NAS already; try again in a minute")

// Plan is how much a speed test moves: the sizes of the downloads and
// uploads in bytes, one after the other, smallest first. A size is only
// tried while the one before took less than Long, so a slow line moves far
// less than the sum. The default moves at most 86 MB down and 41 MB up.
type Plan struct {
	Pings     int
	Downloads []int64
	Uploads   []int64
	Long      time.Duration
	Total     time.Duration
	// Progress hears the stage: "latency", "download", "upload".
	Progress func(stage string) `json:"-"`
}

// DefaultPlan is the plan of the Agent's speed test.
var DefaultPlan = Plan{
	Pings:     10,
	Downloads: []int64{1_000_000, 10_000_000, 25_000_000, 50_000_000},
	Uploads:   []int64{1_000_000, 5_000_000, 10_000_000, 25_000_000},
	Long:      3 * time.Second,
	Total:     SpeedTime,
}

// Max is the most bytes a plan can move down and up.
func (p Plan) Max() (down, up int64) {
	for _, n := range p.Downloads {
		down += n
	}
	for _, n := range p.Uploads {
		up += n
	}
	return
}

// Speed is the result of one speed test.
type Speed struct {
	// Server is "cloudflare" or "own"; Name the host of the own server or
	// "Cloudflare", Location the Cloudflare site that answered (FRA …).
	Server        string  `json:"server"`
	Name          string  `json:"name"`
	Location      string  `json:"location,omitempty"`
	DownloadMbps  float64 `json:"downloadMbps"`
	UploadMbps    float64 `json:"uploadMbps"`
	LatencyMs     float64 `json:"latencyMs"`
	JitterMs      float64 `json:"jitterMs"`
	DownloadBytes int64   `json:"downloadBytes"`
	UploadBytes   int64   `json:"uploadBytes"`
	Seconds       float64 `json:"seconds"`
	// Partial says the time ran out before every phase was measured.
	Partial bool `json:"partial,omitempty"`
}

var speedMu sync.Mutex

// endpoints are the addresses of one server.
type endpoints struct {
	ping, upload string
	down         func(n int64) string
	server, name string
}

// Measure runs one speed test against own (a LibreSpeed address) or, when
// own is empty, against Cloudflare. client nil uses a client of its own:
// no proxy, no compression, no redirects, no cookies.
func Measure(ctx context.Context, client *http.Client, own string, plan Plan) (Speed, error) {
	return measure(ctx, client, own, endpoints{}, plan)
}

func measure(ctx context.Context, client *http.Client, own string, ep endpoints, plan Plan) (Speed, error) {
	if !speedMu.TryLock() {
		return Speed{}, ErrBusy
	}
	defer speedMu.Unlock()
	if plan.Total <= 0 || plan.Total > SpeedTime {
		plan.Total = SpeedTime
	}
	ctx, cancel := context.WithTimeout(ctx, plan.Total)
	defer cancel()
	if client == nil {
		client = speedClient()
	}
	start := time.Now()
	var err error
	switch {
	case ep.ping != "":
	case own == "":
		ep = cloudflare(Cloudflare)
	default:
		if ep, err = libreSpeed(ctx, client, own); err != nil {
			return Speed{Server: "own"}, err
		}
	}
	res := Speed{Server: ep.server, Name: ep.name}
	m := &meter{client: client}
	stage := func(s string) {
		if plan.Progress != nil {
			plan.Progress(s)
		}
	}
	stage("latency")
	lat, loc, err := m.latency(ctx, ep.ping, max(3, plan.Pings))
	if err != nil {
		return res, fmt.Errorf("the speed test server did not answer: %w", err)
	}
	res.LatencyMs, res.JitterMs, res.Location = round(lat.ms, 1), round(lat.jitter, 1), loc
	rtt := time.Duration(lat.ms * float64(time.Millisecond))
	stage("download")
	res.DownloadMbps, res.DownloadBytes, err = m.phase(ctx, plan, plan.Downloads, rtt, func(n int64) (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, ep.down(n), nil)
	})
	if err != nil && res.DownloadBytes == 0 {
		return res, fmt.Errorf("the download could not be measured: %w", err)
	}
	if ctx.Err() == nil {
		stage("upload")
		res.UploadMbps, res.UploadBytes, err = m.phase(ctx, plan, plan.Uploads, rtt, func(n int64) (*http.Request, error) {
			r, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.upload, &filler{left: n})
			if err == nil {
				r.ContentLength = n
				r.Header.Set("Content-Type", "application/octet-stream")
			}
			return r, err
		})
		if err != nil && res.UploadBytes == 0 && ctx.Err() == nil {
			return res, fmt.Errorf("the upload could not be measured: %w", err)
		}
	}
	res.Partial = ctx.Err() != nil || res.UploadMbps == 0
	res.Seconds = round(time.Since(start).Seconds(), 1)
	return res, nil
}

func speedClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return &http.Client{
		Transport: &http.Transport{
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
			DisableCompression:    true,
			ForceAttemptHTTP2:     true,
			MaxIdleConnsPerHost:   2,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirects are not followed") },
	}
}

func cloudflare(base string) endpoints {
	return endpoints{
		ping:   base + "/__down?bytes=0",
		upload: base + "/__up",
		down:   func(n int64) string { return base + "/__down?bytes=" + strconv.FormatInt(n, 10) },
		server: "cloudflare", name: "Cloudflare",
	}
}

// libreSpeed finds the layout of a LibreSpeed server: the PHP backend of
// the stock image (backend/empty.php, backend/garbage.php?ckSize=MiB), or
// the Go and Rust servers (empty, garbage at the address or below backend/).
func libreSpeed(ctx context.Context, client *http.Client, raw string) (endpoints, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return endpoints{}, errors.New("the address of the own speed test server is not valid")
	}
	base := strings.TrimRight(u.Scheme+"://"+u.Host+u.EscapedPath(), "/")
	for _, l := range [][2]string{{"backend/empty.php", "backend/garbage.php"}, {"empty", "garbage"}, {"backend/empty", "backend/garbage"}} {
		empty, garbage := base+"/"+l[0], base+"/"+l[1]
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, empty, nil)
		if err != nil {
			return endpoints{}, err
		}
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		res, err := client.Do(req.WithContext(pctx))
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
			res.Body.Close()
		}
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return endpoints{}, ctx.Err()
			}
			// The host does not answer at all: no other layout will.
			return endpoints{}, fmt.Errorf("the own speed test server %s does not answer", u.Host)
		}
		if res.StatusCode != http.StatusOK {
			continue
		}
		return endpoints{
			ping:   empty,
			upload: empty,
			down: func(n int64) string {
				return garbage + "?ckSize=" + strconv.FormatInt(max(1, n>>20), 10)
			},
			server: "own", name: u.Host,
		}, nil
	}
	return endpoints{}, fmt.Errorf("%s is no LibreSpeed server (no empty/garbage endpoints)", u.Host)
}

type meter struct{ client *http.Client }

type latency struct{ ms, jitter float64 }

var serverTiming = regexp.MustCompile(`;dur=([\d.]+)`)

// latency is the median time to the first byte of empty answers (after a
// first request that opens the connection), less the time the server says
// it took; jitter the mean difference between neighbouring samples.
func (m *meter) latency(ctx context.Context, address string, n int) (latency, string, error) {
	var samples []float64
	location := ""
	for i := 0; i <= n && ctx.Err() == nil; i++ {
		var first time.Time
		trace := &httptrace.ClientTrace{GotFirstResponseByte: func() { first = time.Now() }}
		target := address
		if !strings.Contains(target, "__down") {
			target += sep(target) + "r=" + strconv.Itoa(i)
		}
		req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, target, nil)
		if err != nil {
			return latency{}, "", err
		}
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("User-Agent", "TitanOS")
		start := time.Now()
		res, err := m.client.Do(req)
		if err != nil {
			return latency{}, "", err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return latency{}, "", fmt.Errorf("status %d", res.StatusCode)
		}
		if location == "" {
			location = cfLocation(res.Header)
		}
		if i == 0 || first.IsZero() {
			continue
		}
		ms := float64(first.Sub(start).Microseconds()) / 1000
		// Cloudflare names its own time (cfRequestDuration, or now
		// cfSpeedEdge and cfSpeedWorker): one after the other, so the sum.
		server := 0.0
		for _, s := range serverTiming.FindAllStringSubmatch(strings.Join(res.Header.Values("Server-Timing"), ","), -1) {
			if d, err := strconv.ParseFloat(s[1], 64); err == nil {
				server += d
			}
		}
		if server < ms {
			ms -= server
		}
		samples = append(samples, ms)
	}
	if len(samples) == 0 {
		return latency{}, "", errors.New("no answer in time")
	}
	jitter := 0.0
	for i := 1; i < len(samples); i++ {
		d := samples[i] - samples[i-1]
		if d < 0 {
			d = -d
		}
		jitter += d
	}
	if len(samples) > 1 {
		jitter /= float64(len(samples) - 1)
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)
	return latency{ms: sorted[len(sorted)/2], jitter: jitter}, location, nil
}

// cfLocation is the Cloudflare site of an answer ("FRA"), from cf-ray or
// the colo header; never the public address of the NAS.
func cfLocation(h http.Header) string {
	if c := strings.TrimSpace(h.Get("Cf-Meta-Colo")); isCode(c) {
		return c
	}
	if ray := h.Get("Cf-Ray"); strings.Contains(ray, "-") {
		if c := ray[strings.LastIndex(ray, "-")+1:]; isCode(c) {
			return c
		}
	}
	return ""
}

func isCode(s string) bool {
	if len(s) < 3 || len(s) > 4 {
		return false
	}
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func sep(address string) string {
	if strings.Contains(address, "?") {
		return "&"
	}
	return "?"
}

// phase moves the sizes of a plan one after the other while there is time
// and the last one was quick, and returns the best rate in Mbit/s and the
// bytes moved.
func (m *meter) phase(ctx context.Context, plan Plan, sizes []int64, rtt time.Duration, build func(int64) (*http.Request, error)) (float64, int64, error) {
	best, moved := 0.0, int64(0)
	var lastErr error
	for _, n := range sizes {
		if ctx.Err() != nil {
			break
		}
		req, err := build(n)
		if err != nil {
			return best, moved, err
		}
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("User-Agent", "TitanOS")
		start := time.Now()
		res, err := m.client.Do(req)
		got := int64(0)
		if err == nil {
			got, err = io.Copy(io.Discard, io.LimitReader(res.Body, n+1<<20))
			res.Body.Close()
			if err == nil && res.StatusCode != http.StatusOK {
				err = fmt.Errorf("status %d", res.StatusCode)
			}
		}
		took := time.Since(start)
		if f, ok := req.Body.(*filler); ok {
			// An upload counts what went out, also when it failed.
			got = n - f.left
		}
		moved += got
		if err != nil {
			lastErr = err
			break
		}
		// One round trip is the request, not the transfer.
		spent := max(took-rtt, took/2)
		if mbps := float64(got*8) / spent.Seconds() / 1e6; got > 0 && mbps > best {
			best = round(mbps, 1)
		}
		if plan.Long > 0 && took >= plan.Long {
			break
		}
	}
	return best, moved, lastErr
}

// filler is the body of an upload: bytes that do not compress, the same
// for every test, never data of the NAS.
type filler struct {
	left int64
	pos  int
}

var fill = func() []byte {
	b := make([]byte, 64<<10)
	x := uint32(2463534242)
	for i := range b {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		b[i] = byte(x)
	}
	return b
}()

// Close lets the request keep the filler itself as its body, so that
// phase can count what was sent.
func (f *filler) Close() error { return nil }

func (f *filler) Read(p []byte) (int, error) {
	if f.left <= 0 {
		return 0, io.EOF
	}
	n := 0
	for n < len(p) && f.left > 0 {
		c := copy(p[n:], fill[f.pos:])
		if int64(c) > f.left {
			c = int(f.left)
		}
		n += c
		f.left -= int64(c)
		f.pos = (f.pos + c) % len(fill)
	}
	return n, nil
}
