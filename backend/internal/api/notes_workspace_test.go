package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestNotesWorkspaceShortcuts(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	mark := noteShortcut{Kind: "bookmark", Note: "0000000000000001", Target: "draw:efab"}
	filter := noteShortcut{Kind: "filter", Query: "#garten has:pdf"}
	for _, entry := range []noteShortcut{mark, filter, mark} {
		res, _ := ts.request("PUT", "/api/v1/preferences/notesworkspace", map[string]any{"entry": entry})
		if res.StatusCode != http.StatusOK {
			t.Fatal(res.Status)
		}
	}
	res, body := ts.request("PUT", "/api/v1/preferences/notesworkspace", map[string]any{"entry": mark, "remove": true})
	var w noteWorkspace
	if res.StatusCode != http.StatusOK || json.Unmarshal(body, &w) != nil || len(w.Entries) != 1 || w.Entries[0] != filter {
		t.Fatalf("workspace: %s %s", res.Status, body)
	}
	res, _ = ts.request("PUT", "/api/v1/preferences/notesworkspace", map[string]any{"entry": noteShortcut{Kind: "location", Note: mark.Note, Folder: "invalid"}})
	if res.StatusCode != http.StatusBadRequest {
		t.Fatal(res.Status)
	}
	res, _ = ts.do(ts.newClient(), "PUT", "/api/v1/preferences/notesworkspace", map[string]any{"entry": filter})
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatal(res.Status)
	}
}
