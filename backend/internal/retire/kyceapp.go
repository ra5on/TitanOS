package retire

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/config"
	command "github.com/ra5on/TitanOS/backend/internal/run"
)

// The Kyce app per account of 1.92 and 1.93 (package kyceapp, removed in
// 1.94: Kyce is built into titand again). Its containers carry the label
// titanos.kyce, their networks and projects are titanos-kyce-<id>, their
// data lies in .titanos/kyce/<account> next to Docker's data root, and the
// list of instances in /config/system/kyce-instances.json. The built-in
// Kyce keeps its data in .titanos/kyce-agent, which this never touches.
const (
	kyceLabel     = "label=titanos.kyce"
	kyceImage     = "ghcr.io/ra5on/kyce-server"
	kyceInstances = "system/kyce-instances.json"
	kyceDir       = "kyce"
	kyceNetworks  = "titanos-kyce-"
	kyceGuard     = "titanos_kyce"
)

// StopKyceApp stops the running Kyce containers at once (1.94 start): they
// keep their data, and with the restart policy "unless-stopped" they stay
// stopped, also after a restart of Docker. A fall-back to 1.93 starts them
// again; removing them waits for KyceApp.
func StopKyceApp(ctx context.Context, docker command.Runner) error {
	run := func(args ...string) (string, error) {
		c, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		return docker.Run(c, "", "docker", args...)
	}
	out, err := run("ps", "-q", "--filter", kyceLabel)
	if err != nil {
		return err
	}
	if ids := strings.Fields(out); len(ids) > 0 {
		_, err = run(append([]string{"stop"}, ids...)...)
	}
	return err
}

// KyceApp takes away what the Kyce containers left: containers, networks,
// the image, their host rule, their data and the list on the stick.
// Without Docker running it waits.
func KyceApp(store *config.Store, docker, nft command.Runner, dockerRoot func() string) Step {
	return Step{Name: "kyceapp", Fresh: true, Do: func(ctx context.Context) error {
		run := func(args ...string) (string, error) {
			c, cancel := context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
			return docker.Run(c, "", "docker", args...)
		}
		if _, err := run("info", "--format", "{{.ID}}"); err != nil {
			return fmt.Errorf("docker does not run: %w", err)
		}
		if out, err := run("ps", "-aq", "--filter", kyceLabel); err != nil {
			return err
		} else if ids := strings.Fields(out); len(ids) > 0 {
			if _, err := run(append([]string{"rm", "-f"}, ids...)...); err != nil {
				return err
			}
		}
		out, err := run("network", "ls", "-q", "--filter", "name="+kyceNetworks)
		if err != nil {
			return err
		}
		for _, id := range strings.Fields(out) {
			if _, err := run("network", "rm", id); err != nil {
				return err
			}
		}
		out, err = run("image", "ls", "-q", "--no-trunc", kyceImage)
		if err != nil {
			return err
		}
		for _, id := range unique(strings.Fields(out)) {
			if _, err := run("image", "rm", "-f", id); err != nil {
				return err
			}
		}
		// The host rule lives in RAM; a table that is gone is fine.
		if nft != nil {
			c, cancel := context.WithTimeout(ctx, 30*time.Second)
			_, _ = nft.Run(c, "", "nft", "delete", "table", "inet", kyceGuard)
			cancel()
		}
		root := dockerRoot()
		if root == "" {
			return errors.New("docker's volume is not known yet")
		}
		dir := kyceAppDir(root)
		if dir == "" {
			return fmt.Errorf("refusing to remove the Kyce folder next to %s", root)
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		if err := store.Remove(kyceInstances); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}}
}

// kyceAppDir is .titanos/kyce next to Docker's data root (.titanos/docker),
// "" when the root is not where it belongs.
func kyceAppDir(dockerRoot string) string {
	parent := filepath.Dir(filepath.Clean(dockerRoot))
	if filepath.Base(parent) != ".titanos" || filepath.Base(dockerRoot) != "docker" {
		return ""
	}
	return filepath.Join(parent, kyceDir)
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
