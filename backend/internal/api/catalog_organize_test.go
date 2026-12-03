package api

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// takenJPEG is a tiny JPEG whose EXIF says when it was taken.
func takenJPEG(t *testing.T, taken string) []byte {
	t.Helper()
	var plain bytes.Buffer
	if err := jpeg.Encode(&plain, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	var tiff bytes.Buffer
	be := binary.BigEndian
	tiff.WriteString("MM")
	binary.Write(&tiff, be, uint16(42))
	binary.Write(&tiff, be, uint32(8))
	binary.Write(&tiff, be, uint16(1))
	binary.Write(&tiff, be, []uint16{0x8769, 4})
	binary.Write(&tiff, be, uint32(1))
	binary.Write(&tiff, be, uint32(26))
	binary.Write(&tiff, be, uint32(0))
	binary.Write(&tiff, be, uint16(1))
	binary.Write(&tiff, be, []uint16{0x9003, 2})
	binary.Write(&tiff, be, uint32(20))
	binary.Write(&tiff, be, uint32(44))
	binary.Write(&tiff, be, uint32(0))
	tiff.WriteString(taken + "\x00")
	segment := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write([]byte{0xFF, 0xD8, 0xFF, 0xE1})
	binary.Write(&out, be, uint16(len(segment)+2))
	out.Write(segment)
	out.Write(plain.Bytes()[2:])
	return out.Bytes()
}

func organizeTool(t *testing.T, ts *testServer) func(args map[string]any) (map[string]string, json.RawMessage, error) {
	user := mustUser(t, ts, "alex")
	for _, tool := range ts.server.catalogTools(user) {
		if tool.Name == "files_organize" {
			return func(args map[string]any) (map[string]string, json.RawMessage, error) {
				raw, _ := json.Marshal(args)
				a, err := tool.Plan(t.Context(), raw)
				if err != nil {
					return nil, nil, err
				}
				body, _ := json.Marshal(a.Body)
				if a.Path != "/api/v1/files/organize" || a.Method != "POST" || a.Key != "files.organize" {
					t.Fatalf("card: %+v", a)
				}
				return a.Params, body, nil
			}
		}
	}
	t.Fatal("files_organize missing from the catalog")
	return nil
}

// 1.75: "Fotos nach Jahr sortieren" – year folders by EXIF, else the change
// time; nothing replaced; the card's count guards the approval.
func TestFilesOrganizeByYear(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	dir := ts.withShare()
	write := func(name string, data []byte, mod time.Time) {
		full := filepath.Join(dir, "Fotos", name)
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(full, mod, mod)
	}
	old := time.Date(2019, 5, 1, 12, 0, 0, 0, time.UTC)
	write("urlaub.jpg", takenJPEG(t, "2024:07:14 09:30:00"), old)
	write("Handy/geburtstag.jpg", takenJPEG(t, "2026:02:03 18:00:00"), old)
	write("scan.png", []byte("\x89PNG\r\n\x1a\nnot really"), time.Date(2025, 3, 9, 8, 0, 0, 0, time.UTC))
	write("notiz.txt", []byte("bleibt"), old)
	// Already sorted, and a name that is taken at its target.
	write("2024/alt.jpg", takenJPEG(t, "2024:01:01 10:00:00"), old)
	write("2026/geburtstag.jpg", []byte("other file"), time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC))
	write("Handy/zweites.jpg", takenJPEG(t, "2026:02:04 10:00:00"), old)

	plan := organizeTool(t, ts)
	if _, _, err := plan(map[string]any{"root": "share/Docs", "path": "Fotos", "by": "week", "reason": "x"}); err == nil {
		t.Fatal("unknown rule accepted")
	}
	params, body, err := plan(map[string]any{"root": "share/Docs", "path": "Fotos", "reason": "Fotos nach Jahr"})
	if err != nil {
		t.Fatal(err)
	}
	if params["count"] != "3" || params["taken"] != "2" || params["modified"] != "1" || params["clashes"] != "1" || params["already"] != "2" {
		t.Fatalf("card: %v", params)
	}

	res, out := ts.request("POST", "/api/v1/files/organize", json.RawMessage(body))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("organize: %d %s", res.StatusCode, out)
	}
	for _, p := range []string{"2024/urlaub.jpg", "2026/zweites.jpg", "2025/scan.png", "notiz.txt", "Handy/geburtstag.jpg", "2026/geburtstag.jpg", "2024/alt.jpg"} {
		if _, err := os.Stat(filepath.Join(dir, "Fotos", p)); err != nil {
			t.Errorf("%s: %v (%s)", p, err, out)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "Fotos", "2026", "geburtstag.jpg")); string(data) != "other file" {
		t.Fatal("a file was replaced")
	}

	// By month, into another folder.
	params, _, err = plan(map[string]any{"root": "share/Docs", "path": "Fotos/2024", "by": "month", "target": "Archiv", "reason": "x"})
	if err != nil || params["count"] != "2" || params["folders"] != "2" {
		t.Fatalf("month: %v %v", params, err)
	}

	// Many more files than the card showed: refused, nothing moved.
	var many map[string]any
	json.Unmarshal(body, &many)
	many["planned"] = 1
	for i := range 30 {
		write(filepath.Join("neu", "bild"+string(rune('a'+i%26))+string(rune('a'+i/26))+".png"), []byte("x"), old)
	}
	res, out = ts.request("POST", "/api/v1/files/organize", many)
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("more than approved: %d %s", res.StatusCode, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "Fotos", "neu", "bildaa.png")); err != nil {
		t.Fatal("moved without a new card")
	}
}
