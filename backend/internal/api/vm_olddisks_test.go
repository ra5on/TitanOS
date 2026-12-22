package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/vm"
)

// Only a person at the web UI can have read the warning about VM disks that
// may be out of date.
func TestOldDisksAnswerCountsOnlyFromAPerson(t *testing.T) {
	var req struct {
		oldDisksAnswer
	}
	if err := json.Unmarshal([]byte(`{"acceptOldDisks":true}`), &req); err != nil || !req.AcceptOldDisks {
		t.Fatal(req, err)
	}
	browser := httptest.NewRequest(http.MethodPost, "/api/v1/vms/x/start", nil)
	if !vm.AcceptedOldDisks(req.context(browser)) || vm.AcceptedOldDisks(oldDisksAnswer{}.context(browser)) {
		t.Fatal("a person in the web UI")
	}
	for name, key := range map[string]any{"token": apiTokenIdentity{}, "assistant, Home Assistant": inProcessIdentity{}} {
		r := browser.WithContext(context.WithValue(context.Background(), key, "x"))
		if vm.AcceptedOldDisks(req.context(r)) {
			t.Fatal(name)
		}
	}
	if status, code, _ := vmErrorOf(errors.Join(vm.ErrOldDisks)); status != http.StatusConflict || code != "vm_old_disks" {
		t.Fatal(status, code)
	}
}
