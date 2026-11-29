package speech

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ra5on/TitanOS/backend/internal/docker"
	"go.yaml.in/yaml/v3"
)

// appConfig is what TitanOS enters into a speech app's compose file.
type appConfig struct {
	engine string
	// image replaces the service's image; "" keeps it (Phonon).
	image string
	env   [][2]string
	// data is the folder of .titanos/speech mounted at /config; "" for
	// Phonon, which keeps its own folder.
	data string
	// hardware is the graphics card (x-titanos-hardware), nil for none.
	hardware []string
}

var errCompose = errors.New("speech: the compose file of the app cannot be read")

// configureCompose enters cfg into the service of the app that offers role
// with cfg.engine, keeping everything else of the file (comments, the other
// services, the description). For Whisper and Piper it also makes sure the
// app stays without the internet: only the network titanos-speech, no
// published port, no host network, not privileged, and only its own
// folder of .titanos/speech mounted.
func configureCompose(text, role string, cfg appConfig) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return "", errCompose
	}
	root := doc.Content[0]
	services := mapGet(root, "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return "", errCompose
	}
	// A service with the labels of the direction wins. Phonon installed
	// before the labels is found by its image – only the service that
	// speaks Wyoming, not the one with the same image that prepares its
	// folder (as docker.SpeechApps).
	labelled := false
	for i := 0; i+1 < len(services.Content); i += 2 {
		if label(services.Content[i+1], docker.SpeechEngineLabel) != "" {
			labelled = true
		}
	}
	var service *yaml.Node
	for i := 0; i+1 < len(services.Content); i += 2 {
		svc := services.Content[i+1]
		if svc.Kind != yaml.MappingNode {
			continue
		}
		image := scalar(mapGet(svc, "image"))
		match := label(svc, docker.SpeechRoleLabel) == role && label(svc, docker.SpeechEngineLabel) == cfg.engine
		if cfg.engine == EnginePhonon && !labelled && imageRepository(image) == docker.PhononRepository && hasEnv(svc, "PTTS_WYOMING_ADDR") {
			match = true
		}
		if !match {
			continue
		}
		if service != nil {
			return "", fmt.Errorf("%w: two services offer %s", ErrNotSpeech, role)
		}
		if imageRepository(image) != engineRepository(cfg.engine) {
			return "", fmt.Errorf("%w: the image is not %s", ErrNotSpeech, engineRepository(cfg.engine))
		}
		service = svc
	}
	if service == nil {
		return "", ErrNotSpeech
	}
	if cfg.engine != EnginePhonon {
		// Whisper and Piper: one service, written out in full – nothing that
		// comes from elsewhere (an anchor, a merge, extends, an include) and
		// no other service that could take its folder or network.
		if mapGet(root, "include") != nil || len(services.Content) != 2 {
			return "", fmt.Errorf("%w: only the one service of the app", ErrNotSpeech)
		}
		if borrowed(service) {
			return "", fmt.Errorf("%w: the service takes parts from elsewhere", ErrNotSpeech)
		}
		keepOnly(service, allowedKeys)
	}
	if cfg.image != "" {
		mapSet(service, "image", str(cfg.image))
	}
	setEnv(service, cfg.env)
	if cfg.engine != EnginePhonon {
		if err := ownFolder(service, cfg.data); err != nil {
			return "", err
		}
		mapSet(service, "security_opt", &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{str("no-new-privileges=true")}})
		mapSet(service, "networks", &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{str(docker.SpeechNetwork)}})
		if len(cfg.hardware) > 0 {
			list := &yaml.Node{Kind: yaml.SequenceNode}
			for _, id := range cfg.hardware {
				list.Content = append(list.Content, str(id))
			}
			mapSet(service, "x-titanos-hardware", list)
		}
		networks := mapGet(root, "networks")
		if networks == nil || networks.Kind != yaml.MappingNode {
			networks = &yaml.Node{Kind: yaml.MappingNode}
			mapSet(root, "networks", networks)
		}
		mapSet(networks, docker.SpeechNetwork, &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{str("external"), {Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"}}})
	}
	// The symbol of the app on the Docker page, as an install from the app
	// store writes it (web/src/lib/compose/template.ts).
	if meta := mapGet(root, "x-titanos"); meta != nil && label(service, "titanos.icon") == "" {
		if icon := scalar(mapGet(meta, "icon")); strings.HasPrefix(icon, "https://") && !strings.ContainsAny(icon, " \n") {
			setLabel(service, "titanos.icon", icon)
		}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// allowedKeys are what a Whisper or Piper service keeps of its file; all
// else (ports, devices, capabilities, namespaces of the host, other
// folders, …) goes when TitanOS enters its settings.
var allowedKeys = []string{"image", "restart", "environment", "labels", "logging", "healthcheck", "cpuset", "cpus", "mem_limit", "mem_reservation", "stop_grace_period"}

func keepOnly(m *yaml.Node, keys []string) {
	kept := []*yaml.Node{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if slices.Contains(keys, m.Content[i].Value) {
			kept = append(kept, m.Content[i], m.Content[i+1])
		}
	}
	m.Content = kept
}

// borrowed says whether a node takes content from elsewhere: an anchor,
// an alias, a merge key or extends.
func borrowed(n *yaml.Node) bool {
	if n.Kind == yaml.AliasNode || n.Anchor != "" {
		return true
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if k := n.Content[i].Value; k == "<<" || k == "extends" {
				return true
			}
		}
	}
	for _, c := range n.Content {
		if borrowed(c) {
			return true
		}
	}
	return false
}

// ownFolder makes data at /config the only folder of the service (a bind
// that never creates its source: a volume that is not there leaves the app
// stopped instead of writing into the RAM of the NAS). Whisper and Piper
// need nothing else; another folder – of .titanos or above it – is dropped.
func ownFolder(service *yaml.Node, data string) error {
	if data == "" || !strings.Contains(data, "/.titanos/"+feature+"/") {
		return errors.New("speech: no folder for the models")
	}
	mount := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
		str("type"), str("bind"), str("source"), str(data), str("target"), str("/config"),
		str("bind"), {Kind: yaml.MappingNode, Content: []*yaml.Node{str("create_host_path"), {Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"}}},
	}}
	mapSet(service, "volumes", &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{mount}})
	return nil
}

// volumeParts reads the source and target of a volume entry, short
// ("src:dst:ro") or long (type/source/target).
func volumeParts(entry *yaml.Node) (source, target string) {
	switch entry.Kind {
	case yaml.ScalarNode:
		parts := strings.Split(entry.Value, ":")
		if len(parts) == 1 {
			return "", parts[0]
		}
		return parts[0], parts[1]
	case yaml.MappingNode:
		return scalar(mapGet(entry, "source")), scalar(mapGet(entry, "target"))
	}
	return "", ""
}

func str(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func scalar(n *yaml.Node) string {
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}

func mapGet(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// mapSet sets key in place where it is (keeping its position), else at the end.
func mapSet(m *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = value
			return
		}
	}
	m.Content = append(m.Content, str(key), value)
}

// label reads a label of a service, whether its labels are a map or a list.
func label(service *yaml.Node, key string) string {
	labels := mapGet(service, "labels")
	if labels == nil {
		return ""
	}
	if labels.Kind == yaml.MappingNode {
		return scalar(mapGet(labels, key))
	}
	for _, entry := range labels.Content {
		if k, v, ok := strings.Cut(entry.Value, "="); ok && k == key {
			return v
		}
	}
	return ""
}

func setLabel(service *yaml.Node, key, value string) {
	labels := mapGet(service, "labels")
	if labels == nil {
		labels = &yaml.Node{Kind: yaml.MappingNode}
		mapSet(service, "labels", labels)
	}
	if labels.Kind == yaml.MappingNode {
		mapSet(labels, key, str(value))
		return
	}
	labels.Content = append(labels.Content, str(key+"="+value))
}

// hasEnv says whether a service sets a variable (map or list form).
func hasEnv(service *yaml.Node, name string) bool {
	environment := mapGet(service, "environment")
	if environment == nil {
		return false
	}
	if environment.Kind == yaml.MappingNode {
		return mapGet(environment, name) != nil
	}
	for _, entry := range environment.Content {
		if k, _, _ := strings.Cut(entry.Value, "="); k == name {
			return true
		}
	}
	return false
}

// setEnv sets variables of a service, whether its environment is a map or
// a list; others stay, also a ${NAME} that refers to a secret of the app.
func setEnv(service *yaml.Node, env [][2]string) {
	if len(env) == 0 {
		return
	}
	environment := mapGet(service, "environment")
	if environment == nil || (environment.Kind != yaml.MappingNode && environment.Kind != yaml.SequenceNode) {
		environment = &yaml.Node{Kind: yaml.MappingNode}
		mapSet(service, "environment", environment)
	}
	for _, kv := range env {
		if environment.Kind == yaml.MappingNode {
			mapSet(environment, kv[0], &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: kv[1], Style: yaml.DoubleQuotedStyle})
			continue
		}
		set := false
		for _, entry := range environment.Content {
			if name, _, _ := strings.Cut(entry.Value, "="); name == kv[0] {
				entry.Value, set = kv[0]+"="+kv[1], true
			}
		}
		if !set {
			environment.Content = append(environment.Content, str(kv[0]+"="+kv[1]))
		}
	}
}
