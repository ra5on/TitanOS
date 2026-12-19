package api

// TestNodE2E (1.99, scripts/test-nod-e2e.sh) is the end-to-end test of an
// account's Nod with the real images: the web UI that is built (the
// header policy of index.html included), the real app proxy with the
// account's pass and Nod's token, the Nod manager writing and starting
// the stack with docker compose, and the remote view with the real viewer
// image. Only the browser and workspace containers of the stack are left
// out (the page does not need them). It runs only with NOD_E2E_DIR and
// serves until the file NOD_E2E_DIR/stop appears; the script drives
// Chromium against it and cleans up. Docker is the host's.
//
//	NOD_E2E_DIR      scratch folder (stack, profiles, info.json)
//	NOD_E2E_UI       web/build
//	NOD_E2E_NAME     name of the NAS (default thor: thor.local)
//	NOD_E2E_DOMAIN   a domain of one's own besides (optional)
//	NOD_E2E_PORT     HTTPS port (default 8443; 443 needs root)
//	NOD_E2E_LISTEN   addresses to listen on (default 127.0.0.1 and the
//	                 Docker bridge, so the Nod reaches TitanOS's MCP)
//	NOD_E2E_VIEWER   image ID of titanos-viewer (optional: no remote view)
//	NOD_E2E_MNT      the "data volumes" of the remote view (not in RAM:
//	                 the viewer refuses tmpfs; default NOD_E2E_DIR/mnt)

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/appaccess"
	"github.com/ra5on/TitanOS/backend/internal/appproxy"
	"github.com/ra5on/TitanOS/backend/internal/docker"
	"github.com/ra5on/TitanOS/backend/internal/nod"
	"github.com/ra5on/TitanOS/backend/internal/pim/store"
	"github.com/ra5on/TitanOS/backend/internal/viewer"
	"github.com/ra5on/TitanOS/backend/internal/viewer/proto"
)

// e2eEngine is Docker's command line with only postgres and the server
// of a stack (no browser or workspace image needed).
type e2eEngine struct{ nod.CLI }

func (e e2eEngine) HasImage(ctx context.Context, ref string) bool {
	if strings.Contains(ref, "titanos-nod-browser@") || strings.Contains(ref, "titanos-nod-workspace@") {
		return true
	}
	return e.CLI.HasImage(ctx, ref)
}

func (e e2eEngine) Compose(ctx context.Context, project, file string, args ...string) ([]byte, error) {
	if len(args) > 0 && args[0] == "up" {
		var kept []string
		for _, a := range args {
			if a != "--remove-orphans" {
				kept = append(kept, a)
			}
		}
		args = append(kept, "--no-deps", "postgres", "server")
	}
	return e.CLI.Compose(ctx, project, file, args...)
}

// e2eRelease answers the viewer's manifest with the local image.
type e2eRelease struct{ version, image string }

func (r e2eRelease) ReleaseManifest(context.Context, string) ([]byte, error) {
	return json.Marshal(map[string]any{"version": r.version, "tag": "v" + r.version, "viewer": map[string]any{
		"asset": "titanos-viewer-" + r.version + ".tar.zst", "sha256": strings.Repeat("0", 64), "size": 1, "imageId": r.image}})
}

func (r e2eRelease) DownloadReleaseAsset(context.Context, string, string, string, string, int64) error {
	return os.ErrNotExist
}

func TestNodE2E(t *testing.T) {
	dir := os.Getenv("NOD_E2E_DIR")
	if dir == "" || os.Getenv("NOD_E2E_UI") == "" {
		t.Skip("NOD_E2E_DIR and NOD_E2E_UI not set (scripts/test-nod-e2e.sh)")
	}
	name := envOr("NOD_E2E_NAME", "thor")
	port, _ := strconv.Atoi(envOr("NOD_E2E_PORT", "8443"))
	listen := strings.Fields(envOr("NOD_E2E_LISTEN", "127.0.0.1 172.17.0.1"))
	domain := os.Getenv("NOD_E2E_DOMAIN")
	// 2.02: the port of Nod's desktop app (appproxy.NodDesktopPort).
	desktopPort, _ := strconv.Atoi(envOr("NOD_E2E_DESKTOP_PORT", strconv.Itoa(appproxy.NodDesktopPort)))

	cert, caPEM := e2eCertificate(t, name, domain, listen)
	var routes *appproxy.Manager
	var rights *appaccess.Manager
	var nods *nod.Manager
	var views *viewer.Manager
	ts := newTestServerWith(t, func(o *Options) {
		o.UI = os.DirFS(os.Getenv("NOD_E2E_UI"))
		o.Version = "1.99.0"
		routes = appproxy.NewManager(o.Store)
		routes.Hostname = func() string { return name }
		routes.HTTPSPort, routes.Reserved = port, []int{port}
		if domain != "" {
			if err := routes.SetDomain(domain); err != nil {
				t.Fatal(err)
			}
		}
		rights = appaccess.New(o.Store)
		rights.Lookup = func(n string) (appaccess.Account, bool) {
			u, ok := o.Users.Get(n)
			return appaccess.Account{Name: u.Name, Admin: u.Role.CanAdminister(), Disabled: u.Disabled}, ok
		}
		routes.Access = rights
		o.AppProxy, o.AppAccess = routes, rights
		users := o.Users
		nods = &nod.Manager{
			Store: o.Store, Engine: e2eEngine{}, DockerSocket: "/run/docker.sock",
			DockerRoot:  func() string { return filepath.Join(dir, "docker") },
			RuntimeRoot: filepath.Join(dir, "run"),
			Lookup: func(n string) (nod.Account, bool) {
				u, ok := users.Get(n)
				return nod.Account{Name: u.Name, UID: u.UID, Created: u.Created, Disabled: u.Disabled}, ok
			},
			URL: routes.URL,
			Publish: func(list []nod.Published) {
				names := map[string]appproxy.Personal{}
				for _, p := range list {
					names[p.App] = appproxy.Personal{Port: p.Port, Bearer: p.Bearer, Owner: p.Owner, DesktopKey: p.Desktop}
				}
				routes.SetPersonal(names)
			},
			CA: func() []byte { return caPEM },
		}
		o.Nod = nods
		o.NodDesktopPort = func() (int, bool, string) { return desktopPort, true, "" }
		if image := os.Getenv("NOD_E2E_VIEWER"); image != "" {
			engine := docker.NewManager(o.Store, "")
			_ = engine.Load()
			views = viewer.New(o.Store)
			views.Engine, views.Version = engine, "1.99.0"
			views.Release = e2eRelease{version: "1.99.0", image: image}
			views.MountRoot = envOr("NOD_E2E_MNT", filepath.Join(dir, "mnt"))
			views.Mounted = func() []string { return []string{"Data"} }
			views.DockerVolume = func() string { return "Data" }
			views.PolicyRoot = filepath.Join(dir, "policy")
			views.Policy = proto.ChromiumPolicy
			views.Personal = func(app string) (viewer.Personal, bool) {
				v, ok := nods.View(app)
				return viewer.Personal{Owner: v.Owner, Container: v.Container, Port: v.Port, Host: v.Host, Bearer: v.Bearer, Running: v.Running}, ok
			}
			o.Viewer = views
		}
	})
	rights.SessionUsable = ts.server.sessions.Usable
	if err := os.MkdirAll(filepath.Join(envOr("NOD_E2E_MNT", filepath.Join(dir, "mnt")), "Data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := nods.Load(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel) // last: the Nod is switched off before
	go nods.Run(ctx)
	if views != nil {
		if err := views.Load(); err != nil {
			t.Fatal(err)
		}
		go views.Run(ctx)
	}

	// TitanOS answers first: the Nod checks TitanOS's MCP when it is set up.
	site := routes.Handler(ts.server)
	for _, addr := range listen {
		ln, err := net.Listen("tcp", net.JoinHostPort(addr, strconv.Itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{Handler: site, TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}, ReadHeaderTimeout: 10 * time.Second}
		go srv.ServeTLS(ln, "", "")
		t.Cleanup(func() { srv.Close() })
		// 2.02: the desktop app's own port on the same addresses, with the
		// certificate that names them (no DNS name needed).
		dln, err := net.Listen("tcp", net.JoinHostPort(addr, strconv.Itoa(desktopPort)))
		if err != nil {
			t.Fatal(err)
		}
		dsrv := &http.Server{Handler: routes.DesktopHandler(), TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}, ReadHeaderTimeout: 10 * time.Second}
		go dsrv.ServeTLS(dln, "", "")
		t.Cleanup(func() { dsrv.Close() })
	}
	if err := os.WriteFile(filepath.Join(dir, "ca.pem"), caPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	ts.setup() // the owner alex
	// 2.03: NOD_E2E_ONLY=rights – a model of the test and a calendar
	// (nod_e2e_rights_test.go); TitanOS waits 3 s per call, so the model
	// has to call again while the person has not confirmed.
	rightsMode := os.Getenv("NOD_E2E_ONLY") == "rights"
	model := map[string]string{"kind": "later"}
	var fake *e2eModel
	var pim *store.Store
	if rightsMode {
		var url string
		fake, url = e2eStartModel(t, dir, listen[len(listen)-1])
		model = map[string]string{"kind": "url", "url": url, "model": e2eModelID}
		pim = e2eRightsPIM(t, ts)
		wait := nodApprovalWait
		nodApprovalWait = 3 * time.Second
		t.Cleanup(func() { nodApprovalWait = wait })
	}
	// As the dialog in the user management does: MCP server on with it.
	if res, body := ts.request("PUT", "/api/v1/users/alex/nod", map[string]any{"enabled": true, "model": model, "enableMCP": true}); res.StatusCode != http.StatusOK {
		t.Fatalf("switch on: %d %s", res.StatusCode, body)
	}
	t.Cleanup(func() {
		// Off and its data gone: down, the stack's folder removed.
		_ = nods.Disable("alex", true)
		deadline := time.Now().Add(2 * time.Minute)
		for time.Now().Before(deadline) {
			if _, ok := nods.Status(context.Background(), "alex", false); !ok {
				break
			}
			time.Sleep(time.Second)
		}
	})
	deadline := time.Now().Add(6 * time.Minute)
	var st nod.Status
	for time.Now().Before(deadline) {
		st, _ = nods.Status(context.Background(), "alex", false)
		if st.State == "running" || st.State == "failed" {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if st.State != "running" {
		t.Fatalf("Nod did not start: %+v", st)
	}

	// 2.01: Nod's desktop app with the desktop key (nod_e2e_desktop_test.go).
	desktopKey := e2eDesktop(t, ts, routes.URL(st.App), port, caPEM)
	// 2.02: the same by the address of the NAS, without any name.
	desktopIP := "https://" + net.JoinHostPort(listen[len(listen)-1], strconv.Itoa(desktopPort))
	e2eDesktopIP(t, desktopIP, desktopKey, caPEM)

	ui := "https://" + name + ".local:" + strconv.Itoa(port)
	info, _ := json.Marshal(map[string]any{
		"desktopKey": desktopKey, "desktopIP": desktopIP,
		"ui": ui, "ip": "https://127.0.0.1:" + strconv.Itoa(port), "domainUI": domainUI(domain, port),
		"user": "alex", "password": testPassword, "app": st.App, "nod": routes.URL(st.App),
		"version": st.Version, "viewer": views != nil,
	})
	if err := os.WriteFile(filepath.Join(dir, "info.json"), info, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("serving %s (Nod %s at %s); touch %s to stop", ui, st.Version, routes.URL(st.App), filepath.Join(dir, "stop"))
	if rightsMode {
		e2eRights(t, ts, fake, pim, desktopIP, desktopKey, caPEM, dir)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
			return
		}
		time.Sleep(time.Second)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func domainUI(domain string, port int) string {
	if domain == "" {
		return ""
	}
	return "https://" + domain + ":" + strconv.Itoa(port)
}

// e2eCertificate is a self-signed certificate (its own CA) for the NAS's
// names, the apps' names and the addresses.
func e2eCertificate(t *testing.T, name, domain string, addrs []string) (tls.Certificate, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{name + ".local", "*." + name + ".local"}
	if domain != "" {
		names = append(names, domain, "*."+domain)
	}
	var ips []net.IP
	for _, a := range addrs {
		ips = append(ips, net.ParseIP(a))
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "TitanOS e2e"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		DNSNames: names, IPAddresses: ips, IsCA: true, BasicConstraintsValid: true,
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}
