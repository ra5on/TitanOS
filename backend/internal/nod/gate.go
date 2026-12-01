package nod

// The runtime gate (PLAN §149). Nod's server runs commands in its
// workspace and talks to its browser through the Docker CLI. Nod's own
// self-host stack gives a container of its own the Docker socket and lets
// a small filter through; on a NAS the socket in a container is root on
// the NAS. Here titand is that filter: each Nod gets a Unix socket of its
// own, mounted into its server, and titand passes on exactly what Nod's
// filter (deployment/self-host/docker-proxy.mjs) passes, for exactly the
// two containers of that Nod:
//
//   - GET /_ping and /version (answered here);
//   - GET /containers/{workspace|browser}/json (answered here, with only
//     the running state);
//   - POST /containers/{workspace|browser}/exec with Nod's commands: in the
//     browser only node /app/bridge.mjs as node; in the workspace as node
//     in /var/tmp or /workspace/<uuid>, or as one of Nod's tool users
//     (2xxxx–5xxxx:1002) in /var/tmp; never privileged, a TTY, detached or
//     with environment;
//   - POST /exec/{id}/start (attached, stream upgraded) and GET
//     /exec/{id}/json, only for executions made through this gate.
//
// Everything else is refused with 403.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"
)

// Gate is the runtime gate of one Nod.
type Gate struct {
	// Docker is the engine's socket (/run/docker.sock).
	Docker    string
	Workspace string
	Browser   string

	mu    sync.Mutex
	execs map[string]time.Time
}

// NewGate is the gate for the Nod with the given ID.
func NewGate(docker, id string) *Gate {
	return &Gate{Docker: docker, Workspace: Workspace(id), Browser: Browser(id), execs: map[string]time.Time{}}
}

var (
	apiPrefix  = regexp.MustCompile(`^/v1\.\d+(/.*)$`)
	createPath = regexp.MustCompile(`^/containers/([^/]+)/exec$`)
	inspectPth = regexp.MustCompile(`^/containers/([^/]+)/json$`)
	execPath   = regexp.MustCompile(`^/exec/([a-f0-9]{64})/(start|json)$`)
	execID     = regexp.MustCompile(`^[a-f0-9]{64}$`)
	toolUser   = regexp.MustCompile(`^[2-5]\d{4}:1002$`)
	workDir    = regexp.MustCompile(`^/workspace/[0-9a-f-]{36}$`)
)

func refuse(w http.ResponseWriter) { http.Error(w, "Runtime operation refused.", http.StatusForbidden) }

// Serve answers on the listener until ctx ends.
func (g *Gate) Serve(ctx context.Context, l net.Listener) error {
	srv := &http.Server{Handler: g, ReadHeaderTimeout: 10 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() { <-ctx.Done(); _ = srv.Close() }()
	err := srv.Serve(l)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (g *Gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if m := apiPrefix.FindStringSubmatch(path); m != nil {
		path = m[1]
	}
	switch {
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && path == "/_ping":
		w.Header().Set("API-Version", "1.44")
		w.Header().Set("Docker-Experimental", "false")
		io.WriteString(w, "OK")
		return
	case r.Method == http.MethodGet && path == "/version":
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"ApiVersion":"1.44","MinAPIVersion":"1.44"}`)
		return
	}
	if m := inspectPth.FindStringSubmatch(path); m != nil && r.Method == http.MethodGet && g.mine(m[1]) {
		g.inspect(w, r, m[1])
		return
	}
	if m := createPath.FindStringSubmatch(path); m != nil && r.Method == http.MethodPost && g.mine(m[1]) {
		g.create(w, r, m[1])
		return
	}
	if m := execPath.FindStringSubmatch(path); m != nil && g.known(m[1]) {
		switch {
		case m[2] == "json" && r.Method == http.MethodGet:
			g.forward(w, r, nil)
		case m[2] == "start" && r.Method == http.MethodPost:
			g.start(w, r)
		default:
			refuse(w)
		}
		return
	}
	refuse(w)
}

func (g *Gate) mine(name string) bool { return name == g.Workspace || name == g.Browser }

func (g *Gate) known(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for k, at := range g.execs {
		if now.Sub(at) > time.Hour {
			delete(g.execs, k)
		}
	}
	_, ok := g.execs[id]
	return ok
}

func readBody(r *http.Request) (map[string]json.RawMessage, error) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 64<<10+1))
	if err != nil || len(data) > 64<<10 {
		return nil, errors.New("body too large")
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(data, &body); err != nil || body == nil {
		return nil, errors.New("not an object")
	}
	return body, nil
}

// execRequest is the body of POST /containers/{name}/exec Nod sends.
type execRequest struct {
	User, WorkingDir, DetachKeys            string
	Cmd                                     []string
	AttachStdin, AttachStdout, AttachStderr bool
	Tty, Privileged, Detach                 bool
	Env                                     []string
}

// AllowExec is the rule of Nod's filter for one execution.
func AllowExec(container string, isBrowser bool, body map[string]json.RawMessage) bool {
	for key := range body {
		if !slices.Contains([]string{"User", "WorkingDir", "Cmd", "AttachStdin", "AttachStdout", "AttachStderr", "Tty", "Privileged", "Env", "DetachKeys", "Detach"}, key) {
			return false
		}
	}
	raw, _ := json.Marshal(body)
	var e execRequest
	if json.Unmarshal(raw, &e) != nil {
		return false
	}
	if e.Privileged || e.Detach || e.Tty || len(e.Env) > 0 || e.DetachKeys != "" || !e.AttachStdin || !e.AttachStdout || !e.AttachStderr || len(e.Cmd) == 0 {
		return false
	}
	for _, part := range e.Cmd {
		if bytes.IndexByte([]byte(part), 0) >= 0 {
			return false
		}
	}
	if isBrowser {
		bridge := slices.Equal(e.Cmd, []string{"node", "/app/bridge.mjs"}) || slices.Equal(e.Cmd, []string{"node", "/app/bridge.mjs", "--multiplex"})
		return e.User == "node" && e.WorkingDir == "" && bridge
	}
	if e.User == "node" {
		return e.WorkingDir == "/var/tmp" || workDir.MatchString(e.WorkingDir)
	}
	return toolUser.MatchString(e.User) && e.WorkingDir == "/var/tmp"
}

func (g *Gate) create(w http.ResponseWriter, r *http.Request, name string) {
	body, err := readBody(r)
	if err != nil || !AllowExec(name, name == g.Browser, body) {
		refuse(w)
		return
	}
	g.mu.Lock()
	full := len(g.execs) >= 4096
	g.mu.Unlock()
	if full {
		http.Error(w, "busy", http.StatusServiceUnavailable)
		return
	}
	data, _ := json.Marshal(body)
	res, err := g.do(r.Context(), http.MethodPost, r.URL.Path, data)
	if err != nil {
		http.Error(w, "Runtime unavailable.", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	var out struct {
		ID string `json:"Id"`
	}
	if res.StatusCode != http.StatusCreated || json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out) != nil || !execID.MatchString(out.ID) {
		http.Error(w, "Runtime execution could not start.", http.StatusBadGateway)
		return
	}
	g.mu.Lock()
	g.execs[out.ID] = time.Now()
	g.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]string{"Id": out.ID}) // the client went away
}

func (g *Gate) inspect(w http.ResponseWriter, r *http.Request, name string) {
	res, err := g.do(r.Context(), http.MethodGet, r.URL.Path, nil)
	if err != nil {
		http.Error(w, "Runtime unavailable.", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	var got struct {
		State struct{ Running, Paused, Restarting bool }
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&got) != nil {
		http.Error(w, "Runtime unavailable.", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"Id": name, "Name": "/" + name, "Config": map[string]bool{"Tty": false},
		"State": map[string]bool{"Running": got.State.Running, "Paused": got.State.Paused, "Restarting": got.State.Restarting}})
}

// forward passes a request on as it is (GET /exec/{id}/json).
func (g *Gate) forward(w http.ResponseWriter, r *http.Request, body []byte) {
	res, err := g.do(r.Context(), r.Method, r.URL.Path, body)
	if err != nil {
		http.Error(w, "Runtime unavailable.", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(res.Body, 1<<20)) // the client went away
}

// start runs an execution attached: the connection is upgraded to a raw
// stream both ways, as the Docker CLI expects.
func (g *Gate) start(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil || len(body) != 2 || string(body["Detach"]) != "false" || string(body["Tty"]) != "false" {
		refuse(w)
		return
	}
	data, _ := json.Marshal(body)
	upstream, err := net.DialTimeout("unix", g.Docker, 5*time.Second)
	if err != nil {
		http.Error(w, "Runtime unavailable.", http.StatusBadGateway)
		return
	}
	req, _ := http.NewRequest(http.MethodPost, "http://docker"+r.URL.Path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "tcp")
	if err := req.Write(upstream); err != nil {
		upstream.Close()
		http.Error(w, "Runtime unavailable.", http.StatusBadGateway)
		return
	}
	reader := bufio.NewReader(upstream)
	res, err := http.ReadResponse(reader, req)
	if err != nil || res.StatusCode != http.StatusSwitchingProtocols {
		upstream.Close()
		status := http.StatusBadGateway
		if err == nil {
			status = res.StatusCode
		}
		http.Error(w, "Runtime execution could not start.", status)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		upstream.Close()
		http.Error(w, "no upgrade", http.StatusInternalServerError)
		return
	}
	client, buf, err := hj.Hijack()
	if err != nil {
		upstream.Close()
		return
	}
	defer client.Close()
	defer upstream.Close()
	if _, err := io.WriteString(client, "HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.raw-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n"); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() {
		// What the client wrote after its request, then the rest.
		if n := buf.Reader.Buffered(); n > 0 {
			head, _ := buf.Reader.Peek(n)
			_, _ = upstream.Write(head) // a broken stream ends with the copy below
		}
		_, _ = io.Copy(upstream, client) // either side may close: the stream ends
		if c, ok := upstream.(*net.UnixConn); ok {
			_ = c.CloseWrite()
		}
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, reader) // either side may close: the stream ends
		if c, ok := client.(interface{ CloseWrite() error }); ok {
			_ = c.CloseWrite()
		}
		done <- struct{}{}
	}()
	<-done
	<-done
}

func (g *Gate) do(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", g.Docker)
		},
	}}
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		slog.Warn("nod: runtime gate", "err", err)
	}
	return res, err
}
