package docker

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Speech apps (PLAN §138-2, 1.52, docs/SPEECH.md): apps of the catalog that
// offer speech to text or text to speech over the Wyoming protocol –
// Whisper (Wyoming), Piper (Wyoming), Phonon. Package speech chooses one per
// direction and hands Home Assistant's ports through to it. They are found
// by the labels of their running or stopped containers (the Docker API,
// never the stick), Phonon also by its image: it came into the catalog
// before the labels, and a catalog update leaves installed files as they
// are.
//
// The labels use their own keys: a container with the label SpeechLabel
// ("titanos.speech") is one of the managed speech services and is no app.
const (
	SpeechRoleLabel    = "titanos.speech.role"    // stt or tts
	SpeechEngineLabel  = "titanos.speech.engine"  // whisper, piper or phonon
	SpeechWyomingLabel = "titanos.speech.wyoming" // the Wyoming port inside the container
)

// PhononRepository is the image of the catalog app Phonon.
const PhononRepository = "ghcr.io/gradium-ai/ptts-openai-server"

// SpeechMount is a mount of a speech app's container.
type SpeechMount struct {
	Source      string `json:"-"`
	Destination string `json:"-"`
}

// SpeechApp is the container of an app that offers speech.
type SpeechApp struct {
	App       string
	Service   string
	Container string
	Role      string
	Engine    string
	// Wyoming is the port inside the container.
	Wyoming int
	// Image as the app names it; ImageID the image it runs.
	Image   string
	ImageID string
	Running bool
	State   string
	// Networks the container is attached to, and its address there;
	// NetworkIDs the IDs of those networks.
	Networks   map[string]string
	NetworkIDs map[string]string
	// Published says whether a port of it is published on the NAS.
	Published   bool
	Privileged  bool
	HostNetwork bool
	// More of what the container may do beyond its own namespaces.
	CapAdd []string
	// Devices are the devices of the host it has (plus CDI requests).
	Devices    int
	CDI        []string
	HostSpaces bool // pid, ipc or user namespace of the host
	Unconfined bool // a security option switched off (seccomp, apparmor)
	Mounts     []SpeechMount
	// Token says whether HF_TOKEN has a value (Phonon). Only that: the
	// value itself is never kept.
	Token bool
}

type speechAppInspect struct {
	ID    string `json:"Id"`
	Image string
	State struct {
		Running bool
		Status  string
	}
	Config struct {
		Image  string
		Env    []string
		Labels map[string]string
	}
	HostConfig struct {
		Privileged     bool
		NetworkMode    string
		PortBindings   map[string][]struct{ HostPort string }
		CapAdd         []string
		Devices        []struct{ PathOnHost string }
		DeviceRequests []struct {
			Driver    string
			DeviceIDs []string
		}
		PidMode     string
		IpcMode     string
		UsernsMode  string
		SecurityOpt []string
	}
	Mounts []struct {
		Source      string
		Destination string
	}
	NetworkSettings struct {
		Networks map[string]struct{ IPAddress, NetworkID string }
	}
}

// imageRepository is the repository of an image reference: without tag
// and digest.
func imageRepository(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if colon := strings.LastIndex(image, ":"); colon > strings.LastIndex(image, "/") {
		image = image[:colon]
	}
	return image
}

// SpeechApps lists the containers of known apps that offer speech.
func (m *Manager) SpeechApps(ctx context.Context) ([]SpeechApp, error) {
	m.mu.Lock()
	known := m.knownApps()
	m.mu.Unlock()
	list, err := m.api.containers(ctx)
	if err != nil {
		return nil, err
	}
	out := []SpeechApp{}
	for _, c := range list {
		app := c.Labels["com.docker.compose.project"]
		if !slices.Contains(known, app) {
			continue
		}
		role, engine := c.Labels[SpeechRoleLabel], c.Labels[SpeechEngineLabel]
		port, _ := strconv.Atoi(c.Labels[SpeechWyomingLabel])
		byImage := false
		if engine == "" {
			ref, err := m.imageRef(ctx, c)
			if notFound(err) {
				continue
			} else if err != nil {
				return nil, err
			}
			byImage = imageRepository(ref) == PhononRepository
		}
		if byImage {
			role, engine, port = "tts", "phonon", 10200
		}
		if (role != "stt" && role != "tts") || (engine != "whisper" && engine != "piper" && engine != "phonon") || port < 1 || port > 65535 {
			continue
		}
		var info speechAppInspect
		if err := m.api.getJSON(ctx, "/containers/"+c.ID+"/json", nil, &info); err != nil {
			if notFound(err) {
				continue
			}
			return nil, err
		}
		a := SpeechApp{App: app, Service: c.Labels["com.docker.compose.service"], Container: info.ID, Role: role, Engine: engine,
			Wyoming: port, Image: info.Config.Image, ImageID: info.Image, Running: info.State.Running, State: info.State.Status,
			Networks: map[string]string{}, NetworkIDs: map[string]string{}, Privileged: info.HostConfig.Privileged, HostNetwork: info.HostConfig.NetworkMode == "host",
			CapAdd: info.HostConfig.CapAdd, Devices: len(info.HostConfig.Devices),
			HostSpaces: info.HostConfig.PidMode == "host" || info.HostConfig.IpcMode == "host" || info.HostConfig.UsernsMode == "host"}
		for name, n := range info.NetworkSettings.Networks {
			a.Networks[name], a.NetworkIDs[name] = n.IPAddress, n.NetworkID
		}
		for _, r := range info.HostConfig.DeviceRequests {
			if r.Driver != "cdi" {
				a.Devices++
				continue
			}
			a.CDI = append(a.CDI, r.DeviceIDs...)
		}
		for _, opt := range info.HostConfig.SecurityOpt {
			if strings.Contains(opt, "unconfined") {
				a.Unconfined = true
			}
		}
		for _, bindings := range info.HostConfig.PortBindings {
			if len(bindings) > 0 {
				a.Published = true
			}
		}
		for _, mount := range info.Mounts {
			a.Mounts = append(a.Mounts, SpeechMount{Source: mount.Source, Destination: mount.Destination})
		}
		wyoming := false
		for _, env := range info.Config.Env {
			if value, ok := strings.CutPrefix(env, "HF_TOKEN="); ok {
				a.Token = strings.TrimSpace(value) != ""
			}
			wyoming = wyoming || strings.HasPrefix(env, "PTTS_WYOMING_ADDR=")
		}
		// Phonon without labels: only the service that speaks Wyoming, not
		// the one that prepares its folder (same image).
		if byImage && !wyoming {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

// SpeechNetworkID is the ID of the network of the speech services, only
// if it is that network: internal and with its label. "" if there is none.
func (m *Manager) SpeechNetworkID(ctx context.Context) (string, error) {
	var n struct {
		ID       string `json:"Id"`
		Internal bool
		Labels   map[string]string
	}
	err := m.api.getJSON(ctx, "/networks/"+SpeechNetwork, nil, &n)
	if notFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !n.Internal || n.Labels[SpeechLabel] != "1" {
		return "", nil
	}
	return n.ID, nil
}

// AppJob is the setup, update or change of an app that runs or failed.
func (m *Manager) AppJob(name string) (Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job := m.jobs[name]
	if job == nil {
		return Job{}, false
	}
	return *job, true
}

// usesSpeechNetwork says whether a compose file attaches to the network of
// the speech services: an app of the catalog like Whisper (Wyoming) names it
// as external, so it must be there before "up".
func usesSpeechNetwork(compose string) bool {
	if !strings.Contains(compose, SpeechNetwork) {
		return false
	}
	var doc struct {
		Networks map[string]struct {
			Name     string `yaml:"name"`
			External any    `yaml:"external"`
		} `yaml:"networks"`
	}
	if yaml.Unmarshal([]byte(compose), &doc) != nil {
		return false
	}
	for key, n := range doc.Networks {
		if key == SpeechNetwork || n.Name == SpeechNetwork {
			return true
		}
	}
	return false
}
