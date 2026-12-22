package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/config"
	"github.com/ra5on/TitanOS/backend/internal/storage"
	"github.com/ra5on/TitanOS/backend/internal/vm"
)

const rebuildPath = "/api/v1/storage/volumes/tank/returned/rebuild"

func rebuildServer(t *testing.T, change func(*storage.VolumeConfig)) (*testServer, map[string]any) {
	t.Helper()
	ts := newTestServer(t)
	ts.setup()
	found := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	v := storage.VolumeConfig{Name: "tank", Level: "raid1", Filesystem: "btrfs", Returned: []storage.ReturnedDisk{{ID: "2", Model: "M", Serial: "S", Found: found, PartUUID: "p"}}}
	change(&v)
	if err := config.Open(ts.store.Dir()).WriteJSON("storage/volumes.json", []storage.VolumeConfig{v}); err != nil {
		t.Fatal(err)
	}
	if err := ts.disks.Load(); err != nil {
		t.Fatal(err)
	}
	return ts, map[string]any{"disk": map[string]any{"id": "2", "found": found}}
}

func TestRebuildReturnedDiskIsRefused(t *testing.T) {
	for code, change := range map[string]func(*storage.VolumeConfig){
		"rebuild_encrypted": func(v *storage.VolumeConfig) { v.Encryption = &storage.EncryptionConfig{} },
		"rebuild_two_disks": func(v *storage.VolumeConfig) { v.Returned = append(v.Returned, v.Returned[0]) },
		"returned_changed":  func(v *storage.VolumeConfig) { v.Returned[0].ID = "1" },
		"rebuild_not_ready": func(*storage.VolumeConfig) {}, // not mounted
		"rebuild_started":   func(v *storage.VolumeConfig) { v.Rebuild = &storage.DiskRebuild{State: storage.RebuildErased} },
	} {
		ts, disk := rebuildServer(t, change)
		if res, body := ts.request("POST", rebuildPath, disk); res.StatusCode != http.StatusConflict || errorCode(t, body) != code {
			t.Error(code, res.StatusCode, string(body))
		}
	}
}

// Only an administrator at the web UI orders it or takes it back.
func TestRebuildNeedsAnAdministratorAtTheBrowser(t *testing.T) {
	ts, disk := rebuildServer(t, func(v *storage.VolumeConfig) {
		v.Rebuild = &storage.DiskRebuild{ID: "2", State: storage.RebuildAsked, PartUUID: "p"}
	})
	guest := ts.signIn("gast", auth.RoleUser)
	for _, method := range []string{"POST", "DELETE"} {
		if res, _ := ts.do(guest, method, rebuildPath, disk); res.StatusCode != http.StatusForbidden {
			t.Fatal(method, res.StatusCode)
		}
	}
	refused := storageArea{webSession: func(w http.ResponseWriter, _ *http.Request) bool {
		w.WriteHeader(http.StatusForbidden)
		return false
	}} // no storage: reaching it would panic
	for _, handle := range []http.HandlerFunc{refused.handleRebuildReturned, refused.handleCancelRebuild} {
		w := httptest.NewRecorder()
		handle(w, httptest.NewRequestWithContext(context.Background(), "POST", rebuildPath, strings.NewReader("{}")))
		if w.Code != http.StatusForbidden {
			t.Fatal(w.Code)
		}
	}
	if !ts.disks.RebuildAsked("tank") {
		t.Fatal("the order is gone")
	}
	if _, body := ts.request("GET", "/api/v1/storage", nil); strings.Contains(string(body), "partUUID") || !strings.Contains(string(body), `"state":"asked"`) {
		t.Fatal(string(body))
	}
	if res, body := ts.request("DELETE", rebuildPath, nil); res.StatusCode != http.StatusNoContent || ts.disks.RebuildAsked("tank") {
		t.Fatal(res.StatusCode, string(body))
	}
	if status, code, _ := vmErrorOf(errors.Join(vm.ErrRebuildPending)); status != http.StatusConflict || code != "vm_rebuild_pending" {
		t.Fatal(status, code)
	}
}

// A VM that is on is only seen once the order keeps others from starting; the
// order is taken back then.
func TestRebuildIsTakenBackForARunningVM(t *testing.T) {
	ts, _ := rebuildServer(t, func(v *storage.VolumeConfig) {
		v.Rebuild = &storage.DiskRebuild{ID: "2", State: storage.RebuildAsked, PartUUID: "p"}
	})
	a := storageArea{storage: ts.disks, runningVMs: func(volume string) []string {
		if !ts.disks.RebuildAsked(volume) {
			t.Error("asked before the order was saved")
		}
		return []string{"win"}
	}}
	w := httptest.NewRecorder()
	if a.vmsOff(w, httptest.NewRequest("POST", rebuildPath, nil), "tank") || w.Code != http.StatusConflict || errorCode(t, w.Body.Bytes()) != "rebuild_vms_running" || ts.disks.RebuildAsked("tank") {
		t.Fatal(w.Code, w.Body.String())
	}
}
