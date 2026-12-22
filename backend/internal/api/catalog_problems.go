package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/backup"
	"github.com/ra5on/TitanOS/backend/internal/ddns"
	"github.com/ra5on/TitanOS/backend/internal/docker"
	"github.com/ra5on/TitanOS/backend/internal/firewall"
	"github.com/ra5on/TitanOS/backend/internal/letsencrypt"
	"github.com/ra5on/TitanOS/backend/internal/maintenance"
	"github.com/ra5on/TitanOS/backend/internal/network"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	"github.com/ra5on/TitanOS/backend/internal/replication"
	"github.com/ra5on/TitanOS/backend/internal/shares"
	"github.com/ra5on/TitanOS/backend/internal/storage"
	"github.com/ra5on/TitanOS/backend/internal/system"
	"github.com/ra5on/TitanOS/backend/internal/tlscert"
	"github.com/ra5on/TitanOS/backend/internal/update"
	"github.com/ra5on/TitanOS/backend/internal/ups"
	"github.com/ra5on/TitanOS/backend/internal/version"
	"github.com/ra5on/TitanOS/backend/internal/vm"
)

// system_problems: what is wrong with the NAS now, in one call. It only
// reads what the managers know already and takes over their judgement (the
// state of a volume, backup.Overdue, the SMART warnings, the thresholds of
// the notifications). What cannot be told is listed as not checked, never
// as in order. docs/MCP.md, "Was gerade nicht stimmt".

const (
	problemTimeout = 4 * time.Second
	// problemRuns is how many runs of one check may be under way: a check
	// that hangs does not pile up goroutines with every call.
	problemRuns = 3
	problemMax  = 100
	// startingUp is how long after a start volumes and apps may be missing.
	startingUp = 5 * time.Minute
	// messageAge is how far back the notifications are looked at.
	messageAge = 7 * 24 * time.Hour
	// certificateSoon is when an expiring certificate is reported, as in
	// watchCertificate (titand) and package letsencrypt.
	certificateSoon = 14 * 24 * time.Hour
	// A container the restart policy started this often, the last time this
	// recently, is in a restart loop.
	loopRestarts = 3
	loopRecent   = 10 * time.Minute
)

// problemKind is what TitanOS says about one kind of problem. Tool is a
// reading tool of the catalog, File and Heading are arguments of docs_read.
type problemKind struct {
	severity, tool, file, heading, meaning string
}

const (
	docBtrfs       = "docs/BTRFS.md"
	docBtrfsCheck  = "Prüfen und eine fehlende Platte ersetzen"
	docSwap        = "docs/DISK-SWAP.md"
	docSmart       = "docs/SMART.md"
	docWorkflows   = "docs/WORKFLOWS.md"
	docMaintenance = "Gemeinsame Wartungsplanung"
	docBackups     = "Geprüfte und koordinierte Backups"
	docNotify      = "docs/NOTIFICATIONS.md"
	docHardware    = "Meldungen zu Stick und Hardware"
)

var problemKinds = map[string]problemKind{
	"volume_failed":        {notify.Error, "storage_overview", docSwap, "", "Too many disks of the volume are missing; its data cannot be used."},
	"volume_missing":       {notify.Error, "storage_overview", docSwap, "", "None of the volume's disks was found: check cables, power and controller."},
	"volume_not_mounted":   {notify.Error, "storage_overview", "", "", "The disks are there, but the volume is not mounted; shares, apps and VMs on it do not work."},
	"volume_degraded":      {notify.Error, "storage_overview", docSwap, "", "A disk is missing or failed. The data is there, but less protected against the next failure."},
	"volume_unmirrored":    {notify.Warning, "storage_overview", docBtrfs, docBtrfsCheck, "All disks are there, but part of the data has fewer copies than intended. No new disk is needed."},
	"volume_outdated":      {notify.Warning, "storage_overview", docBtrfs, docBtrfsCheck, "A disk came back with old copies; TitanOS renews them with a check."},
	"volume_old_copies":    {notify.Warning, "storage_overview", docBtrfs, docBtrfsCheck, "A disk was away while the volume was written to. VM disks on it can be out of date, and nobody has confirmed that they are in order."},
	"volume_rebuild_order": {notify.Info, "storage_overview", docBtrfs, docBtrfsCheck, "A disk that came back is to be erased and rebuilt; it is erased with the next start of the NAS."},
	"volume_rebuilding":    {notify.Warning, "storage_overview", docSwap, "Tempo beim Wiederaufbau", "The volume is being rebuilt and is not fully protected until that is done."},
	"volume_syncing":       {notify.Info, "storage_overview", "", "", "The first sync of a new volume is running."},
	"volume_changing":      {notify.Info, "storage_overview", docBtrfs, "", "Disks are being added or removed, or the profile changes."},
	"volume_locked":        {notify.Warning, "storage_overview", "docs/ENCRYPTION.md", "Entsperren nach dem Start", "The encrypted volume waits for its password."},
	"volume_cache_missing": {notify.Error, "storage_overview", "docs/SSD-CACHE.md", "", "The SSD that caches this volume is missing."},
	"volume_mismatches":    {notify.Warning, "storage_overview", docWorkflows, docMaintenance, "The last check found copies that differ or could not be read."},
	"volume_full":          {notify.Warning, "storage_overview", docWorkflows, "Btrfs-Snapshots und Speicherverbrauch", "The volume is almost full."},

	"volume_check_failed":  {notify.Warning, "storage_overview", docWorkflows, docMaintenance, "The last planned check of the volume failed or its outcome is unknown."},
	"volume_check_overdue": {notify.Warning, "storage_overview", docWorkflows, docMaintenance, "The planned check of the volume has missed its last two dates."},
	"maintenance_failed":   {notify.Warning, "logs_search", docWorkflows, docMaintenance, "A planned maintenance job failed or its outcome is unknown."},

	"disk_failing": {notify.Error, "storage_overview", docSmart, "Schwellen der Abzeichen", "The disk itself says it is failing (SMART). Make sure there is a backup and replace it."},
	"disk_faulty":  {notify.Error, "storage_overview", docSwap, "", "The volume no longer uses this disk because of errors."},
	"disk_wear":    {notify.Warning, "storage_overview", docSmart, "Schwellen der Abzeichen", "SMART shows signs of wear or damage."},
	"disk_hot":     {notify.Warning, "storage_overview", "docs/FANS.md", "", "The disk is too warm; check fans and airflow."},

	"stick_missing": {notify.Error, "hardware_status", docNotify, docHardware, "The boot stick is not found. The NAS keeps running, but cannot save settings and will not start again without it."},
	"stick_errors":  {notify.Error, "logs_search", docNotify, docHardware, "The boot stick had read or write errors since the last start. Check its backup and replace it soon."},

	"backup_none":         {notify.Warning, "backup_status", docWorkflows, docBackups, "No data backup is switched on. RAID does not replace a backup."},
	"backup_overdue":      {notify.Error, "backup_status", docWorkflows, docBackups, "The job has gone without a backup that worked for at least two of its dates."},
	"backup_failed":       {notify.Warning, "backup_status", docWorkflows, docBackups, "The last run of the backup job failed."},
	"backup_incomplete":   {notify.Warning, "backup_status", docWorkflows, docBackups, "The last backup was made, but could not save everything."},
	"backup_check_failed": {notify.Error, "backup_status", docWorkflows, docBackups, "The check of the backup's repository found errors."},
	"backup_probe_failed": {notify.Warning, "backup_status", docWorkflows, docBackups, "The trial restore of the backup failed."},
	"stick_backup_failed": {notify.Warning, "logs_search", "", "", "The configuration on the boot stick could not be backed up to a volume."},
	"replication_failed":  {notify.Warning, "logs_search", "docs/REPLICATION.md", "Einstellungen und Grenzen", "The last transfer of the volume to the other NAS failed."},
	"replication_overdue": {notify.Warning, "logs_search", "docs/REPLICATION.md", "Einstellungen und Grenzen", "The volume has not been sent to the other NAS for more than two of its intervals."},

	"docker_not_running":   {notify.Error, "logs_search", "", "", "Docker is switched on, but its engine does not answer; no app runs or can be judged."},
	"container_restarting": {notify.Error, "container_logs", "", "", "The container ends and is started again over and over."},
	"container_unhealthy":  {notify.Warning, "container_logs", "", "", "The container runs, but its own health check fails."},
	"container_failed":     {notify.Warning, "container_logs", "", "", "The container ended with an error and does not run."},
	"app_setup_failed":     {notify.Error, "docker_list", "docs/APP-AUTO-UPDATE.md", "", "The last installation, change or update of the app failed."},

	"vm_io_error":           {notify.Error, "vm_list", docWorkflows, "", "The VM was paused after a read or write error of one of its disks on the NAS."},
	"vm_backup_held":        {notify.Error, "vm_list", "docs/VM-SNAPSHOTS.md", "Unterbrechung und Voraussetzungen", "The VM does not start until its disks are repaired after an interrupted backup."},
	"vm_old_disks":          {notify.Warning, "vm_list", docBtrfs, docBtrfsCheck, "The VM's disks may be out of date; TitanOS does not start it by itself."},
	"vm_volume_unavailable": {notify.Warning, "vm_list", "", "", "A volume the VM needs is not mounted."},
	"vm_job_failed":         {notify.Warning, "vm_list", "", "", "The last job with the VM's disks (copy, import or snapshot) failed."},

	"update_failed":          {notify.Error, "update_status", "docs/APP-UPDATES.md", "", "The last installation of a TitanOS update failed."},
	"update_did_not_start":   {notify.Warning, "update_status", "docs/APP-UPDATES.md", "", "This version did not come up on this NAS and TitanOS went back; it is not installed again by itself."},
	"update_restart_pending": {notify.Info, "update_status", "docs/APP-UPDATES.md", "", "An update or a way back is prepared and takes effect with the next restart."},
	"update_unconfirmed":     {notify.Info, "update_status", "docs/APP-UPDATES.md", "", "The running system is on trial and not yet confirmed as good."},
	"update_check_failed":    {notify.Warning, "update_status", "docs/APP-UPDATES.md", "", "TitanOS could not look for updates."},
	"update_no_kernel":       {notify.Info, "update_status", "docs/APP-UPDATES.md", "", "A newer TitanOS exists, but not with the chosen kernel variant; it is not offered until that choice changes."},
	"update_available":       {notify.Info, "update_status", "docs/APP-UPDATES.md", "", "A newer TitanOS is available."},

	"shares_not_loaded":        {notify.Error, "logs_search", "", "", "The shares could not be read from the boot stick; none is offered."},
	"shares_not_applied":       {notify.Error, "logs_search", "", "", "The shares cannot be brought to Samba and NFS; changes to shares or accounts have no effect."},
	"share_volume_unavailable": {notify.Error, "shares_list", "", "", "The volume of the share is not mounted; the share is not offered."},
	"share_guard_locked":       {notify.Error, "shares_list", "docs/SHARE-PROTECTION.md", "Ransomware-Schutz", "The ransomware protection locked the share against writing; an administrator has to look and lift the lock."},
	"share_account_skipped":    {notify.Warning, "logs_search", "", "", "The account could not be set up for the shares and cannot open them."},

	"network_not_applied":  {notify.Error, "network_status", "docs/NETWORKING.md", "Probelauf und lokale Rettung", "The stored network settings could not be put in place."},
	"network_unconfirmed":  {notify.Warning, "network_status", "docs/NETWORKING.md", "Probelauf und lokale Rettung", "A network change is on trial and goes back by itself unless a person confirms it in TitanOS."},
	"firewall_not_applied": {notify.Error, "firewall_status", "docs/FIREWALL.md", "", "The firewall rules could not be loaded completely; the NAS may be less protected than set."},
	"firewall_unconfirmed": {notify.Warning, "firewall_status", "docs/FIREWALL.md", "Auf Probe und Rückfall", "A firewall change is on trial and goes back by itself unless a person confirms it in TitanOS."},

	"ddns_failed":               {notify.Warning, "network_diagnostics", "docs/DDNS.md", "Fehler und Grenzen der Anbieter", "The host names could not be updated; the NAS may not be reachable under them."},
	"ddns_heartbeat_failed":     {notify.Warning, "network_diagnostics", "docs/DDNS.md", "IPv64.net", "The last ping to the health check of IPv64.net failed."},
	"certificate_expired":       {notify.Error, "logs_search", "docs/LETSENCRYPT.md", "Verhalten", "The certificate has run out; browsers and apps refuse the connection."},
	"certificate_expiring":      {notify.Warning, "logs_search", "docs/LETSENCRYPT.md", "Verhalten", "The certificate runs out within two weeks."},
	"certificate_renew_failed":  {notify.Warning, "logs_search", "docs/LETSENCRYPT.md", "Verhalten", "Let's Encrypt did not issue the certificate at the last attempt."},
	"ups_not_connected":         {notify.Warning, "ups_status", "", "", "The UPS does not answer; TitanOS would not notice a power failure."},
	"ups_on_battery":            {notify.Warning, "ups_status", "", "", "The NAS runs on battery."},
	"ups_battery_low":           {notify.Error, "ups_status", "", "", "The battery is almost empty or the NAS is already shutting down."},
	"clock_not_synchronized":    {notify.Warning, "logs_search", "", "", "No time server keeps the clock right; certificates, two-factor codes and schedules can go wrong."},
	"reported_in_notifications": {notify.Warning, "notifications", docNotify, "", "TitanOS reported this in its notifications of the last seven days. It is an event, not a measured state: it may be settled."},
}

// openProblem is one entry of the answer.
type openProblem struct {
	Severity string `json:"severity"`
	Check    string `json:"check"`
	Kind     string `json:"kind"`
	// Object is what it is about: a volume, disk, job, container …
	Object  string     `json:"object,omitempty"`
	Since   *time.Time `json:"since,omitempty"`
	Meaning string     `json:"meaning"`
	Detail  string     `json:"detail,omitempty"`
	Tool    string     `json:"nextTool,omitempty"`
	// Manual are arguments for docs_read.
	Manual *problemManual `json:"manual,omitempty"`
}

type problemManual struct {
	File    string `json:"file"`
	Heading string `json:"heading,omitempty"`
}

type uncheckedItem struct {
	Check  string `json:"check"`
	Object string `json:"object,omitempty"`
	Reason string `json:"reason"`
}

// problemFindings is what one check found. It belongs to the goroutine of
// the check until that hands it over.
type problemFindings struct {
	problems  []openProblem
	unchecked []uncheckedItem
	unused    []uncheckedItem
	clean     func(string) string
}

func (f *problemFindings) problem(check, kind, object string, since *time.Time, detail string) {
	k := problemKinds[kind]
	p := openProblem{Severity: k.severity, Check: check, Kind: kind, Object: f.clean(object), Meaning: k.meaning, Detail: f.clean(detail), Tool: k.tool}
	if since != nil && !since.IsZero() {
		p.Since = since
	}
	if k.file != "" {
		p.Manual = &problemManual{k.file, k.heading}
	}
	f.problems = append(f.problems, p)
}

func (f *problemFindings) unknown(check, object, reason string) {
	f.unchecked = append(f.unchecked, uncheckedItem{check, f.clean(object), f.clean(reason)})
}

func (f *problemFindings) notInUse(check, reason string) {
	f.unused = append(f.unused, uncheckedItem{Check: check, Reason: reason})
}

// problemCheck looks at one source and answers for the named checks.
type problemCheck struct {
	names []string
	// scope a token needs besides system:read, as for the tool that shows
	// the same objects.
	scope string
	look  func(ctx context.Context, f *problemFindings)
}

// problemSlots counts the runs under way per check.
type problemSlots struct {
	mu   sync.Mutex
	busy map[string]int
}

func (s *problemSlots) take(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy == nil {
		s.busy = map[string]int{}
	}
	if s.busy[name] >= problemRuns {
		return false
	}
	s.busy[name]++
	return true
}

func (s *problemSlots) give(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy[name]--
}

type problemReport struct {
	CheckedAt time.Time     `json:"checkedAt"`
	Summary   string        `json:"summary"`
	Problems  []openProblem `json:"problems"`
	// Omitted counts problems beyond problemMax.
	Omitted    int             `json:"omittedProblems,omitempty"`
	OK         []string        `json:"checkedAndOK"`
	NotChecked []uncheckedItem `json:"notChecked"`
	NotInUse   []uncheckedItem `json:"notInUse"`
}

// runProblemChecks runs all checks side by side. One that does not end in
// time is reported as not checked; its late result is dropped.
func runProblemChecks(ctx context.Context, checks []problemCheck, slots *problemSlots, limit time.Duration, clean func(string) string, allowed func(scope string) bool) problemReport {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	failed := func(check problemCheck, reason string) *problemFindings {
		f := &problemFindings{clean: clean}
		for _, name := range check.names {
			f.unknown(name, "", reason)
		}
		return f
	}
	results := make([]chan *problemFindings, len(checks))
	for i, check := range checks {
		// Buffered: a late check hands over to nobody and ends.
		done := make(chan *problemFindings, 1)
		results[i] = done
		if check.scope != "" && !allowed(check.scope) {
			done <- failed(check, "the token lacks the scope "+check.scope)
			continue
		}
		if !slots.take(check.names[0]) {
			done <- failed(check, "earlier runs of this check still hang")
			continue
		}
		go func() {
			defer slots.give(check.names[0])
			defer func() {
				if p := recover(); p != nil {
					slog.Error("system_problems: check failed", "check", check.names[0], "panic", p, "stack", string(debug.Stack()))
					done <- failed(check, "the check failed with an internal error")
				}
			}()
			f := &problemFindings{clean: clean}
			check.look(ctx, f)
			done <- f
		}()
	}
	report := problemReport{CheckedAt: time.Now(), Problems: []openProblem{}, OK: []string{}, NotChecked: []uncheckedItem{}, NotInUse: []uncheckedItem{}}
	for i, check := range checks {
		var f *problemFindings
		select {
		case f = <-results[i]:
		case <-ctx.Done():
			select {
			case f = <-results[i]:
			default:
				f = failed(check, "no answer in time")
			}
		}
		report.Problems = append(report.Problems, f.problems...)
		report.NotChecked = append(report.NotChecked, f.unchecked...)
		report.NotInUse = append(report.NotInUse, f.unused...)
		for _, name := range check.names {
			named := func(item uncheckedItem) bool { return item.Check == name }
			if !slices.ContainsFunc(f.problems, func(p openProblem) bool { return p.Check == name }) &&
				!slices.ContainsFunc(f.unchecked, named) && !slices.ContainsFunc(f.unused, named) {
				report.OK = append(report.OK, name)
			}
		}
	}
	rank := map[string]int{notify.Error: 0, notify.Warning: 1, notify.Info: 2}
	slices.SortStableFunc(report.Problems, func(a, b openProblem) int { return rank[a.Severity] - rank[b.Severity] })
	count := map[string]int{}
	for _, p := range report.Problems {
		count[p.Severity]++
	}
	report.Summary = fmt.Sprintf("%d errors, %d warnings, %d notes; %d checks in order, %d things could not be checked.",
		count[notify.Error], count[notify.Warning], count[notify.Info], len(report.OK), len(report.NotChecked))
	if len(report.Problems) > problemMax {
		report.Omitted = len(report.Problems) - problemMax
		report.Problems = report.Problems[:problemMax]
	}
	return report
}

func (s *Server) toolProblems(user auth.User) func(context.Context, json.RawMessage) (any, error) {
	return noArgs(func(ctx context.Context) (any, error) {
		allowed := func(scope string) bool {
			call, _ := ctx.Value(mcpCallKey{}).(*mcpCall)
			return call == nil || slices.Contains(call.scopes, scope)
		}
		return runProblemChecks(ctx, s.problemChecks(user, allowed), &s.problemSlots, problemTimeout, problemText(s.redactor().Text), allowed), nil
	})
}

var (
	problemURL = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*)://[^\s"'<>]+`)
	// The redactor knows long names of secrets; providers also use these.
	problemPair = regexp.MustCompile(`(?i)\b(key|pass|pwd|pw|sig|signature|code|hash)=[^\s&;,"']+`)
)

// problemText makes text from elsewhere (names, messages of programs and
// servers) short and free of secrets: only the host of an address stays.
func problemText(redact func(string) string) func(string) string {
	return func(text string) string {
		text = problemURL.ReplaceAllStringFunc(text, func(found string) string {
			address, err := url.Parse(found)
			if err != nil || address.Host == "" {
				return "<address removed>"
			}
			return address.Scheme + "://" + address.Host
		})
		text = redact(problemPair.ReplaceAllString(text, "$1=<removed>"))
		text = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
		if runes := []rune(text); len(runes) > 240 {
			text = string(runes[:240]) + " …"
		}
		return text
	}
}

const (
	reasonUnavailable = "not available on this system (development mode or not set up)"
	reasonNotLoaded   = "the settings could not be read from the boot stick"
	reasonStarting    = "the NAS has just started"
)

// problemChecks are the checks with the managers of this server. Fetching
// and judging are apart, so that the judges can be tested with plain data.
func (s *Server) problemChecks(user auth.User, allowed func(scope string) bool) []problemCheck {
	env := s.toolEnv()
	on := env.servicesOn
	uptime := func() time.Duration { return time.Duration(env.monitor.Info().UptimeSeconds) * time.Second }
	return []problemCheck{
		{names: []string{"volumes", "disks"}, look: func(ctx context.Context, f *problemFindings) {
			status, err := volumeStatus(ctx, env.storage)
			if err != nil {
				f.unknown("volumes", "", err.Error())
				f.unknown("disks", "", err.Error())
				return
			}
			judgeVolumes(f, status.Volumes, uptime() < startingUp)
			judgeDisks(f, status.Disks)
		}},
		{names: []string{"volume_checks", "maintenance"}, look: func(ctx context.Context, f *problemFindings) {
			m := env.maintenance
			if m == nil || m.Disabled || !m.Loaded() {
				for _, name := range []string{"volume_checks", "maintenance"} {
					f.unknown(name, "", missing(m != nil && !m.Disabled))
				}
				return
			}
			plan := m.Status()
			judgeMaintenance(f, plan)
			status, err := volumeStatus(ctx, env.storage)
			if err != nil {
				f.unknown("volume_checks", "", err.Error())
				return
			}
			judgeVolumeChecks(f, status.Volumes, plan, func(v maintenance.View) bool { return m.Overdue(v, time.Now()) })
		}},
		{names: []string{"boot_stick"}, look: func(ctx context.Context, f *problemFindings) {
			if env.stickFailing == nil {
				f.unknown("boot_stick", "", reasonUnavailable)
				return
			}
			judgeStick(f, env.monitor.Info(), env.stickFailing())
		}},
		{names: []string{"stick_backup"}, look: func(ctx context.Context, f *problemFindings) {
			m := env.configBackup
			if m == nil || m.Disabled {
				f.unknown("stick_backup", "", reasonUnavailable)
				return
			}
			loaded, checked, problem := m.LastResult()
			judgeStickBackup(f, loaded, m.Settings().Enabled, checked, problem)
		}},
		{names: []string{"backups"}, look: func(ctx context.Context, f *problemFindings) {
			if env.backup == nil || env.backup.Disabled || !env.backup.Loaded() {
				f.unknown("backups", "", missing(env.backup != nil && !env.backup.Disabled))
				return
			}
			// CachedViews: List would read state files from the volumes.
			judgeBackups(f, env.backup.CachedViews(), env.backup.Overdue)
		}},
		{names: []string{"replication"}, look: func(ctx context.Context, f *problemFindings) {
			if env.replication == nil || env.replication.Disabled || !env.replication.Loaded() {
				f.unknown("replication", "", missing(env.replication != nil && !env.replication.Disabled))
				return
			}
			judgeReplication(f, env.replication.Jobs(), time.Now())
		}},
		{names: []string{"docker", "containers", "apps"}, scope: "docker:read", look: func(ctx context.Context, f *problemFindings) {
			names := []string{"docker", "containers", "apps"}
			if !on()["docker"] {
				for _, name := range names {
					f.notInUse(name, "Docker is switched off")
				}
				return
			}
			if env.docker == nil || env.docker.Disabled || !env.docker.Loaded() {
				for _, name := range names {
					f.unknown(name, "", missing(env.docker != nil && !env.docker.Disabled))
				}
				return
			}
			judgeDocker(f, env.docker.Status(ctx), uptime() < startingUp, time.Now())
		}},
		{names: []string{"vms"}, scope: "vms:read", look: func(ctx context.Context, f *problemFindings) {
			if !on()["vms"] {
				f.notInUse("vms", "virtual machines are switched off")
				return
			}
			if env.vms == nil || env.vms.Disabled || !env.vms.Loaded() {
				f.unknown("vms", "", missing(env.vms != nil && !env.vms.Disabled))
				return
			}
			judgeVMs(f, env.vms.List(env.storage.Mounted()))
		}},
		{names: []string{"update"}, look: func(ctx context.Context, f *problemFindings) {
			if env.update == nil || env.update.Disabled {
				f.unknown("update", "", reasonUnavailable)
				return
			}
			judgeUpdate(f, env.update.Status())
		}},
		{names: []string{"shares"}, scope: "files:read", look: func(ctx context.Context, f *problemFindings) {
			if env.shares == nil || env.shares.Disabled {
				f.unknown("shares", "", reasonUnavailable)
				return
			}
			loaded, problem, since := env.shares.ApplyState()
			judgeShares(f, shareState{loaded, problem, since, env.shares.List(), env.storage.Mounted(), env.shares.SkippedAccounts()}, uptime() < startingUp)
		}},
		{names: []string{"network"}, look: func(ctx context.Context, f *problemFindings) {
			if env.network == nil || env.network.Disabled || !env.network.Loaded() {
				f.unknown("network", "", missing(env.network != nil && !env.network.Disabled))
				return
			}
			judgeNetwork(f, env.network.Status(ctx))
		}},
		{names: []string{"firewall"}, look: func(ctx context.Context, f *problemFindings) {
			if env.firewall == nil || env.firewall.Disabled || !env.firewall.Loaded() {
				f.unknown("firewall", "", missing(env.firewall != nil && !env.firewall.Disabled))
				return
			}
			judgeFirewall(f, env.firewall.Status(""))
		}},
		{names: []string{"dynamic_dns"}, look: func(ctx context.Context, f *problemFindings) {
			if env.ddns == nil || env.ddns.Disabled || !env.ddns.Loaded() {
				f.unknown("dynamic_dns", "", missing(env.ddns != nil && !env.ddns.Disabled))
				return
			}
			judgeDDNS(f, env.ddns.Status())
		}},
		{names: []string{"certificates"}, look: func(ctx context.Context, f *problemFindings) {
			if env.certificate == nil {
				f.unknown("certificates", "", reasonUnavailable)
				return
			}
			var own *tlscert.Info
			if info, ok := env.certificate.Custom(); ok {
				own = &info
			}
			var acme *letsencrypt.Status
			if m := env.letsEncrypt; m == nil || m.Disabled || !m.Loaded() {
				f.unknown("certificates", "Let's Encrypt", missing(m != nil && !m.Disabled))
			} else {
				status := m.Status()
				acme = &status
			}
			judgeCertificates(f, own, acme, time.Now())
		}},
		{names: []string{"ups"}, look: func(ctx context.Context, f *problemFindings) {
			if env.ups == nil || env.ups.Disabled || !env.ups.Loaded() {
				f.unknown("ups", "", missing(env.ups != nil && !env.ups.Disabled))
				return
			}
			settings, _ := env.ups.Settings()
			judgeUPS(f, settings.Mode, env.ups.Status())
		}},
		{names: []string{"clock"}, look: func(ctx context.Context, f *problemFindings) {
			synchronized, err := system.ClockSynchronized()
			judgeClock(f, synchronized, err, uptime() < startingUp)
		}},
		{names: []string{"notifications"}, look: func(ctx context.Context, f *problemFindings) {
			if env.notify == nil || !env.notify.Loaded() {
				f.unknown("notifications", "", missing(env.notify != nil))
				return
			}
			messages, complete := env.notify.CachedMessagesFor(user.Name)
			if !complete {
				f.unknown("notifications", "", "the notifications of before the last start are not loaded")
			}
			judgeMessages(f, messages, allowed, time.Now())
		}},
	}
}

// missing is why a manager cannot be asked: there is one, but its settings
// were not read, or there is none.
func missing(present bool) string {
	if present {
		return reasonNotLoaded
	}
	return reasonUnavailable
}

// volumeStatus is the state of the storage, or why it says nothing.
func volumeStatus(ctx context.Context, m *storage.Manager) (storage.Status, error) {
	if m == nil {
		return storage.Status{}, errors.New(reasonUnavailable)
	}
	if !m.Loaded() {
		return storage.Status{}, errors.New(reasonNotLoaded)
	}
	return m.Status(ctx)
}

func syncDetail(sync *storage.Sync) string {
	if sync == nil {
		return ""
	}
	return fmt.Sprintf("%.0f%% done", sync.Percent)
}

func judgeVolumes(f *problemFindings, volumes []storage.Volume, starting bool) {
	if len(volumes) == 0 {
		f.notInUse("volumes", "no volume is set up")
	}
	for _, v := range volumes {
		problem := func(kind string, since *time.Time, detail string) { f.problem("volumes", kind, v.Name, since, detail) }
		if v.Encryption != nil && v.Encryption.Locked {
			problem("volume_locked", nil, "")
			continue
		}
		down := v.State == storage.VolumeMissing || v.State == storage.VolumeFailed
		if starting && (down || !v.Mounted) {
			f.unknown("volumes", v.Name, reasonStarting)
			continue
		}
		switch v.State {
		case storage.VolumeMissing:
			problem("volume_missing", nil, "")
		case storage.VolumeFailed:
			problem("volume_failed", nil, "")
		case storage.VolumeDegraded:
			switch {
			case v.Unmirrored:
				problem("volume_unmirrored", nil, "")
			case !v.Outdated:
				problem("volume_degraded", nil, fmt.Sprintf("%d of %d disks found", len(v.Members), v.RaidDisks))
			}
		case storage.VolumeRebuilding:
			problem("volume_rebuilding", nil, syncDetail(v.Sync))
		case storage.VolumeSyncing:
			problem("volume_syncing", nil, syncDetail(v.Sync))
		case storage.VolumeReshaping:
			problem("volume_changing", nil, syncDetail(v.Sync))
		case storage.VolumeOK, storage.VolumeChecking:
		default:
			f.unknown("volumes", v.Name, "unknown state "+v.State)
		}
		if !v.Mounted && !down {
			problem("volume_not_mounted", nil, "")
		}
		if v.Outdated {
			problem("volume_outdated", nil, "")
		}
		for _, disk := range v.Returned {
			if disk.Checked == nil {
				problem("volume_old_copies", &disk.Found, "disk "+disk.Model)
			}
		}
		if r := v.Rebuild; r != nil && r.State == storage.RebuildAsked {
			problem("volume_rebuild_order", &r.Asked, "disk "+r.Model)
		}
		if v.Cache != nil && v.Cache.Missing {
			problem("volume_cache_missing", nil, "")
		}
		if v.Mismatches > 0 {
			problem("volume_mismatches", nil, strconv.FormatUint(v.Mismatches, 10)+" found")
		}
		if v.Mounted && v.SizeBytes > 0 {
			if percent := v.UsedBytes * 100 / v.SizeBytes; percent >= notify.FullPercent {
				problem("volume_full", nil, fmt.Sprintf("%d%% used", percent))
			}
		}
	}
}

func judgeDisks(f *problemFindings, disks []storage.Disk) {
	looked := 0
	for _, d := range disks {
		// The stick has its own check; a disk given to a VM is the VM's.
		if d.Role == storage.RoleStick || d.UnavailableReason == "vm" {
			continue
		}
		looked++
		name := strings.TrimSpace(d.Name + " " + d.Model)
		if d.MemberState == storage.MemberFaulty {
			f.problem("disks", "disk_faulty", name, nil, "volume "+d.Volume)
		}
		if d.Smart == nil {
			f.unknown("disks", name, "no SMART data: not supported, not read yet or asleep since the start")
			continue
		}
		if !d.Smart.Healthy {
			f.problem("disks", "disk_failing", name, nil, "")
		}
		var wear []string
		for _, code := range d.SmartWarnings {
			if slices.Contains(storage.WearWarnings, code) {
				wear = append(wear, code)
			}
		}
		if len(wear) > 0 {
			f.problem("disks", "disk_wear", name, nil, strings.Join(wear, ", "))
		}
		if d.Smart.TemperatureC >= notify.HotCelsius {
			f.problem("disks", "disk_hot", name, nil, fmt.Sprintf("%d °C at the last look", d.Smart.TemperatureC))
		}
	}
	if looked == 0 {
		f.unknown("disks", "", "no disk was found")
	}
}

// judgeVolumeChecks looks at the RAID check or scrub of each volume, as the
// hint on the storage page does (checks-hint.ts).
func judgeVolumeChecks(f *problemFindings, volumes []storage.Volume, plan maintenance.Status, overdue func(maintenance.View) bool) {
	applies := 0
	for _, v := range volumes {
		// RAID 0 of mdadm has nothing to compare; a missing volume is told
		// by its own check.
		if v.State == storage.VolumeMissing || v.Level == "raid0" && v.Filesystem != "btrfs" {
			continue
		}
		applies++
		i := slices.IndexFunc(plan.Jobs, func(j maintenance.View) bool {
			return j.Job.Kind == "raid-check" && j.Job.Target == v.Name && j.Job.Enabled
		})
		switch {
		case !plan.Settings.Enabled || i < 0:
			f.unknown("volume_checks", v.Name, "no regular check is planned (Tools › Maintenance), so TitanOS does not know when the volume was last checked")
		case !plan.Available:
			f.unknown("volume_checks", v.Name, "the volume with the results of the maintenance is not available")
		case plan.Jobs[i].State.Blocked || plan.Jobs[i].State.Error != "":
			f.problem("volume_checks", "volume_check_failed", v.Name, plan.Jobs[i].State.LastAttempt, plan.Jobs[i].State.Error)
		case overdue(plan.Jobs[i]):
			f.problem("volume_checks", "volume_check_overdue", v.Name, plan.Jobs[i].State.LastOK, "since is the last check that worked")
		case plan.Jobs[i].State.LastOK == nil:
			f.unknown("volume_checks", v.Name, "the planned check has not run yet")
		}
	}
	if applies == 0 {
		f.notInUse("volume_checks", "no volume that can be checked")
	}
}

func judgeMaintenance(f *problemFindings, plan maintenance.Status) {
	jobs := slices.DeleteFunc(slices.Clone(plan.Jobs), func(j maintenance.View) bool { return !j.Job.Enabled || j.Job.Kind == "raid-check" })
	switch {
	case !plan.Settings.Enabled || len(jobs) == 0:
		f.notInUse("maintenance", "no maintenance job besides volume checks is switched on")
		return
	case plan.Error != "" || !plan.Available:
		f.unknown("maintenance", "", strings.TrimSpace("the volume with the results is not available "+plan.Error))
		return
	}
	for _, j := range jobs {
		switch {
		case j.State.Blocked || j.State.Error != "":
			f.problem("maintenance", "maintenance_failed", j.Job.Name, j.State.LastAttempt, j.State.Error)
		case j.State.LastOK == nil:
			f.unknown("maintenance", j.Job.Name, "the job has not run yet")
		}
	}
}

func judgeStick(f *problemFindings, info system.Info, failing time.Time) {
	if info.Image == nil {
		f.unknown("boot_stick", "", "TitanOS does not run from a boot stick here")
		return
	}
	if !info.Stick.Present {
		f.problem("boot_stick", "stick_missing", "", nil, "")
	}
	if !failing.IsZero() {
		f.problem("boot_stick", "stick_errors", "", &failing, "")
	}
}

func judgeStickBackup(f *problemFindings, loaded, enabled bool, checked time.Time, problem string) {
	switch {
	case !loaded:
		f.unknown("stick_backup", "", reasonNotLoaded)
	case !enabled:
		f.notInUse("stick_backup", "the backup of the boot stick is switched off")
	case problem != "":
		f.problem("stick_backup", "stick_backup_failed", "", nil, problem)
	case checked.IsZero():
		f.unknown("stick_backup", "", "no look at the configuration since the start yet")
	}
}

func judgeBackups(f *problemFindings, views []backup.View, overdue func(backup.View) bool) {
	enabled := 0
	for _, v := range views {
		if !v.Job.Enabled {
			continue
		}
		enabled++
		name, state := v.Job.ID, v.State
		if !v.StateKnown {
			f.unknown("backups", name, "what the job remembers is not known: its volume is missing or was not read yet")
			continue
		}
		switch {
		case overdue(v):
			since := state.LastOK
			if since == nil {
				since = state.FailingSince
			}
			f.problem("backups", "backup_overdue", name, since, state.LastError)
		// "cancelled": a person stopped it (backup.errCancelled).
		case state.LastError != "" && state.LastError != "cancelled":
			f.problem("backups", "backup_failed", name, state.FailingSince, state.LastError)
		case state.LastOK == nil:
			f.unknown("backups", name, "the job has not finished a backup yet")
		}
		if state.Warning != "" {
			f.problem("backups", "backup_incomplete", name, state.LastRun, state.Warning)
		}
		if state.CheckError != "" {
			f.problem("backups", "backup_check_failed", name, state.LastCheck, state.CheckError)
		}
		if state.Probe != nil && state.Probe.Error != "" {
			f.problem("backups", "backup_probe_failed", name, &state.Probe.At, state.Probe.Error)
		}
	}
	if enabled == 0 {
		f.problem("backups", "backup_none", "", nil, "")
	}
}

func judgeReplication(f *problemFindings, jobs []replication.JobView, now time.Time) {
	enabled := 0
	for _, j := range jobs {
		if !j.Job.Enabled {
			continue
		}
		enabled++
		switch state := j.State; {
		case state.LastError != "":
			f.problem("replication", "replication_failed", j.Job.Name, state.LastRun, state.LastError)
		case state.LastOK == nil:
			f.unknown("replication", j.Job.Name, "no transfer has finished since titand started; earlier results are not kept")
		case !state.Running && now.Sub(*state.LastOK) > 2*time.Duration(j.Job.EveryHours)*time.Hour:
			f.problem("replication", "replication_overdue", j.Job.Name, state.LastOK, "since is the last transfer that worked")
		}
	}
	if enabled == 0 {
		f.notInUse("replication", "no replication is switched on")
	}
}

var exitedWith = regexp.MustCompile(`^Exited \((\d+)\)`)

func judgeDocker(f *problemFindings, status docker.Status, starting bool, now time.Time) {
	if !status.Settings.Enabled {
		for _, name := range []string{"docker", "containers", "apps"} {
			f.notInUse(name, "Docker is switched off")
		}
		return
	}
	for name, job := range status.Jobs {
		if job.State == "failed" {
			// Not the output of the job: it can hold what the app's
			// settings hold.
			f.problem("apps", "app_setup_failed", name, nil, job.Code)
		}
	}
	if !status.Running {
		f.unknown("containers", "", "the Docker engine does not answer")
		if starting {
			f.unknown("docker", "", reasonStarting)
		} else {
			f.problem("docker", "docker_not_running", "", nil, "volume "+status.Settings.Volume)
		}
		return
	}
	for _, c := range status.Containers {
		var since *time.Time
		if !c.Since.IsZero() {
			since = &c.Since
		}
		exit := 0
		if m := exitedWith.FindStringSubmatch(c.StatusText); m != nil {
			exit, _ = strconv.Atoi(m[1])
		}
		switch {
		case c.State == "restarting" || c.State == "running" && c.RestartCount >= loopRestarts && since != nil && now.Sub(*since) < loopRecent:
			f.problem("containers", "container_restarting", c.Name, since, fmt.Sprintf("restarted %d times", c.RestartCount))
		case strings.Contains(c.StatusText, "(unhealthy)"):
			f.problem("containers", "container_unhealthy", c.Name, nil, "")
		// 130, 137 and 143 are how a stopped container ends.
		case c.State == "dead" || c.State == "exited" && !slices.Contains([]int{0, 130, 137, 143}, exit):
			f.problem("containers", "container_failed", c.Name, since, fmt.Sprintf("exit code %d", exit))
		}
	}
}

func judgeVMs(f *problemFindings, list []vm.Status) {
	if len(list) == 0 {
		f.notInUse("vms", "there is no virtual machine")
	}
	for _, v := range list {
		name := v.Name
		if v.IOError {
			f.problem("vms", "vm_io_error", name, nil, "")
		}
		if v.BackupHeld {
			f.problem("vms", "vm_backup_held", name, nil, "")
		}
		if v.OldDisks {
			f.problem("vms", "vm_old_disks", name, nil, "")
		}
		if !v.Available {
			f.problem("vms", "vm_volume_unavailable", name, nil, "")
		}
		if v.Job != nil && v.Job.State == "failed" {
			f.problem("vms", "vm_job_failed", name, nil, v.Job.Text)
		}
	}
}

func judgeUpdate(f *problemFindings, status update.Status) {
	if status.Progress.Phase == "failed" {
		f.problem("update", "update_failed", "", nil, status.Progress.Error)
	}
	if status.FailedVersion != "" {
		f.problem("update", "update_did_not_start", version.Display(status.FailedVersion), nil, "")
	}
	if p := status.Pending; p != nil {
		f.problem("update", "update_restart_pending", version.Display(p.Version), &p.Since, p.Kind)
	}
	if status.Unconfirmed {
		f.problem("update", "update_unconfirmed", version.Display(status.Version), nil, "")
	}
	switch {
	case status.CheckError != "":
		f.problem("update", "update_check_failed", "", status.LastCheck, status.CheckError)
	case status.LastCheck == nil:
		f.unknown("update", "", "TitanOS has not looked for updates since the start")
	}
	if status.KernelMissing != "" {
		f.problem("update", "update_no_kernel", version.Display(status.KernelMissing), nil, "")
	}
	if status.Available != nil && !status.KernelSwitch {
		f.problem("update", "update_available", version.Display(status.Available.Version), nil, "")
	}
}

type shareState struct {
	loaded  bool
	problem string
	since   time.Time
	shares  []shares.Share
	mounted []string
	skipped []string
}

func judgeShares(f *problemFindings, state shareState, starting bool) {
	if !state.loaded {
		f.problem("shares", "shares_not_loaded", "", nil, "")
		return
	}
	if state.problem != "" {
		f.problem("shares", "shares_not_applied", "", &state.since, state.problem)
	}
	for _, sh := range state.shares {
		if sh.GuardLocked != nil {
			f.problem("shares", "share_guard_locked", sh.Name, &sh.GuardLocked.At, "")
		}
		if !slices.Contains(state.mounted, sh.Volume) {
			if starting {
				f.unknown("shares", sh.Name, reasonStarting)
			} else {
				f.problem("shares", "share_volume_unavailable", sh.Name, nil, "volume "+sh.Volume)
			}
		}
	}
	for _, account := range state.skipped {
		f.problem("shares", "share_account_skipped", account, nil, "")
	}
	if len(state.shares) == 0 && state.problem == "" {
		f.notInUse("shares", "there is no share")
	}
}

func judgeNetwork(f *problemFindings, status network.Status) {
	if status.NotApplied != "" {
		f.problem("network", "network_not_applied", "", nil, status.NotApplied)
	}
	if status.Pending != nil {
		f.problem("network", "network_unconfirmed", "", nil, fmt.Sprintf("%d seconds left", status.PendingSeconds))
	}
}

func judgeFirewall(f *problemFindings, status firewall.Status) {
	for _, problem := range []string{status.Error, status.DockerError} {
		if problem != "" {
			f.problem("firewall", "firewall_not_applied", "", nil, problem)
		}
	}
	if status.Pending != nil {
		f.problem("firewall", "firewall_unconfirmed", "", nil, fmt.Sprintf("%d seconds left", status.PendingSeconds))
	}
	if !status.Config.Enabled && len(f.problems) == 0 {
		f.notInUse("firewall", "the firewall is switched off")
	}
}

func judgeDDNS(f *problemFindings, status ddns.Status) {
	beat := status.Settings.Heartbeat.Enabled
	if !status.Settings.Enabled && !beat {
		f.notInUse("dynamic_dns", "dynamic DNS is switched off")
		return
	}
	if status.Settings.Enabled {
		switch {
		case status.LastError != "":
			f.problem("dynamic_dns", "ddns_failed", strings.Join(status.Settings.Hostnames, ", "), nil, status.LastError)
		case status.LastCheck == nil:
			f.unknown("dynamic_dns", "", "no look at the addresses since the start yet")
		}
	}
	if beat {
		switch {
		case status.Heartbeat.LastError != "":
			f.problem("dynamic_dns", "ddns_heartbeat_failed", "", status.Heartbeat.LastPing, status.Heartbeat.LastError)
		case status.Heartbeat.LastPing == nil && !status.Heartbeat.Paused:
			f.unknown("dynamic_dns", "IPv64.net", "no ping since the start yet")
		}
	}
}

// judgeCertificates looks at the administrator's own certificate and the
// one from Let's Encrypt; TitanOS renews its own by itself.
func judgeCertificates(f *problemFindings, own *tlscert.Info, acme *letsencrypt.Status, now time.Time) {
	expiry := func(name string, info *tlscert.Info) {
		if info == nil {
			return
		}
		detail := "valid until " + info.NotAfter.Format(time.DateOnly)
		switch {
		case !now.Before(info.NotAfter):
			f.problem("certificates", "certificate_expired", name, &info.NotAfter, detail)
		case info.NotAfter.Sub(now) < certificateSoon:
			f.problem("certificates", "certificate_expiring", name, nil, detail)
		}
	}
	expiry("own certificate", own)
	if acme == nil || !acme.Settings.Enabled {
		return
	}
	expiry("Let's Encrypt", acme.Certificate)
	switch {
	case acme.LastError != "":
		f.problem("certificates", "certificate_renew_failed", "Let's Encrypt", acme.LastAttempt, acme.LastError)
	case acme.Certificate == nil:
		f.unknown("certificates", "Let's Encrypt", "no certificate was fetched yet")
	}
}

func judgeUPS(f *problemFindings, mode string, status ups.Status) {
	switch {
	case mode == "off" || mode == "":
		f.notInUse("ups", "no UPS is set up")
	case status.Mode != mode:
		f.unknown("ups", "", "the UPS was not asked yet")
	case !status.Connected:
		f.problem("ups", "ups_not_connected", status.Model, nil, status.Error)
	case status.LowBattery || status.ShuttingDown:
		f.problem("ups", "ups_battery_low", status.Model, status.Since, fmt.Sprintf("charge %d%%", status.Charge))
	case status.OnBattery:
		f.problem("ups", "ups_on_battery", status.Model, status.Since, fmt.Sprintf("charge %d%%", status.Charge))
	}
}

func judgeClock(f *problemFindings, synchronized bool, err error, starting bool) {
	switch {
	case err != nil:
		f.unknown("clock", "", err.Error())
	case !synchronized && starting:
		f.unknown("clock", "", reasonStarting)
	case !synchronized:
		f.problem("clock", "clock_not_synchronized", "", nil, "")
	}
}

// reportedKinds are the notifications about things no check above can see,
// with the scope a token needs for their subject and what settles them.
var reportedKinds = map[string]struct{ scope, settledBy string }{
	"fan_stopped": {}, "temperature_critical": {}, "heat_shutdown": {}, "heat_shutdown_failed": {},
	"memory_corrected": {}, "memory_uncorrected": {}, "unclean_shutdown": {},
	"script_failed": {}, "script_volume_missing": {},
	"volume_replace_failed": {}, "volume_replace_no_space": {}, "volume_disk_remove_failed": {settledBy: "volume_disk_removed"},
	"volume_rebuild_stuck": {}, "volume_rebuild_errors": {}, "volume_target_unclear": {}, "volume_not_rebuilt": {}, "volume_renew_errors": {},
	"snapshot_restore_failed": {}, "firewall_reverted": {},
	"system_data_volume_missing": {settledBy: "system_data_volume_back"},
	"docker_update_failed":       {scope: "docker:read", settledBy: "docker_auto_updated"},
	"docker_update_rolled_back":  {scope: "docker:read", settledBy: "docker_auto_updated"},
}

// judgeMessages takes messages newest first, as the bell shows them.
func judgeMessages(f *problemFindings, messages []notify.Message, allowed func(scope string) bool, now time.Time) {
	seen := map[string]bool{}
	hidden := false
	for _, m := range messages {
		key := m.Kind + "\x00" + m.Subject
		again := seen[key]
		seen[key] = true
		kind, known := reportedKinds[m.Kind]
		if !known || again || kind.settledBy != "" && seen[kind.settledBy+"\x00"+m.Subject] || now.Sub(m.Time) > messageAge {
			continue
		}
		if kind.scope != "" && !allowed(kind.scope) {
			hidden = true
			continue
		}
		f.problem("notifications", "reported_in_notifications", m.Subject, &m.Time, m.Kind+": "+m.Title)
		f.problems[len(f.problems)-1].Severity = m.Severity
	}
	if hidden {
		f.unknown("notifications", "", "some are left out: the token lacks the scope docker:read")
	}
}
