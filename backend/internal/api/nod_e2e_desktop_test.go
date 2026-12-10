package api

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// e2eDesktop (2.01, part of TestNodE2E) does with the real Nod server what
// Nod's desktop app does after "Connect to a server" (Nod v0.10.13,
// desktop/main/main.mjs): checkRemoteConnection asks GET /api/session with
// the token as Bearer (no redirect, a JSON with user.id and a boolean
// settings.onboardingCompleted), then the window sends the Bearer with its
// pages, fetch and EventSource (/api/events). The client here comes like
// the app: by the Nod's name with TitanOS's certificate authority trusted,
// no pass of TitanOS, only the desktop key. It switches the desktop access
// on over the API as the account itself and returns the key for the
// browser part (test-nod-e2e.mjs).
func e2eDesktop(t *testing.T, ts *testServer, nodURL string, port int, caPEM []byte) string {
	t.Helper()
	same := func(method, path string, in any) (int, []byte) {
		data, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, ts.url+path, strings.NewReader(string(data)))
		req.Header.Set("Origin", ts.url)
		req.Header.Set("Content-Type", "application/json")
		res, err := ts.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, out
	}
	var on struct {
		Enabled bool   `json:"enabled"`
		Address string `json:"address"`
		Key     string `json:"key"`
	}
	code, body := same("PUT", "/api/v1/nod/desktop", map[string]any{"enabled": true})
	if json.Unmarshal(body, &on); code != 200 || !on.Enabled || on.Address != nodURL {
		t.Fatalf("desktop access on: %d %s (want address %s)", code, body, nodURL)
	}

	host := strings.TrimPrefix(nodURL, "https://")
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool},
			// The name resolves to this machine, as mDNS or a hosts line would.
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
			},
		},
		// redirect: 'manual' in the desktop app.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       20 * time.Second,
	}
	get := func(path, key string, header map[string]string) (*http.Response, []byte) {
		req, _ := http.NewRequest("GET", nodURL+path, nil)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		for k, v := range header {
			req.Header.Set(k, v)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		return res, out
	}
	// checkRemoteConnection.
	session := func(key string) (int, string) {
		res, body := get("/api/session", key, nil)
		if res.StatusCode != 200 {
			return res.StatusCode, ""
		}
		var s struct {
			User     struct{ ID string } `json:"user"`
			Settings struct {
				Onboarding *bool `json:"onboardingCompleted"`
			} `json:"settings"`
		}
		if err := json.Unmarshal(body, &s); err != nil || s.User.ID == "" || s.Settings.Onboarding == nil {
			t.Fatalf("/api/session is not what the desktop app takes: %s", body)
		}
		return 200, s.User.ID
	}
	code, owner := session(on.Key)
	if code != 200 {
		t.Fatalf("/api/session with the desktop key: %d", code)
	}
	t.Logf("desktop app: /api/session 200, user %s, on %s", owner, host)
	// Without anything, with a wrong key, with a key of the wrong form.
	for _, key := range []string{"", strings.Repeat("x", 43), "Bearer"} {
		if code, _ := session(key); code != http.StatusForbidden && code != http.StatusUnauthorized {
			t.Fatalf("/api/session with %q: %d", key, code)
		}
	}
	// The window's page: Nod's HTML, without the bridge of TitanOS (the
	// desktop app brings window.nodDesktop itself).
	res, page := get("/", on.Key, map[string]string{"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document", "Accept": "text/html"})
	if res.StatusCode != 200 || !strings.Contains(strings.ToLower(string(page)), "<html") || strings.Contains(string(page), "/.titanos/desktop.js") {
		t.Fatalf("page: %d %.200s", res.StatusCode, page)
	}
	// A fetch of the page, with the Origin of the name.
	if res, body := get("/api/state", on.Key, map[string]string{"Origin": nodURL, "Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "same-origin"}); res.StatusCode != 200 {
		t.Fatalf("fetch with Origin: %d %s", res.StatusCode, body)
	}
	// EventSource: /api/events streams.
	req, _ := http.NewRequest("GET", nodURL+"/api/events?account="+owner, nil)
	req.Header.Set("Authorization", "Bearer "+on.Key)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Origin", nodURL)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	stream, err := client.Do(req.WithContext(ctx))
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	if stream.StatusCode != 200 || !strings.HasPrefix(stream.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("events: %d %s", stream.StatusCode, stream.Header.Get("Content-Type"))
	}
	line, err := bufio.NewReader(stream.Body).ReadString('\n')
	stream.Body.Close()
	cancel()
	if err != nil {
		t.Fatalf("events: no first line: %v", err)
	}
	t.Logf("desktop app: /api/events streams (%q)", strings.TrimSpace(line))
	// Renew: the old key stops at once, the new one works.
	var renewed struct {
		Key string `json:"key"`
	}
	code, body = same("POST", "/api/v1/nod/desktop/renew", nil)
	if json.Unmarshal(body, &renewed); code != 200 || renewed.Key == "" || renewed.Key == on.Key {
		t.Fatalf("renew: %d %s", code, body)
	}
	if code, _ := session(on.Key); code != http.StatusUnauthorized {
		t.Fatalf("old key after renewing: %d", code)
	}
	if code, _ := session(renewed.Key); code != 200 {
		t.Fatalf("new key: %d", code)
	}
	// Off and on again: off refuses, on gives a new key.
	same("PUT", "/api/v1/nod/desktop", map[string]any{"enabled": false})
	if code, _ := session(renewed.Key); code == 200 {
		t.Fatalf("desktop access off: %d", code)
	}
	code, body = same("PUT", "/api/v1/nod/desktop", map[string]any{"enabled": true})
	if json.Unmarshal(body, &on); code != 200 || on.Key == "" {
		t.Fatalf("on again: %d %s", code, body)
	}
	if code, _ := session(on.Key); code != 200 {
		t.Fatalf("key after on again: %d", code)
	}
	t.Logf("desktop app: wrong, old and switched-off keys refused; renewed and new keys work")
	return on.Key
}

// e2eDesktopIP (2.02, owner 11.12.2026: "Could not reach your server
// (ENOTFOUND)") connects like Nod's desktop app to the desktop port by
// the NAS's address: no name, nothing to resolve, the authority's
// certificate naming the address. Nod (the real server) gets its name as
// Host and Origin from the proxy.
func e2eDesktopIP(t *testing.T, base, key string, caPEM []byte) {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)
	client := &http.Client{
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       20 * time.Second,
	}
	get := func(path, key string, header map[string]string) (*http.Response, []byte) {
		req, _ := http.NewRequest("GET", base+path, nil)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		for k, v := range header {
			req.Header.Set(k, v)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s%s: %v", base, path, err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		return res, out
	}
	res, body := get("/api/session", key, nil)
	var s struct {
		User     struct{ ID string } `json:"user"`
		Settings struct {
			Onboarding *bool `json:"onboardingCompleted"`
		} `json:"settings"`
	}
	if res.StatusCode != 200 || json.Unmarshal(body, &s) != nil || s.User.ID == "" || s.Settings.Onboarding == nil {
		t.Fatalf("desktop port %s: /api/session %d %s", base, res.StatusCode, body)
	}
	t.Logf("desktop port: /api/session 200 by %s, user %s", base, s.User.ID)
	if res, page := get("/", key, map[string]string{"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document", "Accept": "text/html"}); res.StatusCode != 200 || !strings.Contains(strings.ToLower(string(page)), "<html") || strings.Contains(string(page), "/.titanos/desktop.js") {
		t.Fatalf("desktop port page: %d %.200s", res.StatusCode, page)
	}
	if res, body := get("/api/state", key, map[string]string{"Origin": base, "Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "same-origin"}); res.StatusCode != 200 {
		t.Fatalf("desktop port fetch with the address as Origin: %d %s", res.StatusCode, body)
	}
	if res, _ := get("/api/state", key, map[string]string{"Origin": "https://evil.example"}); res.StatusCode != http.StatusForbidden {
		t.Fatalf("desktop port with a foreign Origin: %d", res.StatusCode)
	}
	req, _ := http.NewRequest("GET", base+"/api/events?account="+s.User.ID, nil)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Origin", base)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	stream, err := client.Do(req.WithContext(ctx))
	if err != nil || stream.StatusCode != 200 {
		t.Fatalf("desktop port events: %v", err)
	}
	line, err := bufio.NewReader(stream.Body).ReadString('\n')
	stream.Body.Close()
	if err != nil {
		t.Fatalf("desktop port events: %v", err)
	}
	t.Logf("desktop port: /api/events streams (%q)", strings.TrimSpace(line))
	for _, k := range []string{"", strings.Repeat("x", 43)} {
		if res, _ := get("/api/session", k, nil); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("desktop port with key %q: %d", k, res.StatusCode)
		}
	}
	// Without the authority the TLS handshake fails, as in the app before
	// ca.cer is installed.
	if _, err := (&http.Client{Timeout: 10 * time.Second}).Get(base + "/api/session"); err == nil {
		t.Fatal("desktop port: a client without the authority got through")
	}
	t.Logf("desktop port: no key and a wrong key refused, a client without the authority refused")
}
