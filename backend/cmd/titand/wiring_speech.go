package main

import (
	"context"
	"log/slog"
	"net"
	"net/url"

	"github.com/ra5on/TitanOS/backend/internal/catalog"
	"github.com/ra5on/TitanOS/backend/internal/speech"
)

// wireSpeech wires speech to text and text to speech (PLAN 92, §138-2,
// docs/SPEECH.md): the speech apps of the catalog chosen on the page, and
// until the move to them faster-whisper and Piper in two containers of
// their own that speech manages through Docker, off by default. The models live on
// a data volume (.titanos/speech); a volume that goes away takes the
// containers with it at the next look. In development mode there is no
// Docker: the settings and the downloads work, nothing is started.
func (w *titand) wireSpeech() error {
	ctx := w.ctx
	w.voices = speech.New(w.store)
	w.voices.Mounted = w.volumes.Mounted
	if !w.opts.dev {
		w.voices.Engine = w.containers
		w.voices.Devices = w.devices.ContainerDevices
		// Since 1.52 the speech apps of the catalog (Whisper (Wyoming),
		// Piper (Wyoming), Phonon) serve the directions chosen on the page.
		w.voices.Apps = w.containers
	}
	// The templates of the official catalog for the move to the apps.
	w.voices.Template = func(id string) (string, error) {
		if w.appCatalog == nil {
			return "", catalog.ErrNotFound
		}
		return w.appCatalog.Compose(catalog.BuiltinID, id)
	}
	// Who may use the Wyoming ports with "only Home Assistant": the
	// addresses of the connections set up under Settings › Home Assistant.
	w.voices.HomeAssistant = func(ctx context.Context) []net.IP {
		var out []net.IP
		for _, m := range w.homes.All() {
			ha, _ := m.Settings()
			u, err := url.Parse(ha.URL)
			if err != nil || u.Hostname() == "" {
				continue
			}
			addrs, err := net.DefaultResolver.LookupIPAddr(ctx, u.Hostname())
			if err != nil {
				continue
			}
			for _, a := range addrs {
				out = append(out, a.IP)
			}
		}
		return out
	}
	if err := w.voices.Load(); err != nil {
		slog.Warn("speech settings not readable from /config; speech stays off until a start reads them", "err", err)
	}
	w.background(func() { w.voices.Run(ctx) })
	w.containers.KeepImages = keptImages(w.recorder, w.voices)
	return nil
}

// imageKeeper is a feature whose pinned images the Docker cleanup leaves
// while it is set up (nvr.Manager, speech.Manager).
type imageKeeper interface{ KeptImages() []string }

// keptImages tells the Docker cleanup which images the NVR and speech keep
// (N-102-29): digest → reason as shown on the page.
func keptImages(recorder, voices imageKeeper, more ...imageKeeper) func() map[string]string {
	return func() map[string]string {
		out := map[string]string{}
		keepers := map[string]imageKeeper{"nvr": recorder, "speech": voices}
		if len(more) > 0 && more[0] != nil {
			keepers["nod"] = more[0] // 1.69 (PLAN §149)
		}
		if len(more) > 1 && more[1] != nil {
			keepers["kyce"] = more[1] // the Kyce instances (docs/KYCE-APP.md)
		}
		for reason, k := range keepers {
			for _, digest := range k.KeptImages() {
				out[digest] = reason
			}
		}
		return out
	}
}
