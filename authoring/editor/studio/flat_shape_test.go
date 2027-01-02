package studio

import (
	"image"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Put the goal in front of a tile, even though its node comes first.
// The corners outside its silhouette should show and pick the tile.
func TestPickShape(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	s := a.s
	st := s.store()
	var goal, floor node
	for _, n := range s.nodes {
		if n.role == map2d.Goal {
			goal = n
		}
		if n.name == "Floor A" {
			floor = n
		}
	}
	e, ok := st.Lookup(goal.id)
	if !ok {
		t.Fatal("missing goal")
	}
	c := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
	tr := st.Get(e, world.TransformComponentID).(*world.Transform)
	tr.Position = mgl32.Vec3{}
	c.Radius = .75
	c.Height = 1.5
	c.HalfExtents = mgl32.Vec3{1, .25, .5}
	floor.box = map2d.Box{ID: floor.id, MinX: -2, MinY: -2, MaxX: 2, MaxY: 2}
	goal.tint, floor.tint = 0x772233, 0x224477
	s.view.focus, s.view.distance = vec{}, 5
	s.selected = 1
	vp := s.viewRect(a.size)
	for _, tc := range []struct {
		shape           uint8
		angle           float32
		inside, outside [2]float32
	}{
		{physics.ShapeSphere, 0, [2]float32{.4, .4}, [2]float32{.65, .65}},
		{physics.ShapeBox, math.Pi / 4, [2]float32{.55, .55}, [2]float32{.55, -.55}},
		{physics.ShapeCapsule, math.Pi / 4, [2]float32{-.83, .83}, [2]float32{.83, .83}},
		{physics.ShapeCapsule, 0, [2]float32{.15, 1.35}, [2]float32{.65, 1.35}},
	} {
		c.Shape = tc.shape
		tr.Rotation = mgl32.QuatRotate(tc.angle, mgl32.Vec3{0, 0, 1})
		goal.box, goal.role, goal.shape = map2d.Project(st, e)
		s.nodes = []node{goal, floor}
		img := image.NewRGBA(image.Rectangle{Max: a.size})
		p := painter{size: a.size, out: a.size, dst: raster{layer: img}}
		s.paintFlat(p)
		for want, xy := range [][2]float32{tc.inside, tc.outside} {
			pt := a.at(xy[0], xy[1])
			if !pt.In(s.camera2D(vp).Pixels(sprite(goal).Rect)) {
				t.Fatal("bad fixture", tc, pt)
			}
			if got := s.pickFlat(vp, pt); got != want {
				t.Errorf("shape %+v at %v: picked %d, want %d", tc, xy, got, want)
			}
			if got := img.RGBAAt(pt.X, pt.Y); got != rgba(s.nodes[want].tint) {
				t.Errorf("shape %+v at %v: saw %v, want node %d", tc, xy, got, want)
			}
		}
	}
	if s.pickFlat(vp, vp.Max) != -1 {
		t.Fatal("picked outside map")
	}
}

func TestTileSpans(t *testing.T) {
	// Compare scan lines to a distance test in local space. Include
	// near-horizontal edges, negative angles and a fractional camera.
	for _, angle := range []float64{0, .005, .91, -1.04, math.Pi / 2, 2.7} {
		s, c := math.Sincos(angle)
		for _, radius := range []float64{0, 5.4} {
			tile := tilePixels{x: 34.03, y: 28.16, hw: 5.4, hh: 12.7, r: radius, s: s, c: c}
			for y := range 60 {
				lo, hi := tile.span(y)
				for x := range 68 {
					dx, dy := float64(x)+.5-tile.x, tile.y-float64(y)-.5
					u, v := dx*c+dy*s, -dx*s+dy*c
					want := math.Abs(u) < tile.hw && math.Abs(v) < tile.hh
					if radius > 0 {
						want = math.Hypot(u, max(0, math.Abs(v)-tile.hh)) < radius
					}
					if got := x >= lo && x < hi; got != want {
						t.Fatalf("angle %g radius %g at %d,%d: span %d..%d, want inside %v", angle, radius, x, y, lo, hi, want)
					}
				}
			}
		}
	}
}

func TestClippedShapeRuns(t *testing.T) {
	// A clipped shaft emits just one GPU quad, independent of height.
	panel := image.Rect(100, 30, 400, 500)
	layer := &mapLayer{panel: panel}
	p := painter{dst: layer, size: panel.Max, out: panel.Max}
	tile := tilePixels{x: 100, y: 200, hw: 15, hh: 1000, r: 15, c: 1}
	tile.paint(p, panel, 0x112233)
	if len(layer.quads) != 1 || layer.quads[0].Rect != image.Rect(0, 0, 15, panel.Dy()) {
		t.Fatal(layer.quads)
	}
	tile.x = 450
	tile.paint(p, panel, 0x112233)
	if len(layer.quads) != 1 {
		t.Fatal("offscreen fills", layer.quads)
	}
}
