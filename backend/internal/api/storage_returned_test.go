package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/config"
	"github.com/ra5on/TitanOS/backend/internal/storage"
)

func TestConfirmReturnedDisk(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	found := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	note := []storage.VolumeConfig{{Name: "tank", Level: "raid1", Filesystem: "btrfs", Returned: []storage.ReturnedDisk{{ID: "2", Model: "M", Serial: "S", Found: found, PartUUID: "p"}}}}
	if err := config.Open(ts.store.Dir()).WriteJSON("storage/volumes.json", note); err != nil {
		t.Fatal(err)
	}
	if err := ts.disks.Load(); err != nil {
		t.Fatal(err)
	}
	seen := map[string]any{"disks": []map[string]any{{"id": "2", "found": found}}}
	const path = "/api/v1/storage/volumes/tank/returned"
	guest := ts.signIn("gast", auth.RoleUser)
	if res, _ := ts.do(guest, "POST", path, seen); res.StatusCode != http.StatusForbidden {
		t.Fatal("not an administrator:", res.StatusCode)
	}
	if res, body := ts.request("POST", path, map[string]any{}); res.StatusCode != http.StatusConflict || errorCode(t, body) != "returned_changed" {
		t.Fatal("confirmed unseen:", res.StatusCode, string(body))
	}
	if !ts.disks.MayHoldOldVMs("tank") {
		t.Fatal("the note is gone")
	}
	if res, body := ts.request("POST", path, seen); res.StatusCode != http.StatusNoContent || ts.disks.MayHoldOldVMs("tank") {
		t.Fatal(res.StatusCode, string(body))
	}
	if _, body := ts.request("GET", "/api/v1/storage", nil); strings.Contains(string(body), "partUUID") {
		t.Fatal(string(body))
	}
}

// The answer of the dialog is all that tells of a rebuild that failed at once.
func TestFailedRebuildSaysNoSpace(t *testing.T) {
	w := httptest.NewRecorder()
	err := fmt.Errorf("%w: btrfs replace start: exit status 1", storage.ErrReplaceNoSpace)
	writeCryptError(w, httptest.NewRequest("POST", "/", nil), "add disk", err)
	if w.Code != http.StatusConflict || errorCode(t, w.Body.Bytes()) != "replace_no_space" {
		t.Fatal(w.Code, w.Body.String())
	}
}
