package appproxy

// Nod's desktop app on a personal name (2.01, owner 10.12.2026; nod.Desktop,
// docs/NOD.md "Desktop-App"). The app has no pass of TitanOS: it brings the
// account's desktop key as "Authorization: Bearer" with every request of
// its window (Nod desktop/main/main.mjs, authenticationHeaders), and with
// the Host and Origin of the name, which is what Nod was started with. The
// proxy lets such a request in only while the account's desktop access is
// on, the key matches (constant time), the account is not locked and still
// owns the name; then the key is replaced by Nod's own token like for a
// browser with the pass. Wrong keys are counted per address and slow the
// next attempts down (auth.Limiter). A browser's pass wins over any Bearer.

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// personalAllower tells whether an account (still) may open a personal name:
// not locked, and the owner of the name (appaccess.Manager.Allows).
type personalAllower interface {
	Allows(user, app string) bool
}

// desktopLimiter is the manager's count of wrong desktop keys per address.
func (m *Manager) desktopLimiter() *auth.Limiter {
	m.desktopOnce.Do(func() { m.desktopFails = auth.NewLimiter() })
	return m.desktopFails
}

// desktopRequest marks a request that came in with the desktop key.
type desktopRequest struct{}

// fromDesktop tells whether a request came in with the desktop key: its
// pages do not get the bridge script, Nod's desktop app has its own.
func fromDesktop(r *http.Request) bool {
	return r != nil && r.Context().Value(desktopRequest{}) != nil
}

// bearer is the token of an Authorization header ("" none).
func bearer(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// desktopGate decides a request of a personal name without the pass that
// brings a Bearer while the desktop access is on. It returns the request
// to go on with, or nil when it answered itself.
func (m *Manager) desktopGate(w http.ResponseWriter, r *http.Request, app string, p Personal, key string) *http.Request {
	limiter := m.desktopLimiter()
	client := "nod-desktop:" + r.RemoteAddr
	if addr, ok := remoteIP(r.RemoteAddr); ok {
		client = "nod-desktop:" + addr.String()
	}
	if wait := limiter.RetryAfter(client); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		http.Error(w, "Too many wrong desktop keys. Try again later.", http.StatusTooManyRequests)
		return nil
	}
	allower, _ := m.Access.(personalAllower)
	match := subtle.ConstantTimeCompare([]byte(key), []byte(p.DesktopKey)) == 1
	if !match || allower == nil || !allower.Allows(p.Owner, app) {
		if !match {
			limiter.Fail(client)
			slog.Warn("app proxy: wrong key of Nod's desktop app", "app", app, "ip", strings.TrimPrefix(client, "nod-desktop:"))
		}
		// A plain answer, never the page of the gate: the desktop app
		// takes 401 as "token rejected" (checkRemoteConnection).
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "This desktop key is not valid.", http.StatusUnauthorized)
		return nil
	}
	limiter.Reset(client)
	return r.WithContext(context.WithValue(r.Context(), desktopRequest{}, true))
}
