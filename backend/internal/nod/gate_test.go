package nod

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func body(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	var b map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &b); err != nil {
		t.Fatal(err)
	}
	return b
}

// The rule of Nod's own filter, case by case.
func TestAllowExec(t *testing.T) {
	ok := `"AttachStdin":true,"AttachStdout":true,"AttachStderr":true`
	for _, tc := range []struct {
		browser bool
		body    string
		want    bool
	}{
		{true, `{"User":"node","Cmd":["node","/app/bridge.mjs"],` + ok + `}`, true},
		{true, `{"User":"node","Cmd":["node","/app/bridge.mjs","--multiplex"],` + ok + `}`, true},
		{true, `{"User":"node","Cmd":["sh","-c","id"],` + ok + `}`, false},
		{true, `{"User":"root","Cmd":["node","/app/bridge.mjs"],` + ok + `}`, false},
		{false, `{"User":"node","WorkingDir":"/var/tmp","Cmd":["bash","-lc","ls"],` + ok + `}`, true},
		{false, `{"User":"node","WorkingDir":"/workspace/0b6f6c3e-1d2a-4f61-9a8e-5c2f9d1e7a10","Cmd":["ls"],` + ok + `}`, true},
		{false, `{"User":"node","WorkingDir":"/","Cmd":["ls"],` + ok + `}`, false},
		{false, `{"User":"21000:1002","WorkingDir":"/var/tmp","Cmd":["tool"],` + ok + `}`, true},
		{false, `{"User":"0:0","WorkingDir":"/var/tmp","Cmd":["sh"],` + ok + `}`, false},
		{false, `{"User":"root","WorkingDir":"/var/tmp","Cmd":["sh"],` + ok + `}`, false},
		{false, `{"User":"node","WorkingDir":"/var/tmp","Cmd":["ls"],"Privileged":true,` + ok + `}`, false},
		{false, `{"User":"node","WorkingDir":"/var/tmp","Cmd":["ls"],"Tty":true,` + ok + `}`, false},
		{false, `{"User":"node","WorkingDir":"/var/tmp","Cmd":["ls"],"Env":["A=1"],` + ok + `}`, false},
		{false, `{"User":"node","WorkingDir":"/var/tmp","Cmd":["ls"],"HostConfig":{},` + ok + `}`, false},
		{false, `{"User":"node","WorkingDir":"/var/tmp","Cmd":[],` + ok + `}`, false},
		{false, `{"User":"node","WorkingDir":"/var/tmp","Cmd":["ls"],"AttachStdin":false,"AttachStdout":true,"AttachStderr":true}`, false},
	} {
		if got := AllowExec("c", tc.browser, body(t, tc.body)); got != tc.want {
			t.Errorf("browser=%v %s: %v, want %v", tc.browser, tc.body, got, tc.want)
		}
	}
}

// fakeDocker answers like the engine for the few calls of the gate.
func fakeDocker(t *testing.T) (string, *[]string) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "docker.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	id := strings.Repeat("ab", 32)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/json") && strings.Contains(r.URL.Path, "/containers/"):
			io.WriteString(w, `{"Id":"x","State":{"Running":true},"HostConfig":{"Privileged":false},"Config":{"Env":["SECRET=1"]}}`)
		case strings.HasSuffix(r.URL.Path, "/exec") && strings.Contains(r.URL.Path, "/containers/"):
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"Id":"`+id+`"}`)
		case strings.HasSuffix(r.URL.Path, "/start"):
			io.ReadAll(r.Body)
			conn, buf, _ := w.(http.Hijacker).Hijack()
			defer conn.Close()
			io.WriteString(conn, "HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			line, _ := buf.ReadString('\n')
			io.WriteString(conn, "echo:"+line)
		default:
			http.NotFound(w, r)
		}
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return sock, &seen
}

func TestGate(t *testing.T) {
	docker, seen := fakeDocker(t)
	g := NewGate(docker, "a1b2c3d4e5")
	sock := filepath.Join(t.TempDir(), "gate.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	go g.Serve(t.Context(), l)
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	call := func(method, path, data string) (int, string) {
		req, _ := http.NewRequest(method, "http://docker"+path, strings.NewReader(data))
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, _ := call("GET", "/v1.44/_ping", ""); code != 200 {
		t.Errorf("ping %d", code)
	}
	for _, path := range []string{"/v1.44/containers/json", "/v1.44/containers/titanos-nod-a1b2c3d4e5-server/json", "/v1.44/containers/nod-browser-titanos-ffffffffff/json", "/v1.44/images/json", "/v1.44/info"} {
		if code, _ := call("GET", path, ""); code != 403 {
			t.Errorf("%s: %d, want 403", path, code)
		}
	}
	code, out := call("GET", "/v1.44/containers/nod-browser-titanos-a1b2c3d4e5/json", "")
	if code != 200 || strings.Contains(out, "SECRET") || !strings.Contains(out, `"Running":true`) {
		t.Errorf("inspect %d %s", code, out)
	}
	ok := `"AttachStdin":true,"AttachStdout":true,"AttachStderr":true`
	if code, _ := call("POST", "/v1.44/containers/nod-workspace-titanos-a1b2c3d4e5/exec", `{"User":"root","WorkingDir":"/var/tmp","Cmd":["sh"],`+ok+`}`); code != 403 {
		t.Errorf("root exec %d", code)
	}
	unknown := strings.Repeat("cd", 32)
	if code, _ := call("POST", "/v1.44/exec/"+unknown+"/start", `{"Detach":false,"Tty":false}`); code != 403 {
		t.Errorf("start of a foreign execution %d", code)
	}
	code, out = call("POST", "/v1.44/containers/nod-workspace-titanos-a1b2c3d4e5/exec", `{"User":"node","WorkingDir":"/var/tmp","Cmd":["ls"],`+ok+`}`)
	var made struct {
		ID string `json:"Id"`
	}
	if code != 201 || json.Unmarshal([]byte(out), &made) != nil || made.ID == "" {
		t.Fatalf("exec %d %s", code, out)
	}
	// Start: upgraded both ways.
	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	payload := `{"Detach":false,"Tty":false}`
	io.WriteString(conn, "POST /v1.44/exec/"+made.ID+"/start HTTP/1.1\r\nHost: docker\r\nContent-Type: application/json\r\nConnection: Upgrade\r\nUpgrade: tcp\r\nContent-Length: "+strconv.Itoa(len(payload))+"\r\n\r\n"+payload)
	r := bufio.NewReader(conn)
	status, _ := r.ReadString('\n')
	if !strings.Contains(status, "101") {
		t.Fatalf("start: %q", status)
	}
	for {
		line, _ := r.ReadString('\n')
		if line == "\r\n" || line == "" {
			break
		}
	}
	io.WriteString(conn, "hello\n")
	if got, _ := r.ReadString('\n'); got != "echo:hello\n" {
		t.Errorf("stream %q", got)
	}
	if strings.Join(*seen, ",") == "" {
		t.Error("engine never asked")
	}
}
