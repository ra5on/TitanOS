package replication

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/run"
)

// Real btrfs send and receive, which the tests above only imitate. Needs
// root and two throwaway Btrfs file systems, so only for a disposable VM:
// TITANOS_TEST_BTRFS names a folder with one mounted on send/tank and one
// on receive/backup.
func TestReplicationOnRealBtrfs(t *testing.T) {
	base := os.Getenv("TITANOS_TEST_BTRFS")
	if base == "" {
		t.Skip("set TITANOS_TEST_BTRFS in a disposable VM")
	}
	p := newPair(t)
	p.sender.mountRoot, p.receiver.MountRoot = filepath.Join(base, "send"), filepath.Join(base, "receive")
	p.sender.runner, p.receiver.runner = run.Exec{}, run.Exec{}
	var sent []string // the arguments of every btrfs send
	p.sender.command = func(ctx context.Context, args ...string) *exec.Cmd {
		sent = append(sent, strings.Join(args, " "))
		return exec.CommandContext(ctx, "btrfs", args...)
	}
	p.receiver.command = NewReceiver().command
	inbox := filepath.Join(base, "receive/backup", receivedDir, "home")
	volume := filepath.Join(base, "send/tank")

	big := make([]byte, 8<<20)
	rand.Read(big)
	os.WriteFile(filepath.Join(volume, "big"), big, 0o600)
	id, err := p.sender.Save("", Request{Name: "offsite", Enabled: true, Volume: "tank", Code: code(p.server.URL+"/home", "home", "secret"), EveryHours: 24, Keep: 2})
	if err != nil {
		t.Fatal(err)
	}
	field := func(path, name string) string {
		t.Helper()
		out, err := exec.Command("btrfs", "subvolume", "show", path).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		match := regexp.MustCompile(`(?m)^\s*` + name + `:\s*(\S+)`).FindSubmatch(out)
		if match == nil {
			t.Fatalf("no %s: %s", name, out)
		}
		return string(match[1])
	}
	var names []string
	for i := range 4 {
		text := strings.Repeat("run ", i+1)
		os.WriteFile(filepath.Join(volume, "small"), []byte(text), 0o600)
		state := p.runOnce(t, id)
		names = append(names, state.Snapshot)
		replica := filepath.Join(inbox, state.Snapshot)
		if got, err := os.ReadFile(filepath.Join(replica, "small")); err != nil || string(got) != text {
			t.Fatalf("run %d: %q %v", i, got, err)
		}
		if got, err := os.ReadFile(filepath.Join(replica, "big")); err != nil || !bytes.Equal(got, big) {
			t.Fatalf("run %d: big file differs: %v", i, err)
		}
		// The published snapshot is read-only and known by the UUID of the
		// sent one: that is what the next difference is applied to.
		local := filepath.Join(volume, localDir, id, state.Snapshot)
		if got, want := field(replica, "Received UUID"), field(local, "UUID"); got != want {
			t.Fatalf("run %d: received UUID %s, want %s", i, got, want)
		}
		if out, _ := exec.Command("btrfs", "property", "get", replica, "ro").Output(); strings.TrimSpace(string(out)) != "ro=true" {
			t.Fatalf("run %d: %s", i, out)
		}
		if left, _ := os.ReadDir(filepath.Join(inbox, ".incoming")); len(left) != 0 {
			t.Fatalf("run %d: left in the inbox: %v", i, left)
		}
		if i > 0 && (!strings.Contains(sent[i], " -p ") || state.Bytes > int64(len(big))/4) {
			t.Fatalf("run %d is no difference: %s, %d bytes", i, sent[i], state.Bytes)
		}
		t.Logf("run %d: %d bytes", i, state.Bytes)
		p.clock = p.clock.Add(25 * time.Hour)
	}
	if got := received(inbox); len(got) != 2 || got[1] != names[3] {
		t.Fatalf("received: %v", got)
	}
	restored, err := p.receiver.Restore(context.Background(), "backup", "home", names[3])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(restored, "small"), []byte("writable"), 0o600); err != nil {
		t.Fatal(err)
	}
}
