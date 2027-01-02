package studio

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Vertex selection is transient. Undo or a change of tile may shorten or
// replace the polygon, so clamp before using a stored index.
type vertexSelection struct {
	id    uuid.UUID
	index int
}

func (v vertexSelection) at(id uuid.UUID, count int) int {
	if v.id != id || count == 0 {
		return 0
	}
	return min(v.index, count-1)
}

// A midpoint would be collinear. Move it towards the exterior of the
// counterclockwise edge, shortening the offset near tight corners.
func splitEdge(poly *map2d.Polygon, at int, step float32) error {
	points := poly.Vertices()
	a, b := points[at], points[(at+1)%len(points)]
	d := b.Sub(a)
	length := d.Len()
	if length == 0 {
		return fmt.Errorf("choose a longer edge")
	}
	normal := mgl32.Vec2{d[1], -d[0]}.Mul(1 / length)
	mid := a.Add(b).Mul(.5)
	points = slices.Insert(points, at+1, mid)
	for offset := min(step, length*.25); offset > 0; offset *= .5 {
		v := mid.Add(normal.Mul(offset))
		if v == mid {
			break
		}
		points[at+1] = v
		if poly.SetVertices(points) == nil {
			return nil
		}
	}
	return fmt.Errorf("choose a longer edge to keep the polygon convex")
}

func (e *studio) editPolygon(id uuid.UUID, field string, dir int) {
	if err := e.changePolygon(id, field, dir, nil); err != nil {
		e.fail(err)
	}
}

// changePolygon takes a step, or puts a corner's X or Y at a typed value.
func (e *studio) changePolygon(id uuid.UUID, field string, dir int, to *float64) error {
	if !e.flat || e.play != nil || e.conflict != nil || e.layout != nil || e.current().id != id {
		return nil
	}
	st := e.store()
	obj, ok := st.Lookup(id)
	if !ok {
		return nil
	}
	c, ok := st.Get(obj, physics.ColliderComponentID).(*physics.Collider)
	if !ok || c.Shape != physics.ShapeBox {
		return nil
	}
	poly := map2d.GetPolygon(st, obj)
	points := poly.Vertices()
	if field != "enabled" && (!poly.Enabled || len(points) < 3 && field != "reset") {
		return nil
	}
	at := e.vertex.at(id, len(points))
	var err error
	switch field {
	case "enabled":
		poly.Enabled = !poly.Enabled
		at = 0
	case "vertex":
		e.vertex = vertexSelection{id, (at + dir + len(points)) % len(points)}
		return nil
	case "x", "y":
		axis := 0
		if field == "y" {
			axis = 1
		}
		points[at][axis] += float32(dir) * e.stepSize()
		if to != nil {
			points[at][axis] = float32(*to)
		}
		err = poly.SetVertices(points)
	case "insert":
		if len(points) >= map2d.MaxVertices {
			return nil
		}
		err = splitEdge(&poly, at, e.stepSize())
		at++
	case "remove":
		if len(points) <= 3 {
			return nil
		}
		err = poly.SetVertices(slices.Delete(points, at, at+1))
		at = min(at, int(poly.Count)-1)
	case "reset":
		poly = map2d.DefaultPolygon(mgl32.Vec2{c.HalfExtents[0], c.HalfExtents[1]})
		poly.Enabled = true
		at = 0
	default:
		return nil
	}
	if err != nil && to != nil {
		return errors.New("The polygon must stay convex, with its corners in the same order")
	}
	if err == nil {
		err = map2d.SetPolygon(e.scene.Document, id, poly)
	}
	if err != nil {
		return err
	}
	e.vertex = vertexSelection{id, at}
	e.status = "Box collider"
	if poly.Enabled {
		e.status = fmt.Sprintf("Convex polygon    /    Vertex %d of %d", at+1, poly.Count)
	}
	e.refresh(id)
	e.remember()
	return nil
}

func (e *studio) paintPolygon(p painter, dock image.Rectangle, y int, n node) int {
	st := e.store()
	obj, ok := st.Lookup(n.id)
	if !ok {
		return y
	}
	c, ok := st.Get(obj, physics.ColliderComponentID).(*physics.Collider)
	if !ok || c.Shape != physics.ShapeBox {
		return y
	}
	poly := map2d.GetPolygon(st, obj)
	control := func(field string, dir int) button {
		return button{field: "polygon/" + field, step: dir, do: func() { e.editPolygon(n.id, field, dir) }}
	}
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	toggle := control("enabled", 0)
	toggle.name, toggle.selected = "Convex polygon", poly.Enabled
	r := image.Rect(x0, y, x1, y+34)
	p.text(image.Rect(x0, y, x1-48, y+34), toggle.name, theme.Small, theme.Bright, true)
	p.switchControl(r, toggle)
	y += 38
	if !poly.Enabled {
		return y
	}
	points := poly.Vertices()
	if len(points) < 3 || n.role == map2d.Unsupported {
		p.button(image.Rect(x0, y, x1, y+ctlH), action{label: "Reset invalid polygon"}, control("reset", 0))
		return y + ctlH + 6
	}
	at := e.vertex.at(n.id, len(points))
	row := func(field, label, value string, typed ...number) {
		x := x0 + (x1-x0)/3
		p.text(image.Rect(x0, y, x, y+ctlH), label, theme.Small, theme.Quiet, false)
		pair := [2]button{control(field, -1), control(field, 1)}
		if at := image.Rect(x, y, x1, y+ctlH); len(typed) > 0 {
			p.stepNumber(at, "", value, 0, &pair, typed[0])
		} else {
			p.stepper(at, "", value, 0, &pair)
		}
		y += ctlH + 3
	}
	row("vertex", "Vertex", fmt.Sprintf("%d of %d", at+1, len(points)))
	for axis, field := range []string{"x", "y"} {
		row(field, "XY"[axis:axis+1]+" (m)", tidy(fmt.Sprintf("%g", points[at][axis])), number{unit: "m", now: float64(points[at][axis]), lo: -endless, hi: endless,
			set: func(v float64) error { return e.changePolygon(n.id, field, 0, &v) }})
	}
	w := (x1 - x0) / 3
	p.button(image.Rect(x0, y, x0+w-3, y+ctlH), action{label: "Insert", off: len(points) == map2d.MaxVertices}, control("insert", 1))
	p.button(image.Rect(x0+w, y, x1-w, y+ctlH), action{label: "Remove", off: len(points) == 3}, control("remove", -1))
	p.button(image.Rect(x1-w+3, y, x1, y+ctlH), action{label: "Reset"}, control("reset", 0))
	return y + ctlH + 6
}
