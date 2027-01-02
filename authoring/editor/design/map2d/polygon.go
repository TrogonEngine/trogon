package map2d

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/simulation/physics/flat"
)

// MaxVertices is the maximum number of corners of a map polygon.
const MaxVertices = flat.MaxVertices

// Polygon replaces a box's 2D footprint when enabled. List 3 to 8
// strictly convex corners counterclockwise, in metres relative to
// the collider centre before scale and rotation. Positive Y points up.
//
//god3:component name=map2d.polygon id=202 version=1
type Polygon struct {
	Enabled bool       `god3:"id=1,name=enabled,class=authored"`
	Count   uint8      `god3:"id=2,name=count,class=authored,min=3,max=8"`
	P0      mgl32.Vec2 `god3:"id=3,name=p0,class=authored,unit=m"`
	P1      mgl32.Vec2 `god3:"id=4,name=p1,class=authored,unit=m"`
	P2      mgl32.Vec2 `god3:"id=5,name=p2,class=authored,unit=m"`
	P3      mgl32.Vec2 `god3:"id=6,name=p3,class=authored,unit=m"`
	P4      mgl32.Vec2 `god3:"id=7,name=p4,class=authored,unit=m"`
	P5      mgl32.Vec2 `god3:"id=8,name=p5,class=authored,unit=m"`
	P6      mgl32.Vec2 `god3:"id=9,name=p6,class=authored,unit=m"`
	P7      mgl32.Vec2 `god3:"id=10,name=p7,class=authored,unit=m"`
}

// DefaultPolygon is a disabled ramp rising left to right inside a box.
func DefaultPolygon(half mgl32.Vec2) Polygon {
	x, y := half[0], half[1]
	return Polygon{Count: 3, P0: mgl32.Vec2{-x, -y}, P1: mgl32.Vec2{x, -y}, P2: mgl32.Vec2{x, y}}
}

// Vertices returns a copy in authored order. A malformed count returns nil.
func (p Polygon) Vertices() []mgl32.Vec2 {
	if p.Count < 3 || p.Count > MaxVertices {
		return nil
	}
	points := [MaxVertices]mgl32.Vec2{p.P0, p.P1, p.P2, p.P3, p.P4, p.P5, p.P6, p.P7}
	return points[:p.Count]
}

// SetVertices replaces all corners at once, keeping Enabled unchanged.
// On error the receiver is unchanged.
func (p *Polygon) SetVertices(points []mgl32.Vec2) error {
	if _, err := flat.Polygon(points...); err != nil {
		return err
	}
	var v [MaxVertices]mgl32.Vec2
	copy(v[:], points)
	p.Count = uint8(len(points))
	p.P0, p.P1, p.P2, p.P3 = v[0], v[1], v[2], v[3]
	p.P4, p.P5, p.P6, p.P7 = v[4], v[5], v[6], v[7]
	return nil
}

// GetPolygon returns the authored corners or a disabled ramp sized to the box.
func GetPolygon(st world.Store, e world.Entity) Polygon {
	if p, ok := st.Get(e, PolygonComponentID).(*Polygon); ok {
		return *p
	}
	if c, ok := st.Get(e, physics.ColliderComponentID).(*physics.Collider); ok {
		return DefaultPolygon(mgl32.Vec2{c.HalfExtents[0], c.HalfExtents[1]})
	}
	return DefaultPolygon(mgl32.Vec2{.5, .5})
}

// PreviewVertex moves a corner to a world XY point without editing the store.
// Return the proposed local polygon and its display geometry for this frame.
func PreviewVertex(st world.Store, e world.Entity, index int, at mgl32.Vec2) (Polygon, Box, Silhouette, error) {
	p := GetPolygon(st, e)
	v := p.Vertices()
	g, ok := world.WorldTransform(st, e)
	c, _ := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
	if !ok || c == nil || c.Shape != physics.ShapeBox || !p.Enabled || index < 0 || index >= len(v) ||
		g.Scale[0] == 0 || g.Scale[1] == 0 {
		return p, Box{}, Silhouette{}, fmt.Errorf("cannot move polygon vertex")
	}
	f, sn, cs := tileFrame(st.ID(e), g, c)
	d := at.Sub(f.Position)
	v[index] = mgl32.Vec2{(cs*d[0] + sn*d[1]) / g.Scale[0], (cs*d[1] - sn*d[0]) / g.Scale[1]}
	if err := p.SetVertices(v); err != nil {
		return p, Box{}, Silhouette{}, err
	}
	_, box, _, shape, err := projectPolygon(&p, g.Scale, f, sn, cs)
	return p, box, shape, err
}

// SetPolygon validates an edit before journaling it as one undo step.
func SetPolygon(d *document.Document, id uuid.UUID, p Polygon) error {
	st, _ := world.StoreOf(d.World())
	e, ok := st.Lookup(id)
	if !ok {
		return fmt.Errorf("missing polygon %s", id)
	}
	if info, ok := st.Get(e, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
		return fmt.Errorf("locked polygon %s", id)
	}
	col, _ := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
	g, ok := world.WorldTransform(st, e)
	if !ok || col == nil || col.Shape != physics.ShapeBox || st.Has(e, physics.CharacterBodyComponentID) {
		return fmt.Errorf("polygon %s needs a box collider and transform without a character", id)
	}
	if err := p.SetVertices(p.Vertices()); err != nil {
		return fmt.Errorf("polygon %s: %w", id, err)
	}
	f, _, _, _, err := tile(id, g, col, &p)
	if err != nil {
		return err
	}
	var s flat.Space
	if b := GetBody(st, e); b.Dynamic {
		if err := checkBody(st, e, col); err != nil {
			return err
		}
		err = s.AddBody(b.makeBody(f, col, g))
	} else {
		err = s.Add(f)
	}
	if err != nil {
		return err
	}
	if GetPolygon(st, e) == p {
		return nil
	}
	return editSetting(d, st, e, "Set 2D polygon", &p)
}

// projectPolygon gives physics scaled local vertices and the inspector
// rotated offsets from the AABB centre. A reflection reverses winding.
// Reverse only the solver copy so editor handles retain their indices.
func projectPolygon(p *Polygon, scale mgl32.Vec3, f flat.Collider, sn, cs float32) (flat.Collider, Box, Role, Silhouette, error) {
	v := p.Vertices()
	if _, err := flat.Polygon(v...); err != nil {
		return invalidPolygon(f, err)
	}
	var shape Silhouette
	shape.Count = len(v)
	var lo, hi mgl32.Vec2
	for i, q := range v {
		x, y := float32(q[0]*scale[0]), float32(q[1]*scale[1])
		v[i] = mgl32.Vec2{x, y}
		a := float32(x*cs) - float32(y*sn)
		b := float32(x*sn) + float32(y*cs)
		shape.Vertices[i] = mgl32.Vec2{a, b}
		if i == 0 {
			lo, hi = shape.Vertices[i], shape.Vertices[i]
		}
		lo[0], lo[1] = min(lo[0], a), min(lo[1], b)
		hi[0], hi[1] = max(hi[0], a), max(hi[1], b)
	}
	if (scale[0] < 0) != (scale[1] < 0) {
		slices.Reverse(v)
	}
	var err error
	f.Shape, err = flat.Polygon(v...)
	if err != nil {
		return invalidPolygon(f, err)
	}
	center := lo.Add(hi).Mul(.5)
	for i := range v {
		shape.Vertices[i] = shape.Vertices[i].Sub(center)
	}
	lo, hi = lo.Add(f.Position), hi.Add(f.Position)
	role := Solid
	if f.Trigger {
		role = Goal
	}
	return f, Box{ID: f.ID, MinX: lo[0], MinY: lo[1], MaxX: hi[0], MaxY: hi[1]}, role, shape, nil
}

func invalidPolygon(f flat.Collider, err error) (flat.Collider, Box, Role, Silhouette, error) {
	return f, rectangle(f.ID, f.Position[0], f.Position[1], .25, .25), Unsupported, Silhouette{}, fmt.Errorf("polygon %s: %w", f.ID, err)
}
