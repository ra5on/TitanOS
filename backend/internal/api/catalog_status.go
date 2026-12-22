package api

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/diagnose"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
	"github.com/ra5on/TitanOS/backend/internal/update"
	"github.com/ra5on/TitanOS/backend/internal/version"
)

// The reading tools of the catalog for owners and administrators. Each
// returns a compact JSON object for the model.

func (s *Server) toolSystemStatus(ctx context.Context) (any, error) {
	env := s.toolEnv()
	info := env.monitor.Info()
	type temperature struct {
		Sensor    string   `json:"sensor"`
		Celsius   float64  `json:"celsius"`
		CriticalC *float64 `json:"criticalC,omitempty"`
	}
	temperatures := []temperature{}
	for _, t := range info.Temperatures {
		if t.Celsius == nil {
			continue
		}
		name := strings.TrimSpace(strings.Join([]string{t.Chip, t.Label, t.Device}, " "))
		temperatures = append(temperatures, temperature{Sensor: name, Celsius: *t.Celsius, CriticalC: t.CriticalC})
	}
	res := map[string]any{
		"hostname":      info.Hostname,
		"version":       version.Display(env.version),
		"kernel":        info.Kernel,
		"uptimeSeconds": info.UptimeSeconds,
		"cpu": map[string]any{
			"model": info.CPU.Model, "threads": info.CPU.Threads, "usagePercent": math.Round(info.CPU.UsagePercent*10) / 10,
		},
		"memory": map[string]uint64{
			"totalBytes": info.Memory.TotalBytes, "usedBytes": info.Memory.UsedBytes, "availableBytes": info.Memory.AvailableBytes,
		},
		"temperatures": temperatures,
		"stickPresent": info.Stick.Present,
	}
	if env.update != nil && env.update.Base != "" {
		// Not the running version (owner, 17 Nov 2026): the system image
		// under the app update.
		res["systemImageBase"] = version.Display(env.update.Base)
		res["note"] = "version is the running TitanOS; systemImageBase is not the running version but the system image under the app update."
	}
	if info.Image != nil {
		res["slot"] = info.Image.Slot
		res["overlay"] = map[string]uint64{"usedBytes": info.Image.OverlayUsedBytes, "totalBytes": info.Image.OverlayTotalBytes}
	}
	return res, nil
}

// toolNotifications lists what the bell of the token's account shows (a
// camera's message only to its recipients).
func (s *Server) toolNotifications(user auth.User) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, args json.RawMessage) (any, error) {
		return s.notificationsFor(user, args)
	}
}

func (s *Server) notificationsFor(user auth.User, args json.RawMessage) (any, error) {
	env := s.toolEnv()
	var req struct {
		Limit       int    `json:"limit"`
		MinSeverity string `json:"minSeverity"`
	}
	if err := toolcatalog.DecodeArgs(args, &req); err != nil {
		return nil, err
	}
	rank := map[string]int{notify.Info: 0, notify.Warning: 1, notify.Error: 2}
	least, known := rank[req.MinSeverity]
	if req.MinSeverity != "" && !known {
		return nil, toolcatalog.Errorf("minSeverity must be info, warning or error")
	}
	if req.Limit <= 0 {
		req.Limit = 20
	}
	type message struct {
		Time     time.Time `json:"time"`
		Severity string    `json:"severity"`
		Kind     string    `json:"kind"`
		Subject  string    `json:"subject"`
		Title    string    `json:"title"`
		Text     string    `json:"text"`
	}
	list := []message{}
	for _, m := range env.notify.MessagesFor(user.Name) {
		if rank[m.Severity] < least {
			continue
		}
		list = append(list, message{Time: m.Time, Severity: m.Severity, Kind: m.Kind, Subject: m.Subject, Title: m.Title, Text: m.Text})
		if len(list) == min(req.Limit, 100) {
			break
		}
	}
	return map[string]any{"notifications": list}, nil
}

func (s *Server) toolUpdateStatus(ctx context.Context) (any, error) {
	env := s.toolEnv()
	if env.update == nil {
		running := version.Display(env.version)
		return map[string]any{"running": running, "upToDate": false,
			"answer": "TitanOS " + running + " läuft; nach Updates sieht dieses NAS nicht (keine Update-Verwaltung)."}, nil
	}
	return updateStatusView(env.update.Status()), nil
}

// updateStatusNote says what the other version numbers are (owner, 17 Nov
// 2026: asked whether there is an update, the agent took the base 0.99 for
// the running version).
const updateStatusNote = "running is the TitanOS version that runs now, as TitanOS shows it; answer with it. " +
	"systemImageBase and fallbackSystems are not the running version: the system image under the app update and the systems to go back to."

// updateStatusView is what update_status gives the model: the running
// version as TitanOS shows it ("1.04", never the raw "1.4.0"), whether a
// check found nothing newer, a newer version if one was found, and one
// sentence to answer with. The base of an app update and the versions in
// the two system slots carry names that cannot pass for the running one.
func updateStatusView(status update.Status) map[string]any {
	running := version.Display(status.Version)
	res := map[string]any{
		"running":     running,
		"channel":     status.Settings.Channel,
		"autoInstall": status.Settings.AutoInstall,
		"unconfirmed": status.Unconfirmed,
		"lastCheck":   status.LastCheck,
		"nextCheck":   status.NextCheck,
		"checkEvery":  status.Settings.CheckEvery,
		"kernel":      status.Variant,
		"note":        updateStatusNote,
	}
	type fallback struct {
		Slot     string `json:"slot"`
		Version  string `json:"version"`
		Running  bool   `json:"running"`
		Complete bool   `json:"complete"`
		Next     bool   `json:"next"`
		Kernel   string `json:"kernel,omitempty"`
	}
	systems := make([]fallback, 0, len(status.Slots))
	for _, sl := range status.Slots {
		v := ""
		if sl.Version != "" {
			v = version.Display(sl.Version)
		}
		systems = append(systems, fallback{Slot: sl.Name, Version: v, Running: sl.Running, Complete: sl.Complete, Next: sl.Next, Kernel: sl.Variant})
	}
	res["fallbackSystems"] = systems
	if status.Base != "" {
		res["systemImageBase"] = version.Display(status.Base)
	}
	if status.CheckError != "" {
		res["checkError"] = status.CheckError
	}
	if status.FailedVersion != "" {
		res["failedVersion"] = version.Display(status.FailedVersion)
	}
	if status.KernelMissing != "" {
		res["kernelMissing"] = version.Display(status.KernelMissing)
	}
	if status.Pending != nil {
		res["pendingRestart"] = map[string]any{"kind": status.Pending.Kind, "version": version.Display(status.Pending.Version), "since": status.Pending.Since}
	}
	// A newer release, or the running one with the other kernel variant
	// (KernelSwitch): the latter is no newer version.
	newest := ""
	if a := status.Available; a != nil {
		changelog := a.Changelog
		if len(changelog) > 4000 {
			changelog = changelog[:4000] + " …"
		}
		res["available"] = map[string]any{"version": version.Display(a.Version), "channel": a.Channel, "released": a.Released, "kind": status.Kind, "kernelSwitch": status.KernelSwitch, "changelog": changelog}
		if !status.KernelSwitch {
			newest = version.Display(a.Version)
			res["newest"] = newest
		}
	}
	checked := status.LastCheck != nil && !status.LastCheck.IsZero()
	// A newer release that has no system with the chosen kernel variant is
	// found, but not offered: TitanOS is not up to date then either.
	missing := ""
	if status.KernelMissing != "" {
		missing = version.Display(status.KernelMissing)
	}
	upToDate := checked && status.CheckError == "" && newest == "" && missing == ""
	res["upToDate"] = upToDate
	answer := ""
	switch {
	case newest != "":
		answer = "TitanOS " + running + " läuft; " + newest + " ist verfügbar."
		if status.FailedVersion != "" && version.Display(status.FailedVersion) == newest {
			answer += " Diese Version ist auf diesem NAS schon einmal nicht gestartet; sie wird nicht von selbst wieder installiert."
		}
	case missing != "":
		answer = "TitanOS " + running + " läuft; " + missing + " ist erschienen, aber nicht mit der gewählten Kernel-Variante (Einstellungen › Updates)."
	case status.CheckError != "":
		answer = "TitanOS " + running + " läuft; konnte nicht prüfen, ob es ein neueres Release gibt: " + status.CheckError
	case !checked:
		answer = "TitanOS " + running + " läuft; nach Updates wurde noch nicht gesucht."
	default:
		answer = "TitanOS " + running + " läuft; zuletzt geprüft " + status.LastCheck.Local().Format("02.01.2006 15:04") + ": kein neueres Release."
	}
	if status.Available != nil && status.KernelSwitch {
		answer += " Bereit liegt dieselbe Version mit der anderen Kernel-Variante (" + version.Display(status.Available.Version) + ")."
	}
	if status.Pending != nil && status.Pending.Kind == "update" {
		answer += " Ein Neustart in " + version.Display(status.Pending.Version) + " steht aus."
	}
	res["answer"] = answer
	return res
}

func (s *Server) toolUPSStatus(ctx context.Context) (any, error) {
	env := s.toolEnv()
	if env.ups == nil {
		return map[string]any{"mode": "none"}, nil
	}
	status := env.ups.Status()
	// Raw is everything the driver said; the fields below are what counts.
	status.Raw = ""
	return status, nil
}

func (s *Server) toolStorage(ctx context.Context) (any, error) {
	env := s.toolEnv()
	status, err := env.storage.Status(ctx)
	if err != nil {
		return nil, err
	}
	type volume struct {
		Name       string `json:"name"`
		Level      string `json:"level"`
		Filesystem string `json:"filesystem"`
		State      string `json:"state"`
		Mounted    bool   `json:"mounted"`
		SizeBytes  uint64 `json:"sizeBytes"`
		UsedBytes  uint64 `json:"usedBytes"`
		RaidDisks  int    `json:"raidDisks"`
		Members    any    `json:"members"`
		Sync       any    `json:"sync,omitempty"`
		Mismatches uint64 `json:"mismatches,omitempty"`
		// All disks are there: no new one is needed (storage.Volume).
		Unmirrored bool `json:"unmirrored,omitempty"`
		Outdated   bool `json:"outdated,omitempty"`
		// Disks that came back with old copies: VM disks may be old.
		Returned any `json:"returned,omitempty"`
	}
	type disk struct {
		Name        string `json:"name"`
		Model       string `json:"model"`
		Kind        string `json:"kind"`
		SizeBytes   uint64 `json:"sizeBytes"`
		Role        string `json:"role"`
		Volume      string `json:"volume,omitempty"`
		MemberState string `json:"memberState,omitempty"`
		Testing     bool   `json:"testing,omitempty"`
		Smart       any    `json:"smart"`
	}
	volumes := []volume{}
	for _, v := range status.Volumes {
		item := volume{Name: v.Name, Level: v.Level, Filesystem: v.Filesystem, State: v.State, Mounted: v.Mounted,
			SizeBytes: v.SizeBytes, UsedBytes: v.UsedBytes, RaidDisks: v.RaidDisks, Members: v.Members, Mismatches: v.Mismatches,
			Unmirrored: v.Unmirrored, Outdated: v.Outdated}
		if len(v.Returned) > 0 {
			item.Returned = v.Returned
		}
		if v.Sync != nil {
			item.Sync = v.Sync
		}
		volumes = append(volumes, item)
	}
	disks := []disk{}
	for _, d := range status.Disks {
		disks = append(disks, disk{Name: d.Name, Model: d.Model, Kind: d.Kind, SizeBytes: d.SizeBytes, Role: d.Role,
			Volume: d.Volume, MemberState: d.MemberState, Testing: d.Testing, Smart: d.Smart})
	}
	return map[string]any{"volumes": volumes, "disks": disks}, nil
}

func (s *Server) toolShares(ctx context.Context) (any, error) {
	env := s.toolEnv()
	mounted := env.storage.Mounted()
	type share struct {
		Root        string `json:"root"`
		Writable    bool   `json:"writable"`
		Name        string `json:"name"`
		Volume      string `json:"volume"`
		Path        string `json:"path"`
		Available   bool   `json:"available"`
		SMB         bool   `json:"smb"`
		NFS         bool   `json:"nfs"`
		Guest       bool   `json:"guest"`
		Recycle     bool   `json:"recycleBin"`
		TimeMachine bool   `json:"timeMachine"`
	}
	// Who may open a share is left out: it names the accounts.
	list := []share{}
	for _, sh := range env.shares.List() {
		list = append(list, share{Root: "share/" + sh.Name, Writable: slices.Contains(mounted, sh.Volume), Name: sh.Name, Volume: sh.Volume, Path: env.shares.Path(sh), Available: slices.Contains(mounted, sh.Volume),
			SMB: sh.SMB, NFS: sh.NFS.Enabled, Guest: sh.Guest, Recycle: sh.Recycle.Enabled, TimeMachine: sh.TimeMachine.Enabled})
	}
	return map[string]any{"shares": list}, nil
}

func (s *Server) toolDocker(ctx context.Context) (any, error) {
	env := s.toolEnv()
	status := env.docker.Status(ctx)
	type container struct {
		ID              string    `json:"id"`
		Name            string    `json:"name"`
		Image           string    `json:"image"`
		State           string    `json:"state"`
		StatusText      string    `json:"statusText,omitempty"`
		Since           time.Time `json:"since"`
		App             string    `json:"app,omitempty"`
		CPUPercent      float64   `json:"cpuPercent"`
		MemoryBytes     uint64    `json:"memoryBytes"`
		Ports           any       `json:"ports"`
		UpdateAvailable bool      `json:"updateAvailable"`
		UpdateState     string    `json:"updateState"`
		UpdateError     string    `json:"updateError,omitempty"`
	}
	list := []container{}
	for _, c := range status.Containers {
		list = append(list, container{ID: c.ID, Name: c.Name, Image: c.Image, State: c.State, StatusText: c.StatusText, Since: c.Since, App: c.App,
			CPUPercent: math.Round(c.CPUPercent*10) / 10, MemoryBytes: c.MemoryBytes, Ports: c.Ports, UpdateAvailable: c.UpdateAvailable, UpdateState: c.UpdateState, UpdateError: c.UpdateError})
	}
	// The output of a setup stays on the Docker page: it may quote values.
	type setup struct {
		App   string `json:"app"`
		State string `json:"state"`
		Code  string `json:"code,omitempty"`
	}
	failed, setups := []string{}, []setup{}
	for name, job := range status.Jobs {
		setups = append(setups, setup{name, job.State, job.Code})
		if job.State == "failed" {
			failed = append(failed, name)
		}
	}
	slices.Sort(failed)
	slices.SortFunc(setups, func(a, b setup) int { return strings.Compare(a.App, b.App) })
	res := map[string]any{"observedAt": time.Now(), "updateConclusion": "Only current/available entries were checked successfully; failed/not_checked/pinned are not evidence of no updates.", "engineRunning": status.Running, "enabled": status.Settings.Enabled, "containers": list, "failedAppSetups": failed, "appSetups": setups}
	if !status.UpdatesChecked.IsZero() {
		res["updatesChecked"] = status.UpdatesChecked
	}
	return res, nil
}

// redactor hides addresses, account names and secrets in log lines.
func (s *Server) redactor() *diagnose.Redactor {
	env := s.toolEnv()
	var accounts []string
	for _, user := range env.users.List() {
		accounts = append(accounts, user.Name)
	}
	return diagnose.NewRedactor("", accounts)
}

func (s *Server) toolContainerLogs(ctx context.Context, args json.RawMessage) (any, error) {
	env := s.toolEnv()
	var req struct {
		Container string `json:"container"`
		Lines     int    `json:"lines"`
	}
	if err := toolcatalog.DecodeArgs(args, &req); err != nil {
		return nil, err
	}
	name := strings.TrimPrefix(strings.TrimSpace(req.Container), "/")
	var id string
	for _, c := range env.docker.Status(ctx).Containers {
		if c.Name == name || len(name) >= 12 && strings.HasPrefix(c.ID, name) {
			id = c.ID
			break
		}
	}
	if id == "" {
		return nil, toolcatalog.Errorf("no container %q; docker_list shows the names", req.Container)
	}
	logs, err := env.docker.Logs(ctx, id, clampLines(req.Lines))
	if err != nil {
		return nil, err
	}
	return map[string]any{"container": name, "logs": s.redactor().Text(logs)}, nil
}

func (s *Server) toolVMs(ctx context.Context) (any, error) {
	env := s.toolEnv()
	type machine struct {
		Name        string    `json:"name"`
		DisplayName string    `json:"displayName,omitempty"`
		Description string    `json:"description,omitempty"`
		State       string    `json:"state"`
		Available   bool      `json:"available"`
		VCPUs       int       `json:"vcpus"`
		MemoryMiB   int       `json:"memoryMiB"`
		CPUPercent  float64   `json:"cpuPercent"`
		MemoryBytes uint64    `json:"memoryBytes"`
		Since       time.Time `json:"since"`
		Autostart   bool      `json:"autostart"`
		// Not started by itself: its disks may be out of date (vm.ErrOldDisks).
		OldDisks  bool     `json:"oldDisks,omitempty"`
		Addresses []string `json:"addresses,omitempty"`
	}
	list := []machine{}
	for _, vm := range env.vms.List(env.storage.Mounted()) {
		item := machine{Name: vm.Name, DisplayName: vm.DisplayName, Description: vm.Description, State: vm.State, Available: vm.Available,
			VCPUs: vm.VCPUs, MemoryMiB: vm.MemoryMiB, CPUPercent: math.Round(vm.CPUPercent*10) / 10, MemoryBytes: vm.MemoryBytes, Since: vm.Since, Autostart: vm.Autostart, OldDisks: vm.OldDisks}
		if vm.State == "running" {
			lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
			if addresses, err := env.vms.Addresses(lookup, vm.Name); err == nil {
				item.Addresses = addresses.Addresses
			}
			cancel()
		}
		list = append(list, item)
	}
	slices.SortFunc(list, func(a, b machine) int { return strings.Compare(a.Name, b.Name) })
	return map[string]any{"kvm": env.vms.HasKVM(), "vms": list}, nil
}

func (s *Server) toolBackups(ctx context.Context) (any, error) {
	env := s.toolEnv()
	type job struct {
		ID          string     `json:"id"`
		Enabled     bool       `json:"enabled"`
		Destination string     `json:"destination"`
		Sources     []string   `json:"sources"`
		Running     bool       `json:"running"`
		Percent     float64    `json:"percent,omitempty"`
		LastRun     *time.Time `json:"lastRun"`
		LastOK      *time.Time `json:"lastOK"`
		LastError   string     `json:"lastError,omitempty"`
		Warning     string     `json:"warning,omitempty"`
		Next        *time.Time `json:"next"`
		Overdue     bool       `json:"overdue"`
	}
	list := []job{}
	for _, view := range env.backup.List() {
		list = append(list, job{ID: view.Job.ID, Enabled: view.Job.Enabled, Destination: view.Job.Destination.Type, Sources: view.Job.Sources,
			Running: view.State.Running, Percent: view.State.Percent, LastRun: view.State.LastRun, LastOK: view.State.LastOK,
			LastError: view.State.LastError, Warning: view.State.Warning, Next: view.Next, Overdue: env.backup.Overdue(view)})
	}
	return map[string]any{"jobs": list}, nil
}

func (s *Server) toolLogs(ctx context.Context, args json.RawMessage) (any, error) {
	env := s.toolEnv()
	var req struct {
		Source   string `json:"source"`
		MinLevel string `json:"minLevel"`
		Search   string `json:"search"`
		Lines    int    `json:"lines"`
		Since    string `json:"since"`
		Until    string `json:"until"`
	}
	if err := toolcatalog.DecodeArgs(args, &req); err != nil {
		return nil, err
	}
	since, err := parseMoment(req.Since, time.Now())
	if err != nil {
		return nil, toolcatalog.Errorf("since: %v", err)
	}
	until, err := parseMoment(req.Until, time.Now())
	if err != nil {
		return nil, toolcatalog.Errorf("until: %v", err)
	}
	if req.Source == "all" {
		req.Source = ""
	}
	if _, known := diagnose.Sources[req.Source]; !known {
		return nil, toolcatalog.Errorf("unknown source %q", req.Source)
	}
	priority := map[string]int{"": 6, "info": 6, "warning": 4, "error": 3}
	level, known := priority[req.MinLevel]
	if !known {
		return nil, toolcatalog.Errorf("minLevel must be error, warning or info")
	}
	if len(req.Search) > 200 {
		return nil, toolcatalog.Errorf("search is too long")
	}
	logs, err := env.diagnose.Logs(ctx, diagnose.Query{Source: req.Source, Priority: level, Search: req.Search, Lines: clampLines(req.Lines), Since: since, Until: until})
	if err != nil {
		return nil, err
	}
	redactor := s.redactor()
	type line struct {
		Time    time.Time `json:"time"`
		Level   string    `json:"level"`
		Source  string    `json:"source"`
		Message string    `json:"message"`
	}
	lines := []line{}
	for _, entry := range logs.Entries {
		lvl := "info"
		switch {
		case entry.Priority <= 3:
			lvl = "error"
		case entry.Priority == 4:
			lvl = "warning"
		case entry.Priority == 7:
			lvl = "debug"
		}
		lines = append(lines, line{Time: entry.Time, Level: lvl, Source: entry.Source, Message: redactor.Text(entry.Message)})
	}
	return map[string]any{"lines": lines}, nil
}

func (s *Server) toolLXC(ctx context.Context) (any, error) {
	env := s.toolEnv()
	type container struct {
		Name         string  `json:"name"`
		DisplayName  string  `json:"displayName,omitempty"`
		Description  string  `json:"description,omitempty"`
		State        string  `json:"state"`
		Available    bool    `json:"available"`
		Distribution string  `json:"distribution"`
		Release      string  `json:"release"`
		CPUPercent   float64 `json:"cpuPercent"`
		MemoryBytes  uint64  `json:"memoryBytes"`
	}
	list := []container{}
	if env.lxc != nil {
		for _, c := range env.lxc.List(env.storage.Mounted()) {
			list = append(list, container{c.Name, c.DisplayName, c.Description, c.State, c.Available, c.Distribution, c.Release, math.Round(c.CPUPercent*10) / 10, c.MemoryBytes})
		}
	}
	return map[string]any{"containers": list}, nil
}

// momentHelp describes the time arguments parseMoment reads.
const momentHelp = "A moment: 2026-11-17T03:00 (local time), 2026-11-17, or how long ago such as 8h or 30m. Optional."

// parseMoment reads a moment of a tool argument: RFC 3339, a local date
// with or without time, or a duration back from now ("8h", "90m", "2d").
// Empty is the zero time.
func parseMoment(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, now.Location()); err == nil {
			return t, nil
		}
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		var n int
		if _, err := fmt.Sscanf(days, "%d", &n); err == nil && n >= 0 && n <= 3650 {
			return now.AddDate(0, 0, -n), nil
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d >= 0 {
		return now.Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("%q is no moment (2026-11-17T03:00, 2026-11-17 or 8h)", s)
}
