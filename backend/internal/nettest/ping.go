// Package nettest measures the network from the NAS for the personal Agent
// (1.50, PLAN §137, owner 29.11.2026: "ich habe gerade nach einem Ping
// gefragt, konnte der Agent leider nicht … dass er einen Speedtest mal
// starten kann"): a ping of one host the person names and a speed test
// against Cloudflare or the person's own LibreSpeed server.
//
// Both are bounded: a ping sends at most four packets in ten seconds, a
// speed test moves a fixed number of bytes in at most 45 seconds and only
// one runs on the NAS at a time. Nothing of the account goes into a
// request: the ping payload is fixed, the speed test sends zero-free
// filler bytes and asks for sizes.
package nettest

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/idna"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

const (
	// PingCount is the number of echo requests of one ping.
	PingCount = 4
	// PingTime bounds one ping from name resolution to the last reply.
	PingTime = 10 * time.Second
	pingWait = 2 * time.Second
	pingGap  = 500 * time.Millisecond
)

// ErrHost is a host that is no IP address and no valid host name.
var ErrHost = errors.New("give one host name or IP address, e.g. example.org, 192.168.1.1 or 2001:db8::1")

// ErrResolve is a name without an address: a result for the person, not a
// fault of the ping.
var ErrResolve = errors.New("the name could not be resolved")

// Ping is the result of one ping.
type Ping struct {
	Host      string  `json:"host"`
	Address   string  `json:"address"`
	Sent      int     `json:"sent"`
	Received  int     `json:"received"`
	Loss      float64 `json:"lossPercent"`
	MinMs     float64 `json:"minMs,omitempty"`
	AvgMs     float64 `json:"avgMs,omitempty"`
	MaxMs     float64 `json:"maxMs,omitempty"`
	Reachable bool    `json:"reachable"`
	// Method says how it was measured: icmp (own socket) or ping (the
	// system program as fallback).
	Method string `json:"method"`
}

var hexNumber = regexp.MustCompile(`^0x[0-9a-f]*$`)

var label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Host checks what the person named: an IPv4 or IPv6 address (IPv6 also
// in brackets) or a host name of letters, digits and hyphens. A name in
// other scripts becomes its ASCII form (münchen.de → xn--mnchen-3ya.de).
// It never starts with "-": nothing that could read as an option of a
// program passes.
func Host(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
	if s == "" || len(s) > 253 || strings.HasPrefix(s, "-") {
		return "", ErrHost
	}
	if a, err := netip.ParseAddr(s); err == nil {
		if a.Zone() != "" || !usable(a) {
			return "", ErrHost
		}
		return a.Unmap().String(), nil
	}
	ascii, err := idna.Lookup.ToASCII(strings.TrimSuffix(s, "."))
	if err != nil || ascii == "" || len(ascii) > 253 {
		return "", ErrHost
	}
	ascii = strings.ToLower(ascii)
	labels := strings.Split(ascii, ".")
	for _, l := range labels {
		if !label.MatchString(l) {
			return "", ErrHost
		}
	}
	// "1.2.3" or "300.1.1.1" are no names: the last label is not numeric,
	// nor a number in hex ("0x7f000001", which the resolver of the C
	// library reads as 127.0.0.1); octal ones are all digits anyway.
	last := labels[len(labels)-1]
	if _, err := strconv.Atoi(last); err == nil || hexNumber.MatchString(last) {
		return "", ErrHost
	}
	return ascii, nil
}

// Public reports whether an address is on the public internet: not
// private, loopback, link-local, unique local (fc00::/7), CGNAT or
// Tailscale (100.64.0.0/10), multicast or unspecified.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsValid() && a.IsGlobalUnicast() && !a.IsPrivate() && !cgnat.Contains(a)
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// usable: no unspecified, multicast or broadcast address (an IPv4 address
// in IPv6 form counts as IPv4; x.x.x.255 is the broadcast of most home
// networks).
func usable(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || a.IsUnspecified() || a.IsMulticast() {
		return false
	}
	return !a.Is4() || a.As4()[3] != 255
}

// Pinger measures one ping; Ping is the real one, tests replace it.
type Pinger func(ctx context.Context, host string) (Ping, error)

var pings = make(chan struct{}, 4)

// Resolver resolves names for Run; tests may replace it.
var Resolver = net.DefaultResolver

// Run pings host (checked with Host) up to PingCount times within
// PingTime. At most four pings run at once on the NAS.
func Run(ctx context.Context, host string) (Ping, error) {
	host, err := Host(host)
	if err != nil {
		return Ping{}, err
	}
	select {
	case pings <- struct{}{}:
		defer func() { <-pings }()
	default:
		return Ping{}, errors.New("several pings are running already; try again in a few seconds")
	}
	ctx, cancel := context.WithTimeout(ctx, PingTime)
	defer cancel()
	addr, err := resolve(ctx, host)
	if err != nil {
		return Ping{Host: host}, err
	}
	res, err := icmpPing(ctx, addr)
	if err != nil {
		// No ICMP socket for this process (a ping group range without it
		// and no raw socket): the system program has its own right.
		res, err = programPing(ctx, addr)
	}
	res.Host = host
	if err != nil {
		return res, err
	}
	res.Reachable = res.Received > 0
	return res, nil
}

func resolve(ctx context.Context, host string) (netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return a, nil
	}
	rctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	addrs, err := Resolver.LookupNetIP(rctx, "ip", host)
	if err != nil || len(addrs) == 0 {
		return netip.Addr{}, fmt.Errorf("%w: %s", ErrResolve, host)
	}
	// Like the system ping: IPv4 first when the name has one.
	for _, a := range addrs {
		if a.Unmap().Is4() && usable(a.Unmap()) {
			return a.Unmap(), nil
		}
	}
	for _, a := range addrs {
		if usable(a) && a.Zone() == "" {
			return a, nil
		}
	}
	return netip.Addr{}, fmt.Errorf("%w: %s has no usable address", ErrResolve, host)
}

// icmpPing tries an unprivileged ICMP socket first, then a raw one (titand
// runs as root).
func icmpPing(ctx context.Context, addr netip.Addr) (Ping, error) {
	v4 := addr.Is4()
	proto, kinds := 58, []string{"udp6", "ip6:ipv6-icmp"}
	var echo, reply icmp.Type = ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply
	listen := "::"
	if v4 {
		proto, kinds, echo, reply, listen = 1, []string{"udp4", "ip4:icmp"}, ipv4.ICMPTypeEcho, ipv4.ICMPTypeEchoReply, "0.0.0.0"
	}
	var conn *icmp.PacketConn
	var err error
	kind := ""
	for _, kind = range kinds {
		if conn, err = icmp.ListenPacket(kind, listen); err == nil {
			break
		}
	}
	if err != nil {
		return Ping{}, err
	}
	defer func() { _ = conn.Close() }() // the probe is over; a failed close changes nothing
	var dst net.Addr = &net.IPAddr{IP: addr.AsSlice()}
	if strings.HasPrefix(kind, "udp") {
		dst = &net.UDPAddr{IP: addr.AsSlice()}
	}
	// An id of its own per ping: four pings may run at once, a raw socket
	// sees the replies of all of them.
	id := int(rand.Uint32() & 0xffff)
	res := Ping{Address: addr.String(), Method: "icmp"}
	var rtts []float64
	buf := make([]byte, 1500)
	for seq := 1; seq <= PingCount && ctx.Err() == nil; seq++ {
		if seq > 1 {
			select {
			case <-ctx.Done():
			case <-time.After(pingGap):
			}
			if ctx.Err() != nil {
				break
			}
		}
		msg := icmp.Message{Type: echo, Body: &icmp.Echo{ID: id, Seq: seq, Data: []byte("TitanOS-ping-0123456789abcdef")}}
		data, err := msg.Marshal(nil)
		if err != nil {
			return res, err
		}
		start := time.Now()
		if _, err := conn.WriteTo(data, dst); err != nil {
			if seq == 1 {
				return res, err
			}
			continue
		}
		res.Sent++
		deadline := start.Add(pingWait)
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
		_ = conn.SetReadDeadline(deadline)
		for {
			n, peer, err := conn.ReadFrom(buf)
			if err != nil {
				break
			}
			if !fromHost(peer, addr) {
				continue // a reply of another host
			}
			m, err := icmp.ParseMessage(proto, buf[:n])
			if err != nil || m.Type != reply {
				continue
			}
			e, ok := m.Body.(*icmp.Echo)
			// A datagram socket gets only its own replies; the kernel
			// sets the id. A raw socket sees every reply of the host.
			if !ok || e.Seq != seq || kind[:3] != "udp" && e.ID != id {
				continue
			}
			rtts = append(rtts, float64(time.Since(start).Microseconds())/1000)
			res.Received++
			break
		}
	}
	finish(&res, rtts)
	return res, nil
}

// fromHost reports whether a reply came from the pinged address.
func fromHost(peer net.Addr, addr netip.Addr) bool {
	var ip net.IP
	switch p := peer.(type) {
	case *net.UDPAddr:
		ip = p.IP
	case *net.IPAddr:
		ip = p.IP
	default:
		return false
	}
	got, ok := netip.AddrFromSlice(ip)
	return ok && got.Unmap() == addr.Unmap()
}

func finish(res *Ping, rtts []float64) {
	if res.Sent > 0 {
		res.Loss = round(100*float64(res.Sent-res.Received)/float64(res.Sent), 1)
	}
	if len(rtts) == 0 {
		return
	}
	lo, hi, sum := rtts[0], rtts[0], 0.0
	for _, r := range rtts {
		lo, hi, sum = min(lo, r), max(hi, r), sum+r
	}
	res.MinMs, res.MaxMs, res.AvgMs = round(lo, 2), round(hi, 2), round(sum/float64(len(rtts)), 2)
}

func round(v float64, places int) float64 {
	p := 1.0
	for range places {
		p *= 10
	}
	return float64(int64(v*p+0.5)) / p
}

// programPing runs the system ping with a fixed argument list. It only
// ever gets an IP literal that netip parsed, never a name.
func programPing(ctx context.Context, addr netip.Addr) (Ping, error) {
	family := "-4"
	if addr.Is6() {
		family = "-6"
	}
	cmd := exec.CommandContext(ctx, "ping", family, "-n", "-q", "-c", strconv.Itoa(PingCount), "-i", "0.5", "-W", "2", "-w", strconv.Itoa(int(PingTime/time.Second)-1), addr.String())
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	out, err := cmd.Output()
	res, perr := parsePing(string(out))
	res.Address, res.Method = addr.String(), "ping"
	if perr != nil {
		if err != nil {
			return res, fmt.Errorf("ping could not run: %w", err)
		}
		return res, perr
	}
	// Exit code 1 is "no reply": a result, not a failure.
	return res, nil
}

var (
	pingSummary = regexp.MustCompile(`(\d+) packets transmitted, (\d+) (?:packets )?received`)
	pingRTT     = regexp.MustCompile(`= ([\d.]+)/([\d.]+)/([\d.]+)`)
)

// parsePing reads the summary of iputils ping (LC_ALL=C).
func parsePing(out string) (Ping, error) {
	var res Ping
	m := pingSummary.FindStringSubmatch(out)
	if m == nil {
		return res, errors.New("ping gave no summary")
	}
	res.Sent, _ = strconv.Atoi(m[1])
	res.Received, _ = strconv.Atoi(m[2])
	res.Received = min(res.Received, res.Sent)
	var rtts []float64
	if r := pingRTT.FindStringSubmatch(out); r != nil && res.Received > 0 {
		lo, _ := strconv.ParseFloat(r[1], 64)
		avg, _ := strconv.ParseFloat(r[2], 64)
		hi, _ := strconv.ParseFloat(r[3], 64)
		finish(&res, rtts)
		res.MinMs, res.AvgMs, res.MaxMs = round(lo, 2), round(avg, 2), round(hi, 2)
		res.Reachable = true
		return res, nil
	}
	finish(&res, rtts)
	return res, nil
}
