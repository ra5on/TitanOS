package nod

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestLive starts a real Nod from images built on this machine with the
// compose file of Render and the runtime gate instead of a Docker socket
// (NOD_LIVE=1, images in NOD_SERVER, NOD_BROWSER, NOD_WORKSPACE; a
// development machine with Docker only).
func TestLive(t *testing.T) {
	if os.Getenv("NOD_LIVE") != "1" {
		t.Skip("NOD_LIVE=1 runs a real Nod")
	}
	id := "f00dbabe42"
	dir := t.TempDir()
	for _, d := range []string{"server", "postgres", "workspace", "tools", "browser", "runtime"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	token := make([]byte, 32)
	rand.Read(token)
	vault := make([]byte, 32)
	rand.Read(vault)
	pass := make([]byte, 16)
	rand.Read(pass)
	access := base64.RawURLEncoding.EncodeToString(append(token, token[:4]...))
	env := "NOD_AUTH_TOKEN=" + access + "\nNOD_VAULT_KEY=" + base64.StdEncoding.EncodeToString(vault) +
		"\nPOSTGRES_PASSWORD=" + hex.EncodeToString(pass) + "\nDATABASE_URL=postgresql://nod:" + hex.EncodeToString(pass) + "@postgres:5432/nod\n"
	envFile := filepath.Join(dir, "nod.env")
	if err := os.WriteFile(envFile, []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	spec := Spec{ID: id, Port: port, PublicURL: "https://nod-" + id + ".nas.local", Dir: dir, EnvFile: envFile, RuntimeDir: filepath.Join(dir, "runtime"), local: true,
		Version: Version{Version: "live", Images: Images{Server: os.Getenv("NOD_SERVER"), Browser: os.Getenv("NOD_BROWSER"), Workspace: os.Getenv("NOD_WORKSPACE")}}}
	compose, err := Render(spec)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "compose.json")
	os.WriteFile(file, []byte(compose), 0o600)
	gate := NewGate("/var/run/docker.sock", id)
	sock := filepath.Join(spec.RuntimeDir, "docker.sock")
	gl, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(sock, 0o660)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go gate.Serve(ctx, gl)
	dc := func(args ...string) ([]byte, error) {
		return exec.Command("docker", append([]string{"compose", "-f", file, "-p", Project(id)}, args...)...).CombinedOutput()
	}
	defer func() {
		if os.Getenv("NOD_KEEP") == "" {
			dc("down", "--volumes", "--remove-orphans", "--timeout", "10")
			exec.Command("docker", "run", "--rm", "--user", "root", "-v", dir+":/d", "--entrypoint", "sh", spec.Version.Images.Workspace, "-c", "rm -rf /d/* || true").Run()
		}
	}()
	began := time.Now()
	if out, err := dc("up", "--detach", "--wait", "--wait-timeout", "240"); err != nil {
		logs, _ := dc("logs", "--tail", "40")
		t.Fatalf("up: %v\n%s\n%s", err, out, logs)
	}
	t.Logf("started in %s", time.Since(began).Round(time.Second))
	req, _ := http.NewRequest("GET", "http://127.0.0.1:"+itoa(port)+"/api/health", nil)
	req.Host = "nod-" + id + ".nas.local"
	req.Header.Set("Authorization", "Bearer "+access)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("health: %v %v", err, res)
	}
	// The Docker CLI inside the server reaches its workspace only through
	// the gate, and nothing else.
	run := func(args ...string) (string, error) {
		out, err := exec.Command("docker", append([]string{"exec", Server(id), "docker"}, args...)...).CombinedOutput()
		return string(out), err
	}
	out, err := run("exec", "-i", "--user", "node", "-w", "/var/tmp", Workspace(id), "sh", "-c", "echo hallo-$(id -u)")
	if err != nil || !strings.Contains(out, "hallo-1000") {
		t.Errorf("workspace through the gate: %v %s", err, out)
	}
	if out, err := run("exec", "-i", "--user", "root", "-w", "/var/tmp", Workspace(id), "id"); err == nil {
		t.Errorf("root in the workspace got through: %s", out)
	}
	if out, err := run("ps"); err == nil {
		t.Errorf("docker ps got through: %s", out)
	}
	if out, err := run("exec", "-i", "--user", "node", Postgres(id), "id"); err == nil {
		t.Errorf("exec in the database got through: %s", out)
	}
	if _, err := os.Stat("/var/run/docker.sock"); err == nil {
		if out, _ := exec.Command("docker", "exec", Server(id), "ls", "/var/run/docker.sock").CombinedOutput(); !strings.Contains(string(out), "No such file") {
			t.Errorf("the server sees a Docker socket: %s", out)
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
