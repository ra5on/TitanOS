package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/kyce"
)

func TestPhoneHandoffHTTP(t *testing.T) {
	ts, _ := kyceTestServer(t, &fakeKyceModel{})
	browser := func(command any) kyce.PhoneReply {
		t.Helper()
		status, b := ts.kyceReq("POST", "/api/v1/kyce/phones", command)
		var r kyce.PhoneReply
		if status != 200 || json.Unmarshal(b, &r) != nil {
			t.Fatalf("Browser %+v: %d %s", command, status, b)
		}
		return r
	}
	// Without the password no phone is paired.
	for _, password := range []string{"", "falsches Passwort"} {
		if status, b := ts.kyceReq("POST", "/api/v1/kyce/phones", map[string]string{"op": "pair", "name": "Testhandy", "password": password}); status != 403 {
			t.Fatalf("Kopplung ohne Passwort: %d %s", status, b)
		}
	}
	pair := map[string]string{"op": "pair", "name": "Testhandy", "password": testPassword}
	link := browser(pair)
	parts := strings.Split(link.Code, "/")
	if len(parts) != 3 || parts[1] != link.Device.ID {
		t.Fatal("Kopplungslink ungültig")
	}
	sync := func(command kyce.PhoneCommand, key string, want int) []byte {
		t.Helper()
		data, _ := json.Marshal(command)
		req, _ := http.NewRequest("POST", ts.url+"/api/v1/kyce-phone/sync", bytes.NewReader(data))
		req.Header.Set("X-Kyce-Account", parts[0])
		req.Header.Set("X-Kyce-Device-Key", key)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("Android %s: %d statt %d", command.Op, res.StatusCode, want)
		}
		return out
	}
	id := link.Device.ID
	key := strings.Repeat("12", 32)
	sync(kyce.PhoneCommand{Op: "claim", Device: id, Secret: key}, parts[2], 200)
	cmd := kyce.PhoneCommand{Op: "save", Device: id, Number: "+49305550123", Text: "Erste Fassung"}
	draft := browser(cmd).Device.Drafts[0]
	cmd.ID = draft.ID
	cmd.Revision = 1
	cmd.Text = "Aktuelle Fassung & Milch"
	browser(cmd)
	var reply kyce.PhoneReply
	data := sync(kyce.PhoneCommand{Op: "poll", Device: id}, key, 200)
	if json.Unmarshal(data, &reply) != nil || len(reply.Device.Drafts) != 1 || reply.Device.Drafts[0].Text != cmd.Text || reply.Device.Drafts[0].Opened {
		t.Fatal("Aktueller Entwurf fehlt")
	}
	open := kyce.PhoneCommand{Op: "open", Device: id, ID: draft.ID, Revision: 1}
	sync(open, key, 409)
	open.Revision = 2
	sync(open, key, 200)
	if n := len(sync(kyce.PhoneCommand{Op: "speed", Device: id}, key, 200)); n != 1<<20 {
		t.Fatalf("Testdownload: %d Bytes", n)
	}
	browser(kyce.PhoneCommand{Op: "revoke", Device: id})
	sync(open, key, 403)
	// A password set anew by an administrator unpairs the phones as well.
	link = browser(pair)
	parts = strings.Split(link.Code, "/")
	id = link.Device.ID
	sync(kyce.PhoneCommand{Op: "claim", Device: id, Secret: key}, parts[2], 200)
	ts.server.devicesRevokeAll("alex")
	sync(kyce.PhoneCommand{Op: "poll", Device: id}, key, 403)
	if list := browser(kyce.PhoneCommand{Op: "list"}); len(list.Devices) != 0 {
		t.Fatalf("Noch gekoppelt: %+v", list.Devices)
	}
}
