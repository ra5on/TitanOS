package api

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/apptemplate"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/catalog"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// The app catalog over MCP: looking for an app, what installing it means,
// and the installation (apps_install.go holds its limits).

func (s *Server) appCatalogTools(user auth.User) []toolcatalog.Tool {
	source := str("Source ID as app_catalog shows it; the official catalog if left out.")
	list := func(description string, properties map[string]any, required ...string) map[string]any {
		return map[string]any{"type": "array", "maxItems": 50, "items": schema(properties, required...), "description": description}
	}
	return []toolcatalog.Tool{
		reading("app_catalog", "Search the app catalog for Docker apps that can be installed, by name, category or description. Says which are installed. docker_list shows the installed ones with their state.",
			schema(map[string]any{
				"query":    map[string]any{"type": "string", "maxLength": 100, "description": "Words to look for; all apps if left out."},
				"category": map[string]any{"type": "string", "maxLength": 30, "description": "Only this category, as the results name it."},
				"offset":   map[string]any{"type": "integer", "minimum": 0, "description": "Next page from nextOffset when cut is true."},
			}), true, s.toolAppCatalog),
		reading("app_catalog_details", "What installing an app of the catalog means: variables to fill in, folders, ports and who uses them, what TitanOS fills in itself, what is missing, and whether app_install can install it (installable, else reasons). Read it before app_install and show the person images, ports, folders and notes.",
			schema(map[string]any{"app": str("App ID as app_catalog shows it."), "source": source}, "app"), true, s.toolAppDetails(user)),
		actionTool("app_install", "Propose to install an app of the official catalog as a Docker app. Always dangerous: it runs software of others on the NAS. Takes templateHash from app_catalog_details. Ask the person for required values and never agree to license terms (such as EULA) for them. Secrets are never arguments: TitanOS makes its own, and apps that need one from the person are installed in the browser. Afterwards docker_list shows in appSetups whether it is running, done or failed.",
			map[string]any{
				"app":          str("App ID as app_catalog shows it."),
				"source":       source,
				"templateHash": map[string]any{"type": "string", "maxLength": 64, "description": "templateHash of app_catalog_details; the call is refused if the template changed since."},
				"name":         map[string]any{"type": "string", "maxLength": 32, "description": "Name of the app on the NAS (a-z, 0-9, - and _); the app ID if left out."},
				"values": list("Variables of the template that are not secret; each counts for every service that has it.",
					map[string]any{"name": str("Name of the variable."), "value": map[string]any{"type": "string", "maxLength": 1000, "description": "Its value; empty for the default of the app."}}, "name", "value"),
				"ports": list("Ports of the NAS other than those of the template.",
					map[string]any{"container": map[string]any{"type": "integer", "minimum": 1, "maximum": 65535, "description": "Port in the container."},
						"protocol": enum("tcp if left out.", "tcp", "udp"),
						"host":     map[string]any{"type": "integer", "minimum": 1, "maximum": 65535, "description": "Port of the NAS."}}, "container", "host"),
				"shares": list("Shares for folders the template asks one for (takesShare); without, the app keeps them in its own folder.",
					map[string]any{"path": str("Folder in the container."), "share": str("Name of the share.")}, "path", "share"),
			}, []string{"app", "templateHash"}, s.planAppInstall(user)),
	}
}

// installedCopies are the installed apps that carry the name of a template:
// its ID, or the ID with a number for a second copy.
func installedCopies(id string, apps []string) []string {
	copies := []string{}
	name := regexp.MustCompile(`^` + regexp.QuoteMeta(id) + `(-[0-9]+)?$`)
	for _, app := range apps {
		if name.MatchString(app) {
			copies = append(copies, app)
		}
	}
	return copies
}

func (s *Server) toolAppCatalog(ctx context.Context, args json.RawMessage) (any, error) {
	var req struct {
		Query, Category string
		Offset          int
	}
	if err := toolcatalog.DecodeArgs(args, &req); err != nil {
		return nil, err
	}
	area := s.appStoreArea()
	sources, apps := area.catalog.Status()
	installed := area.installer().Status(ctx).Apps
	type entry struct {
		App         string            `json:"app"`
		Source      string            `json:"source"`
		Name        string            `json:"name"`
		Category    string            `json:"category"`
		Description map[string]string `json:"description"`
		Image       string            `json:"image"`
		Services    int               `json:"services"`
		Installed   []string          `json:"installedAs"`
	}
	list, categories := []entry{}, []string{}
	for _, app := range apps {
		if app.Category != "" && !slices.Contains(categories, app.Category) {
			categories = append(categories, app.Category)
		}
		if req.Category != "" && !strings.EqualFold(app.Category, strings.TrimSpace(req.Category)) {
			continue
		}
		text := strings.ToLower(app.ID + " " + app.Name + " " + app.Category)
		for _, description := range app.Description {
			text += " " + strings.ToLower(description)
		}
		if slices.ContainsFunc(strings.Fields(strings.ToLower(req.Query)), func(word string) bool { return !strings.Contains(text, word) }) {
			continue
		}
		list = append(list, entry{app.ID, app.Source, app.Name, app.Category, app.Description, app.Image, app.Services, installedCopies(app.ID, installed)})
	}
	slices.Sort(categories)
	type sourceInfo struct {
		ID       string    `json:"id"`
		Name     string    `json:"name"`
		Official bool      `json:"official"`
		Updated  time.Time `json:"updated"`
		Error    string    `json:"error,omitempty"`
	}
	from := []sourceInfo{}
	for _, source := range sources {
		from = append(from, sourceInfo{source.ID, source.Name, source.Builtin, source.Updated, source.Error})
	}
	offset := min(req.Offset, len(list))
	end := min(offset+30, len(list))
	return map[string]any{"apps": list[offset:end], "total": len(list), "nextOffset": end, "cut": end < len(list), "categories": categories, "sources": from}, nil
}

func (s *Server) toolAppDetails(user auth.User) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, args json.RawMessage) (any, error) {
		var req struct{ App, Source string }
		if err := toolcatalog.DecodeArgs(args, &req); err != nil {
			return nil, err
		}
		if req.Source == "" {
			req.Source = catalog.BuiltinID
		}
		area := s.appStoreArea()
		_, apps := area.catalog.Status()
		at := slices.IndexFunc(apps, func(app catalog.App) bool { return app.Source == req.Source && app.ID == req.App })
		if at < 0 {
			return nil, appToolError(catalog.ErrNotFound)
		}
		app := apps[at]
		out := map[string]any{"app": app.ID, "source": app.Source, "name": app.Name, "category": app.Category, "description": app.Description}
		if app.PerAccount != "" {
			out["installable"] = false
			out["reasons"] = []apptemplate.Reason{{Code: apptemplate.ReasonPerAccount, Detail: "TitanOS sets this app up per account itself"}}
			return out, nil
		}
		// Nothing is generated for looking at an app.
		t, err := area.installTemplate(ctx, user, app.Source, app.ID, app.ID, func(string) string { return "generated" })
		if err != nil {
			return nil, appToolError(err)
		}
		out["templateHash"] = t.hash
		out["installedAs"] = installedCopies(app.ID, t.status.Apps)
		out["dockerRunning"] = t.status.Running
		out["installable"] = len(t.reasons) == 0
		out["reasons"] = slices.Concat([]apptemplate.Reason{}, t.reasons)
		if t.form != nil {
			t.describe(out)
		}
		return out, nil
	}
}

// describe adds the fields of a template; secrets by name only.
func (t installTemplate) describe(out map[string]any) {
	type variable struct {
		Name     string `json:"name"`
		Service  string `json:"service"`
		Label    any    `json:"label,omitempty"`
		Help     any    `json:"help,omitempty"`
		Example  string `json:"example,omitempty"`
		Value    string `json:"value"`
		FilledBy string `json:"filledBy"`
		Required bool   `json:"required"`
	}
	type folder struct {
		Container  string `json:"container"`
		Service    string `json:"service"`
		Label      any    `json:"label,omitempty"`
		NAS        string `json:"nas"`
		ReadOnly   bool   `json:"readOnly"`
		TakesShare bool   `json:"takesShare"`
	}
	type port struct {
		Container string `json:"container"`
		Protocol  string `json:"protocol"`
		Service   string `json:"service"`
		Label     any    `json:"label,omitempty"`
		WebUI     bool   `json:"webui"`
		Host      string `json:"host"`
		InUse     bool   `json:"inUse"`
		UsedBy    string `json:"usedBy,omitempty"`
		Free      string `json:"free"`
	}
	variables, folders, ports := []variable{}, []folder{}, []port{}
	missing, generated, browserOnly := []string{}, []string{}, []string{}
	for _, v := range t.form.Vars {
		switch {
		case v.Origin == "generated":
			generated = append(generated, v.Name)
		case v.Private():
			browserOnly = append(browserOnly, v.Name)
		default:
			variables = append(variables, variable{v.Name, v.Service, v.Label, v.Help, v.Placeholder, v.Value, v.Origin, v.Required})
			if v.Required && strings.TrimSpace(v.Value) == "" && !slices.Contains(missing, v.Name) {
				missing = append(missing, v.Name)
			}
		}
	}
	for _, p := range t.form.Paths {
		folders = append(folders, folder{p.Container, p.Service, p.Label, p.Host, p.ReadOnly(), p.Wanted})
	}
	for _, p := range t.form.Ports {
		entry := port{Container: p.Container, Protocol: p.Protocol, Service: p.Service, Label: p.Label, WebUI: p.WebUI, Host: p.TemplateHost, Free: p.Host}
		if p.BlockedBy != nil {
			if entry.InUse, entry.UsedBy = true, *p.BlockedBy; entry.UsedBy == "" {
				entry.UsedBy = "system"
			}
		}
		ports = append(ports, entry)
	}
	shares := []map[string]any{}
	for _, share := range t.shares {
		shares = append(shares, map[string]any{"name": share.Name, "writable": t.writable[share.Path]})
	}
	out["notes"], out["images"] = t.form.Tips, t.form.Images
	out["variables"], out["folders"], out["ports"], out["shares"] = variables, folders, ports, shares
	out["missing"], out["generatedSecrets"], out["browserOnly"] = missing, generated, browserOnly
	if len(generated) > 0 {
		out["secretsNote"] = generatedSecretsNote
	}
	out["httpsNote"] = "app_install sets up no HTTPS name; the person can add one in the browser under Docker."
}

func (s *Server) planAppInstall(user auth.User) plan {
	return func(ctx context.Context, args json.RawMessage) (*toolcatalog.Action, error) {
		var req struct {
			App, Source string
			appInstallRequest
		}
		if err := toolcatalog.DecodeArgs(args, &req); err != nil {
			return nil, err
		}
		if req.Source == "" {
			req.Source = catalog.BuiltinID
		}
		if req.Name == "" {
			req.Name = req.App
		}
		// The secrets are made by the route, not for a plan.
		if _, err := s.appStoreArea().prepareInstall(ctx, user, req.Source, req.App, req.appInstallRequest, func(string) string { return "generated" }); err != nil {
			return nil, appToolError(err)
		}
		return withLevel(card("app.install", map[string]string{"name": req.Name, "app": req.App}, "POST",
			"/apps/sources/"+esc(req.Source)+"/apps/"+esc(req.App)+"/install", req.appInstallRequest), toolcatalog.LevelDanger, "", ""), nil
	}
}

func appToolError(err error) error {
	var refused *installError
	switch {
	case errors.As(err, &refused):
		return toolcatalog.CodedErrorf(refused.code, "%s", refused.message)
	case errors.Is(err, catalog.ErrNotFound):
		return toolcatalog.CodedErrorf("source_not_found", "no such app in the catalog; app_catalog shows source and app")
	}
	return toolcatalog.Errorf("%v", err)
}
