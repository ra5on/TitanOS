package homeassistant

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"strings"
)

// Problem is the kind of a failed request to Home Assistant, so that
// Kyce and the check of the connection can name the cause (1.97).
type Problem string

const (
	ProblemNone        Problem = ""
	ProblemOff         Problem = "off"
	ProblemNotAllowed  Problem = "not_allowed"
	ProblemMCPMissing  Problem = "mcp_missing"
	ProblemToken       Problem = "token"
	ProblemCertificate Problem = "certificate"
	ProblemTimeout     Problem = "timeout"
	ProblemUnreachable Problem = "unreachable"
	// ProblemOther is an answer of Home Assistant that is none of these.
	ProblemOther Problem = "other"
)

// Classify says what kind of failure err is. Errors that only arrive as
// text (an in-process call through the routes) are read by their words.
func Classify(err error) Problem {
	if err == nil {
		return ProblemNone
	}
	var (
		unknown  x509.UnknownAuthorityError
		hostname x509.HostnameError
		invalid  x509.CertificateInvalidError
		verify   *tls.CertificateVerificationError
		netErr   net.Error
		dnsErr   *net.DNSError
		opErr    *net.OpError
	)
	switch {
	case errors.Is(err, ErrMCPMissing):
		return ProblemMCPMissing
	case errors.Is(err, ErrToken):
		return ProblemToken
	case errors.Is(err, ErrFingerprint), errors.As(err, &unknown), errors.As(err, &hostname), errors.As(err, &invalid), errors.As(err, &verify):
		return ProblemCertificate
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return ProblemTimeout
	case errors.Is(err, ErrOff):
		return ProblemOff
	case errors.Is(err, ErrNotAllowed):
		return ProblemNotAllowed
	case errors.As(err, &dnsErr), errors.As(err, &opErr):
		return ProblemUnreachable
	}
	return classifyText(err.Error())
}

func classifyText(text string) Problem {
	t := strings.ToLower(text)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(t, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("/api/mcp (404)", "ha_mcp_missing"):
		return ProblemMCPMissing
	case has("token was refused", "refused the sign-in", "(401)"):
		return ProblemToken
	case has("x509", "certificate", "tls: "):
		return ProblemCertificate
	case has("timeout", "deadline exceeded", "timed out"):
		return ProblemTimeout
	case has("homeassistant: not set up", "ha_off"):
		return ProblemOff
	case has("homeassistant: not released", "ha_not_allowed"):
		return ProblemNotAllowed
	case has("connection refused", "no such host", "no route to host", "network is unreachable", "connection reset", "eof"):
		return ProblemUnreachable
	case has("homeassistant: server unreachable", "ha_unreachable"):
		return ProblemOther
	}
	return ProblemNone
}
