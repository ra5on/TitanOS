package retire

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ra5on/TitanOS/backend/internal/config"
)

// agentDirs are the private folders of the personal Agent (1.13 to 1.91)
// below .titanos on a data volume: chats with their steps, memory,
// approvals, schedules and the sealed archive of the Kyce mirror. The
// share KI-Agent (chats as Markdown, documents, notes) is a share of the
// person's and stays; so does .titanos/agent-old, which can hold copies of
// that share from a move of the Agent's volume.
var agentDirs = []string{"agent", "agent-v2"}

// agentFiles are the Agent's files on the stick that nothing reads any more.
// Its settings (system/agent.json), the web search and the speed test
// server stay: Kyce's tools still use them.
var agentFiles = []string{
	"system/agent-buddy.json",
	"system/agent-photos.key",
	"system/agent-volume.json",
	"system/personal-agent-resource-epoch.json",
}

// agentUserFiles are what the Agent and the Kyce mirror kept per account in
// /config/users/<name>/, by prefix.
var agentUserFiles = []string{"assist-consent.json", "personal-agent-epoch.json", "kyce-archive-"}

// Agent takes away the old Agent's private data on every data volume and
// its files on the stick. mounts gives the mount points of the mounted
// volumes and how many configured volumes are not mounted: while one is
// missing (locked, not yet assembled) the step stays open, so its folder
// is taken away when it comes back.
func Agent(store *config.Store, mounts func() (points []string, missing int)) Step {
	// The stick's part is done once; a retry while a volume is missing only
	// looks at the volumes (no hourly reading of /config).
	stickDone := false
	return Step{Name: "agent", Do: func(ctx context.Context) error {
		points, missing := mounts()
		for _, point := range points {
			if err := ctx.Err(); err != nil {
				return err
			}
			for _, name := range agentDirs {
				dir := filepath.Join(point, ".titanos", name)
				info, err := os.Lstat(dir)
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err != nil {
					return err
				}
				if !info.IsDir() {
					return fmt.Errorf("refusing to remove %s: not a folder", dir)
				}
				if err := os.RemoveAll(dir); err != nil {
					return err
				}
			}
		}
		if !stickDone {
			if err := removeAgentFiles(store); err != nil {
				return err
			}
			stickDone = true
		}
		if missing > 0 {
			return fmt.Errorf("%d volume(s) not mounted yet", missing)
		}
		return nil
	}}
}

func removeAgentFiles(store *config.Store) error {
	for _, name := range agentFiles {
		if err := store.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	users, err := store.List("users")
	if err != nil {
		return err
	}
	for _, user := range users {
		files, err := store.List("users/" + user)
		if err != nil {
			continue // a file, not an account's folder
		}
		for _, f := range files {
			for _, prefix := range agentUserFiles {
				if f == prefix || (strings.HasSuffix(prefix, "-") && strings.HasPrefix(f, prefix)) {
					if err := store.Remove("users/" + user + "/" + f); err != nil && !errors.Is(err, fs.ErrNotExist) {
						return err
					}
				}
			}
		}
	}
	return nil
}
