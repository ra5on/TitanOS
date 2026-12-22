// Package apptemplate fills in the templates of the app catalog on the
// server, for installations over MCP. It gives the same fields and the same
// compose file as web/src/lib/compose/template.ts, which does this for the
// install page: both are checked against the examples in testdata.
//
// Refuse says what keeps a template from being installed this way. Build
// only covers what Refuse lets through.
package apptemplate

import (
	"crypto/rand"
	"errors"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	webuiLabel     = "titanos.webui"
	publicURLLabel = "titanos.public-url"
	iconLabel      = "titanos.icon"
)

// Input is what TitanOS knows when it fills in a template.
type Input struct {
	Compose  string
	Timezone string
	UID, GID int
	// AppData is the folder that holds the data folders of all apps.
	AppData string
	// Shares are offered for paths whose template asks for one.
	Shares []Share
	// Used maps "port/protocol" to who has it: a container's name, or ""
	// for the system.
	Used map[string]string
	// Secret makes the value of a variable with secret: generate.
	Secret func(name string) string
}

// Share is a share of the NAS with its folder.
type Share struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Var is a variable of the template. Origin is template, titanos,
// generated or required.
type Var struct {
	Service     string `json:"service"`
	Name        string `json:"name"`
	Label       any    `json:"label,omitempty"`
	Help        any    `json:"help,omitempty"`
	Placeholder string `json:"placeholder"`
	Value       string `json:"value"`
	Origin      string `json:"origin"`
	Secret      bool   `json:"secret"`
	Required    bool   `json:"required"`
	Fill        string `json:"fill"`
}

// Path is a folder of the NAS in a container.
type Path struct {
	Service   string `json:"service"`
	Index     int    `json:"index"`
	Container string `json:"container"`
	Label     any    `json:"label,omitempty"`
	// Template is the path as the template has it.
	Template string `json:"template"`
	// Share is the share TitanOS suggests; Wanted: the template asks for one.
	Share    *Share `json:"share"`
	Wanted   bool   `json:"wanted"`
	Host     string `json:"host"`
	Touched  bool   `json:"touched"`
	readOnly bool
}

// ReadOnly reports whether the app only reads the folder.
func (p Path) ReadOnly() bool { return p.readOnly }

// Port is a published port.
type Port struct {
	Service      string `json:"service"`
	Index        int    `json:"index"`
	Container    string `json:"container"`
	Protocol     string `json:"protocol"`
	Label        any    `json:"label,omitempty"`
	WebUI        bool   `json:"webui"`
	TemplateHost string `json:"templateHost"`
	// BlockedBy is who has the template's port, nil if it is free.
	BlockedBy *string `json:"blockedBy"`
	Host      string  `json:"host"`
}

// Image is the image of a service.
type Image struct {
	Service string `json:"service"`
	Image   string `json:"image"`
}

// Form are the fields of a template.
type Form struct {
	Images    []Image `json:"images"`
	PublicURL string  `json:"publicUrl"`
	Name      string  `json:"name"`
	Tips      any     `json:"tips,omitempty"`
	Main      string  `json:"main"`
	Vars      []Var   `json:"vars"`
	Paths     []Path  `json:"paths"`
	Ports     []Port  `json:"ports"`
}

type pair struct{ name, value string }

type pathRow struct {
	host, container string
	readOnly        bool
	raw             *yaml.Node
}

type portRow struct {
	host, container, protocol string
	raw                       *yaml.Node
}

// service is one service of a compose file as the form sees it.
type service struct {
	image, webui, publicURL string
	env, labels             []pair
	paths                   []pathRow
	ports                   []portRow
}

func pairs(n *yaml.Node) []pair {
	var list []pair
	if n == nil {
		return nil
	}
	switch n.Kind {
	case yaml.SequenceNode:
		for _, entry := range n.Content {
			name, v, _ := strings.Cut(text(value(entry)), "=")
			list = append(list, pair{name, v})
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			list = append(list, pair{key(n.Content[i]), text(value(n.Content[i+1]))})
		}
	}
	return list
}

func items(n *yaml.Node) []*yaml.Node {
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil
	}
	return n.Content
}

var (
	portRE   = regexp.MustCompile(`^(?:([0-9]+):)?([0-9]+)(?:/(tcp|udp))?$`)
	digitsRE = regexp.MustCompile(`^[0-9]+$`)
	hostRE   = regexp.MustCompile(`^[./~]`)
)

func readPort(entry *yaml.Node) portRow {
	switch v := value(entry).(type) {
	case string, float64:
		if m := portRE.FindStringSubmatch(text(v)); m != nil {
			protocol := m[3]
			if protocol == "" {
				protocol = "tcp"
			}
			return portRow{host: m[1], container: m[2], protocol: protocol}
		}
	case map[string]any:
		row := portRow{protocol: "tcp"}
		ok := v["target"] != nil
		for name, field := range v {
			switch name {
			case "target":
				row.container = text(field)
				ok = ok && digitsRE.MatchString(row.container)
			case "published":
				row.host = text(field)
				ok = ok && digitsRE.MatchString(row.host)
			case "protocol":
				row.protocol = text(field)
				ok = ok && (field == "tcp" || field == "udp")
			case "mode":
				ok = ok && field == "ingress"
			default:
				ok = false
			}
		}
		if ok {
			return row
		}
	}
	return portRow{protocol: "tcp", raw: entry}
}

func readPath(entry *yaml.Node) pathRow {
	switch v := value(entry).(type) {
	case string:
		parts := strings.Split(v, ":")
		if (len(parts) == 2 || len(parts) == 3 && (parts[2] == "ro" || parts[2] == "rw")) && hostRE.MatchString(parts[0]) {
			return pathRow{host: parts[0], container: parts[1], readOnly: len(parts) == 3 && parts[2] == "ro"}
		}
	case map[string]any:
		source, hasSource := v["source"].(string)
		target, hasTarget := v["target"].(string)
		ok := v["type"] == "bind" && hasSource && hasTarget && hostRE.MatchString(source)
		for name, field := range v {
			switch name {
			case "type", "source", "target", "read_only":
			case "bind":
				ok = ok && reflect.DeepEqual(field, map[string]any{"create_host_path": true})
			default:
				ok = false
			}
		}
		if ok {
			trim := func(s string) string {
				if strings.HasSuffix(s, ":ro") {
					return strings.TrimSuffix(s, ":ro")
				}
				return strings.TrimSuffix(s, ":rw")
			}
			return pathRow{host: trim(source), container: trim(target),
				readOnly: v["read_only"] == true || strings.HasSuffix(source, ":ro") || strings.HasSuffix(target, ":ro")}
		}
	}
	return pathRow{raw: entry}
}

func readService(n *yaml.Node) service {
	image, _ := value(get(n, "image")).(string)
	s := service{image: image, env: pairs(get(n, "environment"))}
	for _, label := range pairs(get(n, "labels")) {
		switch label.name {
		case webuiLabel:
			s.webui = label.value
		case publicURLLabel:
			s.publicURL = label.value
		default:
			s.labels = append(s.labels, label)
		}
	}
	for _, entry := range items(get(n, "volumes")) {
		s.paths = append(s.paths, readPath(entry))
	}
	for _, entry := range items(get(n, "ports")) {
		s.ports = append(s.ports, readPort(entry))
	}
	return s
}

func serviceNames(root *yaml.Node) []string {
	var names []string
	if n := get(root, "services"); n != nil && n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			names = append(names, key(n.Content[i]))
		}
	}
	return names
}

func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

var (
	envNameRE    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	filled       = map[string]string{"TZ": "timezone", "PUID": "uid", "PGID": "gid"}
	mediaShares  = []string{"media", "medien", "video", "videos", "filme", "movies", "musik", "music", "fotos", "photos"}
	secretLetter = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
)

// GenerateSecret returns 32 random letters and digits; look-alikes are left out.
func GenerateSecret(string) string {
	limit := 256 - 256%len(secretLetter)
	secret := make([]byte, 0, 32)
	for len(secret) < 32 {
		var random [32]byte
		rand.Read(random[:])
		for _, b := range random {
			if int(b) < limit && len(secret) < 32 {
				secret = append(secret, secretLetter[int(b)%len(secretLetter)])
			}
		}
	}
	return string(secret)
}

func relative(path string) bool { return strings.HasPrefix(path, "./") || path == "." }

// source returns the variable whose secret this one repeats (from: NAME).
func source(info map[string]any) string {
	if from, _ := info["from"].(string); envNameRE.MatchString(from) {
		return from
	}
	return ""
}

// Read turns a template into its fields.
func Read(in Input, name string) (*Form, error) {
	root, err := parse(in.Compose)
	if err != nil {
		return nil, err
	}
	services := serviceNames(root)
	if len(services) == 0 {
		return nil, errors.New("apptemplate: no services")
	}
	meta := object(value(get(root, "x-titanos")))
	variables, paths, ports := object(meta["variables"]), object(meta["paths"]), object(meta["ports"])
	main, fixed := meta["main"].(string)
	form := &Form{Name: name, Tips: meta["tips"], Main: main, Images: []Image{}, Vars: []Var{}, Paths: []Path{}, Ports: []Port{}}
	if !fixed || !slices.Contains(services, main) {
		form.Main = services[0]
	}
	form.PublicURL = readService(get(get(root, "services"), form.Main)).publicURL
	fills := map[string]string{"timezone": in.Timezone, "uid": strconv.Itoa(in.UID), "gid": strconv.Itoa(in.GID)}
	reserved := map[string]bool{}

	for _, name := range services {
		entries := readService(get(get(root, "services"), name))
		if entries.image != "" {
			form.Images = append(form.Images, Image{name, entries.image})
		}
		for _, p := range entries.env {
			info := object(variables[p.name])
			if source(info) != "" {
				continue
			}
			secret := info["secret"] == "generate" || info["secret"] == true
			// The same secret in two services is one value.
			if secret && slices.ContainsFunc(form.Vars, func(v Var) bool { return v.Secret && v.Name == p.name && v.Service != name }) {
				continue
			}
			fill, _ := info["fill"].(string)
			if _, known := fills[fill]; !known {
				fill = filled[p.name]
			}
			placeholder, _ := info["placeholder"].(string)
			field := Var{Service: name, Name: p.name, Label: info["label"], Help: info["help"], Placeholder: placeholder,
				Value: p.value, Origin: "template", Secret: secret, Required: info["required"] == true, Fill: fill}
			switch {
			case info["secret"] == "generate":
				field.Value, field.Origin = in.Secret(p.name), "generated"
			case fill != "":
				field.Value, field.Origin = fills[fill], "titanos"
			case field.Required && field.Value == "":
				field.Origin = "required"
			}
			form.Vars = append(form.Vars, field)
		}
		for i, row := range entries.paths {
			if row.raw != nil {
				continue
			}
			info := object(paths[row.container])
			suggest := info["suggest"]
			field := Path{Service: name, Index: i, Container: row.container, Label: info["label"], Template: row.host,
				Wanted: suggest == "media" || suggest == "share", readOnly: row.readOnly}
			if suggest == "media" {
				if at := slices.IndexFunc(in.Shares, func(s Share) bool { return slices.Contains(mediaShares, strings.ToLower(s.Name)) }); at >= 0 {
					field.Share = &in.Shares[at]
				}
			}
			if field.Wanted && field.Share == nil && len(in.Shares) == 1 {
				field.Share = &in.Shares[0]
			}
			switch {
			case field.Share != nil:
				field.Host = field.Share.Path
			case relative(row.host):
				field.Host = strings.TrimRight(in.AppData+"/"+form.Name+row.host[1:], "/")
			default:
				field.Host = row.host
			}
			form.Paths = append(form.Paths, field)
		}
		for i, row := range entries.ports {
			if row.raw != nil || row.host == "" {
				continue
			}
			label := row.container
			if row.protocol == "udp" {
				label += "/udp"
			}
			info := object(ports[label])
			wanted, err := strconv.Atoi(row.host)
			if err != nil {
				return nil, errUnsupported
			}
			at := func(port int) string { return strconv.Itoa(port) + "/" + row.protocol }
			port := wanted
			for port < 65535 {
				if _, used := in.Used[at(port)]; !used && !reserved[at(port)] {
					break
				}
				port++
			}
			reserved[at(port)] = true
			field := Port{Service: name, Index: i, Container: row.container, Protocol: row.protocol, Label: info["label"],
				WebUI: info["webui"] == true, TemplateHost: row.host, Host: strconv.Itoa(port)}
			if port != wanted {
				by := in.Used[at(wanted)]
				field.BlockedBy = &by
			}
			form.Ports = append(form.Ports, field)
			if field.WebUI && !fixed {
				form.Main = name
			}
		}
	}
	return form, nil
}

// Problems are the fields that still have to be corrected.
type Problems struct {
	Images   []bool   `json:"images"`
	Name     string   `json:"name"`
	Vars     []string `json:"vars"`
	Ports    []string `json:"ports"`
	Blocking bool     `json:"blocking"`
}

var (
	nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	tagRE  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
)

func validPort(s string) bool {
	port, err := strconv.Atoi(s)
	return err == nil && digitsRE.MatchString(s) && len(s) <= 5 && port >= 1 && port <= 65535
}

func validImage(image string) bool {
	image = strings.TrimSpace(image)
	if image == "" || strings.ContainsAny(image, " \t\r\n\v\f") {
		return false
	}
	if strings.ContainsAny(image, "$@") {
		return true
	}
	repository, tag := image, "latest"
	if colon := strings.LastIndexByte(image, ':'); colon > strings.LastIndexByte(image, '/') {
		repository, tag = image[:colon], image[colon+1:]
	}
	return repository != "" && tagRE.MatchString(tag)
}

func validPublicURL(address string) bool {
	u, err := url.Parse(address)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(address, " \t\r\n")
}

// Check looks at the fields like the install page does.
func Check(form *Form, installed []string, used map[string]string) Problems {
	p := Problems{Images: []bool{}, Vars: []string{}, Ports: []string{}}
	for _, image := range form.Images {
		bad := !validImage(image.Image)
		p.Images = append(p.Images, bad)
		p.Blocking = p.Blocking || bad
	}
	switch {
	case !nameRE.MatchString(form.Name):
		p.Name = "invalid"
	case slices.Contains(installed, form.Name):
		p.Name = "exists"
	}
	for _, v := range form.Vars {
		problem := ""
		if v.Required && strings.TrimSpace(v.Value) == "" {
			problem = "required"
		}
		p.Vars = append(p.Vars, problem)
		p.Blocking = p.Blocking || problem != ""
	}
	at := func(port Port) string {
		if !validPort(port.Host) {
			return ""
		}
		n, _ := strconv.Atoi(port.Host)
		return strconv.Itoa(n) + "/" + port.Protocol
	}
	for i, port := range form.Ports {
		problem := ""
		_, taken := used[at(port)]
		switch {
		case !validPort(port.Host) || !validPort(port.Container):
			problem = "invalid"
		case slices.IndexFunc(form.Ports, func(o Port) bool { return at(o) == at(port) }) != i ||
			slices.ContainsFunc(form.Ports[i+1:], func(o Port) bool { return at(o) == at(port) }):
			problem = "duplicate"
		case taken:
			problem = "inUse"
		}
		p.Ports = append(p.Ports, problem)
		p.Blocking = p.Blocking || problem != ""
	}
	for _, path := range form.Paths {
		p.Blocking = p.Blocking || strings.TrimSpace(path.Host) == "" || !strings.HasPrefix(strings.TrimSpace(path.Container), "/")
	}
	p.Blocking = p.Blocking || p.Name != "" || strings.TrimSpace(form.PublicURL) != "" && !validPublicURL(strings.TrimSpace(form.PublicURL))
	return p
}

var webuiRE = regexp.MustCompile(`^(https?://\[host\]:)?([0-9]+)(.*)$`)

// Build writes the fields into the template. Secrets are returned apart:
// the compose file refers to them as ${NAME}.
func Build(compose string, form *Form) (string, map[string]string, error) {
	root, err := parse(compose)
	if err != nil {
		return "", nil, err
	}
	meta := object(value(get(root, "x-titanos")))
	variables := object(meta["variables"])
	env := map[string]string{}
	for _, name := range serviceNames(root) {
		node := get(get(root, "services"), name)
		before, entries := readService(node), readService(node)
		if name == form.Main {
			entries.publicURL = form.PublicURL
			if icon, ok := meta["icon"].(string); ok {
				entries.labels = slices.DeleteFunc(entries.labels, func(p pair) bool { return p.name == iconLabel })
				entries.labels = append(entries.labels, pair{iconLabel, icon})
			}
		}
		for i := range entries.env {
			p := &entries.env[i]
			at := slices.IndexFunc(form.Vars, func(v Var) bool { return v.Service == name && v.Name == p.name })
			if at < 0 {
				if from := source(object(variables[p.name])); from != "" {
					p.value = "${" + from + "}"
				} else if slices.ContainsFunc(form.Vars, func(v Var) bool { return v.Secret && v.Name == p.name && v.Value != "" }) {
					p.value = "${" + p.name + "}"
				}
				continue
			}
			p.value = form.Vars[at].Value
			if form.Vars[at].Secret && p.value != "" {
				env[p.name] = p.value
				p.value = "${" + p.name + "}"
			}
		}
		// Many apps take an empty value for a wrong one.
		entries.env = slices.DeleteFunc(entries.env, func(p pair) bool { return p.value == "" })
		for _, field := range form.Paths {
			if field.Service != name {
				continue
			}
			row := &entries.paths[field.Index]
			if row.host = field.Template; field.Touched || field.Share != nil {
				row.host = strings.TrimSpace(field.Host)
			}
		}
		for _, field := range form.Ports {
			if field.Service == name {
				entries.ports[field.Index].host = strings.TrimLeft(field.Host, "0")
			}
		}
		entries.webui = movedWebUI(name, before, entries.webui, form)
		writeService(node, before, entries)
	}
	out, err := render(root)
	if err != nil {
		return "", nil, err
	}
	// What was written must read as what was meant.
	again, err := parse(out)
	if err != nil {
		return "", nil, err
	}
	if !reflect.DeepEqual(value(again), value(root)) {
		return "", nil, errUnsupported
	}
	return out, env, nil
}

// movedWebUI lets the address of the web interface follow its port.
func movedWebUI(name string, before service, webui string, form *Form) string {
	if webui == "" {
		if at := slices.IndexFunc(form.Ports, func(p Port) bool { return p.Service == name && p.WebUI }); at >= 0 {
			return strings.TrimLeft(form.Ports[at].Host, "0")
		}
		return ""
	}
	address := webuiRE.FindStringSubmatch(webui)
	if address == nil {
		return webui
	}
	index := slices.IndexFunc(before.ports, func(row portRow) bool { return row.host == address[2] })
	if at := slices.IndexFunc(form.Ports, func(p Port) bool { return p.Service == name && p.Index == index }); at >= 0 {
		return address[1] + strings.TrimLeft(form.Ports[at].Host, "0") + address[3]
	}
	return webui
}

// writeService writes back what differs; everything else keeps its form.
func writeService(node *yaml.Node, before, after service) {
	list := func(name string, entries []*yaml.Node) {
		set(node, name, &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: entries})
	}
	if !slices.Equal(before.paths, after.paths) {
		var rows []*yaml.Node
		for _, row := range after.paths {
			if row.raw != nil {
				rows = append(rows, row.raw)
				continue
			}
			mode := ""
			if row.readOnly {
				mode = ":ro"
			}
			rows = append(rows, quoted(strings.TrimSpace(row.host)+":"+strings.TrimSpace(row.container)+mode))
		}
		list("volumes", rows)
	}
	if !slices.Equal(before.ports, after.ports) {
		var rows []*yaml.Node
		for _, row := range after.ports {
			if row.raw != nil {
				rows = append(rows, row.raw)
				continue
			}
			entry := row.container
			if row.host != "" {
				entry = row.host + ":" + entry
			}
			if row.protocol == "udp" {
				entry += "/udp"
			}
			rows = append(rows, quoted(entry))
		}
		list("ports", rows)
	}
	if !slices.Equal(before.env, after.env) {
		set(node, "environment", mapping(after.env))
	}
	if !slices.Equal(before.labels, after.labels) || before.webui != after.webui || before.publicURL != after.publicURL {
		labels := slices.Clone(after.labels)
		if webui := strings.TrimSpace(after.webui); webui != "" {
			labels = append(labels, pair{webuiLabel, webui})
		}
		if address := strings.TrimSpace(after.publicURL); address != "" {
			labels = append(labels, pair{publicURLLabel, address})
		}
		set(node, "labels", mapping(labels))
	}
}

// mapping is a mapping of strings, nil without entries. Of a name given
// twice the last value counts.
func mapping(list []pair) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, p := range list {
		if name := strings.TrimSpace(p.name); name != "" {
			set(n, name, quoted(p.value))
		}
	}
	if len(n.Content) == 0 {
		return nil
	}
	return n
}
