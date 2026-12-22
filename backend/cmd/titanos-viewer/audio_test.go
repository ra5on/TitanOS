package main

import (
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/viewer/proto"
)

func TestSoundForAPageWithoutDecoder(t *testing.T) {
	opus, pcm := strings.Join(audioPipelineArgs(5000, false), " "), strings.Join(audioPipelineArgs(5000, true), " ")
	if !strings.Contains(opus, "opusenc") || strings.Contains(opus, "rtpL16pay") {
		t.Errorf("Opus: %s", opus)
	}
	if strings.Contains(pcm, "opusenc") || !strings.Contains(pcm, "format=S16BE ! rtpL16pay") {
		t.Errorf("plain: %s", pcm)
	}
	if !silent(make([]byte, 3840)) || silent([]byte{0, 0, 0, 1}) {
		t.Error("silence")
	}
}

// Without a video decoder the stream never leaves the tiles, whatever the
// NAS or another page chose.
func TestTilesOnlyIgnoresTheTransport(t *testing.T) {
	c := &client{a: &agent{transport: proto.TransportVideo}}
	if c.transport() != proto.TransportVideo {
		t.Fatal(c.transport())
	}
	c.tilesOnly.Store(true)
	for _, choice := range []string{proto.TransportVideo, proto.TransportAuto} {
		c.a.transport = choice
		if c.transport() != proto.TransportTiles {
			t.Fatalf("%s: %s", choice, c.transport())
		}
		c.switchMode(true, 1) // much moves: nothing to start here
		if c.video != nil || c.tiles != nil {
			t.Fatalf("%s: switched to video", choice)
		}
	}
}
