package shape

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/presentation/text/fonts"
)

func TestEmojiDiscovery(t *testing.T) {
	for _, s := range []string{"👨", "👧", "👨‍👩‍👧", "🇧🇷"} {
		if !NeedsShaping(s) {
			t.Fatal("bypassed shaper", s)
		}
	}
	var sh Shaper
	sh.Layout("ação", 15, false)
	if sh.emojiChecked {
		t.Fatal("unnecessary discovery")
	}
	for _, data := range [][]byte{[]byte("broken"), fonts.InterRegular} {
		p := filepath.Join(t.TempDir(), "face.ttf")
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		if readEmoji(p) != nil {
			t.Fatal("accepted non-emoji file")
		}
	}
}

func TestEmojiFamily(t *testing.T) {
	face := systemEmoji()
	if face == nil {
		t.Skip("requires an outline family ligature, e.g. Noto Emoji")
	}
	const family = "👨‍👩‍👧"
	var sh Shaper
	for _, bold := range []bool{false, true} {
		line := sh.layout(family, 19.5, bold)
		mixed := sh.layout("水"+family+"a", 19.5, bold)
		if off, _ := mixed.Stops(); len(off) != 4 || mixed.Glyphs() != 3 || off[1] != len("水") || off[2] != len("水"+family) {
			t.Fatalf("mixed text stops %v glyphs %d", off, mixed.Glyphs())
		}
		stops, _ := line.Stops()
		if len(stops) != 2 || line.Glyphs() != 1 || line.runs[0].glyphs[0].GID == 0 {
			t.Fatalf("stops %v glyphs %d", stops, line.Glyphs())
		}
		if spans := line.Selection(0, len(family)); len(spans) != 1 || spans[0] != [2]float64{0, line.Width()} {
			t.Fatal(spans)
		}
		render := func(s string) []byte { return sh.Layout(s, 32, bold).Render(96, 64, 4, 44, color.White).Pix }
		if bytes.Equal(render("👨"), render("👩")) || bytes.Equal(render(family), render("👨")) {
			t.Fatal("identical fallback raster")
		}
		t.Logf("bold %v glyph %d advance %.3f", bold, line.runs[0].glyphs[0].GID, line.Width())
	}
}
