package nod

// Nod's desktop app (2.01, owner 10.12.2026: "mit der Nod-Desktop-App für
// Windows mit meinem Nod auf dem NAS verbinden"). Nod's desktop app connects
// to a self-hosted server with its address and a token (Nod
// desktop/main/settings.mjs: an HTTPS origin and a token of at least 43
// characters of [A-Za-z0-9_-]); it then sends that token as
// "Authorization: Bearer" with every request of its window
// (desktop/main/main.mjs, authenticationHeaders).
//
// TitanOS never hands out Nod's own token: the account gets a desktop key
// of its own, which the app proxy checks on the Nod's name and replaces by
// Nod's token (appproxy.Personal.DesktopKey). Renewing or switching it off
// is TitanOS's business; Nod's token never leaves the NAS. Off by default,
// on per account, and only the account itself sees its key.

import (
	"errors"
	"net"
	"time"
)

// Desktop is the desktop access of a Nod as stored (Entry.Desktop).
type Desktop struct {
	// Key is what the desktop app sends as Bearer; 43 characters of
	// base64url (Nod's desktop app takes nothing shorter).
	Key   string    `json:"key"`
	Since time.Time `json:"since"`
}

// DesktopInfo is the desktop access as the account itself sees it.
type DesktopInfo struct {
	// Nod: the account has a Nod that is on.
	Nod     bool `json:"nod"`
	Enabled bool `json:"enabled"`
	// Address is what goes into "Server address": the origin Nod was
	// started with (its NOD_PUBLIC_URL), "" while the name is unknown.
	Address string `json:"address,omitempty"`
	// Host is the name in Address without scheme and port.
	Host string `json:"host,omitempty"`
	// Key is the desktop key, only while the access is on.
	Key   string    `json:"key,omitempty"`
	Since time.Time `json:"since,omitzero"`
}

// ErrDesktopOff: the desktop access is off, nothing to renew.
var ErrDesktopOff = errors.New("nod: the desktop access is off")

// desktopKey is a new desktop key: 32 random bytes, base64url, 43 characters.
func desktopKey() string { return secret(32) }

// Desktop is the desktop access of an account's Nod.
func (m *Manager) Desktop(user string) DesktopInfo {
	e, ok := m.entry(user)
	if !ok || e.Off {
		return DesktopInfo{}
	}
	out := DesktopInfo{Nod: true}
	if host := m.host(e); host != "" {
		out.Address = "https://" + host
		out.Host = hostName(host)
	}
	if e.Desktop != nil && e.Desktop.Key != "" {
		out.Enabled, out.Key, out.Since = true, e.Desktop.Key, e.Desktop.Since
	}
	return out
}

// hostName is a host without its port.
func hostName(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

// SetDesktop switches the desktop access of an account's Nod on (a new
// key, or the one it has) or off (the key is gone).
func (m *Manager) SetDesktop(user string, on bool) (DesktopInfo, error) {
	return m.changeDesktop(user, func(e *Entry) error {
		switch {
		case on && e.Desktop == nil:
			e.Desktop = &Desktop{Key: desktopKey(), Since: time.Now().UTC()}
		case !on:
			e.Desktop = nil
		}
		return nil
	})
}

// RenewDesktop gives the desktop access a new key; the old one stops at once.
func (m *Manager) RenewDesktop(user string) (DesktopInfo, error) {
	return m.changeDesktop(user, func(e *Entry) error {
		if e.Desktop == nil {
			return ErrDesktopOff
		}
		e.Desktop = &Desktop{Key: desktopKey(), Since: time.Now().UTC()}
		return nil
	})
}

func (m *Manager) changeDesktop(user string, fn func(*Entry) error) (DesktopInfo, error) {
	if account, ok := m.Lookup(user); !ok || account.Disabled {
		return DesktopInfo{}, ErrNoAccount
	}
	m.mu.Lock()
	e, ok := m.entries[user]
	if !ok || e.Off {
		m.mu.Unlock()
		return DesktopInfo{}, ErrUnknown
	}
	before := e.Desktop
	if err := fn(&e); err != nil {
		m.mu.Unlock()
		return DesktopInfo{}, err
	}
	m.entries[user] = e
	if err := m.save(); err != nil {
		e.Desktop = before
		m.entries[user] = e
		m.mu.Unlock()
		return DesktopInfo{}, err
	}
	m.mu.Unlock()
	m.publish()
	return m.Desktop(user), nil
}
