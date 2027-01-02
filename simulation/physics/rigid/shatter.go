package rigid

import (
	"errors"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// Fragment contains outward-facing triangles in the new entity's local
// frame. Triangles from Interior onward are fresh cuts, suitable for a
// different material. The volume is in cubic metres.
type Fragment struct {
	ID        uuid.UUID
	Triangles [][3]vec
	Interior  int
	Volume    float32
}

// Shatter fractures a solid box, sphere or capsule into 2 to 64 Voronoi
// regions on first impact. Give one unused entity ID per distinct seed,
// in local metres relative to the collider's centre. Seeds must lie inside
// the body. Returns nil, nil before the threshold is met. Like BreakBox,
// call outside iteration and between ticks.
//
// Rounded surfaces are faceted. Each shard has a volume-weighted mass and
// a nonoverlapping inscribed box or sphere for the rigid-body solver. The
// returned triangles are the visible geometry, not a dynamic mesh collider.
func Shatter(store world.Store, e world.Entity, impacts []physics.ContactEvent, threshold float32, ids []uuid.UUID, seeds []vec) ([]Fragment, error) {
	if len(seeds) != len(ids) {
		return nil, errors.New("rigid: expected one seed per ID")
	}
	parent, c, hit, err := fractureSource(store, e, impacts, threshold, ids)
	if !hit || err != nil {
		return nil, err
	}
	bounds, radius := hullPlanes(c)
	geometry, parts, err := fractureHull(parent, c, ids, seeds, bounds, radius)
	if err != nil {
		return nil, err
	}
	if _, err := spawnPieces(store, e, parent, parts); err != nil {
		return nil, err
	}
	return geometry, nil
}

func fractureHull(parent Body, c physics.Collider, ids []uuid.UUID, seeds []vec, bounds []plane, radius float32) ([]Fragment, []pieceSpec, error) {
	for i, p := range seeds {
		for _, plane := range bounds {
			if !(plane.d > dot(p, plane.n)) {
				return nil, nil, errors.New("rigid: seed outside fracture hull")
			}
		}
		for _, q := range seeds[:i] {
			if length(sub(p, q)) < radius*1e-5 {
				return nil, nil, errors.New("rigid: coincident fracture seeds")
			}
		}
	}
	parts := make([]pieceSpec, len(ids))
	geometry := make([]Fragment, len(ids))
	var total float32
	for i, p := range seeds {
		// Each half-space keeps points closer to p than q.
		planes := bounds
		for j, q := range seeds {
			if i == j {
				continue
			}
			n := normalize(sub(q, p))
			planes = append(planes, plane{n, dot(n, add(p, q)) * .5})
		}
		f, center := mesh(planes, len(bounds), radius, p)
		if !(f.Volume > 0 && f.Volume <= math.MaxFloat32) {
			return nil, nil, errors.New("rigid: degenerate fracture")
		}
		proxy, ok := inscribe(c, planes, center, f.Triangles)
		if !ok {
			return nil, nil, errors.New("rigid: fragment too thin")
		}
		f.ID = ids[i]
		geometry[i] = f
		parts[i] = pieceSpec{f.ID, proxy, center, f.Volume}
		total += f.Volume
	}
	for i := range parts {
		parts[i].mass *= parent.Motion.Mass / total
	}
	return geometry, parts, nil
}

// The solid is the intersection of n·p <= d, with unit outward normals.
type plane struct {
	n vec
	d float32
}

func hullPlanes(c physics.Collider) ([]plane, float32) {
	var result []plane
	if c.Shape == physics.ShapeBox {
		for axis, h := range c.HalfExtents {
			var n vec
			n[axis] = 1
			result = append(result, plane{n, h}, plane{scale(n, -1), h})
		}
		return result, length(c.HalfExtents)
	}
	half := float32(0)
	if c.Shape == physics.ShapeCapsule {
		half = float32(.5 * c.Height)
	}
	// Tangent planes of a sphere swept vertically by the capsule segment.
	result = append(result, plane{vec{0, 1, 0}, c.Radius + half}, plane{vec{0, -1, 0}, c.Radius + half})
	for lat := -2; lat <= 2; lat++ {
		s, t := exact.Sincos(float64(lat) * math.Pi / 6)
		for j := range 12 {
			z, x := exact.Sincos(float64(j) * math.Pi / 6)
			n := vec{float32(t * x), float32(s), float32(t * z)}
			result = append(result, plane{n, c.Radius + float32(half*mgl32.Abs(n[1]))})
		}
	}
	return result, float32(c.Radius*1.2) + half
}

// Construct each planar face by clipping a square enclosing the hull in
// its plane. A face has at most one edge per other half-space.
func mesh(planes []plane, outer int, radius float32, seed vec) (f Fragment, center vec) {
	poly := make([]vec, 0, len(planes)+4)
	tmp := make([]vec, 0, len(planes)+4)
	for i, face := range planes {
		if i == outer {
			f.Interior = len(f.Triangles)
		}
		axis := vec{1, 0, 0}
		if mgl32.Abs(face.n[0]) > .9 {
			axis = vec{0, 1, 0}
		}
		u := scale(normalize(cross(face.n, axis)), 2*radius)
		v := cross(face.n, u)
		o := scale(face.n, face.d)
		poly = append(poly[:0], sub(sub(o, u), v), sub(add(o, u), v), add(add(o, u), v), add(sub(o, u), v))
		for j, wall := range planes {
			if i == j {
				continue
			}
			tmp = tmp[:0]
			a := poly[len(poly)-1]
			da := dot(wall.n, a) - wall.d
			for _, b := range poly {
				db := dot(wall.n, b) - wall.d
				if (da > 0) != (db > 0) {
					tmp = append(tmp, madd(a, sub(b, a), da/(da-db)))
				}
				if db <= 0 {
					tmp = append(tmp, b)
				}
				a, da = b, db
			}
			poly, tmp = tmp, poly
			if len(poly) < 3 {
				break
			}
		}
		for k := 2; k < len(poly); k++ {
			a, b, c := poly[0], poly[k-1], poly[k]
			volume := dot(sub(a, seed), cross(sub(b, seed), sub(c, seed))) / 6
			if volume <= 0 {
				continue
			}
			f.Volume += volume
			center = madd(center, add(add(add(seed, a), b), c), volume*.25)
			f.Triangles = append(f.Triangles, [3]vec{a, b, c})
		}
	}
	if f.Volume > 0 {
		center = scale(center, 1/f.Volume)
		for i, t := range f.Triangles {
			for k, p := range t {
				f.Triangles[i][k] = sub(p, center)
			}
		}
	}
	return
}

// Shrink an axis-aligned bounding box until every corner is inside every
// half-space. Use a sphere instead when that fills more volume.
func inscribe(c physics.Collider, planes []plane, center vec, tris [][3]vec) (physics.Collider, bool) {
	var half vec
	for _, t := range tris {
		for _, p := range t {
			for k := range 3 {
				half[k] = max(half[k], mgl32.Abs(p[k]))
			}
		}
	}
	fit, r := float32(1), float32(math.MaxFloat32)
	for _, wall := range planes {
		room := wall.d - dot(center, wall.n)
		if !(room > 1e-6) {
			return c, false
		}
		n := wall.n
		r = min(r, room)
		fit = min(fit, room/dot(vec{mgl32.Abs(n[0]), mgl32.Abs(n[1]), mgl32.Abs(n[2])}, half))
	}
	c.HalfExtents = scale(half, .998*fit)
	c.Radius = r * .998
	c.Shape = physics.ShapeBox
	if (4*math.Pi/3)*r*r*r > 8*half[0]*half[1]*half[2]*fit*fit*fit {
		c.Shape = physics.ShapeSphere
	}
	return c, true
}
