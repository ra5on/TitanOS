package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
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

// 2.03 (owner 11.12.2026: "Verbindung zum PC per IP ging nicht, nur per
// Tailscale"): the port serves Tailscale's certificate for the NAS's name
// in the tailnet when the app asks for that name (SNI), the same manager
// as the web UI; a client that trusts only the issuer of that certificate
// (as Windows trusts Let's Encrypt, which signs ts.net names) connects by
// the name, while the address without a name gets TitanOS's own.
func TestNodDesktopPortTailnetSNI(t *testing.T) {
	certs, err := tlscert.NewManager(config.Open(t.TempDir()), "thor")
	if err != nil {
		t.Fatal(err)
	}
	// A stand-in for Tailscale's certificate: its own issuer, the name only.
	issuer, issuerKey := testIssuer(t)
	name := "thor.tail1a2b.ts.net"
	leaf := testLeaf(t, issuer, issuerKey, name)
	certs.SetTailnet(&leaf)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	p := &nodDesktopPort{addr: addr, handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "nod desktop")
	}), tls: &tls.Config{GetCertificate: certs.GetCertificate, MinVersion: tls.VersionTLS12}}
	p.Set(true)
	defer p.Close()
	pool := x509.NewCertPool()
	pool.AddCert(issuer)
	_, port, _ := net.SplitHostPort(addr)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool},
		// The name resolves to the NAS (MagicDNS on the PC).
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
	}}
	res, err := client.Get("https://" + name + ":" + port + "/api/session")
	if err != nil {
		t.Fatalf("by the tailnet name: %v", err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "nod desktop" {
		t.Fatalf("body %q", body)
	}
	conn, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: pool, ServerName: name})
	if err != nil {
		t.Fatal(err)
	}
	got := conn.ConnectionState().PeerCertificates[0]
	conn.Close()
	if !slices.Contains(got.DNSNames, name) || got.CheckSignatureFrom(issuer) != nil {
		t.Errorf("served %v", got.DNSNames)
	}
	// By the address the issuer of the tailnet does not vouch.
	if _, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}); err == nil {
		t.Error("the tailnet certificate was served for the address")
	}
}

func testIssuer(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test issuer"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return c, key
}

func testLeaf(t *testing.T, issuer *x509.Certificate, issuerKey *ecdsa.PrivateKey, name string) tls.Certificate {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tpl, issuer, &key.PublicKey, issuerKey)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
