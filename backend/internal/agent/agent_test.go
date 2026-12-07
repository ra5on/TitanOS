package agent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func newChat(text string) *Chat {
	return &Chat{ID: NewID(), State: StateIdle, Entries: []Entry{{ID: NewID(), Role: "user", Content: text}}}
}

func TestPolicy(t *testing.T) {
	std := Policy{Preset: PresetStandard}
	if std.Mode("docker_list", "docker", KindRead) != ModeAllow || std.Mode("folder_create", "files", KindCreate) != ModeAllow || std.Mode("vm_action", "vms", KindChange) != ModeAsk {
		t.Fatal("standard preset")
	}
	if (Policy{Preset: PresetRead}).Mode("vm_action", "vms", KindChange) != ModeDeny || (Policy{Preset: PresetAll}).Mode("power_action", "updates", KindChange) != ModeAllow {
		t.Fatal("read/all preset")
	}
	p := Policy{Preset: PresetAll, Areas: map[string]string{"vms": ModeAsk}, Tools: map[string]string{"vm_list": ModeDeny}}
	if p.Mode("vm_action", "vms", KindChange) != ModeAsk || p.Mode("vm_list", "vms", KindRead) != ModeDeny || p.Mode("memory_save", AreaAgent, KindAgent) != ModeAllow {
		t.Fatal("overrides")
	}
	p.Folders = []FolderRule{{Root: "share/Documents", Path: "Privat", Mode: ModeDeny}, {Root: "volume/Data", Path: "appdata", Mode: ModeAsk}}
	if p.FolderMode("share/Documents", "Privat/steuer.pdf") != ModeDeny || p.FolderMode("share/Documents", "Privatsache") != "" || p.FolderMode("share/Documents", "") != "" {
		t.Fatal("folder rule")
	}
	if !p.FolderHidden("share/Documents", "/Privat") || p.FolderMode("volume/Data", "appdata/x") != ModeAsk {
		t.Fatal("folder rule 2")
	}
	if (Policy{Preset: "x"}).Check() == nil || (Policy{Areas: map[string]string{"a": "maybe"}}).Check() == nil {
		t.Fatal("check")
	}
}

func TestStore(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Open: func() (*os.Root, error) { return os.OpenRoot(dir) }}
	chat := newChat("Hallo")
	chat.Title = "Hallo"
	chat.Entries = append(chat.Entries, Entry{Role: "assistant", Content: "**Hi** du"})
	if err := s.SaveChat("alex", chat); err != nil {
		t.Fatal(err)
	}
	got, err := s.Chat("alex", chat.ID)
	if err != nil || len(got.Entries) != 2 {
		t.Fatalf("read %+v %v", got, err)
	}
	list, _ := s.Chats("alex")
	if len(list) != 1 || list[0].Preview != "Hi du" {
		t.Fatalf("list %+v", list)
	}
	if _, err := s.Chat("maria", chat.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("other account reads chat")
	}
	if _, err := s.Chat("../x", chat.ID); err == nil {
		t.Fatal("bad account")
	}
	if _, err := s.Chat("alex", "../../etc"); !errors.Is(err, ErrNotFound) {
		t.Fatal("bad id")
	}
	if st, _ := os.Stat(dir + "/alex"); st.Mode().Perm() != 0700 {
		t.Fatalf("mode %v", st.Mode())
	}
	if err := s.DeleteChat("alex", chat.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.Chats("alex"); len(list) != 0 {
		t.Fatal("not deleted")
	}
	if got := s.Accounts(); len(got) != 1 || got[0] != "alex" {
		t.Fatalf("accounts %v", got)
	}
	if err := (&Store{}).Available(); !errors.Is(err, ErrNoVolume) {
		t.Fatal("no volume")
	}
}

func TestSchedulesStayInRAM(t *testing.T) {
	dir := t.TempDir()
	opens := 0
	s := &Store{Open: func() (*os.Root, error) { opens++; return os.OpenRoot(dir) }}
	if err := s.SaveSchedules("alex", []Schedule{{ID: "a", Name: "Check", Every: "daily", At: "08:00", Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	if got := s.ScheduleAccounts(); len(got) != 1 || got[0] != "alex" {
		t.Fatalf("accounts %v", got)
	}
	before := opens
	for range 5 {
		if list, _ := s.Schedules("alex"); len(list) != 1 {
			t.Fatal("schedule lost")
		}
		s.ScheduleAccounts()
	}
	if opens != before {
		t.Fatalf("the volume was read %d more times", opens-before)
	}
}

// PLAN 72: trimming drops the oldest chats, never pinned or archived ones.
func TestTrimKeepsPinnedAndArchived(t *testing.T) {
	now := time.Now()
	var index []ChatInfo
	for i := 0; i < MaxChats+3; i++ {
		index = append(index, ChatInfo{ID: fmt.Sprint(i), Updated: now.Add(-time.Duration(i) * time.Minute)})
	}
	index[MaxChats+1].Pinned = true
	index[MaxChats+2].Archived = true
	s := &Store{}
	removed := s.trimLocked(&index)
	if len(removed) != 1 || removed[0] != fmt.Sprint(MaxChats) {
		t.Fatalf("removed %v", removed)
	}
}

// PLAN 76 (F-11-5): a stream that stops without its closing line is a cut
// connection, not a complete answer.
func TestChatRefusesAStreamWithoutItsEnd(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		ok   bool
	}{
		{"complete", `{"message":{"content":"Hallo"}}` + "\n" + `{"message":{"content":""},"done":true}` + "\n", true},
		{"cut off", `{"message":{"content":"Hal"}}` + "\n", false},
		{"empty", "", false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(tc.body))
		}))
		o, err := NewOllama(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		msg, _, err := o.Chat(context.Background(), ChatRequest{Model: "m"}, nil)
		srv.Close()
		if tc.ok && (err != nil || msg.Content != "Hallo") {
			t.Errorf("%s: %q, %v", tc.name, msg.Content, err)
		}
		if !tc.ok && !errors.Is(err, ErrUnreachable) {
			t.Errorf("%s: want ErrUnreachable, got %q, %v", tc.name, msg.Content, err)
		}
	}
}
