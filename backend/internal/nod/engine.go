package nod

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"os/exec"
	"strings"
	"time"
)

// Engine is what a Nod needs of Docker. CLI is the real one; tests bring
// their own.
type Engine interface {
	// HasImage tells whether an image (repository@digest) is there.
	HasImage(ctx context.Context, ref string) bool
	// Pull fetches an image by its digest.
	Pull(ctx context.Context, ref string) error
	// Compose runs docker compose for a project with its file.
	Compose(ctx context.Context, project, file string, args ...string) ([]byte, error)
	// Exec runs a command in a container of a Nod and returns its output.
	Exec(ctx context.Context, container string, cmd ...string) ([]byte, error)
	// Ollama finds an Ollama app of this NAS: its Docker network and the
	// name under which a container in that network reaches it.
	Ollama(ctx context.Context) (network, host string, ok bool)
	// Memory is the RAM the containers of a Nod use now, in bytes.
	Memory(ctx context.Context, id string) int64
}

// CLI talks to Docker through its command line, as the apps do.
type CLI struct{}

func command(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if err != nil {
		text := strings.TrimSpace(errOut.String() + "\n" + out.String())
		if len(text) > 2000 {
			text = text[len(text)-2000:]
		}
		return out.Bytes(), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args[:min(2, len(args))], " "), err, text)
	}
	return out.Bytes(), nil
}

func (CLI) HasImage(ctx context.Context, ref string) bool {
	_, err := command(ctx, 30*time.Second, "docker", "image", "inspect", "--format", "{{.Id}}", ref)
	return err == nil
}

func (CLI) Pull(ctx context.Context, ref string) error {
	_, err := command(ctx, 30*time.Minute, "docker", "pull", "--quiet", ref)
	return err
}

func (CLI) Compose(ctx context.Context, project, file string, args ...string) ([]byte, error) {
	return command(ctx, 10*time.Minute, "docker", append([]string{"compose", "--file", file, "--project-name", project}, args...)...)
}

// Running tells whether a container runs; an error when Docker cannot say
// (a missing container is not running).
func (CLI) Running(ctx context.Context, container string) (bool, error) {
	out, err := command(ctx, 30*time.Second, "docker", "inspect", "--format", "{{.State.Running}}", container)
	if err != nil {
		if strings.Contains(err.Error(), "No such object") || strings.Contains(err.Error(), "no such container") {
			return false, nil
		}
		return false, err
	}
	return strings.TrimSpace(string(out)) == "true", nil
}

func (CLI) Exec(ctx context.Context, container string, cmd ...string) ([]byte, error) {
	return command(ctx, 30*time.Minute, "docker", append([]string{"exec", container}, cmd...)...)
}

func (CLI) Ollama(ctx context.Context) (string, string, bool) {
	out, err := command(ctx, 30*time.Second, "docker", "ps", "--filter", "ancestor=ollama/ollama", "--format", "{{.Names}}\t{{.Networks}}")
	if err != nil {
		return "", "", false
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		name, networks, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		for n := range strings.SplitSeq(networks, ",") {
			if n = strings.TrimSpace(n); n != "" && n != "host" && n != "none" {
				return n, name, true
			}
		}
	}
	return "", "", false
}

func (CLI) Memory(ctx context.Context, id string) int64 {
	out, err := command(ctx, 30*time.Second, "docker", "stats", "--no-stream", "--format", "{{json .}}")
	if err != nil {
		return 0
	}
	var total int64
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		var s struct{ Name, MemUsage string }
		if json.Unmarshal([]byte(line), &s) != nil || !strings.Contains(s.Name, id) {
			continue
		}
		used, _, _ := strings.Cut(s.MemUsage, "/")
		total += parseSize(strings.TrimSpace(used))
	}
	return total
}

// parseSize reads Docker's sizes ("380.4MiB", "1.2GiB", "480KiB").
func parseSize(s string) int64 {
	units := []struct {
		suffix string
		n      float64
	}{{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}, {"GB", 1e9}, {"MB", 1e6}, {"kB", 1e3}, {"B", 1}}
	for _, u := range units {
		if num, ok := strings.CutSuffix(s, u.suffix); ok {
			var f float64
			if _, err := fmt.Sscanf(num, "%g", &f); err == nil {
				return int64(f * u.n)
			}
		}
	}
	return 0
}

// OllamaAddress is the address of the Ollama app's container in its
// network, for titand's model check (modelcheck.go); "" if not found.
func OllamaAddress(ctx context.Context, container string) string {
	if !validContainer(container) {
		return ""
	}
	out, err := command(ctx, 15*time.Second, "docker", "inspect", "--format", "{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}", container)
	if err != nil {
		return ""
	}
	for ip := range strings.FieldsSeq(string(out)) {
		if addr, err := netip.ParseAddr(ip); err == nil {
			return "http://" + netip.AddrPortFrom(addr, 11434).String()
		}
	}
	return ""
}

// validContainer: a Docker container name, nothing else on the command line.
func validContainer(name string) bool {
	if name == "" || len(name) > 128 || name[0] == '-' {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-') {
			return false
		}
	}
	return true
}
