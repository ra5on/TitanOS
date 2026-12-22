package retire

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	command "github.com/ra5on/TitanOS/backend/internal/run"
)

// What the steps for features that ran in containers share.

type dockerCLI struct {
	ctx    context.Context
	runner command.Runner
}

func (d dockerCLI) run(args ...string) (string, error) {
	c, cancel := context.WithTimeout(d.ctx, 2*time.Minute)
	defer cancel()
	return d.runner.Run(c, "", "docker", args...)
}

// answers reports as an error that Docker does not run (yet).
func (d dockerCLI) answers() error {
	if _, err := d.run("info", "--format", "{{.ID}}"); err != nil {
		return fmt.Errorf("docker does not run: %w", err)
	}
	return nil
}

// stop stops the running containers with a label. They keep their data,
// and with the restart policy "unless-stopped" they stay stopped, also
// after a restart of Docker.
func (d dockerCLI) stop(label string) error {
	out, err := d.run("ps", "-q", "--filter", label)
	if err != nil {
		return err
	}
	if ids := strings.Fields(out); len(ids) > 0 {
		_, err = d.run(append([]string{"stop"}, ids...)...)
	}
	return err
}

// removeContainers removes the containers with a label, running or not.
func (d dockerCLI) removeContainers(label string) error {
	out, err := d.run("ps", "-aq", "--filter", label)
	if err != nil {
		return err
	}
	if ids := strings.Fields(out); len(ids) > 0 {
		_, err = d.run(append([]string{"rm", "-f"}, ids...)...)
	}
	return err
}

// removeNetworks removes the networks whose name starts with prefix.
func (d dockerCLI) removeNetworks(prefix string) error {
	out, err := d.run("network", "ls", "--format", "{{.Name}}", "--filter", "name="+prefix)
	if err != nil {
		return err
	}
	for _, name := range strings.Fields(out) {
		// Docker's filter also finds the text in the middle of a name.
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		if _, err := d.run("network", "rm", name); err != nil {
			return err
		}
	}
	return nil
}

// removeImages removes every image of a repository of TitanOS.
func (d dockerCLI) removeImages(repo string) error {
	out, err := d.run("image", "ls", "-q", "--no-trunc", repo)
	if err != nil {
		return err
	}
	for _, id := range unique(strings.Fields(out)) {
		if _, err := d.run("image", "rm", "-f", id); err != nil {
			return err
		}
	}
	return nil
}

// dropTable removes a host rule. It lives in RAM; one that is gone is fine.
func dropTable(ctx context.Context, nft command.Runner, table string) {
	if nft == nil {
		return
	}
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, _ = nft.Run(c, "", "nft", "delete", "table", "inet", table)
}

// besideDocker is .titanos/<name> next to Docker's data root
// (.titanos/docker), "" when the root is not where it belongs.
func besideDocker(dockerRoot, name string) string {
	parent := filepath.Dir(filepath.Clean(dockerRoot))
	if filepath.Base(parent) != ".titanos" || filepath.Base(dockerRoot) != "docker" {
		return ""
	}
	return filepath.Join(parent, name)
}

func unique(list []string) []string {
	seen := map[string]bool{}
	out := list[:0]
	for _, v := range list {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
