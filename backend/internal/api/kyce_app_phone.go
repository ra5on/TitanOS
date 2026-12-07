package api

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/appdevices"
	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// The Kyce app on a phone in the mode "Über TitanOS" (owner 07.12.2026):
// the account's instance on the NAS thinks and keeps chats and settings;
// the phone shows the same page and sends its commands (Kyce.call) and
// fetches its events here. titand passes them on to the instance with the
// proxy secret, as it does for Home Assistant. Neither the instance's token
// nor the secret reaches the phone, and the app proxy gets no second way in.
//
// Only a session of a paired Kyce app of the account itself counts: not a
// browser, not a token, not the TitanOS app or a watch.

const (
	kycePhonePrefix = "/api/v1/kyce-app/phone/"
	// The instance's routes for the phone (Kyce's server, docs/SERVER.md).
	kycePhoneCall   = "/titan/v1/phone/call"
	kycePhoneEvents = "/titan/v1/phone/events"
	// maxKycePhoneCall is a command with what it carries (a photo, a file
	// the person attached); maxKycePhoneAnswer an answer (a long chat).
	maxKycePhoneCall   = 24 << 20
	maxKycePhoneAnswer = 32 << 20
	// kycePhoneWaitMax is the longest wait of an events request.
	kycePhoneWaitMax = 50
)

// kycePhoneSession reports whether the request comes from a paired Kyce
// app of the account.
func (s *Server) kycePhoneSession(r *http.Request, user auth.User) bool {
	if s.appDevices == nil {
		return false
	}
	session, ok := s.sessionStore().Get(s.authArea().sessionToken(r))
	if !ok || session.Device == "" || session.User != user.Name {
		return false
	}
	d, err := s.appDevices.Device(user, session.Device)
	return err == nil && d.App == appdevices.KyceApp
}

// kycePhoneRoute checks the caller and finds the account's instance.
func (s *Server) kycePhoneRoute(next func(http.ResponseWriter, *http.Request, string, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if !refuseOutsideBrowser(w, r) {
			return
		}
		if !s.kycePhoneSession(r, u) {
			writeError(w, http.StatusForbidden, "kyce_phone_only", "only a paired Kyce app of the account")
			return
		}
		if s.opts.KyceManage == nil {
			writeError(w, http.StatusServiceUnavailable, "kyce_unavailable", "Kyce is not available on this NAS")
			return
		}
		base, secret, ok := s.opts.KyceManage.Endpoint(u.Name)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "kyce_not_running", "the account's Kyce does not run")
			return
		}
		next(w, r, base, secret)
	}
}

// kycePhoneCallRoute passes one command of the page to the instance.
func (s *Server) kycePhoneCallRoute(w http.ResponseWriter, r *http.Request, base, secret string) {
	body := http.MaxBytesReader(w, r.Body, maxKycePhoneCall)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+kycePhoneCall, body)
	if err != nil {
		writeError(w, http.StatusBadGateway, "kyce_unreachable", "the account's Kyce does not answer")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	s.kycePhoneForward(w, req, secret)
}

// kycePhoneEventsRoute waits for the instance's events (long poll).
func (s *Server) kycePhoneEventsRoute(w http.ResponseWriter, r *http.Request, base, secret string) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	wait, _ := strconv.Atoi(r.URL.Query().Get("wait"))
	wait = max(0, min(wait, kycePhoneWaitMax))
	q := url.Values{"after": {strconv.FormatInt(max(after, 0), 10)}, "wait": {strconv.Itoa(wait)}}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(wait+15)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+kycePhoneEvents+"?"+q.Encode(), nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, "kyce_unreachable", "the account's Kyce does not answer")
		return
	}
	s.kycePhoneForward(w, req, secret)
}

func (s *Server) kycePhoneForward(w http.ResponseWriter, req *http.Request, secret string) {
	req.Header.Set("Authorization", "Bearer "+secret)
	res, err := kyceAssistClient.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			writeError(w, http.StatusGatewayTimeout, "kyce_timeout", "the account's Kyce did not answer in time")
			return
		}
		writeError(w, http.StatusBadGateway, "kyce_unreachable", "the account's Kyce does not answer")
		return
	}
	defer res.Body.Close()
	if res.ContentLength > maxKycePhoneAnswer {
		writeError(w, http.StatusBadGateway, "kyce_answer_too_large", "the answer of Kyce is too large")
		return
	}
	// Only JSON comes back; nothing of the instance's own headers.
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(res.Body, maxKycePhoneAnswer))
}

func (s *Server) registerKyceAppPhone(mux *routeMux) {
	g := s.guards()
	phone := func(h func(http.ResponseWriter, *http.Request, string, string)) http.HandlerFunc {
		return g.user(g.clusterLocal(s.kycePhoneRoute(h)))
	}
	mux.HandleFunc("POST "+kycePhonePrefix+"call", phone(s.kycePhoneCallRoute))
	mux.HandleFunc("GET "+kycePhonePrefix+"events", phone(s.kycePhoneEventsRoute))
}
