package primitives

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestShadowLevels(t *testing.T) {
	if shadowLayers(0, 8) != nil || shadowLayers(-5, 8) != nil {
		t.Error("levels without elevation have a shadow")
	}
	if got, want := len(shadowLayers(99, 8)), len(shadowLayers(maxShadowLevel, 8)); got != want {
		t.Errorf("level 99 has %d layers, the last level %d", got, want)
	}
	last := 0.0
	for level := 1; level <= maxShadowLevel; level++ {
		through, reach := 1.0, float32(0)
		for i, l := range shadowLayers(level, 8) {
			if l.alpha < .0025 || l.alpha > .05 || l.radius < 0 {
				t.Errorf("level %d layer %d: %+v", level, i, l)
			}
			through *= 1 - float64(l.alpha)
			reach = max(reach, l.spread+l.offsetY)
		}
		// Stronger and further with every level, and never a black slab.
		if dark := (1 - through) * float64(reach); dark <= last || 1-through > .45 {
			t.Errorf("level %d: opacity %.2f, reach %.1f", level, 1-through, reach)
		} else {
			last = dark
		}
		if n := len(shadowLayers(level, 8)); n > 48 {
			t.Errorf("level %d draws %d rectangles", level, n)
		}
	}
}

// TestShadowMatchesGaussian compares the layers with the exact blur of a
// box, along an edge and out from a corner.
func TestShadowMatchesGaussian(t *testing.T) {
	const size = 200.0
	for level, pair := range casts {
		for _, c := range pair {
			sigma := c.blur / 2
			share := func(v float64) float64 {
				return (math.Erf((size-v)/(sigma*math.Sqrt2)) + math.Erf(v/(sigma*math.Sqrt2))) / 2
			}
			at := func(x, y float64) float64 { // a point in a box of size, unshifted
				through := 1.0
				for _, l := range c.layers() {
					s := float64(l.spread)
					r := max(0, 1.5*float64(l.radius)+s)
					// Signed distance to the layer's rounded rectangle.
					half := size/2 + s
					qx, qy := math.Abs(x-size/2)-half+r, math.Abs(y-size/2)-half+r
					d := math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - r
					if d < 0 {
						through *= 1 - float64(l.alpha)
					}
				}
				return 1 - through
			}
			for v := -2 * c.blur; v < 2*c.blur; v += .25 {
				if got, want := at(v, size/2), c.alpha*share(v); math.Abs(got-want) > .011 {
					t.Errorf("level %d, %.2f from the edge: %.3f, a blur has %.3f", level+1, v, got, want)
				}
				if got, want := at(v, v), c.alpha*share(v)*share(v); math.Abs(got-want) > .035 {
					t.Errorf("level %d, %.2f from the corner: %.3f, a blur has %.3f", level+1, v, got, want)
				}
			}
		}
	}
}

type rectCanvas struct {
	widget.Canvas
	rects []geometry.Rect
	radii []float32
}

func (c *rectCanvas) DrawRoundRect(r geometry.Rect, _ widget.Color, radius float32) {
	c.rects, c.radii = append(c.rects, r), append(c.radii, radius)
}

// A box smaller than its blur casts only the layers that still have a size.
func TestShadowOfTinyBox(t *testing.T) {
	c := &rectCanvas{}
	b := Box().ShadowLevel(5).Rounded(40)
	b.drawShadow(c, geometry.NewRect(10, 10, 6, 4))
	if len(c.rects) == 0 {
		t.Fatal("no shadow")
	}
	for i, r := range c.rects {
		if r.Width() <= 0 || r.Height() <= 0 || c.radii[i] > min(r.Width(), r.Height())/2 {
			t.Errorf("rectangle %v with radius %v", r, c.radii[i])
		}
	}
}
