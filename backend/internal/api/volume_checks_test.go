package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/maintenance"
	"github.com/ra5on/TitanOS/backend/internal/storage"
)

func TestVolumeCheckJobs(t *testing.T) {
	disks := []storage.Disk{{Name: "sdb", Serial: "S1"}, {Name: "sdc", Serial: "S2"}, {Name: "sdd", Serial: "S3"}}
	all := volumeChecks{Parity: true, SmartShort: true, SmartLong: true, Snapshots: true}
	jobs := volumeCheckJobs(storage.CreateRequest{Name: "tank", Filesystem: "btrfs", Disks: []string{"sdb", "sdc"}}, all, disks)
	kinds := map[string]int{}
	for _, j := range jobs {
		kinds[j.Kind]++
		if !j.Enabled || j.Time == "" || j.Missed != "window" {
			t.Errorf("job %+v", j)
		}
		if j.Kind == "snapshot" && (j.Keep != 14 || !j.AllowPrune || j.Every != "daily") {
			t.Errorf("snapshot %+v", j)
		}
	}
	if kinds["raid-check"] != 1 || kinds["snapshot"] != 1 || kinds["smart-short"] != 2 || kinds["smart-long"] != 2 {
		t.Fatalf("kinds %v", kinds)
	}
	ext4 := volumeCheckJobs(storage.CreateRequest{Name: "data", Filesystem: "ext4", Disks: []string{"sdd"}}, all, disks)
	for _, j := range ext4 {
		if j.Kind == "snapshot" {
			t.Fatal("snapshots on ext4")
		}
	}
	if len(volumeCheckJobs(storage.CreateRequest{Name: "x"}, volumeChecks{}, disks)) != 0 {
		t.Fatal("jobs without checks")
	}
}

// 1.78: creating a volume says which checks were planned (for the step
// that sets their times) or why none could be; a check planned already for
// the same target is not added twice.
func TestAddVolumeChecksReportsJobs(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	m := maintenance.New(ts.store)
	var sent maintenance.Settings
	a := volumeUseArea{
		maintenance: func() *maintenance.Manager { return m },
		internalAs: func(_ context.Context, _ auth.User, method, route string, body any) (int, string) {
			sent = body.(maintenance.Settings)
			for i := range sent.Jobs {
				if sent.Jobs[i].ID == "" {
					sent.Jobs[i].ID = "new-" + sent.Jobs[i].Kind
				}
			}
			data, _ := json.Marshal(map[string]any{"settings": sent})
			return http.StatusOK, string(data)
		},
	}
	r := httptest.NewRequest("POST", "/", nil)
	req := storage.CreateRequest{Name: "tank", Filesystem: "btrfs"}
	out := a.addVolumeChecks(t.Context(), r, req, volumeChecks{Parity: true, Snapshots: true})
	if out.Error != "" || len(out.Jobs) != 2 || out.Jobs[0].ID == "" {
		t.Fatalf("planned: %+v", out)
	}
	if !sent.Enabled || sent.Volume != "tank" {
		t.Fatalf("maintenance not switched on: %+v", sent)
	}
	// Planned again (the retry of the step): nothing twice.
	if err := m.Set(sent); err == nil {
		if again := a.addVolumeChecks(t.Context(), r, req, volumeChecks{Parity: true}); len(again.Jobs) != 0 || again.Error != "" {
			t.Fatalf("twice: %+v", again)
		}
	}
	// A refusal comes back with its code.
	a.internalAs = func(context.Context, auth.User, string, string, any) (int, string) {
		return http.StatusBadRequest, `{"error":{"code":"invalid","message":"choose a compatible volume"}}`
	}
	if out := a.addVolumeChecks(t.Context(), r, storage.CreateRequest{Name: "data", Filesystem: "ext4"}, volumeChecks{Parity: true}); out.Error != "invalid" || out.Message == "" {
		t.Fatalf("refused: %+v", out)
	}
}
