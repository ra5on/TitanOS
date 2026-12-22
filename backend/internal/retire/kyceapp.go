package retire

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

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

// StopKyceApp stops the running Kyce containers at once (1.94 start). A
// fall-back to 1.93 starts them again; removing them waits for KyceApp.
func StopKyceApp(ctx context.Context, docker command.Runner) error {
	return dockerCLI{ctx, docker}.stop(kyceLabel)
}

// KyceApp takes away what the Kyce containers left: containers, networks,
// the image, their host rule, their data and the list on the stick.
// Without Docker running it waits.
func KyceApp(store *config.Store, docker, nft command.Runner, dockerRoot func() string) Step {
	return Step{Name: "kyceapp", Fresh: true, Do: func(ctx context.Context) error {
		d := dockerCLI{ctx, docker}
		if err := d.answers(); err != nil {
			return err
		}
		if err := d.removeContainers(kyceLabel); err != nil {
			return err
		}
		if err := d.removeNetworks(kyceNetworks); err != nil {
			return err
		}
		if err := d.removeImages(kyceImage); err != nil {
			return err
		}
		dropTable(ctx, nft, kyceGuard)
		root := dockerRoot()
		if root == "" {
			return errors.New("docker's volume is not known yet")
		}
		dir := besideDocker(root, kyceDir)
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
