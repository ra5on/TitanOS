package api

import (
	"net/http"
	"slices"
	"syscall"

	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.88: where Kyce and the Agent keep everything (chats, messenger
// conversations, knowledge, jobs): the folder of the Agent (agent-v2). The
// owner can pin it to a volume, for example the NVMe; the Location moves it
// once, with the writers held, so the data never lie on two volumes.
type kyceStorageVolume struct {
	Name       string `json:"name"`
	Kind       string `json:"kind,omitempty"` // ssd (NVMe and SATA SSD), hdd, usb, mixed
	Filesystem string `json:"filesystem,omitempty"`
	SizeBytes  uint64 `json:"sizeBytes"`
	FreeBytes  uint64 `json:"freeBytes"`
}

type kyceStorageState struct {
	Volumes []kyceStorageVolume `json:"volumes"`
	// Chosen is the pinned volume, "" while it follows the system data volume.
	Chosen string `json:"chosen"`
	// Current is where the data lie now; Default where they go without a choice.
	Current string `json:"current"`
	Default string `json:"default"`
	Moving  bool   `json:"moving"`
}

func (s *Server) kyceStorageState(r *http.Request) kyceStorageState {
	out := kyceStorageState{Volumes: []kyceStorageVolume{}}
	if s.opts.SystemData == nil || s.opts.Storage == nil {
		return out
	}
	out.Chosen, out.Current, out.Moving = s.opts.SystemData.Chosen(pa.Feature)
	out.Default = s.opts.SystemData.Default()
	kinds, fsys := map[string]string{}, map[string]string{}
	if st, err := s.opts.Storage.Status(r.Context()); err == nil {
		disk := map[string]string{}
		for _, d := range st.Disks {
			disk[d.Name] = d.Kind
		}
		for _, v := range st.Volumes {
			fsys[v.Name] = v.Filesystem
			for _, m := range v.Members {
				k := disk[m.Disk]
				if k == "nvme" {
					k = "ssd"
				}
				switch {
				case k == "":
				case kinds[v.Name] == "":
					kinds[v.Name] = k
				case kinds[v.Name] != k:
					kinds[v.Name] = "mixed"
				}
			}
		}
	}
	for _, name := range slices.Sorted(slices.Values(s.opts.Storage.Mounted())) {
		v := kyceStorageVolume{Name: name, Kind: kinds[name], Filesystem: fsys[name]}
		var st syscall.Statfs_t
		if syscall.Statfs(s.opts.Storage.MountPoint(name), &st) == nil {
			v.SizeBytes = st.Blocks * uint64(st.Bsize)
			v.FreeBytes = st.Bavail * uint64(st.Bsize)
		}
		out.Volumes = append(out.Volumes, v)
	}
	return out
}

func (s *Server) handleKyceStorage(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.kyceStorageState(r))
}

func (s *Server) handleKyceStorageSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Volume string `json:"volume"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if s.opts.SystemData == nil || s.opts.Storage == nil {
		writeError(w, http.StatusConflict, "kyce_storage_unavailable", "No volume available")
		return
	}
	if in.Volume != "" && !slices.Contains(s.opts.Storage.Mounted(), in.Volume) {
		writeError(w, http.StatusBadRequest, "kyce_volume_unmounted", "Volume is not mounted")
		return
	}
	if err := s.opts.SystemData.Pin(pa.Feature, in.Volume); err != nil {
		writeError(w, http.StatusConflict, "kyce_storage_unavailable", err.Error())
		return
	}
	// Starts the move at once instead of with the next use.
	s.opts.SystemData.Volume(pa.Feature)
	writeJSON(w, http.StatusOK, s.kyceStorageState(r))
}
