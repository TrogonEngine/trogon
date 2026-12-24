package ui

import (
	"image"
	"image/draw"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every bundled SVG parses with the supported subset and draws ink inside
// its box, and every symbol that names an SVG finds it.
func TestIcons(t *testing.T) {
	names, err := fs.Glob(iconFiles, "icons/*.svg")
	if err != nil || len(names) == 0 {
		t.Fatal(names, err)
	}
	sheet := image.NewRGBA(image.Rect(0, 0, 40*len(names), 40))
	draw.Draw(sheet, sheet.Rect, solid(rail), image.Point{}, draw.Src)
	for i, path := range names {
		name := strings.TrimSuffix(filepath.Base(path), ".svg")
		icon, err := loadIcon(name)
		if err != nil {
			t.Fatal(err)
		}
		layers := rasterIcon(icon, 18)
		ink, edge := 0, 0
		for _, l := range layers {
			b := l.mask.Bounds()
			for y := range b.Dy() {
				for x := range b.Dx() {
					if a := l.mask.AlphaAt(x, y).A; a > 0 {
						ink++
						if x == 0 || y == 0 || x == b.Dx()-1 || y == b.Dy()-1 {
							edge = max(edge, int(a))
						}
					}
				}
			}
			fg := uint32(typeBright)
			if l.colour != 0 {
				fg = l.colour & 0xffffff
			}
			draw.DrawMask(sheet, b.Add(image.Pt(40*i+11, 11)), solid(fg), image.Point{}, l.mask, image.Point{}, draw.Over)
		}
		if ink < 20 {
			t.Errorf("%s: only %d inked pixels", name, ink)
		}
		// Round caps at 24-unit icons stay inside a 1-unit margin.
		if edge >= 250 {
			t.Errorf("%s: clipped at the box edge (alpha %d)", name, edge)
		}
	}
	for s := range nSymbols {
		if n := s.svgName(); n != "" {
			if _, err := iconFiles.ReadFile("icons/" + n + ".svg"); err != nil {
				t.Errorf("symbol %d: %v", s, err)
			}
		}
		if len(s.layers()) == 0 {
			t.Errorf("symbol %d has no layers", s)
		}
	}
	if dir := os.Getenv("GOD3_TEST_CHROME_DIR"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "icons.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, sheet); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPathTokens(t *testing.T) {
	got := strings.Join(tokens("M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06-2.83-2.83z"), " ")
	want := "M 19.4 15 a 1.65 1.65 0 0 0 .33 1.82 l .06 .06 -2.83 -2.83 z"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	// A half circle from (0,0) to (10,0) bulges to y = -5 with sweep 1
	// in SVG's y-down space, and through the centre (5,0).
	pts := arc(vec2{0, 0}, vec2{10, 0}, 5, 5, 0, false, true)
	mid := pts[len(pts)/2-1]
	if pts[len(pts)-1] != (vec2{10, 0}) || mid.y > -4.5 {
		t.Fatal("arc", mid, pts[len(pts)-1])
	}
}
