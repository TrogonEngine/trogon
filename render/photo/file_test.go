package photo

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"Harbor": "Harbor", "Pássaro 2": "Pássaro 2", "": "Screenshot", " .. ": "Screenshot", "../../etc": "-..-etc",
		`a\b:c*?"<>|`: "a-b-c------", "x\x00\n\u202ey": "x---y", "bad\xffutf": "bad-utf", "end. .": "end",
		"nul": "_nul", "Com1.old": "_Com1.old", "LPT³": "_LPT³", "COM": "COM", "Compass": "Compass", "COM10": "COM10", "CON .x": "_CON .x",
	} {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
	if s := safeName(strings.Repeat("é", 500)); len(s) > maxName || !utf8.ValidString(s) {
		t.Errorf("%d bytes", len(s))
	}
}

func TestNeverReplaces(t *testing.T) {
	dir, at := t.TempDir(), time.Date(2026, 12, 25, 9, 5, 7, 0, time.UTC)
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for _, want := range []string{"Harbor 2026-12-25 09.05.07.png", "Harbor 2026-12-25 09.05.07 (2).png", "Harbor 2026-12-25 09.05.07 (3).png"} {
		got, err := writePicture(dir, "Harbor", at, img)
		if err != nil || got != filepath.Join(dir, want) {
			t.Fatalf("%s, %v; want %s", got, err, want)
		}
	}
	if _, err := writePicture(dir, "Empty", at, image.NewNRGBA(image.Rect(0, 0, 0, 0))); err == nil {
		t.Error("an empty picture was saved")
	}
	if files, _ := os.ReadDir(dir); len(files) != 3 {
		t.Errorf("%d files", len(files))
	}
}
