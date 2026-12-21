package retire

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ra5on/TitanOS/backend/internal/config"
	command "github.com/ra5on/TitanOS/backend/internal/run"
)

// Nod, the agent an account could have (1.69–1.91 and 1.98–2.05), removed
// for good in 2.06 (owner 22.12.2026: "nod entfernen"). Its containers
// carry the label titanos.nod=<id>; the stack is the project
// titanos-nod-<id>, Nod itself wanted nod-workspace-… and nod-browser-….
// Their data lies in .titanos/nod/<id> next to Docker's data root, the list
// with the secrets in /config/nod.
const (
	nodLabel  = "label=titanos.nod"
	nodDir    = "nod"
	nodConfig = "nod"
	// nodGuard is the nft table that kept Nod's browsers out of the home
	// network.
	nodGuard = "titanos_nod"
)

// nodRuntime held the sockets of Nod's gates (a variable for the test).
var nodRuntime = "/run/titanos/nod"

// nodNetworks are the names Nod's networks start with.
var nodNetworks = []string{"titanos-nod-", "nod-workspace-titanos-", "nod-browser-titanos-"}

// nodImages are the repositories of the images TitanOS built for Nod.
var nodImages = []string{
	"ghcr.io/ra5on/titanos-nod-server",
	"ghcr.io/ra5on/titanos-nod-browser",
	"ghcr.io/ra5on/titanos-nod-workspace",
}

// StopNod stops the running Nods at the first start of 2.06, before their
// host rule goes: nothing manages them any more and nobody can open them.
// Their data stays, a fall-back to 2.05 starts them again; removing them
// waits for Nod.
func StopNod(ctx context.Context, docker, nft command.Runner) error {
	if err := (dockerCLI{ctx, docker}).stop(nodLabel); err != nil {
		return err
	}
	dropTable(ctx, nft, nodGuard)
	return nil
}

// Nod takes away the Nods of the accounts: containers, networks and images
// in Docker, the host rule, what the API holds of them (revoke: tokens and
// rights), their folders on Docker's volume and their settings on the
// stick. Without Docker running it waits.
//
// The step is not called "nod": 1.98 noted that name as done on every NAS
// (Runner.Kept), so that 1.92–1.97 leave a Nod alone after a fall-back.
func Nod(store *config.Store, docker, nft command.Runner, dockerRoot func() string, revoke func() error) Step {
	return Step{Name: "nod-2.06", Fresh: true, Do: func(ctx context.Context) error {
		d := dockerCLI{ctx, docker}
		if err := d.answers(); err != nil {
			return err
		}
		// Known before anything goes: without the folder's place the step
		// waits as a whole.
		root := dockerRoot()
		if root == "" {
			return errors.New("docker's volume is not known yet")
		}
		dir := besideDocker(root, nodDir)
		if dir == "" {
			return fmt.Errorf("refusing to remove the Nod folder next to %s", root)
		}
		// The images of the containers: besides TitanOS's own the database.
		used, err := nodImagesInUse(d)
		if err != nil {
			return err
		}
		if err := d.removeContainers(nodLabel); err != nil {
			return err
		}
		for _, prefix := range nodNetworks {
			if err := d.removeNetworks(prefix); err != nil {
				return err
			}
		}
		for _, repo := range nodImages {
			if err := d.removeImages(repo); err != nil {
				return err
			}
		}
		// Without -f, so Docker refuses an image an app uses or another
		// name points to; that one stays.
		for _, id := range used {
			_, _ = d.run("image", "rm", id)
		}
		dropTable(ctx, nft, nodGuard)
		if revoke != nil {
			if err := revoke(); err != nil {
				return err
			}
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		_ = os.RemoveAll(nodRuntime)
		return store.RemoveAll(nodConfig)
	}}
}

func nodImagesInUse(d dockerCLI) ([]string, error) {
	out, err := d.run("ps", "-aq", "--filter", nodLabel)
	if err != nil {
		return nil, err
	}
	ids := strings.Fields(out)
	if len(ids) == 0 {
		return nil, nil
	}
	out, err = d.run(append([]string{"inspect", "--type", "container", "--format", "{{.Image}}"}, ids...)...)
	if err != nil {
		return nil, err
	}
	return unique(strings.Fields(out)), nil
}
