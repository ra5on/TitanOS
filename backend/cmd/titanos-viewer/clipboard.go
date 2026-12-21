package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/viewer/proto"
)

// readClipboard returns the CLIPBOARD selection as text (at most 1 MiB;
// larger contents are ignored).
func readClipboard() (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/xclip", "-selection", "clipboard", "-o", "-t", "UTF8_STRING")
	cmd.Env = baseEnv()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", false
	}
	if err := cmd.Start(); err != nil {
		return "", false
	}
	b, _ := io.ReadAll(io.LimitReader(out, proto.MaxClipboard+1))
	_, _ = io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil || len(b) > proto.MaxClipboard {
		return "", false
	}
	return strings.ToValidUTF8(string(b), "�"), true
}

// writeClipboard owns the CLIPBOARD selection with text. xclip forks
// into the background and serves the selection until another client
// takes it; tini reaps it.
func writeClipboard(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/xclip", "-selection", "clipboard", "-i", "-t", "UTF8_STRING")
	cmd.Env = baseEnv()
	cmd.Stdin = bytes.NewReader([]byte(text))
	return cmd.Run()
}

// 2.02 (owner 10.12.2026: copying and pasting did not work in the remote
// view): the clipboard between the person's device and the browser on the
// NAS.
//
// Paste: the browser sends the person's text ("clipboard") and right
// after it the key Ctrl+V. Keys go straight to X in the reader, the
// clipboard went through the control loop: Ctrl+V could reach Chromium
// before xclip owned the new text, and the app pasted the old one. The reader
// now sets the clipboard itself, before it reads the next message.
//
// Copy: the NAS clipboard was read once a second and only shown in the
// remote view's menu. After a copy key (Ctrl/⌘+C, +X, Ctrl+Insert) the
// agent now looks every 50 ms for up to 1.5 s and always answers, even
// when the text did not change, so the browser can put it on the device's
// clipboard while the key press still counts as a gesture.

// clip guards the last text both sides agree on.
type clip struct {
	mu       sync.Mutex
	last     string
	watching bool
}

// putClipboard sets the NAS clipboard to the person's text and waits
// (at most 500 ms) until X hands it out.
func (c *client) putClipboard(text string) {
	if err := writeClipboard(text); err != nil {
		log.Printf("clipboard: %v", err)
		return
	}
	c.clip.mu.Lock()
	c.clip.last = text
	c.clip.mu.Unlock()
	for deadline := time.Now().Add(500 * time.Millisecond); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if got, ok := readClipboard(); ok && got == text {
			return
		}
	}
}

// sendClipboard sends the NAS clipboard when it changed, or always with
// force. It reports whether it sent. A message that found no room in the
// send queue (tiles fill it on a slow line) is not remembered as sent, so
// the next look sends it again; important waits up to 2 s for room (not
// from the control loop).
func (c *client) sendClipboard(force, important bool) bool {
	text, ok := readClipboard()
	if !ok {
		return false
	}
	c.clip.mu.Lock()
	changed := text != c.clip.last
	c.clip.mu.Unlock()
	if !changed && !force {
		return false
	}
	if !c.sendJSON(proto.Clipboard{T: "clipboard", Text: text}, important) {
		return false
	}
	c.clip.mu.Lock()
	c.clip.last = text
	c.clip.mu.Unlock()
	return true
}

// isCopyKey: a key press that copies or cuts in Chromium.
func isCopyKey(m *proto.ClientMsg) bool {
	if !m.Down || m.Mods.Alt {
		return false
	}
	switch m.Code {
	case "KeyC", "KeyX":
		return m.Mods.Ctrl || m.Mods.Meta
	case "Insert":
		return m.Mods.Ctrl
	}
	return false
}

// watchCopy answers a copy key with the clipboard (see above). After a
// click (answer false) it only looks sooner than the tick, for copy
// buttons of the page, and sends only a change.
func (c *client) watchCopy(answer bool) {
	c.clip.mu.Lock()
	if c.clip.watching {
		c.clip.mu.Unlock()
		return
	}
	c.clip.watching = true
	c.clip.mu.Unlock()
	go func() {
		defer func() {
			c.clip.mu.Lock()
			c.clip.watching = false
			c.clip.mu.Unlock()
		}()
		for deadline := time.Now().Add(1500 * time.Millisecond); time.Now().Before(deadline); {
			select {
			case <-c.ctx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
			if c.sendClipboard(false, true) {
				return
			}
		}
		if answer {
			c.sendClipboard(true, true)
		}
	}()
}
