package api

import (
	"crypto/rand"
	"errors"
	"github.com/ra5on/TitanOS/backend/internal/kyce"
	"io"
	"log/slog"
	"net/http"
)

func (s *Server) registerKycePhones(mux *routeMux, person func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/v1/kyce/phones", person(s.kyceBrowserPhones))
	mux.HandleFunc("POST /api/v1/kyce-phone/sync", s.guards().clusterLocal(s.kycePhoneSync))
}
func phoneCommand(w http.ResponseWriter, r *http.Request, c any) bool {
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	return readJSONBody(w, r, c)
}
func phoneResult(w http.ResponseWriter, reply kyce.PhoneReply, err error) {
	if err == nil {
		writeJSON(w, 200, reply)
		return
	}
	if errors.Is(err, kyce.ErrPhoneConflict) {
		writeError(w, 409, "phone_conflict", err.Error())
		return
	}
	if errors.Is(err, kyce.ErrPhoneAuth) {
		writeError(w, 403, "phone_denied", "Kopplung ungültig")
		return
	}
	writeError(w, 400, "phone_request", "Auftrag nicht gespeichert. Eingaben, Geräteanzahl und Datenvolume prüfen.")
}
func (s *Server) kyceBrowserPhones(w http.ResponseWriter, r *http.Request) {
	if !s.requireWebSession(w, r) {
		return
	}
	u := currentUser(r)
	var c struct {
		kyce.PhoneCommand
		proof
	}
	if !phoneCommand(w, r, &c) {
		return
	}
	if c.Op != "revoke" && s.kyceStopped(u) {
		writeError(w, 403, "kyce_off", "Kyce angehalten")
		return
	}
	// A paired phone keeps its own key, so an open browser alone does not
	// pair one: password (and code) or a passkey, as for a device password.
	if c.Op == "pair" && !s.authArea().reconfirmProof(w, u, c.proof) {
		return
	}
	out, err := s.kyceStore(u).PhoneRequest(c.PhoneCommand, "", true)
	if out.Code != "" {
		out.Code = u.Name + "/" + out.Device.ID + "/" + out.Code
	}
	phoneResult(w, out, err)
}
func (s *Server) kycePhoneSync(w http.ResponseWriter, r *http.Request) {
	key := "kyce-phone:" + remoteIP(r)
	lim := s.rateLimiter()
	if wait := lim.RetryAfter(key); wait > 0 {
		writeRateLimited(w, wait, "Zu viele Kopplungsversuche")
		return
	}
	var c kyce.PhoneCommand
	if !phoneCommand(w, r, &c) {
		return
	}
	u, ok := s.opts.Users.Get(r.Header.Get("X-Kyce-Account"))
	if !ok || u.Disabled || s.kyceStopped(u) {
		lim.Fail(key)
		phoneResult(w, kyce.PhoneReply{}, kyce.ErrPhoneAuth)
		return
	}
	speed := c.Op == "speed"
	if speed {
		c.Op = "poll"
	}
	out, err := s.kyceStore(u).PhoneRequest(c, r.Header.Get("X-Kyce-Device-Key"), false)
	if errors.Is(err, kyce.ErrPhoneAuth) {
		lim.Fail(key)
	}
	if speed && err == nil {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", "1048576")
		_, _ = io.CopyN(w, rand.Reader, 1<<20)
		return
	}
	phoneResult(w, out, err)
}

// kycePhonesRevokeAll unpairs the phones of an account, as devicesRevokeAll
// does with its other devices.
func (s *Server) kycePhonesRevokeAll(name string) {
	u, ok := s.opts.Users.Get(name)
	if !ok {
		return
	}
	if err := s.kyceStore(u).RevokePhones(); err != nil {
		slog.Warn("Kyce phones not unpaired", "account", name, "err", err)
	}
}
