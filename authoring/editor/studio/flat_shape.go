package studio

import (
	"image"
	"math"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/graphics/render/scene/scene2d"
)

// tilePixels is the silhouette in logical pixels. Take the centre from
// the current sprite so the silhouette follows a drag before it commits.
type tilePixels struct {
	x, y, hw, hh, r, s, c float64
	count                 int
	points                [map2d.MaxVertices][2]float64
}

func projectTile(cam scene2d.Camera, rect scene2d.Rect, shape map2d.Silhouette) tilePixels {
	scale := float64(cam.Scale)
	t := tilePixels{
		x:  float64(cam.OffsetX) + float64(rect.X+rect.W/2)*scale,
		y:  float64(cam.OffsetY) + float64(rect.Y+rect.H/2)*scale,
		hw: float64(shape.HalfWidth) * scale, hh: float64(shape.HalfHeight) * scale,
		r: float64(shape.Radius) * scale, s: float64(shape.Sin), c: float64(shape.Cos),
	}
	t.count = shape.Count
	for i, v := range shape.Vertices[:t.count] {
		t.points[i] = [2]float64{float64(v[0]) * scale, float64(v[1]) * scale}
	}
	return t
}

// slab intersects a horizontal scan line with one pair of opposite
// sides of a rotated box: -half <= a*x+b <= half.
func slab(a, b, half float64) (float64, float64) {
	if a == 0 {
		if math.Abs(b) > half {
			return math.Inf(1), math.Inf(-1)
		}
		return math.Inf(-1), math.Inf(1)
	}
	l, r := (-half-b)/a, (half-b)/a
	return min(l, r), max(l, r)
}

// span is the half-open run of pixels on row y, shared by painting and
// picking. All tile shapes are convex, so a row has at most one run.
func (t *tilePixels) span(y int) (int, int) {
	dy := t.y - (float64(y) + .5) // local coordinates have Y up
	lo, hi := math.Inf(1), math.Inf(-1)
	if t.count >= 3 {
		// Cross each non-horizontal edge once, counting a shared vertex
		// only on the half-open side. Either winding works after mirroring.
		a := t.points[t.count-1]
		for _, b := range t.points[:t.count] {
			if (a[1] > dy) != (b[1] > dy) {
				x := a[0] + (dy-a[1])*(b[0]-a[0])/(b[1]-a[1])
				lo, hi = min(lo, x), max(hi, x)
			}
			a = b
		}
	}
	if t.hh > 0 {
		x0, x1 := slab(t.c, dy*t.s, t.hw)
		y0, y1 := slab(-t.s, dy*t.c, t.hh)
		if l, r := max(x0, y0), min(x1, y1); l < r {
			lo, hi = l, r
		}
	}
	if t.r > 0 {
		for _, h := range [2]float64{-t.hh, t.hh} {
			d := dy - h*t.c
			if w2 := t.r*t.r - d*d; w2 > 0 {
				x, w := -h*t.s, math.Sqrt(w2)
				lo, hi = min(lo, x-w), max(hi, x+w)
			}
			if t.hh == 0 { // a circle has one centre
				break
			}
		}
	}
	if lo >= hi {
		return 0, 0
	}
	return int(math.Floor(t.x + lo + .5)), int(math.Floor(t.x + hi + .5))
}

// Merge consecutive equal rows into one fill before hitting either
// painter. A capsule's straight shaft can be hundreds of pixels tall.
func (t tilePixels) paint(p painter, clip image.Rectangle, col uint32) {
	var run image.Rectangle
	for y := clip.Min.Y; y < clip.Max.Y; y++ {
		a, b := t.span(y)
		a, b = max(a, clip.Min.X), min(b, clip.Max.X)
		if a >= b {
			continue
		}
		if run.Max.Y == y && run.Min.X == a && run.Max.X == b {
			run.Max.Y++
			continue
		}
		if !run.Empty() {
			p.fill(run, col)
		}
		run = image.Rect(a, y, b, y+1)
	}
	if !run.Empty() {
		p.fill(run, col)
	}
}
