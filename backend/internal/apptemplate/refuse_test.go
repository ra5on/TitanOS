package apptemplate

import (
	"slices"
	"strings"
	"testing"
)

const metaBlock = "x-titanos: {name: Demo, variables: {PASSWORD: {secret: generate}}, paths: {/media: {suggest: media}}}\n"

func refuseTemplate(t *testing.T, compose string) []string {
	t.Helper()
	form, err := Read(Input{Compose: compose, AppData: "/mnt/Data/appdata", Secret: GenerateSecret}, "demo")
	if err != nil {
		form = nil
	}
	codes := []string{}
	for _, reason := range Refuse(compose, form, nil) {
		if reason.Detail == "" {
			t.Errorf("reason %s without a text", reason.Code)
		}
		codes = append(codes, reason.Code)
	}
	return codes
}

// A template that uses everything that is allowed.
const allowed = metaBlock + `services:
  app:
    image: example/app:1
    restart: unless-stopped
    user: "0:0"
    init: true
    read_only: true
    command: ["sh", "-c", "echo $$HOME"]
    entrypoint: /start
    environment: {PASSWORD: "", COPY: "${PASSWORD:-}", TZ: UTC}
    ports: ["8080:80", {target: 53, published: 53, protocol: udp}]
    volumes: ["./data:/data", ".:/all:ro", "files:/files", {type: bind, source: ./long, target: /long}]
    depends_on: {db: {condition: service_healthy}}
    labels: {titanos.webui: "8080"}
    security_opt: ["no-new-privileges:true"]
    cap_drop: [ALL]
    extra_hosts: ["host.docker.internal:host-gateway"]
    logging: {driver: json-file, options: {max-size: 10m, max-file: "3"}}
    tmpfs: ["/tmp:size=32m,mode=1777"]
    shm_size: 256mb
    healthcheck: {test: [CMD, "true"], interval: 5s}
    networks: [back, titanos-speech]
    configs: [{source: settings, target: /etc/app.conf}]
    network_mode: bridge
    privileged: false
    cap_add: []
    devices: []
  db: {image: example/db}
volumes: {files: }
networks: {back: {internal: true}, titanos-speech: {external: true}}
configs: {settings: {content: "a = $$b"}}
`

func TestAllowedTemplate(t *testing.T) {
	if codes := refuseTemplate(t, allowed); len(codes) != 0 {
		t.Fatalf("refused: %v", codes)
	}
}

// Every way out of the container is refused; what is not known counts as one.
func TestRefusedTemplates(t *testing.T) {
	for name, c := range map[string]struct{ service, top, code string }{
		"privileged":             {"privileged: true", "", ReasonPrivileged},
		"privileged as text":     {`privileged: "true"`, "", ReasonPrivileged},
		"privileged by variable": {"privileged: ${X:-true}", "", ReasonField},
		"host network":           {"network_mode: host", "", ReasonHostNetwork},
		"network by variable":    {"network_mode: ${X:-host}", "", ReasonHostNetwork},
		"network of a container": {"network_mode: container:titanos-nvr", "", ReasonHostNetwork},
		"docker socket":          {`volumes: ["/var/run/docker.sock:/var/run/docker.sock:ro"]`, "", ReasonDockerSocket},
		"docker socket long":     {"volumes: [{type: bind, source: /run/docker.sock, target: /s}]", "", ReasonDockerSocket},
		"folder of the socket":   {`volumes: ["/run:/run"]`, "", ReasonHostPath},
		"root":                   {`volumes: ["/:/host"]`, "", ReasonHostPath},
		"system folder":          {`volumes: ["/etc/localtime:/etc/localtime:ro"]`, "", ReasonHostPath},
		"volume of the NAS":      {`volumes: ["/mnt/Data/Docs:/docs"]`, "", ReasonHostPath},
		"home":                   {`volumes: ["~/x:/x"]`, "", ReasonHostPath},
		"other app":              {`volumes: ["../other:/x"]`, "", ReasonHostPath},
		"other app, hidden":      {`volumes: ["./a/../../other:/x"]`, "", ReasonHostPath},
		"path by variable":       {`volumes: ["${X:-/}:/x"]`, "", ReasonField},
		"path behind ./":         {`volumes: ["./${X}:/x"]`, "", ReasonField},
		"long bind with options": {"volumes: [{type: bind, source: /etc, target: /x, bind: {propagation: rshared}}]", "", ReasonField},
		"unknown volume":         {`volumes: ["other:/x"]`, "", ReasonField},
		"volume of another app":  {`volumes: ["v:/x"]`, "volumes: {v: {external: true, name: other_data}}", ReasonField},
		"volume with a name":     {`volumes: ["v:/x"]`, "volumes: {v: {name: other_data}}", ReasonField},
		"volume as host folder":  {`volumes: ["v:/x"]`, "volumes: {v: {driver_opts: {type: none, o: bind, device: /}}}", ReasonField},
		"capabilities":           {"cap_add: [SYS_ADMIN]", "", ReasonCapabilities},
		"device":                 {`devices: ["/dev/dri:/dev/dri"]`, "", ReasonDevices},
		"gpu":                    {"gpus: all", "", ReasonDevices},
		"gpu reservation":        {"deploy: {resources: {reservations: {devices: [{driver: nvidia}]}}}", "", ReasonDevices},
		"titanos hardware":       {`x-titanos-hardware: ["gpu-0"]`, "", ReasonDevices},
		"pid":                    {"pid: host", "", ReasonField},
		"ipc":                    {"ipc: host", "", ReasonField},
		"userns":                 {"userns_mode: host", "", ReasonField},
		"uts":                    {"uts: host", "", ReasonField},
		"cgroup":                 {"cgroup_parent: /", "", ReasonField},
		"security_opt":           {"security_opt: [apparmor:unconfined]", "", ReasonField},
		"security_opt undone":    {"security_opt: [no-new-privileges:false]", "", ReasonField},
		"device rules":           {`device_cgroup_rules: ["c 1:3 mr"]`, "", ReasonField},
		"volumes_from":           {"volumes_from: [container:other]", "", ReasonField},
		"env_file":               {"env_file: /config/apps/other/.env", "", ReasonField},
		"extends":                {"extends: {file: /etc/x, service: y}", "", ReasonField},
		"build":                  {"build: .", "", ReasonField},
		"hook":                   {"post_start: [{command: id, privileged: true}]", "", ReasonField},
		"container name":         {"container_name: titanos-nvr", "", ReasonField},
		"label of TitanOS":       {`labels: {titanos.nvr: "1"}`, "", ReasonField},
		"log driver":             {"logging: {driver: syslog, options: {syslog-address: 'udp://example.org'}}", "", ReasonField},
		"extra host":             {`extra_hosts: ["nas:192.0.2.1"]`, "", ReasonField},
		"address of the NAS":     {`ports: ["127.0.0.1:80:80"]`, "", ReasonField},
		"port range":             {`ports: ["8000-8010:8000-8010"]`, "", ReasonField},
		"foreign secret":         {"environment: {X: $HOME}", "", ReasonField},
		"variable of titand":     {"environment: {X: '${INVOCATION_ID}'}", "", ReasonField},
		"variable in a command":  {"command: echo ${PASSWORD}", "", ReasonField},
		"odd dollar":             {"command: echo $$$X", "", ReasonField},
		"include":                {"", "include: [/etc/x.yaml]", ReasonField},
		"project name":           {"", "name: other", ReasonField},
		"secrets from a file":    {"", "secrets: {s: {file: /etc/shadow}}", ReasonField},
		"config from a file":     {"", "configs: {c: {file: /etc/shadow}}", ReasonField},
		"foreign network":        {"networks: [n]", "networks: {n: {external: true}}", ReasonField},
		"network by name":        {"networks: [n]", "networks: {n: {name: other_default}}", ReasonField},
		"LAN network":            {"networks: [n]", "networks: {n: {driver: macvlan}}", ReasonField},
		"network of TitanOS":     {"networks: [titanos-viewer]", "networks: {titanos-viewer: }", ReasonField},
		"unknown top level":      {"", "x-other: {}", ReasonField},
		"merge key":              {"", "x-base: &b {privileged: true}\nservices2: {a: {<<: *b}}", ReasonFormat},
		"tag":                    {"privileged: !!bool true", "", ReasonFormat},
		"twice":                  {"restart: always\n    restart: always", "", ReasonFormat},
		"two documents":          {"", "---\nservices: {app: {privileged: true}}", ReasonFormat},
	} {
		t.Run(name, func(t *testing.T) {
			compose := metaBlock + "services:\n  app:\n    image: example/app\n    " + c.service + "\n" + c.top + "\n"
			if codes := refuseTemplate(t, compose); !slices.Contains(codes, c.code) {
				t.Fatalf("want %s, got %v", c.code, codes)
			}
		})
	}
	alias := metaBlock + "services:\n  a: &a {image: x, privileged: true}\n  b: *a\n"
	if codes := refuseTemplate(t, alias); !slices.Contains(codes, ReasonPrivileged) {
		t.Fatalf("alias: %v", codes)
	}
	if codes := refuseTemplate(t, "services: {app: {image: x}}\n"); !slices.Contains(codes, ReasonFormat) {
		t.Fatalf("no x-titanos: %v", codes)
	}
	for meta, code := range map[string]string{"hardware: [gpu]": ReasonDevices, "perAccount: true": ReasonPerAccount, "perAccount: kyce": ReasonPerAccount} {
		if codes := refuseTemplate(t, "x-titanos: {"+meta+"}\nservices: {app: {image: x}}\n"); !slices.Contains(codes, code) {
			t.Fatalf("%s: %v", meta, codes)
		}
	}
}

// Secrets the person has to enter keep a template from MCP, marked or not.
func TestSecretsFromThePerson(t *testing.T) {
	for variable, refused := range map[string]bool{
		"ADMIN_PASSWORD: {secret: true, required: true}": true,
		"API_KEY: {required: true}":                      true,
		"HF_TOKEN: {secret: true}":                       false,
		"USER: {required: true}":                         false,
		"SESSION_KEY: {secret: generate}":                false,
	} {
		name, _, _ := strings.Cut(variable, ":")
		compose := "x-titanos: {variables: {" + variable + "}}\nservices: {app: {image: x, environment: {" + name + ": ''}}}\n"
		if codes := refuseTemplate(t, compose); slices.Contains(codes, ReasonSecret) != refused {
			t.Errorf("%s: %v", variable, codes)
		}
	}
	if codes := refuseTemplate(t, "x-titanos: {variables: {P: {secret: true}}}\nservices: {app: {image: x, environment: {P: changeme}}}\n"); !slices.Contains(codes, ReasonSecret) {
		t.Errorf("well-known password: %v", codes)
	}
	if codes := refuseTemplate(t, "x-titanos: {name: X}\nservices: {app: {image: x, environment: {ADMIN_PASSWORD: changeme}}}\n"); !slices.Contains(codes, ReasonSecret) {
		t.Errorf("unmarked well-known password: %v", codes)
	}
}

// Compose fills in a variable without a value from titand's environment.
// Build leaves none behind, in either form of environment.
func TestNoVariableComesFromTitand(t *testing.T) {
	for _, environment := range []string{"{HOME: , INVOCATION_ID: ~, EMPTY: '', MODE: a}", "[HOME, INVOCATION_ID, EMPTY=, MODE=a]"} {
		compose := "x-titanos: {name: X}\nservices: {app: {image: x, environment: " + environment + "}}\n"
		form, err := Read(Input{Compose: compose, Secret: GenerateSecret}, "demo")
		if err != nil {
			t.Fatal(err)
		}
		built, _, err := Build(compose, form)
		if err != nil {
			t.Fatal(err)
		}
		root, err := parse(built)
		if err != nil {
			t.Fatal(err)
		}
		got := object(value(get(get(get(root, "services"), "app"), "environment")))
		if len(got) != 1 || got["MODE"] != "a" {
			t.Errorf("%s became %v", environment, got)
		}
	}
}

func TestChangesStayInsideTheTemplate(t *testing.T) {
	compose := "x-titanos: {variables: {PASSWORD: {secret: generate}}, paths: {/media: {suggest: media}}}\n" +
		"services: {app: {image: x, environment: {USER: a, PASSWORD: '', API_TOKEN: '', PORT_A: 1}, ports: ['80:80'], volumes: ['./media:/media', './data:/data']}}\n"
	shares := []Share{{"Media", "/mnt/Data/Media"}, {"Odd", "/mnt/Data/a:b"}}
	for name, bad := range map[string]Changes{
		"secret":           {Values: []ValueChange{{"PASSWORD", "geheim"}}},
		"unmarked secret":  {Values: []ValueChange{{"API_TOKEN", "geheim"}}},
		"unknown":          {Values: []ValueChange{{"NEW", "x"}}},
		"variable":         {Values: []ValueChange{{"USER", "${PASSWORD}"}}},
		"second line":      {Values: []ValueChange{{"USER", "a\nprivileged: true"}}},
		"twice":            {Values: []ValueChange{{"USER", "a"}, {"USER", "b"}}},
		"unknown port":     {Ports: []PortChange{{Container: 81, Host: 81}}},
		"unknown protocol": {Ports: []PortChange{{Container: 80, Protocol: "udp", Host: 81}}},
		"unknown share":    {Shares: []ShareChange{{"/media", "Other"}}},
		"path for a share": {Shares: []ShareChange{{"/media", "/etc"}}},
		"other folder":     {Shares: []ShareChange{{"/data", "Media"}}},
		"colon":            {Shares: []ShareChange{{"/media", "Odd"}}},
	} {
		form, err := Read(Input{Compose: compose, Secret: GenerateSecret}, "demo")
		if err != nil {
			t.Fatal(err)
		}
		if err := Apply(form, bad, shares); err == nil || strings.Contains(err.Error(), "geheim") {
			t.Errorf("%s: %v", name, err)
		}
	}
	form, _ := Read(Input{Compose: compose, Secret: GenerateSecret}, "demo")
	if err := Apply(form, Changes{Shares: []ShareChange{{"/media", "Media"}}}, shares); err != nil {
		t.Fatal(err)
	}
	built, env, err := Build(compose, form)
	if err != nil || strings.Contains(built, env["PASSWORD"]) || len(env["PASSWORD"]) != 32 {
		t.Fatalf("%v %s", err, built)
	}
	// Only the chosen share may be mounted.
	if reasons := Refuse(built, form, []string{"/mnt/Data/Media"}); len(reasons) != 0 {
		t.Fatal(reasons)
	}
	if reasons := Refuse(built, form, nil); len(reasons) != 1 || reasons[0].Code != ReasonHostPath {
		t.Fatal(reasons)
	}
}
