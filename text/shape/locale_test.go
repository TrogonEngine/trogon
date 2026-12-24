package shape

import (
	"image/color"
	"slices"
	"testing"
)

// Exercise the same shaper and rasterizer used for UI labels. With the
// pinned Devanagari face, hb-shape --no-glyph-names returns these 16
// glyphs for 22 runes, including conjuncts and reordered vowel signs.
func TestShapeTestLocales(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		rtl        bool
		glyphs     int
	}{
		{"Devanagari", "नमस्ते क्षत्रिय हिन्दी", false, 16},
		{"Arabic", "السلام عليكم", true, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sh Shaper
			if !sh.NeedsShaping(tc.text) {
				t.Fatal("label bypasses shaping")
			}
			regularInk := 0
			for _, bold := range []bool{false, true} {
				line := sh.layout(tc.text, 40, bold)
				var ids []int
				for _, r := range line.runs {
					for _, g := range r.glyphs {
						ids = append(ids, int(g.GID))
					}
				}
				if line.RTL() != tc.rtl || len(ids) != tc.glyphs || slices.Contains(ids, 0) {
					t.Fatalf("bold=%v rtl=%v glyphs=%v", bold, line.RTL(), ids)
				}
				if tc.name == "Devanagari" && !slices.Equal(ids, []int{74, 79, 255, 70, 39, 2, 89, 541, 303, 80, 2, 540, 87, 244, 72, 32}) {
					t.Fatalf("unexpected shaping order %v", ids)
				}
				offsets, _ := line.Stops()
				if !slices.Equal(offsets, Graphemes(tc.text)) {
					t.Fatalf("wrong caret boundaries %v", offsets)
				}
				_, _, a, d := line.Box()
				img := line.Render(int(line.Width())+16, int(a+d)+16, 8, 8+a, color.Black)
				ink := 0
				for i := 3; i < len(img.Pix); i += 4 {
					if img.Pix[i] > 128 {
						ink++
					}
				}
				t.Logf("bold=%v glyphs=%d advance=%.2f ink=%d", bold, len(ids), line.Width(), ink)
				if ink <= regularInk {
					t.Fatalf("missing ink or no increase at bold weight (%d pixels)", ink)
				}
				regularInk = ink
			}
		})
	}
}
