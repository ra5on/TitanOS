package apptemplate

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Reason is why TitanOS does not install a template over MCP.
type Reason struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// Codes of a Reason.
const (
	ReasonFormat        = "format"
	ReasonPrivileged    = "privileged"
	ReasonHostNetwork   = "host_network"
	ReasonDockerSocket  = "docker_socket"
	ReasonHostPath      = "host_path"
	ReasonCapabilities  = "capabilities"
	ReasonDevices       = "devices"
	ReasonMissingDevice = "missing_device"
	ReasonCPU           = "cpu"
	ReasonPerAccount    = "per_account"
	ReasonSecret        = "secret_from_person"
	ReasonSource        = "source"
	// ReasonField is a field or value that is not on the list below.
	ReasonField = "field"
)

// speechNetwork is the internal network of TitanOS between its speech
// services, the only one of another app a template may name.
const speechNetwork = "titanos-speech"

var (
	socketRE    = regexp.MustCompile(`(^|/)(docker|containerd|podman)\.sock$`)
	volumeRE    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	serviceRE   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	restartRE   = regexp.MustCompile(`^(no|always|unless-stopped|on-failure(:[0-9]+)?)$`)
	referenceRE = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)(:-)?\}$`)
	noNewRE     = regexp.MustCompile(`^no-new-privileges([:=]true)?$`)
	secretRE    = regexp.MustCompile(`(?i)(pass|pwd|token|secret|credential|api_?key|(^|_)key(_|$))`)
)

// SecretName reports whether a variable is called like a secret. Templates
// do not mark every one of them.
func SecretName(name string) bool { return secretRE.MatchString(name) }

// Private reports whether the value of a variable stays between the person
// and the browser: it is neither asked for nor shown over MCP.
func (v Var) Private() bool { return v.Secret || SecretName(v.Name) }

// refusal collects the reasons against one compose file.
type refusal struct {
	reasons []Reason
	// secrets are the variables of .env, shares the folders chosen by name.
	secrets map[string]bool
	shares  []string
	volumes map[string]bool
}

func (r *refusal) add(code, format string, args ...any) {
	reason := Reason{code, fmt.Sprintf(format, args...)}
	if !slices.Contains(r.reasons, reason) {
		r.reasons = append(r.reasons, reason)
	}
}

// Refuse returns what keeps a compose file from being installed over MCP.
// Everything that is not known to stay inside the container is refused, so
// that a new Compose option is too. shares are the folders that may be
// mounted besides the app's own; form is nil if it could not be read.
//
// It is asked twice: for the template and for what Build made of it.
func Refuse(compose string, form *Form, shares []string) []Reason {
	r := &refusal{secrets: map[string]bool{}, shares: shares, volumes: map[string]bool{}}
	root, err := parse(compose)
	if err != nil {
		r.add(ReasonFormat, "%v", err)
		return r.reasons
	}
	if form != nil {
		r.form(form)
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		name, node := key(root.Content[i]), root.Content[i+1]
		if name != "x-titanos" {
			r.interpolation(name, node)
		}
		switch name {
		case "services", "x-titanos":
		case "volumes":
			// driver_opts, name and external reach folders of the NAS or
			// the volumes of other apps.
			for volume, definition := range r.object(name, node) {
				if len(object(definition)) > 0 || definition != nil && object(definition) == nil {
					r.add(ReasonField, "volumes.%s is not a plain volume of the app", volume)
				}
				r.volumes[volume] = true
			}
		case "configs":
			for config, definition := range r.object(name, node) {
				if fields := object(definition); len(fields) != 1 || !isText(fields["content"]) {
					r.add(ReasonField, "configs.%s is not given in the template itself", config)
				}
			}
		case "networks":
			for network, definition := range r.object(name, node) {
				fields := object(definition)
				speech := network == speechNetwork && len(fields) == 1 && fields["external"] == true
				internal := len(fields) == 1 && fields["internal"] == true
				if !strings.HasPrefix(network, "titanos-") && (definition == nil || fields != nil && len(fields) == 0 || internal) || speech {
					continue
				}
				r.add(ReasonField, "networks.%s is not a plain network of the app", network)
			}
		default:
			r.add(ReasonField, "%s is not supported", name)
		}
	}
	meta := get(root, "x-titanos")
	if meta == nil || meta.Kind != yaml.MappingNode {
		r.add(ReasonFormat, "the template has no x-titanos block")
	}
	if hardware := get(meta, "hardware"); hardware != nil && !empty(value(hardware)) {
		r.add(ReasonDevices, "the app is given hardware of the NAS (x-titanos.hardware)")
	}
	if account := value(get(meta, "perAccount")); account != nil && account != false {
		r.add(ReasonPerAccount, "TitanOS sets this app up per account itself")
	}
	services := get(root, "services")
	if services == nil || services.Kind != yaml.MappingNode || len(services.Content) == 0 {
		r.add(ReasonFormat, "the template has no services")
		return r.reasons
	}
	for i := 0; i+1 < len(services.Content); i += 2 {
		r.service(key(services.Content[i]), services.Content[i+1])
	}
	return r.reasons
}

// form refuses what only the person at the browser can fill in.
func (r *refusal) form(form *Form) {
	for _, v := range form.Vars {
		switch {
		case v.Origin == "generated":
			r.secrets[v.Name] = true
		case v.Private() && v.Value != "" && v.Origin != "titanos":
			r.add(ReasonSecret, "%s has a default value everybody knows; the person has to choose one", v.Name)
		case v.Private() && v.Required && v.Origin != "titanos":
			r.add(ReasonSecret, "%s is a secret the person has to enter", v.Name)
		}
	}
}

// interpolation refuses variables Compose would fill in: they could turn
// any value into another one after it was checked, or bring in variables
// of titand. Only secrets of the app itself are referred to that way.
func (r *refusal) interpolation(at string, n *yaml.Node) {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			name := key(n.Content[i])
			if strings.Contains(name, "$") {
				r.add(ReasonField, "a name in %s contains $", at)
			}
			r.interpolation(at+"."+name, n.Content[i+1])
		}
	case yaml.SequenceNode:
		for _, child := range n.Content {
			r.interpolation(at, child)
		}
	default:
		v := strings.ReplaceAll(n.Value, "$$", "")
		if !strings.Contains(v, "$") {
			return
		}
		if parts := strings.Split(at, "."); len(parts) >= 4 && parts[0] == "services" && parts[len(parts)-2] == "environment" {
			if m := referenceRE.FindStringSubmatch(n.Value); m != nil && r.secrets[m[1]] {
				return
			}
		}
		r.add(ReasonField, "%s contains a variable that is not a generated secret of the app", at)
	}
}

func (r *refusal) object(at string, n *yaml.Node) map[string]any {
	v := value(n)
	if v != nil && object(v) == nil {
		r.add(ReasonField, "%s has an unusual form", at)
	}
	return object(v)
}

func empty(v any) bool {
	list, isList := v.([]any)
	return v == nil || isList && len(list) == 0
}

func isText(v any) bool { _, ok := v.(string); return ok }

func plain(v any) bool {
	switch v.(type) {
	case string, bool, float64:
		return true
	}
	return false
}

func every(v any, ok func(any) bool) bool {
	list, isList := v.([]any)
	return isList && !slices.ContainsFunc(list, func(entry any) bool { return !ok(entry) })
}

func texts(v any) bool { return every(v, plain) }

func only(v any, names ...string) bool {
	m := object(v)
	for name := range m {
		if !slices.Contains(names, name) {
			return false
		}
	}
	return m != nil
}

// harmless are options of a service that stay inside its container, each
// with the form it may have.
var harmless = map[string]func(any) bool{
	"image":      func(v any) bool { s, ok := v.(string); return ok && validImage(s) },
	"restart":    func(v any) bool { s, ok := v.(string); return ok && restartRE.MatchString(s) },
	"command":    func(v any) bool { return v == nil || plain(v) || texts(v) },
	"entrypoint": func(v any) bool { return v == nil || plain(v) || texts(v) },
	"environment": func(v any) bool {
		names := []string{}
		if list, ok := v.([]any); ok {
			for _, entry := range list {
				name, _, _ := strings.Cut(text(entry), "=")
				names = append(names, name)
			}
		} else {
			for name, entry := range object(v) {
				if entry != nil && !plain(entry) {
					return false
				}
				names = append(names, name)
			}
		}
		return !slices.ContainsFunc(names, func(name string) bool { return !envNameRE.MatchString(name) })
	},
	"depends_on": func(v any) bool {
		for _, dependency := range object(v) {
			if !only(dependency, "condition", "required", "restart") {
				return false
			}
		}
		return texts(v) || object(v) != nil
	},
	"healthcheck": func(v any) bool {
		return only(v, "test", "interval", "timeout", "retries", "start_period", "start_interval", "disable")
	},
	"user":              plain,
	"working_dir":       isText,
	"init":              plain,
	"tty":               plain,
	"stdin_open":        plain,
	"read_only":         plain,
	"stop_grace_period": plain,
	"stop_signal":       plain,
	"shm_size":          plain,
	"mem_limit":         plain,
	"cpus":              plain,
	"pids_limit":        plain,
	"tmpfs":             func(v any) bool { return isText(v) || texts(v) },
	"cap_drop":          texts,
	"security_opt": func(v any) bool {
		return every(v, func(entry any) bool { return noNewRE.MatchString(text(entry)) })
	},
	"extra_hosts": func(v any) bool {
		return every(v, func(entry any) bool { return entry == "host.docker.internal:host-gateway" })
	},
	"logging": func(v any) bool {
		m := object(v)
		return only(v, "driver", "options") && (m["driver"] == "json-file" || m["driver"] == "local") &&
			(m["options"] == nil || only(m["options"], "max-size", "max-file", "compress"))
	},
	"labels": func(v any) bool {
		names := []string{}
		if list, ok := v.([]any); ok {
			for _, entry := range list {
				name, _, _ := strings.Cut(text(entry), "=")
				names = append(names, name)
			}
		}
		for name := range object(v) {
			names = append(names, name)
		}
		known := []string{webuiLabel, publicURLLabel, iconLabel, "titanos.speech.role", "titanos.speech.engine", "titanos.speech.wyoming"}
		return !slices.ContainsFunc(names, func(name string) bool { return !slices.Contains(known, name) })
	},
	"configs": func(v any) bool {
		return every(v, func(entry any) bool { return isText(entry) || only(entry, "source", "target", "uid", "gid", "mode") })
	},
	"networks": func(v any) bool {
		for _, setting := range object(v) {
			if setting != nil {
				return false
			}
		}
		return texts(v) || object(v) != nil
	},
	"network_mode": func(v any) bool { return v == "bridge" },
	"privileged":   func(v any) bool { return v == false },
	"cap_add":      empty,
	"devices":      empty,
}

// codes are the reasons for options people know the danger of.
var codes = map[string]string{
	"privileged": ReasonPrivileged, "network_mode": ReasonHostNetwork, "cap_add": ReasonCapabilities,
	"devices": ReasonDevices, "device_requests": ReasonDevices, "gpus": ReasonDevices, "runtime": ReasonDevices, "deploy": ReasonDevices,
	"x-titanos-hardware": ReasonDevices,
}

func (r *refusal) service(name string, n *yaml.Node) {
	if !serviceRE.MatchString(name) || n.Kind != yaml.MappingNode || get(n, "image") == nil {
		r.add(ReasonField, "services.%s has an unusual form", name)
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		option, node := key(n.Content[i]), n.Content[i+1]
		at := "services." + name + "." + option
		switch option {
		case "volumes":
			if node.Kind != yaml.SequenceNode {
				r.add(ReasonField, "%s has an unusual form", at)
			}
			for _, entry := range items(node) {
				r.mount(at, entry)
			}
		case "ports":
			if node.Kind != yaml.SequenceNode {
				r.add(ReasonField, "%s has an unusual form", at)
			}
			for _, entry := range items(node) {
				if readPort(entry).raw != nil {
					r.add(ReasonField, "%s has an entry TitanOS cannot check (%s)", at, text(value(entry)))
				}
			}
		case "x-titanos-hardware":
			if !empty(value(node)) {
				r.add(ReasonDevices, "%s gives the app hardware of the NAS", at)
			}
		default:
			if ok := harmless[option]; ok != nil && ok(value(node)) {
				continue
			}
			code := codes[option]
			if code == "" {
				code = ReasonField
			}
			r.add(code, "%s is not allowed over MCP", at)
		}
	}
}

// mount checks one entry of volumes: the app's own folder, a volume of the
// app or a share chosen by name.
func (r *refusal) mount(at string, entry *yaml.Node) {
	row := readPath(entry)
	if row.raw != nil {
		short, _ := value(entry).(string)
		parts := strings.Split(short, ":")
		if (len(parts) == 2 || len(parts) == 3 && (parts[2] == "ro" || parts[2] == "rw")) &&
			volumeRE.MatchString(parts[0]) && r.volumes[parts[0]] && strings.HasPrefix(parts[1], "/") {
			return
		}
		r.add(ReasonField, "%s has an entry that is not a folder of the app", at)
		return
	}
	inside := relative(row.host) && !slices.Contains(strings.Split(row.host, "/"), "..") && !strings.Contains(row.host, "\\")
	switch {
	case !strings.HasPrefix(row.container, "/"):
		r.add(ReasonField, "%s has an entry without a folder in the container", at)
	case inside || slices.Contains(r.shares, row.host):
	case socketRE.MatchString(row.host):
		r.add(ReasonDockerSocket, "%s gives the app the Docker socket", at)
	default:
		r.add(ReasonHostPath, "%s mounts %s of the NAS", at, path.Clean(row.host))
	}
}
