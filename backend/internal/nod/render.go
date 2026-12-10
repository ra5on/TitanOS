package nod

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Spec is everything that decides the compose file of one Nod.
type Spec struct {
	ID      string
	Version Version
	// Port is the server's port on 127.0.0.1; the app proxy reaches it there.
	Port int
	// PublicURL is the address the browser uses (https://nod-<id>.<name>):
	// Nod lets only that origin in.
	PublicURL string
	// Dir holds the data: server, postgres, workspace, tools, browser.
	Dir string
	// EnvFile holds the secrets: access token, vault key, database password.
	EnvFile string
	// RuntimeDir holds the socket of titand's runtime gate (gate.go), the
	// only way of the server to its workspace and browser.
	RuntimeDir string
	// CAFile is the TitanOS certificate authority (a copy on the volume):
	// the server trusts the NAS's app names with it ("" none).
	CAFile string
	// Ollama is the Docker network of an Ollama app of this NAS the server
	// joins to reach it ("" none).
	Ollama string
	// Memory limits in MiB (0: Nod's own defaults).
	ServerMiB, BrowserMiB, WorkspaceMiB int
	// local lets tests run images built on the machine.
	local bool
}

// Check tells whether a spec can be rendered.
func (s Spec) Check() error {
	switch {
	case !ValidID(s.ID):
		return errors.New("nod: invalid id")
	case !s.Version.Ready() && !s.local:
		return errors.New("nod: images not pinned")
	case s.Port < 1024 || s.Port > 65535:
		return errors.New("nod: invalid port")
	case !strings.HasPrefix(s.PublicURL, "https://") || strings.ContainsAny(s.PublicURL, " \"'\n"):
		return errors.New("nod: invalid public address")
	case !clean(s.Dir) || !clean(s.EnvFile) || !clean(s.RuntimeDir) || s.CAFile != "" && !clean(s.CAFile):
		return errors.New("nod: invalid path")
	case s.Ollama != "" && !networkRE.MatchString(s.Ollama):
		return errors.New("nod: invalid Ollama network")
	}
	return nil
}

func clean(p string) bool {
	return filepath.IsAbs(p) && filepath.Clean(p) == p && !strings.ContainsAny(p, ":\n\"'$")
}

func mib(n, fallback int) string {
	if n <= 0 {
		n = fallback
	}
	return strconv.Itoa(n) + "m"
}

var networkRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,62}$`)

type obj = map[string]any

// Render makes the compose file of a Nod: Nod's own self-host services
// with titand's names, labels and limits, bind mounts under Dir, and no
// Docker socket anywhere – the server reaches its two containers through
// titand's runtime gate. JSON is YAML, so compose reads it as it is.
func Render(s Spec) (string, error) {
	if err := s.Check(); err != nil {
		return "", err
	}
	id, v := s.ID, s.Version.Images
	labels := func(role string) obj {
		return obj{Label: id, Label + ".role": role, Label + ".version": s.Version.Version}
	}
	hardened := func(service obj) obj {
		service["cap_drop"] = []string{"ALL"}
		service["security_opt"] = []string{"no-new-privileges:true"}
		service["restart"] = "unless-stopped"
		service["init"] = true
		return service
	}
	serverNets := []string{"backend", "outbound"}
	networks := obj{
		"backend":   obj{"internal": true},
		"outbound":  obj{},
		"browser":   obj{"driver_opts": obj{"com.docker.network.bridge.name": BrowserBridge(id)}},
		"workspace": obj{},
	}
	if s.Ollama != "" {
		serverNets = append(serverNets, "ollama")
		networks["ollama"] = obj{"external": true, "name": s.Ollama}
	}
	// The server reaches TitanOS's MCP under its own name (the app proxy
	// answers /.titanos/mcp itself): on the NAS, through the firewall's
	// "apps" like every app.
	host := strings.TrimPrefix(s.PublicURL, "https://")
	host, _, _ = strings.Cut(host, "/")
	host, _, _ = strings.Cut(host, ":")
	serverEnv := obj{
		"NODE_ENV": "production", "NOD_ENVIRONMENT": "production", "NOD_HOST": "0.0.0.0", "PORT": strconv.Itoa(ServerPort),
		"NOD_DATA_ROOT": "/var/lib/nod", "NOD_PUBLIC_URL": s.PublicURL,
		"NOD_ANALYTICS_ENABLED": "false", "NOD_FEEDBACK_ENABLED": "false",
		"DOCKER_HOST":         "unix:///run/nod-runtime/docker.sock",
		"WORKSPACE_CONTAINER": Workspace(id), "BROWSER_CONTAINER": Browser(id),
	}
	serverVolumes := []string{
		s.Dir + "/server:/var/lib/nod",
		s.Dir + "/workspace:/var/lib/nod/workspaces",
		s.RuntimeDir + ":/run/nod-runtime",
	}
	if s.CAFile != "" {
		serverEnv["NODE_EXTRA_CA_CERTS"] = "/etc/titanos/ca.pem"
		serverVolumes = append(serverVolumes, s.CAFile+":/etc/titanos/ca.pem:ro")
	}
	services := obj{
		"server": hardened(obj{
			"image":          v.Server,
			"container_name": Server(id),
			"env_file":       []string{s.EnvFile},
			"environment":    serverEnv,
			"extra_hosts":    []string{host + ":host-gateway"},
			"ports":          []string{"127.0.0.1:" + strconv.Itoa(s.Port) + ":" + strconv.Itoa(ServerPort)},
			"volumes":        serverVolumes,
			"tmpfs":          []string{"/tmp:uid=1000,gid=1000,mode=1777,size=256m"},
			"read_only":      true,
			"pids_limit":     512,
			"mem_limit":      mib(s.ServerMiB, 2048),
			"networks":       serverNets,
			"labels":         labels("server"),
			"depends_on": obj{
				"postgres":  obj{"condition": "service_healthy"},
				"browser":   obj{"condition": "service_healthy"},
				"workspace": obj{"condition": "service_started"},
			},
			"healthcheck": obj{"test": []string{"CMD", "node", "/app/healthcheck.mjs"}, "interval": "15s", "timeout": "6s", "retries": 10, "start_period": "60s"},
		}),
		"postgres": hardened(obj{
			"image":          PostgresImage,
			"container_name": Postgres(id),
			"env_file":       []string{s.EnvFile},
			"environment":    obj{"POSTGRES_USER": "nod", "POSTGRES_DB": "nod"},
			// The entrypoint takes over its folder and then runs as postgres.
			"cap_add":     []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "SETUID", "SETGID"},
			"volumes":     []string{s.Dir + "/postgres:/var/lib/postgresql/data"},
			"pids_limit":  256,
			"mem_limit":   "512m",
			"networks":    []string{"backend"},
			"labels":      labels("postgres"),
			"healthcheck": obj{"test": []string{"CMD-SHELL", "pg_isready -U nod -d nod"}, "interval": "5s", "timeout": "3s", "retries": 30},
		}),
		"browser": hardened(obj{
			"image":          v.Browser,
			"container_name": Browser(id),
			"hostname":       "nod-browser",
			"read_only":      true,
			"pids_limit":     1024,
			"mem_limit":      mib(s.BrowserMiB, 3072),
			"shm_size":       "512m",
			"volumes":        []string{s.Dir + "/browser:/data"},
			"tmpfs":          []string{"/tmp:size=512m", "/home/node:uid=1000,gid=1000,mode=700,size=256m"},
			"networks":       []string{"browser"},
			"labels":         labels("browser"),
			"healthcheck": obj{"test": []string{"CMD", "node", "-e",
				`const s=require("node:net").connect("/data/control.sock");s.on("connect",()=>{s.end();process.exit(0)});s.on("error",()=>process.exit(1))`},
				"interval": "5s", "timeout": "3s", "retries": 30},
		}),
		"workspace": hardened(obj{
			"image":          v.Workspace,
			"container_name": Workspace(id),
			"pids_limit":     512,
			"mem_limit":      mib(s.WorkspaceMiB, 2048),
			"volumes":        []string{s.Dir + "/workspace:/workspace", s.Dir + "/tools:/home/node"},
			"network_mode":   "service:workspace-network",
			"depends_on":     obj{"workspace-network": obj{"condition": "service_healthy", "restart": true}},
			"command":        []string{"sleep", "infinity"},
			"labels":         labels("workspace"),
		}),
		// Keeps the workspace off the home network (Nod's own firewall).
		"workspace-network": hardened(obj{
			"image":          v.Workspace,
			"container_name": Network(id),
			"pull_policy":    "never",
			"dns":            []string{"1.1.1.1", "8.8.8.8"},
			"user":           "root",
			"entrypoint":     "/usr/local/bin/nod-workspace-network",
			"cap_add":        []string{"NET_ADMIN"},
			"read_only":      true,
			"tmpfs":          []string{"/tmp:size=1m"},
			"pids_limit":     32,
			"mem_limit":      "64m",
			"networks":       []string{"workspace"},
			"labels":         labels("workspace-network"),
			"healthcheck":    obj{"test": []string{"CMD", "test", "-f", "/tmp/network-ready"}, "interval": "2s", "timeout": "3s", "retries": 10},
		}),
	}
	for _, name := range []string{"server", "browser", "workspace", "postgres"} {
		services[name].(obj)["pull_policy"] = "never" // titand pulls by digest before
	}
	data, err := json.MarshalIndent(obj{"name": Project(id), "services": services, "networks": networks}, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data) + "\n", nil
}
