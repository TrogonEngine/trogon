package shape

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-text/typesetting/font"

	"github.com/trogonengine/trogon/assets/fonts"
)

func TestIsCJK(t *testing.T) {
	for _, r := range "給水ポンプぽ급。Ａ" {
		if !isCJK(r) || !NeedsShaping(string(r)) {
			t.Errorf("%q not CJK", r)
		}
	}
	for _, r := range "aé1Ж" {
		if isCJK(r) {
			t.Errorf("%q is CJK", r)
		}
	}
}

func TestFindCJKFont(t *testing.T) {
	dir := t.TempDir()
	latin := filepath.Join(dir, "inter.ttf")
	if err := os.WriteFile(latin, fonts.InterRegular, 0o600); err != nil {
		t.Fatal(err)
	}
	junk := filepath.Join(dir, "junk.otf")
	if err := os.WriteFile(junk, []byte("not a font"), 0o600); err != nil {
		t.Fatal(err)
	}
	list := func(lang string) []string {
		return []string{filepath.Join(dir, "collection.ttc"), filepath.Join(dir, "missing.ttf"), junk, latin}
	}
	// Collections, missing files, unparsable files and fonts without CJK
	// glyphs are all skipped.
	if findCJKFonts("", list) != nil {
		t.Fatal("a font without CJK glyphs was chosen")
	}
	if findCJKFonts(latin, nil) != nil {
		t.Fatal("override without CJK glyphs was chosen")
	}
	if got := fontconfigList("xx-nonexistent"); len(got) != 0 {
		t.Fatalf("fontconfig listed %q for an unknown language", got)
	}
}

// TestCJKLayout shapes Japanese with the system fallback when one exists.
func TestCJKLayout(t *testing.T) {
	found := cjkFonts()
	if len(found) == 0 {
		t.Skip("no CJK TrueType font installed (set TROGON_CJK_FONT)")
	}
	data := found[0]
	l := Layout("給水ポンプ", 20, false)
	if offsets, _ := l.Stops(); len(offsets) != 6 || l.Glyphs() != 5 || !coversData(data, "給水ポンプ") {
		t.Fatalf("stops %v, %d glyphs", offsets, l.Glyphs())
	}
	if w := l.Width(); w < 80 || w > 120 {
		t.Fatalf("width %.1f, want about five 20 px em squares", w)
	}
	img := l.Render(110, 30, 0, 22, color.Black)
	ink := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] > 0 {
			ink++
		}
	}
	if ink < 300 {
		t.Fatalf("only %d inked pixels", ink)
	}
}

func coversData(data []byte, s string) bool {
	f, err := font.ParseTTF(bytes.NewReader(data))
	return err == nil && covers(f, s)
}
