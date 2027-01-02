package studio

import (
	"image"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func selectedPolygon(t *testing.T, a author) map2d.Polygon {
	t.Helper()
	st := a.s.store()
	obj, ok := st.Lookup(a.s.current().id)
	if !ok {
		t.Fatal("missing polygon target")
	}
	return map2d.GetPolygon(st, obj)
}

func TestPolygonInspector(t *testing.T) {
	root := platformMap(t)
	var saved map2d.Polygon
	var replay map2d.Result
	t.Run("author", func(t *testing.T) {
		a := openPlatform(t, root)
		a.pick(7, 1)
		a.nudge("polygon/enabled", 0, 1)
		want := map2d.DefaultPolygon(mgl32.Vec2{.5, .75})
		want.Enabled = true
		if got := selectedPolygon(t, a); got != want || a.s.current().shape.Count != 3 {
			t.Fatal("enable", got, a.s.status)
		}
		for _, r := range a.s.rows() {
			if r.component == "map2d.polygon" || r.component == "physics.collider" && r.name() == "shape" {
				t.Fatal("raw incompatible field", r.name())
			}
		}
		doc := a.s.scene.Document
		a.key(platform.KeyZ, true, 1)
		if doc.Dirty() || a.s.current().shape.Count != 0 {
			t.Fatal("undo creation")
		}
		a.key(platform.KeyY, true, 1)
		revision := doc.Revision()
		a.nudge("polygon/vertex", -1, 1)
		if a.s.vertex.index != 2 || doc.Revision() != revision {
			t.Fatal("vertex selection changed document")
		}
		a.nudge("polygon/vertex", 1, 1)
		a.nudge("polygon/insert", 1, 1)
		if got := selectedPolygon(t, a); got.Count != 4 || a.s.vertex.index != 1 || got.P1[1] >= want.P0[1] {
			t.Fatal("insert", got, a.s.status)
		}
		revision = doc.Revision()
		a.nudge("polygon/y", 1, 1) // This would make three vertices collinear.
		if doc.Revision() != revision || a.s.status != a.s.failed || a.s.failed == "" {
			t.Fatal("invalid polygon committed", a.s.status)
		}
		a.nudge("polygon/remove", -1, 1)
		if got := selectedPolygon(t, a); got != want {
			t.Fatal("remove", got)
		}
		a.nudge("polygon/x", 1, 1)
		a.nudge("polygon/y", 1, 1)
		saved = selectedPolygon(t, a)
		if saved.P1 != (mgl32.Vec2{.75, -.5}) {
			t.Fatal("nudge", saved.P1, a.s.status)
		}
		a.nudge("polygon/reset", 0, 1)
		if got := selectedPolygon(t, a); got != want {
			t.Fatal("reset", got)
		}
		a.key(platform.KeyZ, true, 1)
		a.nudge("polygon/enabled", 0, 2)
		if got := selectedPolygon(t, a); got != saved {
			t.Fatal("reenable", got)
		}
		replay = a.play()
		a.key(platform.KeyS, true, 1)
		if doc.Dirty() {
			t.Fatal(a.s.status)
		}
	})
	t.Run("reopen", func(t *testing.T) {
		a := openPlatform(t, root)
		a.pick(7.25, .5)
		if got := selectedPolygon(t, a); got != saved {
			t.Fatal("reopen", got, a.s.status)
		}
		if got := a.play(); got != replay {
			t.Fatal("saved replay", got, replay)
		}
		a.key(platform.KeyZ, true, 1)
		if selectedPolygon(t, a).Enabled {
			t.Fatal("undo across save")
		}
		a.key(platform.KeyY, true, 1)
		if got := selectedPolygon(t, a); got != saved || a.s.scene.Document.Dirty() {
			t.Fatal("redo across save")
		}
	})
}

func TestSlopeExample(t *testing.T) {
	a := openMapExample(t, "slope.scene")
	a.pick(4, .5)
	if n := a.s.current(); n.name != "Ramp" || n.shape.Count != 3 {
		t.Fatal("pick ramp", n.name, n.shape)
	}
	a.key(keyPlay, false, 1)
	if a.s.play == nil || slices.ContainsFunc(a.s.buttons, func(b button) bool { return strings.HasPrefix(b.field, "polygon/") }) {
		t.Fatal("Play", a.s.status)
	}
	a.s.advance(45)
	if got := a.s.route.Result(); got.Done || got.Y < .5 || got.Y > 1.8 {
		t.Fatal("player did not climb", got, a.s.status)
	}
	a.s.advance(135)
	got := a.s.route.Result()
	if !got.Reached || got.Y < 2 || got.X < 5.8 {
		t.Fatal("player missed the upper goal", got, a.s.status)
	}
	a.key(keyPlay, false, 1)
	if replay := a.play(); replay != got {
		t.Fatal("nondeterministic ramp", got, replay)
	}
	a.nudge("polygon/enabled", 0, 1)
	if blocked := a.play(); blocked.Reached || blocked.X >= 1 {
		t.Fatal("box did not block player", blocked)
	}
	a.key(platform.KeyZ, true, 1)
	if a.s.scene.Document.Dirty() || a.play() != got {
		t.Fatal("undo did not restore ramp")
	}
}

// A mirrored and rotated polygon must both show and pick the tile behind
// it in the transparent corners of its bounding box.
func TestPolygonPick(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	a.pick(10, 1)
	a.nudge("polygon/enabled", 0, 1)
	s := a.s
	goal := s.current()
	if goal.role != map2d.Goal || goal.shape.Count != 3 {
		t.Fatal("polygon trigger", goal.name, s.status)
	}
	st := s.store()
	entity, _ := st.Lookup(goal.id)
	tr := st.Get(entity, world.TransformComponentID).(*world.Transform)
	tr.Position = mgl32.Vec3{}
	behind := node{role: map2d.Solid, tint: 0x224477, box: map2d.Box{MinX: -3, MaxX: 3, MinY: -3, MaxY: 3}}
	goal.tint = 0x772233
	s.selected = 1
	s.view.focus, s.view.distance = vec{}, 6
	vp := s.viewRect(a.size)
	for _, angle := range []float32{0, .32, -.61} {
		for _, sx := range []float32{2, -2} {
			tr.Scale = mgl32.Vec3{sx, 1, 1}
			tr.Rotation = mgl32.QuatRotate(angle, mgl32.Vec3{0, 0, 1})
			goal.box, goal.role, goal.shape = map2d.Project(st, entity)
			s.nodes = []node{goal, behind}
			img := image.NewRGBA(image.Rectangle{Max: a.size})
			s.paintFlat(painter{size: a.size, out: a.size, dst: raster{layer: img}})
			c, sn := math.Cos(float64(angle)), math.Sin(float64(angle))
			for want, xy := range [][2]float64{{.06, -.12}, {-.06, .12}} {
				x, y := xy[0]*float64(sx), xy[1]
				pt := a.at(float32(c*x-sn*y), float32(sn*x+c*y))
				if !pt.In(s.camera2D(vp).Pixels(sprite(goal).Rect)) {
					t.Fatal("invalid sample", angle, sx, pt, goal.box)
				}
				if picked := s.pickFlat(vp, pt); picked != want || img.RGBAAt(pt.X, pt.Y) != rgba(s.nodes[want].tint) {
					t.Fatal("paint and pick", angle, sx, pt, picked, want)
				}
			}
		}
	}
}

func TestPolygonLimits(t *testing.T) {
	a := openMapExample(t, "slope.scene")
	a.pick(4, .5)
	check := func(field string, disabled bool) {
		t.Helper()
		for _, b := range a.s.buttons {
			if b.field == "polygon/"+field && b.disabled == disabled {
				return
			}
		}
		t.Errorf("missing %s, disabled=%t", field, disabled)
	}
	check("remove", true)
	check("insert", false)
	for count := 4; count <= map2d.MaxVertices; count++ {
		a.nudge("polygon/insert", 1, 1)
		if got := a.s.current().shape.Count; got != count {
			t.Fatal("insert", count, got, a.s.status)
		}
	}
	check("remove", false)
	check("insert", true)
	if a.s.fieldPage < 1 {
		t.Fatal("no room for field list")
	}
	for _, b := range a.s.buttons {
		if !b.bounds.In(a.s.layer.Rect) {
			t.Errorf("control outside smallest window %s: %v", b.field, b.bounds)
		}
	}
	a.key(platform.KeyZ, true, map2d.MaxVertices-3)
	if a.s.current().shape.Count != 3 || a.s.scene.Document.Dirty() {
		t.Fatal("undo insertions")
	}
}

func TestPolygonDrag(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	a.pick(7, 1)
	a.nudge("polygon/enabled", 0, 1)
	s := a.s
	settings := s.options()
	settings.GridSnap = false
	s.scoped = &settings
	st := s.store()
	id := s.current().id
	obj, _ := st.Lookup(id)
	tr := st.Get(obj, world.TransformComponentID).(*world.Transform)
	tr.Scale = mgl32.Vec3{-1.7, .8, 1}
	tr.Rotation = mgl32.QuatRotate(.58, mgl32.Vec3{0, 0, 1})
	col := st.Get(obj, physics.ColliderComponentID).(*physics.Collider)
	col.Center = mgl32.Vec3{.4, -.2, 0}
	st.Touch()
	s.refresh(id)
	s.view.focus, s.view.distance = tr.Position, 5
	s.paint(a.size)
	doc := s.scene.Document
	before := selectedPolygon(t, a)
	handle := func(i int) image.Point {
		n := s.current()
		return projectTile(s.camera2D(s.viewRect(a.size)), sprite(n).Rect, n.shape).handle(i)
	}
	grab := func(i int) {
		t.Helper()
		s.hit(handle(i), a.size, false)
		if s.drag == nil || s.drag.vertex == nil || s.vertex.index != i {
			t.Fatal("missed handle", i, handle(i), s.status)
		}
	}
	check := func(i int, at image.Point) {
		t.Helper()
		d := handle(i).Sub(at)
		if d.X*d.X+d.Y*d.Y > 1 {
			t.Fatal("vertex missed pointer", d, s.status)
		}
	}
	start := handle(1)
	to := start.Add(image.Pt(-18, 9))
	rev := doc.Revision()
	grab(1)
	s.dragTo(to, a.size)
	check(1, to)
	s.paint(a.size)
	if doc.Revision() != rev || selectedPolygon(t, a) != before {
		t.Fatal("preview changed document")
	}
	a.key(platform.KeyEscape, false, 1)
	s.release()
	if doc.Revision() != rev || handle(1) != start || s.drag != nil {
		t.Fatal("escape changed polygon")
	}
	grab(1)
	s.dragTo(to, a.size)
	s.dragTo(start, a.size)
	s.release()
	if doc.Revision() != rev {
		t.Fatal("return to starting point committed")
	}
	grab(1)
	s.dragTo(to, a.size)
	to = to.Add(image.Pt(4, -3))
	s.dragTo(to, a.size)
	s.release()
	check(1, to)
	if got := selectedPolygon(t, a); got.P1 == before.P1 || got.P0 != before.P0 || got.P2 != before.P2 {
		t.Fatal("wrong point changed", got)
	}
	a.key(platform.KeyZ, true, 1)
	if selectedPolygon(t, a) != before || handle(1) != start {
		t.Fatal("one undo did not restore shape")
	}

	// A four-sided tile can have a concave corner even with positive area.
	p := before
	if err := p.SetVertices([]mgl32.Vec2{{-.5, -.75}, {.5, -.75}, {.5, .75}, {-.5, .75}}); err != nil {
		t.Fatal(err)
	}
	if err := map2d.SetPolygon(doc, id, p); err != nil {
		t.Fatal(err)
	}
	s.refresh(id)
	rev = doc.Revision()
	grab(0)
	bad := handle(0).Add(handle(2).Mul(2)).Div(3)
	s.dragTo(bad, a.size)
	if s.drag.vertex.err == nil {
		t.Fatal("concave preview accepted")
	}
	s.paint(a.size)
	s.release()
	if selectedPolygon(t, a) != p || doc.Revision() != rev {
		t.Fatal("concave drag committed")
	}

	settings.GridSnap, settings.SnapCM = true, 25
	grab(1)
	pt := handle(1).Add(image.Pt(-16, 6))
	s.dragTo(pt, a.size)
	pos := s.plane(s.viewRect(a.size), pt)
	want := a.at(s.snap(pos[0]), s.snap(pos[1]))
	s.release()
	check(1, want)
}
