package main

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
	"github.com/ra5on/TitanOS/backend/internal/firewall"
	"github.com/ra5on/TitanOS/backend/internal/tlscert"
)

// 2.02: the port of Nod's desktop app opens only while it is wanted and
// shows the certificate of TitanOS's authority with the address the app
// dialled (no name: Windows needs no DNS), which a client trusting only
// that authority accepts – what Nod's desktop app does once ca.cer is in
// Windows' store (Node's system certificates, Chromium's verifier).
func TestNodDesktopPortListener(t *testing.T) {
	certs, err := tlscert.NewManager(config.Open(t.TempDir()), "thor")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	p := &nodDesktopPort{
		addr: addr,
		handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, "nod desktop")
		}),
		tls: &tls.Config{GetCertificate: certs.GetCertificate, MinVersion: tls.VersionTLS12},
	}
	der, err := certs.CACertificate()
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	get := func() (string, error) {
		res, err := client.Get("https://" + addr + "/api/session")
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return string(body), nil
	}
	if _, err := get(); err == nil {
		t.Fatal("port open before anyone wanted it")
	}
	p.Set(true)
	defer p.Close()
	body, err := get()
	if err != nil || body != "nod desktop" {
		t.Fatalf("with the authority trusted, by the address: %q %v", body, err)
	}
	if port, open, problem := p.Status(); !open || problem != "" || strconv.Itoa(port) != addr[len("127.0.0.1:"):] {
		t.Errorf("status: %d %v %q", port, open, problem)
	}
	// The certificate names the address itself, signed by the authority.
	conn, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: pool})
	if err != nil {
		t.Fatal(err)
	}
	leaf := conn.ConnectionState().PeerCertificates[0]
	conn.Close()
	if !slices.ContainsFunc(leaf.IPAddresses, func(ip net.IP) bool { return ip.Equal(net.IPv4(127, 0, 0, 1)) }) || leaf.CheckSignatureFrom(ca) != nil {
		t.Errorf("leaf for %v, signed by the authority: %v", leaf.IPAddresses, leaf.CheckSignatureFrom(ca))
	}
	// Without the authority (ca.cer not installed) the handshake fails:
	// the app then says "Could not reach your server (<TLS code>)".
	if _, err := (&http.Client{Timeout: 5 * time.Second}).Get("https://" + addr + "/"); err == nil {
		t.Error("a client without the authority got in")
	}
	// Last desktop access off: closed again.
	p.Set(false)
	if _, err := get(); err == nil {
		t.Error("port still open after the last desktop access went off")
	}
	// Busy port: reported, and tried again with the next call.
	busy, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	p.Set(true)
	if _, open, problem := p.Status(); open || problem == "" {
		t.Errorf("busy port: open %v, problem %q", open, problem)
	}
	busy.Close()
	p.Set(true)
	if _, open, _ := p.Status(); !open {
		t.Error("port not opened once free")
	}
}

// The port belongs to the firewall's "apps" and to titand's own ports.
func TestNodDesktopPortFirewall(t *testing.T) {
	opts := options{httpsAddr: ":443", httpAddr: ":80", nodDesktopAddr: ":8753"}
	ports := webPorts(opts)
	if ports.NodDesktop != 8753 {
		t.Fatalf("web ports: %+v", ports)
	}
	var apps []string
	for _, s := range firewall.Services(&ports) {
		if s.ID == "apps" {
			apps = s.Ports[0].Ports
		}
	}
	if !slices.Equal(apps, []string{"443", "8753"}) {
		t.Errorf("apps: %v", apps)
	}
	if _, reserved := proxyPorts(opts); !slices.Contains(reserved, 8753) {
		t.Errorf("reserved: %v", reserved)
	}
	off := options{httpsAddr: ":443", httpAddr: ":80"}
	if webPorts(off).NodDesktop != 0 || nodDesktopPortNumber(options{dev: true, nodDesktopAddr: ":8753"}) != 0 {
		t.Error("port without -nod-desktop or in development mode")
	}
}
