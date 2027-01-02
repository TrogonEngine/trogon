package studio

import (
	"fmt"
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type vertexDrag struct {
	start, target     image.Point
	index             int
	revision          uint64
	box               map2d.Box
	shape             map2d.Silhouette
	original, preview map2d.Polygon
	err               error
}

func (t tilePixels) handle(i int) image.Point {
	v := t.points[i]
	return image.Pt(int(math.Round(t.x+v[0])), int(math.Round(t.y-v[1])))
}

// Test handles before sprite picking. A corner can be outside the last
// covered scanline, especially on a mirrored tile.
func (e *studio) grabVertex(pt, size image.Point) bool {
	n, vp := e.current(), e.viewRect(size)
	if n.guarded() || n.shape.Count < 3 || !pt.In(vp) || !e.options().Highlight || !e.tools().DragToMove ||
		e.play != nil || e.conflict != nil || e.layout != nil {
		return false
	}
	t := projectTile(e.camera2D(vp), sprite(n).Rect, n.shape)
	index, best := -1, 7*7+1
	for i := range t.count {
		d := pt.Sub(t.handle(i))
		if distance := d.X*d.X + d.Y*d.Y; distance < best {
			index, best = i, distance
		}
	}
	if index < 0 {
		return false
	}
	st := e.store()
	obj, ok := st.Lookup(n.id)
	if !ok {
		return false
	}
	if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
		e.status = "Polygon is locked"
		return true
	}
	p := map2d.GetPolygon(st, obj)
	e.vertex = vertexSelection{n.id, index}
	e.drag = &drag{id: n.id, vertex: &vertexDrag{start: pt, index: index, revision: e.scene.Document.Revision(),
		box: n.box, shape: n.shape, original: p, preview: p}}
	e.status = fmt.Sprintf("Vertex %d    /    Drag to move    /    Esc cancels", index+1)
	return true
}

func (e *studio) dragVertex(d *drag, pt, size image.Point) {
	v := d.vertex
	st := e.store()
	obj, ok := st.Lookup(d.id)
	if !ok || e.current().id != d.id || e.scene.Document.Revision() != v.revision {
		v.err = fmt.Errorf("polygon changed during drag")
		return
	}
	n := &e.nodes[e.selected]
	n.box, n.shape = v.box, v.shape
	v.preview, v.err = v.original, nil
	defer e.redraw()
	if pt == v.start {
		e.status = fmt.Sprintf("Vertex %d", v.index+1)
		return
	}
	vp := e.viewRect(size)
	pos := e.plane(vp, pt)
	at := mgl32.Vec2{e.snap(pos[0]), e.snap(pos[1])}
	p, box, shape, err := map2d.PreviewVertex(st, obj, v.index, at)
	if err != nil {
		v.err = err
		c := e.camera2D(vp)
		v.target = image.Pt(int(math.Round(float64(c.OffsetX+at[0]*c.Scale))), int(math.Round(float64(c.OffsetY-at[1]*c.Scale))))
		e.status = fmt.Sprintf("Invalid vertex    /    %v", err)
		return
	}
	v.preview = p
	n.box, n.shape = box, shape
	q := p.Vertices()[v.index]
	e.status = fmt.Sprintf("Vertex %d    /    X %.3f   Y %.3f    /    Esc cancels", v.index+1, q[0], q[1])
}

func (e *studio) releaseVertex(d *drag) error {
	v := d.vertex
	if v.err != nil {
		return v.err
	}
	e.status = fmt.Sprintf("Vertex %d", v.index+1)
	if v.preview == v.original {
		return nil
	}
	if e.scene.Document.Revision() != v.revision || e.current().id != d.id || e.play != nil || e.conflict != nil {
		return fmt.Errorf("polygon changed during drag")
	}
	return map2d.SetPolygon(e.scene.Document, d.id, v.preview)
}

// Keep the original convex fill. Draw only the rejected candidate's two
// incident edges. Iterate along the dominant axis within the viewport so
// huge offscreen tiles cannot turn a preview into unbounded work.
func (v *vertexDrag) paintError(t tilePixels, at int, vp image.Rectangle, fill func(image.Rectangle, uint32)) {
	for _, i := range []int{(at + t.count - 1) % t.count, (at + 1) % t.count} {
		a, b := v.target, t.handle(i)
		strokeSegment(fill, vp, a, b, 1, theme.Danger)
	}
	q := v.target
	fill(image.Rect(q.X-4, q.Y-4, q.X+5, q.Y+5), theme.Danger)
}
