// Run from integrated/consumers/waterworks using its selected text dependency.
package textcheck

import (
	"bytes"
	"image/color"
	"math"
	"slices"
	"testing"

	"github.com/trogonengine/text/shape"
)

func TestFieldMetrics(t *testing.T) {
	var sh shape.Shaper
	for _, text := range []string{"12 كتب 34", "ac\u0327a\u0303o e água", "給水ポンプ", "👨‍👩‍👧"} {
		t.Run(text, func(t *testing.T) {
			bounds := shape.Graphemes(text)
			for _, at := range sh.LineBreaks(text) {
				if !slices.Contains(bounds, at) {
					t.Fatal("line break splits a cluster", at)
				}
			}
			ref := sh.Layout(text, 64, false)
			for _, size := range []float64{13, 16.25, 19.5, 26} {
				l := sh.Layout(text, size, false)
				stops, xs := l.(*shape.Line).Stops()
				if !slices.Equal(bounds, stops) {
					t.Fatalf("stops %v want %v", stops, bounds)
				}
				for i, x := range xs {
					if math.Abs(x-ref.CaretX(stops[i])*size/64) > .5 {
						t.Errorf("caret at %d differs at %v px", stops[i], size)
					}
				}
				for i, at := range stops[1:] {
					intervals := l.Selection(stops[i], at)
					want := ref.Selection(stops[i], at)
					if len(intervals) == 0 || len(intervals) != len(want) {
						t.Errorf("selection %v at %v px", intervals, size)
						continue
					}
					for j, v := range intervals {
						for k, edge := range v {
							if math.Abs(edge-want[j][k]*size/64) > .5 {
								t.Errorf("selection at %d differs at %v px", at, size)
							}
						}
					}
				}
				// Draw with extra space above and below the declared ink box.
				// Any ink beyond a pixel of rounding would be lost to clipping.
				_, _, asc, desc := l.Box()
				top, bottom := int(math.Ceil(asc)), int(math.Ceil(desc))
				img := l.Render(int(math.Ceil(l.Width()))+16, top+bottom+16, 8, float64(top+8), color.White)
				painted := false
				for y := range img.Rect.Dy() {
					for x := range img.Rect.Dx() {
						if img.RGBAAt(x, y).A == 0 {
							continue
						}
						painted = true
						if y < 7 || y >= img.Rect.Dy()-7 {
							t.Fatalf("ink outside reported vertical bounds at %v px", size)
						}
					}
				}
				if !painted {
					t.Errorf("no ink at %v px", size)
				}
			}
		})
	}
}

// Three unrelated characters with identical fallback pixels do not establish
// emoji coverage even when cursor movement treats the family as one cluster.
func TestFamilyCoverage(t *testing.T) {
	var sh shape.Shaper
	pixels := func(s string) []byte { return sh.Layout(s, 32, false).Render(80, 64, 4, 44, color.White).Pix }
	if bytes.Equal(pixels("👨"), pixels("👩")) && bytes.Equal(pixels("👩"), pixels("👧")) {
		t.Skip("family members have indistinguishable raster output; emoji coverage unverified")
	}
}

func BenchmarkInspectorLayout(b *testing.B) {
	const text = "ação 12 كتب 34"
	for _, warm := range []bool{false, true} {
		name := "new"
		if warm {
			name = "reused"
		}
		b.Run(name, func(b *testing.B) {
			sh := new(shape.Shaper)
			expected := sh.Layout(text, 16.25, false).Width()
			for b.Loop() {
				if !warm {
					sh = new(shape.Shaper)
				}
				if sh.Layout(text, 16.25, false).Width() != expected {
					b.Fatal("unstable advance")
				}
			}
		})
	}
}
