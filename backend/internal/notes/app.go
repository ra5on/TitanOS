package notes

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"sync"

	"github.com/ra5on/TitanOS/backend/internal/config"
	"github.com/ra5on/TitanOS/backend/internal/volumedata"
)

// The switch of the program (PLAN §140: "Installieren schaltet Notizen
// ein, Entfernen schaltet sie aus ohne Datenverlust"). Installing in the
// App-Center records the volume once: the volume of the web apps, else
// Docker's, else the first mounted one (the rule of WordCraft,
// webapps.Manager.Volume). It is never chosen again while it is
// configured: a volume that is not mounted means no notes (503), never
// another volume or the RAM. Removing switches the program off; the
// folder .titanos/notes stays as it is.
//
// /config/system/notes.json {enabled, volume}; both fields optional, an
// older titand does not read the file. Written only on install and
// remove, never by a request that reads.

const appFile = "system/notes.json"

// Feature is the folder below .titanos.
const Feature = "notes"

var (
	// ErrNoVolume: there is no mounted volume to put the notes on.
	ErrNoVolume = errors.New("notes: no mounted volume")
	// ErrVolumeMissing: the recorded volume is configured but not mounted.
	ErrVolumeMissing = errors.New("notes: the volume of the notes is not mounted")
)

type appState struct {
	Enabled bool   `json:"enabled,omitempty"`
	Volume  string `json:"volume,omitempty"`
	// LockSecret (1.62) is mixed into the PIN and password of locked
	// notes (Pepper); written once, on the first lock.
	LockSecret string `json:"lockSecret,omitempty"`
}

// App is the switch and the volume of Notizen.
type App struct {
	Config *config.Store
	// Mounted and Configured list the volumes (RAM only); Choose names the
	// volume for a first install ("" when there is none).
	Mounted    func() []string
	Configured func() []string
	Choose     func() string
	// MountRoot is /mnt; Dev keeps the notes in a temporary folder.
	MountRoot string
	Dev       bool

	mu     sync.Mutex
	state  appState
	loaded bool
	devDir string
}

func (a *App) load() {
	if a.loaded {
		return
	}
	var st appState
	if a.Config != nil {
		if err := a.Config.ReadJSON(appFile, &st); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("Notizen: switch not readable, the program stays off", "err", err)
		}
	}
	a.state, a.loaded = st, true
}

// AppState is what the App-Center shows.
type AppState struct {
	Enabled bool   `json:"enabled"`
	Volume  string `json:"volume,omitempty"`
	// Available: the volume is mounted now (the notes can be read).
	Available bool `json:"available"`
	// Target is where an install would put them now ("" when nowhere).
	Target string `json:"target,omitempty"`
}

// State reads the switch (from RAM after the first time).
func (a *App) State() AppState {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.load()
	out := AppState{Enabled: a.state.Enabled, Volume: a.state.Volume}
	if a.Dev {
		out.Available = out.Enabled
		return out
	}
	mounted := a.mounted()
	out.Available = out.Enabled && slices.Contains(mounted, a.state.Volume)
	out.Target, _ = a.targetLocked(mounted)
	return out
}

// Enabled reports whether the program is installed.
func (a *App) Enabled() bool { return a.State().Enabled }

func (a *App) mounted() []string {
	if a.Mounted == nil {
		return nil
	}
	return a.Mounted()
}

func (a *App) targetLocked(mounted []string) (string, error) {
	if v := a.state.Volume; v != "" {
		if slices.Contains(mounted, v) {
			return v, nil
		}
		if a.Configured != nil && slices.Contains(a.Configured(), v) {
			return "", ErrVolumeMissing
		}
	}
	v := ""
	if a.Choose != nil {
		v = a.Choose()
	}
	if v == "" || !slices.Contains(mounted, v) {
		if len(mounted) == 0 {
			return "", ErrNoVolume
		}
		v = mounted[0]
	}
	return v, nil
}

// Install switches Notizen on and records its volume (once).
func (a *App) Install() (AppState, error) {
	a.mu.Lock()
	a.load()
	next := a.state
	next.Enabled = true
	if !a.Dev {
		v, err := a.targetLocked(a.mounted())
		if err != nil {
			a.mu.Unlock()
			return AppState{}, err
		}
		next.Volume = v
	}
	err := a.saveLocked(next)
	a.mu.Unlock()
	if err != nil {
		return AppState{}, err
	}
	return a.State(), nil
}

// Remove switches Notizen off; nothing on the volume is touched.
func (a *App) Remove() (AppState, error) {
	a.mu.Lock()
	a.load()
	next := a.state
	next.Enabled = false
	err := a.saveLocked(next)
	a.mu.Unlock()
	if err != nil {
		return AppState{}, err
	}
	return a.State(), nil
}

func (a *App) saveLocked(next appState) error {
	if a.Config != nil {
		if err := a.Config.WriteJSON(appFile, next); err != nil {
			return err
		}
	}
	a.state = next
	return nil
}

// Open opens .titanos/notes on the recorded volume (the Store's Open):
// ErrUnavailable while the program is off or the volume is not mounted.
func (a *App) Open() (*os.Root, string, error) {
	a.mu.Lock()
	a.load()
	st := a.state
	if a.Dev {
		defer a.mu.Unlock()
		if !st.Enabled {
			return nil, "", volumedata.ErrUnavailable
		}
		if a.devDir == "" {
			dir, err := os.MkdirTemp("", "titand-notes-")
			if err != nil {
				return nil, "", err
			}
			a.devDir = dir
		}
		root, err := os.OpenRoot(a.devDir)
		return root, "dev", err
	}
	a.mu.Unlock()
	if !st.Enabled || st.Volume == "" {
		return nil, "", volumedata.ErrUnavailable
	}
	root, err := volumedata.Open(a.MountRoot, st.Volume, Feature, a.mounted())
	return root, st.Volume, err
}
