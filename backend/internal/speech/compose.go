package speech

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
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
// published port, no host network, not privileged, and no other folder of
// .titanos mounted.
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
	var service *yaml.Node
	for i := 0; i+1 < len(services.Content); i += 2 {
		svc := services.Content[i+1]
		if svc.Kind != yaml.MappingNode {
			continue
		}
		image := scalar(mapGet(svc, "image"))
		match := label(svc, docker.SpeechRoleLabel) == role && label(svc, docker.SpeechEngineLabel) == cfg.engine
		if cfg.engine == EnginePhonon && label(svc, docker.SpeechEngineLabel) == "" && imageRepository(image) == docker.PhononRepository {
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
	if cfg.image != "" {
		mapSet(service, "image", str(cfg.image))
	}
	setEnv(service, cfg.env)
	if cfg.engine != EnginePhonon {
		if err := ownFolder(service, cfg.data); err != nil {
			return "", err
		}
		for _, key := range []string{"ports", "expose", "network_mode", "privileged", "cap_add", "x-titanos-hardware"} {
			mapDelete(service, key)
		}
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

// ownFolder mounts data at /config (a bind that never creates its source:
// a volume that is not there leaves the app stopped instead of writing into
// the RAM of the NAS) and refuses any other folder of .titanos.
func ownFolder(service *yaml.Node, data string) error {
	if data == "" || !strings.Contains(data, "/.titanos/"+feature+"/") {
		return errors.New("speech: no folder for the models")
	}
	mount := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
		str("type"), str("bind"), str("source"), str(data), str("target"), str("/config"),
		str("bind"), {Kind: yaml.MappingNode, Content: []*yaml.Node{str("create_host_path"), {Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"}}},
	}}
	volumes := mapGet(service, "volumes")
	if volumes == nil || volumes.Kind != yaml.SequenceNode {
		mapSet(service, "volumes", &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{mount}})
		return nil
	}
	kept := []*yaml.Node{}
	for _, entry := range volumes.Content {
		source, target := volumeParts(entry)
		if target == "/config" {
			continue
		}
		if strings.Contains(filepath.Clean(source)+"/", "/.titanos/") {
			return fmt.Errorf("%w: it mounts a folder of .titanos", errAppRefused)
		}
		kept = append(kept, entry)
	}
	volumes.Content = append([]*yaml.Node{mount}, kept...)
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

func mapDelete(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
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
