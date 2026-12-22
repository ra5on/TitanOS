// Command testclient drives a running titanos-viewer container for the
// integration test (scripts/build-viewer-image.sh does not run it; see
// viewer/README.md). It prints "PASS name" / "FAIL name: why" lines and
// exits non-zero on any failure.
//
//	testclient -addr <viewer-ip>:7300 -key <key> [-audio]
//	testclient pngpixel <file.png> <x> <y>
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/ra5on/TitanOS/backend/internal/viewer/proto"
)

var failed bool

func pass(name string, format string, a ...any) {
	fmt.Printf("PASS %s: %s\n", name, fmt.Sprintf(format, a...))
}

func fail(name string, format string, a ...any) {
	failed = true
	fmt.Printf("FAIL %s: %s\n", name, fmt.Sprintf(format, a...))
}

type stream struct {
	conn *websocket.Conn
	mu   sync.Mutex
	// counters
	aus, keys, audio int
	pcm              int // uncompressed sound (2.08), 20 ms each
	auBytes          int64
	keyNALOK         bool
	keyNALs          []int
	firstAU          time.Time
	text             chan map[string]any
	closed           chan struct{}
	lastVideoTS      uint64
	cursors          []string
	// tile mode (PLAN 72)
	jpegTiles, pngTiles int // pngTiles: all lossless tiles (PNG and WebP)
	webpTiles           int
	tileBytes           int64
	tileArea            int64
}

func dial(ctx context.Context, addr, key string) (*stream, error) {
	c, _, err := websocket.Dial(ctx, "ws://"+addr+"/stream", &websocket.DialOptions{HTTPHeader: http.Header{"X-Viewer-Key": {key}}})
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(64 << 20)
	s := &stream{conn: c, text: make(chan map[string]any, 1000), closed: make(chan struct{}), keyNALOK: true}
	go s.read()
	return s, nil
}

func nalTypes(b []byte) []int {
	var t []int
	for i := 0; i+3 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			t = append(t, int(b[i+3]&0x1f))
			i += 3
		}
	}
	return t
}

func (s *stream) read() {
	defer close(s.closed)
	for {
		typ, data, err := s.conn.Read(context.Background())
		if err != nil {
			return
		}
		if typ == websocket.MessageText {
			var m map[string]any
			if json.Unmarshal(data, &m) == nil {
				if m["t"] == "cursor" {
					s.mu.Lock()
					s.cursors = append(s.cursors, fmt.Sprint(m["shape"]))
					s.mu.Unlock()
				}
				select {
				case s.text <- m:
				default:
				}
			}
			continue
		}
		s.mu.Lock()
		switch data[0] {
		case proto.TypeVideo:
			s.aus++
			s.auBytes += int64(len(data))
			if s.firstAU.IsZero() {
				s.firstAU = time.Now()
			}
			s.lastVideoTS = binary.BigEndian.Uint64(data[2:10])
			t := nalTypes(data[10:])
			if len(t) == 0 || t[0] != 9 {
				s.keyNALOK = false
			}
			if data[1]&proto.VideoFlagKey != 0 {
				s.keys++
				s.keyNALs = t
				if !slices.Contains(t, 7) || !slices.Contains(t, 8) || !slices.Contains(t, 5) {
					s.keyNALOK = false
				}
			}
		case proto.TypeAudio:
			if len(data) > 9 {
				s.audio++
			}
		case proto.TypePCM:
			if len(data) == 9+960*4 {
				s.pcm++
			}
		case proto.TypeTile:
			if len(data) > proto.TileHeaderSize {
				switch data[1] {
				case proto.TilePNG:
					s.pngTiles++
				case proto.TileWebP:
					s.pngTiles++
					s.webpTiles++
				default:
					s.jpegTiles++
				}
				s.tileBytes += int64(len(data))
				s.tileArea += int64(binary.BigEndian.Uint16(data[6:])) * int64(binary.BigEndian.Uint16(data[8:]))
			}
		}
		s.mu.Unlock()
	}
}

// tiles returns the tile counters (PLAN 72).
func (s *stream) tiles() (jpegs, pngs int, bytes, area int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jpegTiles, s.pngTiles, s.tileBytes, s.tileArea
}

func (s *stream) counts() (aus, keys, audio int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.aus, s.keys, s.audio
}

// waitText waits for a text message of type t (other types are skipped
// but stats are remembered).
func (s *stream) waitText(t string, d time.Duration, match func(map[string]any) bool) map[string]any {
	deadline := time.After(d)
	for {
		select {
		case m := <-s.text:
			if m["t"] == "stats" {
				lastStats = m
			}
			if m["t"] == t && (match == nil || match(m)) {
				return m
			}
		case <-deadline:
			return nil
		case <-s.closed:
			if t == "" {
				return nil
			}
		}
	}
}

var lastStats map[string]any

func (s *stream) send(v any) {
	b, _ := json.Marshal(v)
	_ = s.conn.Write(context.Background(), websocket.MessageText, b)
}

func (s *stream) key(code, key string, down bool, mods proto.Mods) {
	s.send(map[string]any{"t": "key", "code": code, "key": key, "down": down, "mods": mods})
}

func (s *stream) tap(code, key string, mods proto.Mods) {
	s.key(code, key, true, mods)
	time.Sleep(30 * time.Millisecond)
	s.key(code, key, false, mods)
	time.Sleep(30 * time.Millisecond)
}

func (s *stream) combo(mod, modKey, code, key string) {
	m := proto.Mods{Ctrl: mod == "ControlLeft", Alt: mod == "AltLeft"}
	s.key(mod, modKey, true, m)
	time.Sleep(30 * time.Millisecond)
	s.tap(code, key, m)
	s.key(mod, modKey, false, proto.Mods{})
	time.Sleep(50 * time.Millisecond)
}

// shortcut presses e.g. "ctrl+shift+KeyI" or "F12".
func (s *stream) shortcut(c string) {
	parts := strings.Split(c, "+")
	code := parts[len(parts)-1]
	var m proto.Mods
	var mods []string
	for _, p := range parts[:len(parts)-1] {
		switch p {
		case "ctrl":
			m.Ctrl, mods = true, append(mods, "ControlLeft")
		case "shift":
			m.Shift, mods = true, append(mods, "ShiftLeft")
		case "alt":
			m.Alt, mods = true, append(mods, "AltLeft")
		}
	}
	key := code
	if strings.HasPrefix(code, "Key") {
		key = strings.ToLower(code[3:])
		if m.Shift {
			key = code[3:]
		}
	}
	for _, mc := range mods {
		s.key(mc, mc, true, m)
		time.Sleep(20 * time.Millisecond)
	}
	s.tap(code, key, m)
	for _, mc := range mods {
		s.key(mc, mc, false, proto.Mods{})
	}
	time.Sleep(50 * time.Millisecond)
}

func (s *stream) click(x, y int) {
	s.send(map[string]any{"t": "mouse", "x": x, "y": y, "buttons": 0})
	time.Sleep(50 * time.Millisecond)
	s.send(map[string]any{"t": "mouse", "x": x, "y": y, "buttons": 1})
	time.Sleep(50 * time.Millisecond)
	s.send(map[string]any{"t": "mouse", "x": x, "y": y, "buttons": 0})
	time.Sleep(100 * time.Millisecond)
}

func pngPixel(args []string) {
	f, err := os.Open(args[0])
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	img, err := png.Decode(f)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	x, _ := strconv.Atoi(args[1])
	y, _ := strconv.Atoi(args[2])
	r, g, b, _ := img.At(x, y).RGBA()
	fmt.Printf("%d %d %d %dx%d\n", r>>8, g>>8, b>>8, img.Bounds().Dx(), img.Bounds().Dy())
}

func main() {
	if len(os.Args) == 5 && os.Args[1] == "pngpixel" {
		pngPixel(os.Args[2:])
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "policy" { // policy <origin> <file>
		b, err := proto.ChromiumPolicy(os.Args[2])
		if err == nil {
			err = os.WriteFile(os.Args[3], b, 0o444)
		}
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		return
	}
	addr := flag.String("addr", "", "viewer host:port")
	key := flag.String("key", "", "session key")
	wantAudio := flag.Bool("audio", false, "expect audio packets")
	phase := flag.String("phase", "all", "all | stream (video, size, scale) | big (3840x2160 for 10 s) | hold (wait for bye) | tiles | motion (PLAN 72) | plain (2.08: a page without decoders) | scroll (2.02: measure while the page scrolls)")
	scrollSize := flag.String("size", "3440x1440", "phase scroll: screen size in CSS pixels (scale 1)")
	scrollFor := flag.Duration("for", 8*time.Second, "phase scroll: how long the wheel turns")
	wantGPU := flag.String("wantgpu", "cpu", "expected hello.gpu")
	combo := flag.String("combo", "", "phase keys: shortcuts like ctrl+KeyU,F12 (comma separated), each followed by 1.5 s")
	typeText := flag.String("text", "", "phase keys: text typed after the shortcuts")
	clickAt := flag.String("click", "", "phase keys: x,y clicked after the text")
	taps := flag.String("taps", "", "phase keys: keys as code:key pairs like KeyY:z,Semicolon:ö (space separated; a keyboard that is not US), each held 80 ms, sent after the click")
	flag.Parse()
	ctx := context.Background()
	httpc := &http.Client{Timeout: 10 * time.Second}

	// wrong key is rejected
	for _, k := range []string{"wrong-key-0123456789", ""} {
		if resp, err := get(httpc, "http://"+*addr+"/stream", k); err != nil || resp.StatusCode != 403 {
			fail("auth", "key %q not rejected (%v)", k, err)
		} else {
			resp.Body.Close()
		}
	}
	// the key in the URL is not accepted (only the header)
	if resp, err := httpc.Get("http://" + *addr + "/stream?key=" + *key); err != nil || resp.StatusCode != 403 {
		fail("auth", "key in the URL accepted (%v)", err)
	} else {
		resp.Body.Close()
		pass("auth", "wrong, missing and URL key → 403")
	}

	t0 := time.Now()
	s, err := dial(ctx, *addr, *key)
	if err != nil {
		fail("connect", "%v", err)
		os.Exit(1)
	}
	hello := s.waitText("hello", 10*time.Second, nil)
	if hello == nil {
		fail("hello", "no hello")
		os.Exit(1)
	}
	pass("hello", "%v after %v", hello, time.Since(t0).Round(time.Millisecond))
	if hello["gpu"] != *wantGPU {
		fail("gpu", "hello.gpu %v, want %s", hello["gpu"], *wantGPU)
	}
	switch *phase {
	case "tiles":
		tilesPhase(s, hello)
		exit()
	case "motion":
		motionPhase(s, hello)
		exit()
	case "plain":
		plainPhase(s)
		exit()
	case "scroll":
		scrollPhase(s, *scrollSize, *scrollFor)
		exit()
	case "hold":
		if m := s.waitText("bye", 60*time.Second, nil); m != nil && m["reason"] == proto.ByeStopped {
			pass("bye", "%v", m)
		} else {
			fail("bye", "got %v", m)
		}
		exit()
	case "keys":
		for _, c := range strings.Split(*combo, ",") {
			if c != "" {
				s.shortcut(c)
				time.Sleep(1500 * time.Millisecond)
			}
		}
		if *typeText != "" {
			s.send(map[string]any{"t": "text", "text": *typeText})
			time.Sleep(time.Second)
		}
		if *clickAt != "" {
			var x, y int
			if _, err := fmt.Sscanf(*clickAt, "%d,%d", &x, &y); err != nil {
				fmt.Fprintf(os.Stderr, "-click wants x,y: %v\n", err)
				os.Exit(2)
			}
			s.click(x, y)
			time.Sleep(1500 * time.Millisecond)
		}
		for _, pair := range strings.Fields(*taps) {
			code, key, ok := strings.Cut(pair, ":")
			if !ok {
				fmt.Fprintf(os.Stderr, "-taps wants code:key, got %q\n", pair)
				os.Exit(2)
			}
			s.key(code, key, true, proto.Mods{})
			time.Sleep(80 * time.Millisecond)
			s.key(code, key, false, proto.Mods{})
			time.Sleep(200 * time.Millisecond)
		}
		if *taps != "" {
			time.Sleep(time.Second)
		}
		exit()
	case "big":
		s.send(map[string]any{"t": "size", "width": 1920, "height": 1080, "scale": 2})
		if h := s.waitText("hello", 15*time.Second, func(m map[string]any) bool { return m["width"] == 3840.0 }); h != nil {
			pass("big", "%v", h)
		} else {
			fail("big", "no 3840 hello")
		}
		a0, _, _ := s.counts()
		time.Sleep(8 * time.Second)
		a1, _, _ := s.counts()
		pass("big-fps", "%.1f fps at 3840x2160 (cpu)", float64(a1-a0)/8)
		finish(s)
		exit()
	}
	time.Sleep(5 * time.Second)
	aus, keys, _ := s.counts()
	s.mu.Lock()
	first := s.firstAU.Sub(t0)
	nalOK, kn, kb := s.keyNALOK, s.keyNALs, s.auBytes
	s.mu.Unlock()
	if aus >= 30 && keys >= 1 && nalOK {
		pass("video", "%d AUs in 5 s (%.1f fps), %d key frames, key NALs %v, first AU after %v, %d kbit/s",
			aus, float64(aus)/5, keys, kn, first.Round(time.Millisecond), kb*8/5/1000)
	} else {
		fail("video", "%d AUs, %d keys, nal ok %v (%v)", aus, keys, nalOK, kn)
	}

	// resize
	t1 := time.Now()
	s.send(map[string]any{"t": "size", "width": 1000, "height": 600, "scale": 1})
	h2 := s.waitText("hello", 10*time.Second, func(m map[string]any) bool { return m["width"] == 1000.0 && m["height"] == 600.0 })
	if h2 != nil {
		pass("resize", "new hello %v after %v", h2, time.Since(t1).Round(time.Millisecond))
	} else {
		fail("resize", "no hello with 1000x600")
	}
	time.Sleep(1500 * time.Millisecond)
	if *phase == "stream" {
		// HiDPI: a new scale factor restarts the browser
		t2 := time.Now()
		s.send(map[string]any{"t": "size", "width": 640, "height": 400, "scale": 2})
		if h := s.waitText("hello", 15*time.Second, func(m map[string]any) bool { return m["width"] == 1280.0 && m["scale"] == 2.0 }); h != nil {
			pass("scale", "hello %v after %v", h, time.Since(t2).Round(time.Millisecond))
		} else {
			fail("scale", "no hello with 1280x800 scale 2")
		}
		a0, _, _ := s.counts()
		time.Sleep(3 * time.Second)
		if a1, _, _ := s.counts(); a1-a0 >= 30 {
			pass("scale-video", "%d AUs in 3 s", a1-a0)
		} else {
			fail("scale-video", "%d AUs in 3 s", a1-a0)
		}
		finish(s)
		exit()
	}

	// policy: Tab from the autofocused field to the link to the other server, Enter
	s.click(300, 20)
	s.tap("Tab", "Tab", proto.Mods{})
	s.tap("Enter", "Enter", proto.Mods{})
	time.Sleep(2500 * time.Millisecond)
	fmt.Println("MARK policy-clicked")
	s.combo("AltLeft", "Alt", "ArrowLeft", "ArrowLeft") // back
	time.Sleep(2 * time.Second)

	// typing: physical keys, remapped characters, text message
	s.click(300, 20)
	time.Sleep(300 * time.Millisecond)
	s.mu.Lock()
	cursors := slices.Clone(s.cursors)
	s.mu.Unlock()
	// Chromium sets cursors without XFixes names, so only "default"
	// arrives today; reported, not required (the cursor is optional).
	fmt.Printf("INFO cursor: shapes seen %v (text over the input: %v)\n", cursors, slices.Contains(cursors, "text"))
	for _, c := range "abc" {
		s.tap("Key"+strings.ToUpper(string(c)), string(c), proto.Mods{})
	}
	// German layout: KeyY produces "z", Shift+Digit7 produces "/"
	s.tap("KeyY", "z", proto.Mods{})
	s.key("ShiftLeft", "Shift", true, proto.Mods{Shift: true})
	s.tap("Digit7", "/", proto.Mods{Shift: true})
	s.tap("KeyA", "A", proto.Mods{Shift: true})
	s.key("ShiftLeft", "Shift", false, proto.Mods{})
	s.send(map[string]any{"t": "text", "text": "äö€ Z!"})
	time.Sleep(500 * time.Millisecond)
	want := "abcz/Aäö€ Z!"
	// copy via Ctrl+A, Ctrl+C → clipboard message
	s.combo("ControlLeft", "Control", "KeyA", "a")
	s.combo("ControlLeft", "Control", "KeyC", "c")
	if m := s.waitText("clipboard", 4*time.Second, nil); m != nil && m["text"] == want {
		pass("clipboard-out", "%q", m["text"])
	} else {
		fail("clipboard-out", "got %v want %q", m, want)
	}
	s.tap("Enter", "Enter", proto.Mods{})
	time.Sleep(2 * time.Second)
	fmt.Println("MARK typed " + want)

	// clipboard in: no echo back
	s.send(map[string]any{"t": "clipboard", "text": "from-client"})
	if m := s.waitText("clipboard", 2500*time.Millisecond, nil); m == nil {
		pass("clipboard-in", "set, no echo")
	} else {
		fail("clipboard-in", "echo %v", m)
	}

	// download: back to the form, Tab Tab to the download link, Enter
	s.combo("AltLeft", "Alt", "ArrowLeft", "ArrowLeft")
	time.Sleep(2 * time.Second)
	s.click(300, 20)
	s.tap("Tab", "Tab", proto.Mods{})
	s.tap("Tab", "Tab", proto.Mods{})
	s.tap("Enter", "Enter", proto.Mods{})
	if m := s.waitText("download", 8*time.Second, nil); m != nil {
		id, _ := m["id"].(string)
		resp, err := get(httpc, "http://"+*addr+"/downloads/"+id, *key)
		if err != nil {
			fail("download", "%v", err)
		} else {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if strings.TrimSpace(string(b)) == "hello download" {
				pass("download", "%v, fetched %d bytes, %s", m, len(b), resp.Header.Get("Content-Disposition"))
			} else {
				fail("download", "status %d body %q", resp.StatusCode, b)
			}
		}
		if resp, err := get(httpc, "http://"+*addr+"/downloads/"+id, "bad-key-0123456789"); err == nil && resp.StatusCode == 403 {
			pass("download-auth", "bad key → 403")
		} else {
			fail("download-auth", "bad key not rejected")
		}
	} else {
		fail("download", "no download message")
	}

	// upload with a hostile name
	payload := []byte(strings.Repeat("x", 300<<10))
	s.send(map[string]any{"t": "upload", "id": 7, "name": "../../etc/\u00e4\u202e.txt", "size": len(payload)})
	for off := 0; off < len(payload); off += proto.MaxUploadChunk {
		end := min(off+proto.MaxUploadChunk, len(payload))
		msg := append([]byte{proto.TypeUpload, 0, 0, 0, 7}, payload[off:end]...)
		_ = s.conn.Write(ctx, websocket.MessageBinary, msg)
	}
	if m := s.waitText("uploaded", 5*time.Second, nil); m != nil && m["name"] == "ä.txt" && m["error"] == nil {
		pass("upload", "%v", m)
	} else {
		fail("upload", "%v", m)
	}
	s.send(map[string]any{"t": "upload", "id": 8, "name": "big.bin", "size": int64(3) << 30})
	if m := s.waitText("uploaded", 3*time.Second, nil); m != nil && m["error"] == proto.UploadTooLarge {
		pass("upload-limit", "%v", m)
	} else {
		fail("upload-limit", "%v", m)
	}

	// file dialog: click the file input, type the path of the upload
	s.click(150, 230)
	time.Sleep(2 * time.Second)
	s.combo("ControlLeft", "Control", "KeyL", "l")
	time.Sleep(300 * time.Millisecond)
	s.send(map[string]any{"t": "text", "text": "/profile/Hochgeladen/ä.txt"})
	time.Sleep(time.Second)
	s.click(950, 576) // "Open" (the dialog is fitted to the 1000x600 screen)
	time.Sleep(2 * time.Second)
	s.tap("Escape", "Escape", proto.Mods{}) // close a dialog left open
	fmt.Println("MARK file-dialog")

	// key frame request
	_, k0, _ := s.counts()
	s.send(map[string]any{"t": "keyframe"})
	time.Sleep(2 * time.Second)
	if _, k1, _ := s.counts(); k1 > k0 {
		pass("keyframe", "%d → %d key frames", k0, k1)
	} else {
		fail("keyframe", "no new key frame")
	}

	if *wantAudio {
		if _, _, a := s.counts(); a > 50 {
			pass("audio", "%d Opus packets", a)
		} else {
			fail("audio", "%d Opus packets", a)
		}
	}
	finish(s)

	// a second client replaces the first
	s2, err := dial(ctx, *addr, *key)
	if err != nil {
		fail("replace", "%v", err)
	} else {
		if m := s.waitText("bye", 5*time.Second, nil); m != nil && m["reason"] == proto.ByeReplaced {
			pass("replace", "old client got %v", m)
		} else {
			fail("replace", "old client got %v", m)
		}
		if s2.waitText("hello", 10*time.Second, nil) != nil {
			pass("replace-hello", "new client streaming")
		} else {
			fail("replace-hello", "no hello for new client")
		}
		s2.conn.Close(websocket.StatusNormalClosure, "")
	}
	exit()
}

func exit() {
	if failed {
		os.Exit(1)
	}
	os.Exit(0)
}

// get fetches url with the session key in the X-Viewer-Key header.
func get(c *http.Client, url, key string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("X-Viewer-Key", key)
	}
	return c.Do(req)
}

func finish(s *stream) {
	s.waitText("stats", 2*time.Second, nil)
	if lastStats != nil {
		pass("stats", "%v", lastStats)
	} else {
		fail("stats", "no stats")
	}
}

// tilesPhase checks the tile mode on a calm page (PLAN 72): the first
// frame comes as tiles covering the screen, a calm screen sends (almost)
// nothing, lossy areas are sent again losslessly, typing sends small
// areas only.
func tilesPhase(s *stream, hello map[string]any) {
	if hello["codec"] != proto.CodecTiles {
		fail("tiles-hello", "codec %v, want tiles", hello["codec"])
		return
	}
	// Like the browser: the size of the view, saying that WebP is read.
	scale, _ := hello["scale"].(float64)
	scale = max(scale, 1)
	s.send(map[string]any{"t": "size", "width": hello["width"].(float64) / scale, "height": hello["height"].(float64) / scale, "scale": scale, "webp": true})
	if again := s.waitText("hello", 10*time.Second, nil); again != nil {
		hello = again
	}
	w, h := hello["width"].(float64), hello["height"].(float64)
	time.Sleep(3 * time.Second)
	jpegs, pngs, bytes, area := s.tiles()
	if area < int64(w*h) {
		fail("tiles-first", "%d px of %v×%v covered", area, w, h)
	} else {
		pass("tiles-first", "%d JPEG and %d lossless tiles, %d KiB, screen covered", jpegs, pngs, bytes>>10)
	}
	s.mu.Lock()
	webps := s.webpTiles
	s.mu.Unlock()
	switch {
	case pngs == 0:
		fail("tiles-sharpen", "no lossless tile after a calm moment")
	case webps == 0:
		fail("tiles-webp", "%d lossless tiles, none as WebP although the client reads it", pngs)
	default:
		pass("tiles-sharpen", "%d lossless tiles, %d as WebP", pngs, webps)
	}
	_, _, before, _ := s.tiles()
	time.Sleep(5 * time.Second)
	_, _, after, _ := s.tiles()
	idle := (after - before) / 5
	if idle > 20<<10 {
		fail("tiles-idle", "%d B/s on a calm screen", idle)
	} else {
		pass("tiles-idle", "%d B/s on a calm screen", idle)
	}
	_, _, _, a0 := s.tiles()
	s.click(int(w)/2, 100)
	time.Sleep(300 * time.Millisecond)
	s.send(map[string]any{"t": "text", "text": "TitanOS Kacheln"})
	time.Sleep(2 * time.Second)
	_, _, _, a1 := s.tiles()
	if a1 == a0 {
		fail("tiles-typing", "no tile after typing")
	} else if a1-a0 > int64(w*h) {
		fail("tiles-typing", "typing sent %d px, more than the screen", a1-a0)
	} else {
		pass("tiles-typing", "typing sent %d px (%.1f %% of the screen)", a1-a0, float64(a1-a0)*100/(w*h))
	}
	if m := s.waitText("stats", 3*time.Second, nil); m != nil {
		pass("tiles-stats", "%v", m)
	}
}

// motionPhase checks the switch to video while the whole screen moves and
// back to tiles when it stops (PLAN 72, KasmVNC thresholds 5 s / 3 s).
func motionPhase(s *stream, hello map[string]any) {
	if hello["codec"] != proto.CodecTiles {
		fail("motion-hello", "codec %v, want tiles first", hello["codec"])
		return
	}
	t0 := time.Now()
	m := s.waitText("mode", 15*time.Second, func(m map[string]any) bool { return m["mode"] == "video" })
	if m == nil {
		fail("motion-video", "no switch to video within 15 s")
		return
	}
	pass("motion-video", "video after %v", time.Since(t0).Round(100*time.Millisecond))
	if h := s.waitText("hello", 5*time.Second, func(m map[string]any) bool { return m["codec"] != proto.CodecTiles }); h != nil {
		pass("motion-hello-video", "%v", h)
	}
	time.Sleep(2 * time.Second)
	if aus, _, _ := s.counts(); aus == 0 {
		fail("motion-frames", "no H.264 frames in video mode")
	} else {
		pass("motion-frames", "%d H.264 frames", aus)
	}
	// The page stops its animation after a click.
	s.click(20, 20)
	t1 := time.Now()
	if m := s.waitText("mode", 15*time.Second, func(m map[string]any) bool { return m["mode"] == "tiles" }); m != nil {
		pass("motion-tiles", "back to tiles after %v", time.Since(t1).Round(100*time.Millisecond))
	} else {
		fail("motion-tiles", "no switch back to tiles within 15 s")
	}
}

// plainPhase is a page that was opened without https: it has no decoders
// and says so with its size. While the whole screen moves it must get tiles
// and uncompressed sound, never H.264 or Opus.
func plainPhase(s *stream) {
	s.send(map[string]any{"t": "size", "width": 1280, "height": 800, "scale": 1, "webp": true, "tilesOnly": true, "pcm": true})
	time.Sleep(4 * time.Second)
	count := func() (aus, opus, pcm, tiles int) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.aus, s.audio, s.pcm, s.jpegTiles + s.pngTiles
	}
	aus0, opus0, pcm0, tiles0 := count()
	time.Sleep(8 * time.Second)
	aus, opus, pcm, tiles := count()
	if aus != aus0 || tiles-tiles0 < 50 {
		fail("plain-picture", "%d H.264 frames, %d tiles in 8 s", aus-aus0, tiles-tiles0)
	} else {
		pass("plain-picture", "%d tiles in 8 s while the screen moves, no H.264", tiles-tiles0)
	}
	// 400 packets of 20 ms.
	if n := pcm - pcm0; opus != opus0 || n < 380 || n > 420 {
		fail("plain-sound", "%d uncompressed and %d Opus packets in 8 s", n, opus-opus0)
	} else {
		pass("plain-sound", "%d uncompressed packets in 8 s, no Opus", n)
	}
}

// scrollPhase (2.02, owner: "Vollbild ist sehr stockelig") sets a large
// screen, turns the wheel like someone reading a long chat and reports
// what the agent sends: its stats every second (fps, kbps, latency),
// mode switches, bytes per second, and the time from one wheel tick on a
// calm screen to the first picture data. Prints "PERF" lines.
func scrollPhase(s *stream, size string, dur time.Duration) {
	var w, h int
	if _, err := fmt.Sscanf(size, "%dx%d", &w, &h); err != nil {
		fail("scroll", "size %q: %v", size, err)
		return
	}
	s.send(map[string]any{"t": "size", "width": w, "height": h, "scale": 1})
	if hl := s.waitText("hello", 20*time.Second, func(m map[string]any) bool { return m["width"] == float64(w) }); hl == nil {
		fail("scroll-size", "no hello with width %d", w)
		return
	}
	time.Sleep(4 * time.Second)
	data := func() int64 {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.tileBytes + s.auBytes
	}
	// Reaction: one tick on a calm screen until the first picture bytes.
	reaction := func() time.Duration {
		time.Sleep(2 * time.Second)
		b0 := data()
		t0 := time.Now()
		s.send(map[string]any{"t": "wheel", "dx": 0, "dy": 120})
		for time.Since(t0) < 3*time.Second {
			if data() != b0 {
				return time.Since(t0)
			}
			time.Sleep(2 * time.Millisecond)
		}
		return 3 * time.Second
	}
	// The pointer over the middle of the page, where a person reads.
	s.send(map[string]any{"t": "mouse", "x": w / 2, "y": h / 2, "buttons": 0})
	r1 := reaction()
	// Drain old text messages.
	for len(s.text) > 0 {
		<-s.text
	}
	type sec struct {
		fps, kbps, lat int
		mode           string
	}
	var secs []sec
	mode := "tiles"
	var switched []string
	start := time.Now()
	stop := make(chan struct{})
	go func() {
		dy := 120
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(40 * time.Millisecond):
			}
			if i%75 == 74 {
				dy = -dy // back up after 3 s, a long page has an end
			}
			s.send(map[string]any{"t": "wheel", "dx": 0, "dy": dy})
		}
	}()
	b0 := data()
	deadline := time.After(dur + 5*time.Second)
	scrolling := true
	end := time.After(dur)
loop:
	for {
		select {
		case <-end:
			close(stop)
			scrolling = false
			end = nil
		case m := <-s.text:
			switch m["t"] {
			case "mode":
				mode = fmt.Sprint(m["mode"])
				switched = append(switched, fmt.Sprintf("%s@%.1fs", mode, time.Since(start).Seconds()))
			case "stats":
				if scrolling {
					secs = append(secs, sec{int(m["fps"].(float64)), int(m["kbps"].(float64)), int(m["latencyMs"].(float64)), mode})
				}
			}
		case <-deadline:
			break loop
		}
	}
	total := data() - b0
	r2 := reaction()
	var fps, kbps []int
	sumF, sumK, maxLat := 0, 0, 0
	for _, x := range secs {
		fps = append(fps, x.fps)
		kbps = append(kbps, x.kbps)
		sumF += x.fps
		sumK += x.kbps
		maxLat = max(maxLat, x.lat)
	}
	n := max(1, len(secs))
	fmt.Printf("PERF size=%dx%d scroll=%v fps=%v kbps=%v mean_fps=%.1f mean_kbps=%d max_latency_ms=%d modes=%v bytes=%d reaction_before=%v reaction_after=%v\n",
		w, h, dur, fps, kbps, float64(sumF)/float64(n), sumK/n, maxLat, switched, total, r1.Round(time.Millisecond), r2.Round(time.Millisecond))
	pass("scroll", "measured %d seconds", len(secs))
}
