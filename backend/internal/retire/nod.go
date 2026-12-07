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

// nodSettings is /config/nod/settings.json of the releases 1.69 to 1.91.
const nodSettings = "nod/settings.json"

// nodImages are the repositories of the images Nod pinned.
var nodImages = []string{
	"ghcr.io/ra5on/titanos-nod-server",
	"ghcr.io/ra5on/titanos-nod-browser",
	"ghcr.io/ra5on/titanos-nod-workspace",
}

// Nod takes away the Nods of the accounts: their containers, networks
// and images in Docker, their API tokens, their folders on Docker's volume
// and their settings on the stick. Without Docker running it waits.
func Nod(store *config.Store, docker command.Runner, dockerRoot func() string, revoke func(user, id string) error) Step {
	return Step{Name: "nod", Do: func(ctx context.Context) error {
		var s struct {
			Accounts []struct {
				User     string `json:"user"`
				ID       string `json:"id"`
				MCPToken string `json:"mcpToken"`
			} `json:"accounts"`
		}
		if err := store.ReadJSON(nodSettings, &s); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		run := func(args ...string) (string, error) {
			c, cancel := context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
			return docker.Run(c, "", "docker", args...)
		}
		if _, err := run("info", "--format", "{{.ID}}"); err != nil {
			return fmt.Errorf("docker does not run: %w", err)
		}
		// The containers carry the label titanos.nod (render.go of 1.91).
		if out, err := run("ps", "-aq", "--filter", "label=titanos.nod"); err != nil {
			return err
		} else if ids := strings.Fields(out); len(ids) > 0 {
			if _, err := run(append([]string{"rm", "-f"}, ids...)...); err != nil {
				return err
			}
		}
		for _, prefix := range []string{"titanos-nod-", "nod-workspace-titanos-", "nod-browser-titanos-"} {
			out, err := run("network", "ls", "-q", "--filter", "name="+prefix)
			if err != nil {
				return err
			}
			for _, id := range strings.Fields(out) {
				if _, err := run("network", "rm", id); err != nil {
					return err
				}
			}
		}
		for _, repo := range nodImages {
			out, err := run("image", "ls", "-q", "--no-trunc", repo)
			if err != nil {
				return err
			}
			for _, id := range unique(strings.Fields(out)) {
				if _, err := run("image", "rm", "-f", id); err != nil {
					return err
				}
			}
		}
		for _, a := range s.Accounts {
			if a.MCPToken != "" && revoke != nil {
				_ = revoke(a.User, a.MCPToken) // a token that is gone is fine
			}
		}
		root := dockerRoot()
		if root == "" {
			return errors.New("docker's volume is not known yet")
		}
		{
			dir := filepath.Join(filepath.Dir(root), "nod")
			if filepath.Base(filepath.Dir(dir)) != ".titanos" {
				return fmt.Errorf("refusing to remove %s", dir)
			}
			if err := os.RemoveAll(dir); err != nil {
				return err
			}
		}
		_ = os.RemoveAll("/run/titanos/nod")
		return store.RemoveAll("nod")
	}}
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
