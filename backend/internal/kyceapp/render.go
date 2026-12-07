package kyceapp

import (
	"encoding/json"
	"errors"
	"net/netip"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Spec is everything that decides the compose file of one instance.
type Spec struct {
	ID string
	// Image is Repository@sha256:<digest>, nothing else.
	Image string
	// DataDir is the only folder the container sees (/data); EnvFile
	// holds its token and addresses, CAFile the TitanOS certificate
	// authority ("" none). Both stay outside DataDir.
	DataDir, EnvFile, CAFile string
	// TitanHost is the name of titand's web listener the container uses
	// (one its certificate covers), Gateway the host's address in the
	// instance's network, which that name points to.
	TitanHost, Gateway string
	// MemoryMiB is the memory limit (no swap beyond it).
	MemoryMiB int
	// UID runs the container; it owns DataDir.
	UID int
}

var (
	pinnedRE = regexp.MustCompile(`^` + regexp.QuoteMeta(Repository) + `@sha256:[0-9a-f]{64}$`)
	hostRE   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?)*$`)
)

// Pinned tells whether an image is the Kyce image by digest.
func Pinned(image string) bool { return pinnedRE.MatchString(image) }

// Check tells whether a spec can be rendered.
func (s Spec) Check() error {
	gw, gwErr := netip.ParseAddr(s.Gateway)
	switch {
	case !ValidID(s.ID):
		return errors.New("kyce: invalid id")
	case !Pinned(s.Image):
		return errors.New("kyce: image not pinned by digest")
	case s.CAFile == "":
		// The instance trusts only this authority (KYCE_TITAN_CA): without
		// it, it would never reach titand.
		return errors.New("kyce: no certificate authority of TitanOS")
	case !clean(s.DataDir) || !clean(s.EnvFile) || !clean(s.CAFile):
		return errors.New("kyce: invalid path")
	case strings.HasPrefix(s.EnvFile, s.DataDir+"/") || strings.HasPrefix(s.CAFile, s.DataDir+"/"):
		return errors.New("kyce: secrets inside the data folder")
	case !hostRE.MatchString(s.TitanHost):
		return errors.New("kyce: invalid name of titand")
	case gwErr != nil || !gw.Is4() || !gw.IsPrivate():
		return errors.New("kyce: invalid gateway")
	case s.MemoryMiB < 256:
		return errors.New("kyce: memory limit too low")
	case s.UID < 1:
		return errors.New("kyce: the container must not run as root")
	}
	return nil
}

func clean(p string) bool {
	return filepath.IsAbs(p) && filepath.Clean(p) == p && !strings.ContainsAny(p, ":\n\"'$,")
}

type obj = map[string]any

// Render makes the compose file of an instance: one hardened container
// on its internal network (made by titand, external here), no port, no
// Docker socket, its data folder as the only mount besides the CA. JSON
// is YAML, so compose reads it as it is.
func Render(s Spec) (string, error) {
	if err := s.Check(); err != nil {
		return "", err
	}
	mem := strconv.Itoa(s.MemoryMiB) + "m"
	user := strconv.Itoa(s.UID) + ":" + strconv.Itoa(s.UID)
	env := obj{"KYCE_DATA": "/data", "KYCE_PORT": strconv.Itoa(UIPort)}
	volumes := []string{s.DataDir + ":/data", s.CAFile + ":/etc/titanos/ca.pem:ro"}
	env["KYCE_TITAN_CA"] = "/etc/titanos/ca.pem"
	service := obj{
		"image":          s.Image,
		"pull_policy":    "never", // titand pulls by digest before
		"container_name": ContainerName(s.ID),
		"user":           user,
		"env_file":       []string{s.EnvFile},
		"environment":    env,
		// Only titand's name, pointing at the host's address in this
		// network; the network has no route anywhere else.
		"extra_hosts":   []string{s.TitanHost + ":" + s.Gateway},
		"volumes":       volumes,
		"tmpfs":         []string{"/tmp:size=256m,mode=1777"},
		"read_only":     true,
		"cap_drop":      []string{"ALL"},
		"security_opt":  []string{"no-new-privileges:true"},
		"pids_limit":    256,
		"mem_limit":     mem,
		"memswap_limit": mem,
		"restart":       "unless-stopped",
		"init":          true,
		"networks":      []string{"kyce"},
		"labels":        obj{Label: s.ID, Label + ".role": "instance"},
	}
	doc := obj{
		"name":     Project(s.ID),
		"services": obj{"kyce": service},
		"networks": obj{"kyce": obj{"external": true, "name": Network(s.ID)}},
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data) + "\n", nil
}
