package studio

import (
	"fmt"
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core/contracts/platform"
	theme "github.com/trogonengine/ui/style/studio"
)

type gizmoMode int

const (
	moveHandles gizmoMode = iota // the tool that Studio starts with
	turnHandles
	scaleHandle
)

var handleTools = [...]struct {
	name string
	key  platform.Key
}{
	moveHandles: {"Move", platform.KeyG},
	turnHandles: {"Rotate", platform.KeyR},
	scaleHandle: {"Scale", platform.KeyS},
}

// toolKey is the key of a transform tool. A scene with a procedural graph
// re-runs it with R, so there Rotate is on T.
func (e *studio) toolKey(mode gizmoMode) platform.Key {
	if mode == turnHandles && e.graph != nil {
		return platform.KeyT
	}
	return handleTools[mode].key
}

func (e *studio) editable3D() bool {
	n := e.current()
	return !e.flat && !e.char.on && !e.design.on && e.play == nil && e.conflict == nil &&
		!e.none() && n.key == "" && n.land == nil
}

func (e *studio) gizmoKey(key platform.Key) bool {
	if !e.editable3D() || !e.tools().DragToMove {
		return false
	}
	if key == platform.KeyL {
		e.localPivot = !e.localPivot
		if e.localPivot {
			e.status = "Local axes    /    Pivot at active object"
		} else {
			e.status = "World axes    /    Pivot at selection centre"
		}
		return true
	}
	for mode := moveHandles; mode <= scaleHandle; mode++ {
		if key == e.toolKey(mode) {
			e.handles = mode
			e.status = handleTools[mode].name + "    /    Drag a handle    /    " + e.keyText("L") + " changes pivot"
			return true
		}
	}
	return false
}

func (e *studio) paintTransformTools(p painter, dock image.Rectangle, y int) int {
	if !e.editable3D() || y+2*ctlH+41 > dock.Max.Y-pad {
		return y
	}
	keys := "G   R   S"
	if e.graph != nil {
		keys = "G   T   S"
	}
	y = p.section(dock, y, "Handles", e.keyText(keys))
	x, w := dock.Min.X+pad, dock.Dx()-2*pad
	for mode := moveHandles; mode <= scaleHandle; mode++ {
		tool := handleTools[mode]
		i := int(mode)
		r := image.Rect(x+w*i/3, y, x+w*(i+1)/3-2, y+ctlH)
		active := e.handles == mode
		p.button(r, action{label: tool.name, primary: active, off: !e.tools().DragToMove}, button{key: e.toolKey(mode), selected: active, field: "transform/" + tool.name})
	}
	y += ctlH + 5
	name := "World · centre"
	if e.localPivot {
		name = "Local · active"
	}
	p.button(image.Rect(x, y, x+w-2, y+ctlH), action{label: name, key: "L", off: !e.tools().DragToMove}, button{key: platform.KeyL, field: "transform/pivot", selected: e.localPivot})
	return y + ctlH + 5
}

// A frame is fixed at pointer-down. Keep handles a constant size in logical
// pixels at the pivot depth, including when a user changes the field of view.
type gizmoFrame struct {
	pivot         vec
	axes          [3]vec
	eye           vec
	inverse       mgl32.Quat
	viewport      image.Rectangle
	focal, radius float32
}

func (e *studio) gizmoFrame(size image.Point) (gizmoFrame, bool) {
	vp := e.viewRect(size)
	if !e.editable3D() || !e.tools().DragToMove || vp.Empty() {
		return gizmoFrame{}, false
	}
	n := e.current()
	if n.guarded() {
		return gizmoFrame{}, false
	}
	angle, _ := e.view.optics()
	g := gizmoFrame{pivot: n.pose.Position, axes: [3]vec{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, eye: e.view.eye(),
		inverse: e.view.rotation().Conjugate(), viewport: vp,
		focal: float32(vp.Dy()) / (2 * float32(math.Tan(float64(angle)/2)))}
	if e.localPivot || e.handles == scaleHandle { // a scale is always along the object's own axes
		for i, a := range g.axes {
			g.axes[i] = n.pose.Rotation.Rotate(a)
		}
	}
	if !e.localPivot && len(e.group) > 1 {
		g.pivot = vec{}
		for _, obj := range e.nodes {
			if e.marked(obj.id) {
				g.pivot = g.pivot.Add(obj.pose.Position.Mul(1 / float32(len(e.group))))
			}
		}
	}
	depth := -g.inverse.Rotate(g.pivot.Sub(g.eye))[2]
	if depth <= .01 {
		return gizmoFrame{}, false
	}
	g.radius = depth * min(82/g.focal, .42)
	return g, g.project(g.pivot).In(vp)
}

func (g gizmoFrame) project(point vec) image.Point {
	q := g.inverse.Rotate(point.Sub(g.eye))
	vp := g.viewport
	k := g.focal / -q[2]
	return image.Pt(int(math.Round(float64(float32(vp.Min.X+vp.Max.X)/2+q[0]*k))),
		int(math.Round(float64(float32(vp.Min.Y+vp.Max.Y)/2-q[1]*k))))
}

type handleKind int

const (
	axisHandle handleKind = iota
	planeHandle
	ringHandle
	uniformHandle
	stretchHandle // scales along one axis of the object
)

type transformHandle struct {
	kind handleKind
	axis int // plane normal for plane and ring handles
}

type handlePath struct {
	transformHandle
	points []image.Point
}

func (g gizmoFrame) paths(mode gizmoMode) []handlePath {
	var paths []handlePath
	center := g.project(g.pivot)
	if mode == scaleHandle {
		paths = append(paths, handlePath{transformHandle{uniformHandle, 0}, []image.Point{center, center}})
	}
	dir := g.eye.Sub(g.pivot).Normalize()
	for i, n := range g.axes {
		a, b := g.axes[(i+1)%3], g.axes[(i+2)%3]
		point := func(x, y float32) image.Point {
			return g.project(g.pivot.Add(a.Mul(g.radius * x)).Add(b.Mul(g.radius * y)))
		}
		facing := math.Abs(float64(dir.Dot(n)))
		if mode == scaleHandle && facing < .98 {
			paths = append(paths, handlePath{transformHandle{stretchHandle, i}, []image.Point{
				g.project(g.pivot.Add(n.Mul(g.radius * .11))), g.project(g.pivot.Add(n.Mul(g.radius)))}})
		}
		if mode == moveHandles {
			if facing < .98 {
				paths = append(paths, handlePath{transformHandle{axisHandle, i}, []image.Point{
					g.project(g.pivot.Add(n.Mul(g.radius * .11))), g.project(g.pivot.Add(n.Mul(g.radius)))}})
			}
			if facing > .14 {
				const l, h = .25, .47
				paths = append(paths, handlePath{transformHandle{planeHandle, i}, []image.Point{
					point(l, l), point(l, h), point(h, h), point(h, l), point(l, l)}})
			}
		} else if mode == turnHandles {
			var ring []image.Point
			for j := 0; j <= 72; j++ {
				s, c := math.Sincos(2 * math.Pi * float64(j) / 72)
				ring = append(ring, point(float32(c), float32(s)))
			}
			paths = append(paths, handlePath{transformHandle{ringHandle, i}, ring})
		}
	}
	return paths
}

func (path handlePath) distance(pt image.Point) float64 {
	if path.kind != planeHandle && path.kind != ringHandle {
		q := path.points[1]
		if pt.In(image.Rect(q.X-10, q.Y-10, q.X+11, q.Y+11)) {
			return 0
		}
	}
	best := math.Inf(1)
	inside := false
	for i, b := range path.points[1:] {
		a := path.points[i]
		d := b.Sub(a)
		v := pt.Sub(a)
		t := float64(v.X*d.X+v.Y*d.Y) / float64(max(1, d.X*d.X+d.Y*d.Y))
		t = max(0, min(1, t))
		best = min(best, math.Hypot(float64(v.X)-t*float64(d.X), float64(v.Y)-t*float64(d.Y)))
		if path.kind == planeHandle && (a.Y > pt.Y) != (b.Y > pt.Y) && float64(v.X) < float64(v.Y*d.X)/float64(d.Y) {
			inside = !inside
		}
	}
	if inside {
		return 0
	}
	return best
}

func (e *studio) grabHandle(pt, size image.Point) bool {
	g, ok := e.gizmoFrame(size)
	if !ok || !pt.In(g.viewport) {
		return false
	}
	// The axes meet here. Leave the middle of the object for a free drag.
	if c := pt.Sub(g.project(g.pivot)); e.handles == moveHandles && c.X*c.X+c.Y*c.Y < 9*9 {
		return false
	}
	best := 7.0
	var hit transformHandle
	for _, path := range g.paths(e.handles) {
		if d := path.distance(pt); d < best {
			hit, best = path.transformHandle, d
		}
	}
	if best == 7 {
		return false
	}
	e.beginTransform(g, hit, pt)
	return true
}

func (e *studio) paintGizmo(p painter) {
	g, ok := e.gizmoFrame(p.size)
	if !ok {
		return
	}
	fill := func(r image.Rectangle, col uint32) {
		if r = r.Intersect(g.viewport); !r.Empty() {
			p.fill(r, col)
		}
	}
	for _, path := range g.paths(e.handles) {
		ink := [3]uint32{theme.AxisX, theme.AxisY, theme.AxisZ}[path.axis]
		if path.kind == uniformHandle {
			ink = theme.Bright
		}
		if d := e.drag; d != nil && d.transform != nil && d.transform.handle == path.transformHandle {
			ink = theme.Orange
		}
		for _, width := range []int{2, 1} {
			color := ink
			if width == 2 {
				color = theme.Edge
			}
			for i, q := range path.points[1:] {
				strokeSegment(fill, g.viewport, path.points[i], q, width, color)
			}
		}
		if path.kind != planeHandle && path.kind != ringHandle {
			q := path.points[1]
			box := image.Rect(q.X-10, q.Y-10, q.X+11, q.Y+11)
			if !box.In(g.viewport) {
				continue
			}
			if path.kind == axisHandle {
				p.box(box, 10, theme.Edge, ink)
				p.put(box, "XYZ"[path.axis:path.axis+1], theme.Small, ink, true, alignMid)
			} else {
				p.box(box.Inset(2), 2, theme.Edge, ink)
				fill(box.Inset(6), ink)
			}
		}
	}
}

// A small status readout works even where the viewport is too narrow for labels.
func (h transformHandle) String() string {
	switch h.kind {
	case axisHandle:
		return fmt.Sprintf("Move %c", "XYZ"[h.axis])
	case planeHandle:
		return "Move " + [3]string{"YZ", "XZ", "XY"}[h.axis]
	case stretchHandle:
		return fmt.Sprintf("Scale %c", "XYZ"[h.axis])
	case ringHandle:
		return fmt.Sprintf("Rotate %c", "XYZ"[h.axis])
	default:
		return "Scale uniformly"
	}
}
