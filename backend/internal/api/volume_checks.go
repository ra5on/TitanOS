package api

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"

	"github.com/ra5on/TitanOS/backend/internal/appbackup"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/backup"
	"github.com/ra5on/TitanOS/backend/internal/docker"
	"github.com/ra5on/TitanOS/backend/internal/files"
	"github.com/ra5on/TitanOS/backend/internal/lxc"
	"github.com/ra5on/TitanOS/backend/internal/maintenance"
	"github.com/ra5on/TitanOS/backend/internal/media"
	"github.com/ra5on/TitanOS/backend/internal/monitoring"
	"github.com/ra5on/TitanOS/backend/internal/plugins"
	"github.com/ra5on/TitanOS/backend/internal/shares"
	"github.com/ra5on/TitanOS/backend/internal/storage"
	"github.com/ra5on/TitanOS/backend/internal/vm"
)

// volumeChecks are the regular checks offered when a volume is created
// (decided 31.10.2026): all chosen by default, the person decides. They
// become maintenance jobs; maintenance is switched on with them.
type volumeChecks struct {
	// Parity is the monthly RAID check, or the scrub of a Btrfs volume.
	Parity     bool `json:"parity"`
	SmartShort bool `json:"smartShort"`
	SmartLong  bool `json:"smartLong"`
	// Snapshots are daily, 14 kept; Btrfs only.
	Snapshots bool `json:"snapshots"`
}

func (c volumeChecks) any() bool { return c.Parity || c.SmartShort || c.SmartLong || c.Snapshots }

// volumeUseArea is what asks every part of the NAS about a volume:
// removing a volume (who still uses it), the overview of running work, and
// the checks of a new volume; an area with narrow dependencies (PLAN 8a,
// see fansArea). It holds many managers because the question needs them.
// maintenance and applications read the planned maintenance and the
// coordinator of application backups when they are asked (nil: none; tests
// replace both on a running server). internalAs calls a route of the web
// API in the name of an account.
type volumeUseArea struct {
	storage      *storage.Manager
	shares       *shares.Manager
	files        *files.Manager
	docker       *docker.Manager
	vms          *vm.Manager
	lxc          *lxc.Manager
	backup       *backup.Manager
	media        *media.Manager
	monitoring   *monitoring.Manager
	plugins      *plugins.Manager
	maintenance  func() *maintenance.Manager
	applications func() *appbackup.Manager
	internalAs   func(ctx context.Context, user auth.User, method, route string, body any) (int, string)
}

// volumeUseArea is the area of the server.
func (s *Server) volumeUseArea() volumeUseArea {
	return volumeUseArea{storage: s.opts.Storage, shares: s.opts.Shares, files: s.opts.Files, docker: s.opts.Docker, vms: s.opts.VMs,
		lxc: s.opts.LXC, backup: s.opts.Backup, media: s.opts.Media, monitoring: s.opts.Monitoring, plugins: s.opts.Plugins,
		maintenance:  func() *maintenance.Manager { return s.opts.Maintenance },
		applications: func() *appbackup.Manager { return s.opts.ApplicationBackups },
		internalAs:   s.internalAs}
}

// volumeChecksResult is what became of the checks of a volume (1.78,
// owner 03.12.2026: "danach muss ich sie manuell selber anlegen … da wäre
// so ein Durchlaufdialog … sinnvoll"): the jobs that were planned, for the
// step after creating where the person sets their times or drops them, or
// why none could be planned.
type volumeChecksResult struct {
	Jobs    []maintenance.Job `json:"jobs"`
	Error   string            `json:"error,omitempty"`
	Message string            `json:"message,omitempty"`
}

// addVolumeChecks adds the chosen checks of a volume as maintenance jobs,
// through the same route as the maintenance page so that the same rules
// apply. Checks already planned for the same target are not added twice.
// The volume is there either way.
func (a volumeUseArea) addVolumeChecks(ctx context.Context, r *http.Request, req storage.CreateRequest, checks volumeChecks) volumeChecksResult {
	out := volumeChecksResult{Jobs: []maintenance.Job{}}
	if !checks.any() {
		return out
	}
	if a.maintenance() == nil {
		out.Error = "feature_unavailable"
		return out
	}
	settings := a.maintenance().Status().Settings
	if !settings.Enabled && settings.Volume == "" {
		settings.Volume = req.Name
	}
	settings.Enabled = true
	var disks []storage.Disk
	if checks.SmartShort || checks.SmartLong {
		if status, err := a.storage.Status(ctx); err == nil {
			disks = status.Disks
		}
	}
	known := map[string]bool{}
	for _, j := range settings.Jobs {
		known[j.ID] = true
	}
	added := 0
	for _, j := range volumeCheckJobs(req, checks, disks) {
		if slices.ContainsFunc(settings.Jobs, func(o maintenance.Job) bool { return o.Kind == j.Kind && o.Target == j.Target }) {
			continue
		}
		settings.Jobs = append(settings.Jobs, j)
		added++
	}
	if added == 0 {
		return out
	}
	code, answer := a.internalAs(ctx, currentUser(r), http.MethodPut, "/api/v1/maintenance", settings)
	if code != http.StatusOK {
		slog.Warn("checks of the volume not scheduled", "volume", req.Name, "status", code, "answer", answer)
		var e struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		_ = json.Unmarshal([]byte(answer), &e)
		out.Error, out.Message = cmp.Or(e.Error.Code, "maintenance_failed"), e.Error.Message
		return out
	}
	var status struct {
		Settings maintenance.Settings `json:"settings"`
	}
	if json.Unmarshal([]byte(answer), &status) == nil {
		for _, j := range status.Settings.Jobs {
			if !known[j.ID] {
				out.Jobs = append(out.Jobs, j)
			}
		}
	}
	return out
}

// handleVolumeChecks plans the checks of an existing volume again – the
// step after creating, when planning failed the first time.
func (a volumeUseArea) handleVolumeChecks(w http.ResponseWriter, r *http.Request) {
	var checks volumeChecks
	if !readJSON(w, r, &checks) {
		return
	}
	status, err := a.storage.Status(r.Context())
	if err != nil {
		featureError(w, err)
		return
	}
	i := slices.IndexFunc(status.Volumes, func(v storage.Volume) bool { return v.Name == r.PathValue("name") })
	if i < 0 {
		writeError(w, http.StatusNotFound, "volume_not_found", "no such volume")
		return
	}
	v := status.Volumes[i]
	req := storage.CreateRequest{Name: v.Name, Filesystem: v.Filesystem}
	for _, m := range v.Members {
		req.Disks = append(req.Disks, m.Disk)
	}
	writeJSON(w, http.StatusOK, a.addVolumeChecks(context.WithoutCancel(r.Context()), r, req, checks))
}

// volumeCheckJobs are the maintenance jobs for the checks of a new volume.
func volumeCheckJobs(req storage.CreateRequest, checks volumeChecks, disks []storage.Disk) []maintenance.Job {
	jobs := []maintenance.Job{}
	job := func(name, kind, target, every string) maintenance.Job {
		j := maintenance.Job{Name: name, Kind: kind, Target: target, Enabled: true, Every: every, Time: "03:30", Missed: "window", Weekdays: []int{}}
		switch every {
		case "weekly":
			j.Weekdays = []int{0}
		case "monthly":
			j.MonthDay = 1
		}
		return j
	}
	if checks.Parity {
		name := req.Name + ": RAID-Prüfung"
		if req.Filesystem == "btrfs" {
			name = req.Name + ": Scrub"
		}
		jobs = append(jobs, job(name, "raid-check", req.Name, "monthly"))
	}
	if checks.Snapshots && req.Filesystem == "btrfs" {
		j := job(req.Name+": Snapshots", "snapshot", req.Name, "daily")
		j.Keep, j.AllowPrune = 14, true
		jobs = append(jobs, j)
	}
	if checks.SmartShort || checks.SmartLong {
		{
			for _, d := range disks {
				if d.Serial == "" || !slices.Contains(req.Disks, d.Name) {
					continue
				}
				if checks.SmartShort {
					j := job("SMART kurz: "+d.Serial, "smart-short", d.Serial, "weekly")
					j.Weekdays = []int{3}
					jobs = append(jobs, j)
				}
				if checks.SmartLong {
					j := job("SMART lang: "+d.Serial, "smart-long", d.Serial, "monthly")
					j.MonthDay = 15
					jobs = append(jobs, j)
				}
			}
		}
	}
	return jobs
}
