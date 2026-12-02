package proto

import (
	"net"
	"regexp"
	"strconv"
	"strings"
)

// The name of an app the view reaches through the agent's own proxy
// (1.72, VIEWER_UPSTREAM, viewer.Personal): the agent maps it to that
// proxy in Chromium (--host-resolver-rules), so it must be a plain DNS
// name, optionally with a port – nothing a rule list could read as more.
var hostLabelRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidHost accepts "name.suffix" or "name.suffix:port" (lower case, at
// least two labels, port 1–65535).
func ValidHost(host string) bool {
	name, port := host, ""
	if h, p, err := net.SplitHostPort(host); err == nil {
		if p == "" {
			return false
		}
		name, port = h, p
	} else if strings.Contains(host, ":") {
		return false
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
			return false
		}
	}
	if len(name) > 253 {
		return false
	}
	labels := strings.Split(name, ".")
	// A name, not an address: the last label is not a number.
	if len(labels) < 2 || net.ParseIP(name) != nil || strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return false
	}
	for _, l := range labels {
		if !hostLabelRE.MatchString(l) {
			return false
		}
	}
	return true
}
