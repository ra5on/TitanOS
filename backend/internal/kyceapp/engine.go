package kyceapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"strings"
	"time"
)

// Engine is what an instance needs of Docker. CLI is the real one; tests
// bring their own.
type Engine interface {
	// HasImage tells whether an image (repository@digest) is there.
	HasImage(ctx context.Context, ref string) bool
	// Pull fetches an image by its digest.
	Pull(ctx context.Context, ref string) error
	// ImageID is the local ID (sha256:…) of an image.
	ImageID(ctx context.Context, ref string) (string, error)
	// Compose runs docker compose for a project with its file.
	Compose(ctx context.Context, project, file string, args ...string) ([]byte, error)
	// Network makes the internal network of an instance unless it is
	// there (bridge name, label titanos.kyce=id) and returns its gateway,
	// the host's address in it. A network of that name without the label
	// or not internal is refused, never used.
	Network(ctx context.Context, name, bridge, id string) (gateway string, err error)
	// RemoveNetwork removes the network of an instance (missing: nil).
	RemoveNetwork(ctx context.Context, name, id string) error
	// Container describes the container of an instance and its address in
	// network; a missing container is the zero value.
	Container(ctx context.Context, name, network string) (Container, error)
}

// Container is what titand checks of a running instance.
type Container struct {
	Exists, Running bool
	// Image is the ID of the image it runs (sha256:…).
	Image string
	// Address is its IPv4 address in the instance's network.
	Address string
}

// CLI talks to Docker through its command line, as the apps do.
type CLI struct{}

func command(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		text := strings.TrimSpace(errOut.String() + "\n" + out.String())
		if len(text) > 2000 {
			text = text[len(text)-2000:]
		}
		return out.Bytes(), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args[:min(2, len(args))], " "), err, text)
	}
	return out.Bytes(), nil
}

func missing(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "no such") || strings.Contains(s, "not found")
}

func (CLI) HasImage(ctx context.Context, ref string) bool {
	_, err := command(ctx, 30*time.Second, "docker", "image", "inspect", "--format", "{{.Id}}", ref)
	return err == nil
}

func (CLI) Pull(ctx context.Context, ref string) error {
	_, err := command(ctx, 30*time.Minute, "docker", "pull", "--quiet", ref)
	return err
}

func (CLI) ImageID(ctx context.Context, ref string) (string, error) {
	out, err := command(ctx, 30*time.Second, "docker", "image", "inspect", "--format", "{{.Id}}", ref)
	return strings.TrimSpace(string(out)), err
}

func (CLI) Compose(ctx context.Context, project, file string, args ...string) ([]byte, error) {
	return command(ctx, 10*time.Minute, "docker", append([]string{"compose", "--file", file, "--project-name", project}, args...)...)
}

// inspectNetwork reads label, internal flag and gateway of a network.
func inspectNetwork(ctx context.Context, name string) (label string, internal bool, gateway string, err error) {
	out, err := command(ctx, 30*time.Second, "docker", "network", "inspect", "--format",
		`{{index .Labels "`+Label+`"}}|{{.Internal}}|{{range .IPAM.Config}}{{.Gateway}} {{end}}`, name)
	if err != nil {
		return "", false, "", err
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 3)
	if len(parts) != 3 {
		return "", false, "", errors.New("kyce: unreadable network")
	}
	for g := range strings.FieldsSeq(parts[2]) {
		if a, err := netip.ParseAddr(g); err == nil && a.Is4() {
			gateway = g
			break
		}
	}
	return parts[0], parts[1] == "true", gateway, nil
}

func (CLI) Network(ctx context.Context, name, bridge, id string) (string, error) {
	label, internal, gateway, err := inspectNetwork(ctx, name)
	if err != nil {
		if !missing(err) {
			return "", err
		}
		if _, err := command(ctx, time.Minute, "docker", "network", "create", "--internal", "--driver", "bridge",
			"--opt", "com.docker.network.bridge.name="+bridge, "--label", Label+"="+id, name); err != nil {
			return "", err
		}
		if label, internal, gateway, err = inspectNetwork(ctx, name); err != nil {
			return "", err
		}
	}
	switch {
	case label != id:
		return "", fmt.Errorf("kyce: network %s does not belong to instance %s", name, id)
	case !internal:
		return "", fmt.Errorf("kyce: network %s is not internal", name)
	case gateway == "":
		return "", fmt.Errorf("kyce: network %s has no IPv4 gateway", name)
	}
	return gateway, nil
}

func (CLI) RemoveNetwork(ctx context.Context, name, id string) error {
	label, _, _, err := inspectNetwork(ctx, name)
	if err != nil {
		if missing(err) {
			return nil
		}
		return err
	}
	if label != id {
		return fmt.Errorf("kyce: network %s does not belong to instance %s", name, id)
	}
	_, err = command(ctx, time.Minute, "docker", "network", "rm", name)
	return err
}

func (CLI) Container(ctx context.Context, name, network string) (Container, error) {
	out, err := command(ctx, 30*time.Second, "docker", "inspect", "--type", "container", "--format",
		`{{.State.Running}}|{{.Image}}|{{with index .NetworkSettings.Networks "`+network+`"}}{{.IPAddress}}{{end}}`, name)
	if err != nil {
		if missing(err) {
			return Container{}, nil
		}
		return Container{}, err
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 3)
	if len(parts) != 3 {
		return Container{}, errors.New("kyce: unreadable container")
	}
	return Container{Exists: true, Running: parts[0] == "true", Image: parts[1], Address: parts[2]}, nil
}
