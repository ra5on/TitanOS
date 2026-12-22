package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/ra5on/TitanOS/backend/internal/apptemplate"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/catalog"
	"github.com/ra5on/TitanOS/backend/internal/docker"
	"github.com/ra5on/TitanOS/backend/internal/shares"
	"github.com/ra5on/TitanOS/backend/internal/system"
)

// Installing an app of the official catalog without the browser, for the
// MCP tool app_install. The server fills in the template (apptemplate); the
// request names the app and choices, never a compose file or a path. All
// limits are checked here, on every request: the tool only describes it.

// appInstaller is the part of Docker an installation needs.
type appInstaller interface {
	Status(ctx context.Context) docker.Status
	HasAppData(name string) bool
	CreateApp(ctx context.Context, name, compose string, env map[string]string) error
}

// appInstaller is Docker, or what a test put in its place.
func (s *Server) appInstaller() appInstaller {
	if s.testInstaller != nil {
		return s.testInstaller
	}
	return s.opts.Docker
}

// appInstallRequest is the body of the install route.
type appInstallRequest struct {
	// TemplateHash is the template the person was shown.
	TemplateHash string `json:"templateHash"`
	Name         string `json:"name"`
	apptemplate.Changes
}

// installError is a refusal with the code and status of the route.
type installError struct {
	status        int
	code, message string
}

func (e *installError) Error() string { return e.message }

func refuseInstall(status int, code, format string, args ...any) error {
	return &installError{status, code, fmt.Sprintf(format, args...)}
}

// installTemplate is a template with its fields and what speaks against it.
type installTemplate struct {
	compose, hash string
	form          *apptemplate.Form
	reasons       []apptemplate.Reason
	used          map[string]string
	status        docker.Status
	shares        []apptemplate.Share
	writable      map[string]bool
}

func templateHash(compose string) string {
	sum := sha256.Sum256([]byte(compose))
	return hex.EncodeToString(sum[:])
}

// installTemplate reads a template of the catalog for an account. The error
// is that of the catalog; what keeps the app from being installed is in
// reasons.
func (a appStoreArea) installTemplate(ctx context.Context, user auth.User, source, app, name string, secret func(string) string) (installTemplate, error) {
	compose, err := a.catalog.Compose(source, app)
	if err != nil {
		return installTemplate{}, err
	}
	t := installTemplate{compose: compose, hash: templateHash(compose), used: map[string]string{}, writable: map[string]bool{}, status: a.installer().Status(ctx)}
	for _, port := range system.ListeningPorts() {
		t.used[strconv.Itoa(port.Port)+"/"+port.Protocol] = ""
	}
	for _, c := range t.status.Containers {
		for _, port := range c.Ports {
			t.used[strconv.Itoa(port.Host)+"/"+port.Protocol] = c.Name
		}
	}
	// In a share with a folder per account the app would get a private one.
	perUser := map[string]bool{}
	for _, share := range a.shares.List() {
		perUser[share.Name] = share.PerUser
	}
	// fileRoots leaves out shares whose volume is not mounted.
	for _, root := range a.fileRoots(user) {
		if root.Kind == "share" && !perUser[root.Name] {
			t.shares = append(t.shares, apptemplate.Share{Name: root.Name, Path: root.Dir})
			t.writable[root.Dir] = root.Writable
		}
	}
	// Shares are not suggested: one is mounted only if the request names it.
	t.form, err = apptemplate.Read(apptemplate.Input{Compose: compose, Timezone: a.settings.CurrentTimezone(), UID: user.UID, GID: shares.UsersGID,
		AppData: a.appData(t.status.Settings), Used: t.used, Secret: secret}, name)
	if err != nil {
		t.form = nil
	}
	add := func(code, detail string) {
		t.reasons = append(t.reasons, apptemplate.Reason{Code: code, Detail: detail})
	}
	if source != catalog.BuiltinID {
		add(apptemplate.ReasonSource, "only apps of the official catalog are installed over MCP")
	}
	t.reasons = append(t.reasons, apptemplate.Refuse(compose, t.form, nil)...)
	if err != nil && len(t.reasons) == 0 {
		add(apptemplate.ReasonFormat, err.Error())
	}
	for _, device := range catalog.MissingDevices(compose) {
		add(apptemplate.ReasonMissingDevice, "this NAS has no "+device)
	}
	if missing := a.cpuMissing(compose); len(missing) > 0 {
		add(apptemplate.ReasonCPU, "the CPU of this NAS lacks "+strings.Join(missing, ", "))
	}
	return t, nil
}

// preparedInstall is an installation that passed every check.
type preparedInstall struct {
	compose string
	env     map[string]string
	form    *apptemplate.Form
}

// prepareInstall checks a request and fills in the template. The plan of
// the tool asks with placeholders for the secrets, the route makes them.
func (a appStoreArea) prepareInstall(ctx context.Context, user auth.User, source, app string, req appInstallRequest, secret func(string) string) (preparedInstall, error) {
	none := preparedInstall{}
	if source != catalog.BuiltinID {
		return none, refuseInstall(http.StatusForbidden, "app_source_not_allowed", "only apps of the official catalog are installed over MCP; the person can install this one in the browser")
	}
	t, err := a.installTemplate(ctx, user, source, app, req.Name, secret)
	if err != nil {
		return none, err
	}
	if req.TemplateHash != t.hash {
		return none, refuseInstall(http.StatusConflict, "app_template_changed", "the template is not the one that was shown; read app_catalog_details again and show the person what changed")
	}
	if len(t.reasons) > 0 {
		var details []string
		for _, reason := range t.reasons {
			details = append(details, reason.Detail)
		}
		return none, refuseInstall(http.StatusUnprocessableEntity, "app_not_installable", "this app is not installed over MCP: %s. The person can install it in the browser under Apps", strings.Join(details, "; "))
	}
	if !t.status.Running || !t.status.Settings.Enabled {
		return none, docker.ErrNotRunning
	}
	// A foreign Compose project of that name would lose its containers.
	job, busy := t.status.Jobs[req.Name]
	if slices.Contains(t.status.Apps, req.Name) || busy && job.State == "running" ||
		slices.ContainsFunc(t.status.Containers, func(c docker.Container) bool { return c.App == req.Name }) {
		return none, docker.ErrExists
	}
	if req.Name != app && strings.HasPrefix(req.Name, "titanos") {
		return none, refuseInstall(http.StatusBadRequest, "invalid_app_name", "names starting with titanos belong to TitanOS")
	}
	form := t.form
	if err := apptemplate.Apply(form, req.Changes, t.shares); err != nil {
		return none, refuseInstall(http.StatusBadRequest, "app_fields_invalid", "%s", err)
	}
	chosen := []string{}
	for _, path := range form.Paths {
		if !path.Touched {
			continue
		}
		// The app would reach files the token itself must not.
		scope := "files:write"
		if path.ReadOnly() {
			scope = "files:read"
		}
		if call, ok := ctx.Value(mcpCallKey{}).(*mcpCall); ok && !slices.Contains(call.scopes, scope) {
			return none, refuseInstall(http.StatusForbidden, "app_fields_invalid", "the token lacks the scope %s, which a share for the app needs", scope)
		}
		if !path.ReadOnly() && !t.writable[path.Host] {
			return none, refuseInstall(http.StatusForbidden, "app_fields_invalid", "the app writes in %s, but this account may only read that share", path.Container)
		}
		chosen = append(chosen, path.Host)
	}
	problems := apptemplate.Check(form, t.status.Apps, t.used)
	// Another port than the one shown is never taken silently.
	for i, port := range form.Ports {
		named := slices.ContainsFunc(req.Ports, func(c apptemplate.PortChange) bool {
			return strconv.Itoa(c.Container) == port.Container && (c.Protocol == port.Protocol || c.Protocol == "" && port.Protocol == "tcp")
		})
		if port.BlockedBy != nil && !named {
			return none, refuseInstall(http.StatusConflict, "app_port_in_use", "port %s/%s of the template is in use; %s is free: ask the person and name it in ports (container %s)", port.TemplateHost, port.Protocol, port.Host, port.Container)
		}
		if problem := problems.Ports[i]; problem != "" {
			return none, refuseInstall(http.StatusConflict, "app_port_in_use", "port %s/%s is not usable (%s); choose another one in ports", port.Host, port.Protocol, map[string]string{"invalid": "invalid", "duplicate": "given twice", "inUse": "in use"}[problem])
		}
	}
	if problems.Name != "" {
		return none, docker.ErrInvalidName
	}
	missing := []string{}
	for i, problem := range problems.Vars {
		if problem != "" && !slices.Contains(missing, form.Vars[i].Name) {
			missing = append(missing, form.Vars[i].Name)
		}
	}
	if len(missing) > 0 {
		return none, refuseInstall(http.StatusBadRequest, "app_fields_invalid", "values are missing: %s; ask the person for them", strings.Join(missing, ", "))
	}
	if problems.Blocking {
		return none, refuseInstall(http.StatusUnprocessableEntity, "app_not_installable", "the template has fields that need correcting in the browser")
	}
	if a.installer().HasAppData(req.Name) {
		return none, refuseInstall(http.StatusConflict, "app_data_exists", "an earlier app named %s left its data; choose another name, or the person installs it in the browser to use the data again", req.Name)
	}
	compose, env, err := apptemplate.Build(t.compose, form)
	if err != nil {
		return none, refuseInstall(http.StatusUnprocessableEntity, "app_not_installable", "%s", err)
	}
	// What is started is checked, not only what it was made from.
	if reasons := apptemplate.Refuse(compose, form, chosen); len(reasons) > 0 {
		return none, refuseInstall(http.StatusUnprocessableEntity, "app_not_installable", "%s", reasons[0].Detail)
	}
	return preparedInstall{compose: compose, env: env, form: form}, nil
}

func writeInstallError(w http.ResponseWriter, err error) {
	var refused *installError
	switch {
	case errors.As(err, &refused):
		writeError(w, refused.status, refused.code, refused.message)
	case errors.Is(err, catalog.ErrNotFound), errors.Is(err, catalog.ErrPerAccount):
		writeCatalogError(w, err)
	default:
		writeDockerError(w, err)
	}
}

func (a appStoreArea) handleAppInstall(w http.ResponseWriter, r *http.Request) {
	var req appInstallRequest
	if !readJSON(w, r, &req) {
		return
	}
	noteTarget(r, req.Name)
	user := currentUser(r)
	p, err := a.prepareInstall(r.Context(), user, r.PathValue("source"), r.PathValue("app"), req, apptemplate.GenerateSecret)
	if err != nil {
		writeInstallError(w, err)
		return
	}
	if err := a.installer().CreateApp(r.Context(), req.Name, p.compose, p.env); err != nil {
		var invalid *docker.InvalidComposeError
		if errors.As(err, &invalid) {
			err = &docker.InvalidComposeError{Detail: withoutValues(invalid.Detail, p.env)}
		}
		writeInstallError(w, err)
		return
	}
	slog.Info("app installed from the catalog", "app", req.Name, "template", r.PathValue("app"), "by", user.Name, "ip", remoteIP(r))
	writeJSON(w, http.StatusAccepted, installSummary(req.Name, p.form))
}

// withoutValues takes the secrets of an app out of a message of Docker.
func withoutValues(message string, env map[string]string) string {
	for _, value := range env {
		message = strings.ReplaceAll(message, value, "***")
	}
	return message
}

// installSummary is what the client learns: names, never values of secrets.
func installSummary(name string, form *apptemplate.Form) map[string]any {
	ports, secrets := []map[string]any{}, []string{}
	for _, port := range form.Ports {
		ports = append(ports, map[string]any{"host": port.Host, "protocol": port.Protocol, "webui": port.WebUI})
	}
	for _, v := range form.Vars {
		if v.Origin == "generated" {
			secrets = append(secrets, v.Name)
		}
	}
	out := map[string]any{"app": name, "state": "running", "ports": ports, "generatedSecrets": secrets,
		"note": "Images are being pulled in the background. Ask docker_list: appSetups says running, done or failed, containers their state."}
	if len(secrets) > 0 {
		out["secretsNote"] = generatedSecretsNote
	}
	return out
}

// generatedSecretsNote: the web interface shows a generated password only
// while an app is installed there.
const generatedSecretsNote = "TitanOS makes these secrets itself and never shows them over MCP. If the person needs one to log in, it is in the environment of the container: Docker › the app › Console, command env. To choose or note it beforehand, install the app in the browser."
