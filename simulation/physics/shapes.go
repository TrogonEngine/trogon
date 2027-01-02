//god3:sim

package physics

import (
	"math"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// shape is a collider or character in world space: a box, a triangle of
// a mesh collider, a convex hull, a compound, or a rounded segment.
type shape struct {
	id      uuid.UUID
	box     bool
	deck    bool // static box owned by a ground
	tri     bool // a triangle a-b-c
	trigger bool
	char    bool // a character
	layer   uint32
	mask    uint32 // a trigger's or a rigid body's mask
	turn    quat   // a kinematic collider's rotation, whatever its shape
	// Boxes, hulls and compounds share a center and rotation.
	cvx    *convex
	parts  *compound
	center vec3
	rot    quat
	half   vec3
	// Rounded segment, or triangle.
	a, b, c vec3
	radius  float32
	// A static mesh collider, in space.scan only, before its triangles are
	// added to the statics: its mesh and the mesh's loaded revision (0:
	// not loaded), at center and rot, scaled by half.
	isMesh bool
	mesh   uuid.UUID
	rev    uint32
	// A hull or a compound of a mesh: what the plugin builds from mesh at
	// rev, scaled by half; until then, at the mesh's origin with no cvx or
	// parts.
	fromMesh uint8
	// World-space bounds.
	lo, hi vec3
}

// bounds sets the shape's world-space bounding box.
func (s *shape) bounds() {
	if s.parts != nil {
		s.partsBounds()
		return
	}
	if s.cvx != nil {
		s.hullBounds()
		return
	}

	if s.tri {
		s.lo, s.hi = vmin(vmin(s.a, s.b), s.c), vmax(vmax(s.a, s.b), s.c)
		return
	}
	if !s.box {
		r := vec3{s.radius, s.radius, s.radius}
		s.lo, s.hi = sub(vmin(s.a, s.b), r), add(vmax(s.a, s.b), r)
		return
	}
	if s.rot == (quat{W: 1}) && finite3(s.half) {
		// The three identity columns contribute exactly one extent per
		// axis. Include the zero accumulator for negative zero extents.
		e := add(vec3{}, s.half)
		s.lo, s.hi = sub(s.center, e), add(s.center, e)
		return
	}
	var e vec3
	for j := range 3 {
		var axis vec3
		axis[j] = 1
		c := rotate(s.rot, axis) // column j of the rotation
		for i := range 3 {
			e[i] += float32(abs(c[i]) * s.half[j])
		}
	}
	s.lo, s.hi = sub(s.center, e), add(s.center, e)
}

func abs(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

// overlaps reports whether two bounding boxes overlap.
func overlaps(alo, ahi, blo, bhi vec3) bool {
	return alo[0] <= bhi[0] && blo[0] <= ahi[0] && alo[1] <= bhi[1] && blo[1] <= ahi[1] && alo[2] <= bhi[2] && blo[2] <= ahi[2]
}

// Like overlaps, but read bounds directly from the BVH and dynamic lists.
// Check the ground plane first since characters often share a height.
func overlapInPlace(alo, ahi, blo, bhi *vec3) bool {
	return alo[2] <= bhi[2] && blo[2] <= ahi[2] &&
		alo[0] <= bhi[0] && blo[0] <= ahi[0] &&
		alo[1] <= bhi[1] && blo[1] <= ahi[1]
}

// contact is the result of a distance query between a rounded segment
// (the query) and a shape.
type contact struct {
	dist   float32 // between the surfaces; negative when they overlap
	normal vec3    // unit, from the shape towards the query
	point  vec3    // on the shape's surface
}

// distance returns the contact between the rounded segment p-q of radius
// r and s.
func (s *shape) distance(p, q vec3, r float32) contact {
	if s.parts != nil {
		return s.partsDistance(p, q, r)
	}
	return s.distanceOne(p, q, r)
}

// distanceOne is distance for any shape but a compound.
func (s *shape) distanceOne(p, q vec3, r float32) contact {
	if s.cvx != nil {
		return segmentHull(p, q, r, s)
	}

	if s.box {
		return segmentBox(p, q, r, s.center, s.rot, s.half)
	}
	if s.tri {
		return segmentTriangle(p, q, r, s.a, s.b, s.c)
	}
	c1, c2 := closestSegments(p, q, s.a, s.b)
	n, d := normalize(sub(c1, c2))
	if d == 0 {
		n = vec3{0, 1, 0}
	}
	return contact{dist: d - r - s.radius, normal: n, point: madd(c2, n, s.radius)}
}

const segmentEpsilon = 1e-12

// closestSegments returns the closest points of segments p1-q1 and p2-q2
// (Ericson, Real-Time Collision Detection, 5.1.9).
func closestSegments(p1, q1, p2, q2 vec3) (vec3, vec3) {
	d1, d2, r := sub(q1, p1), sub(q2, p2), sub(p1, p2)
	a, e, f := dot(d1, d1), dot(d2, d2), dot(d2, r)
	var s, t float32
	switch {
	case a <= segmentEpsilon && e <= segmentEpsilon:
		return p1, p2
	case a <= segmentEpsilon:
		t = clampSegmentParam(f / e)
	default:
		c := dot(d1, r)
		if e <= segmentEpsilon {
			s = clampSegmentParam(-c / a)
		} else {
			b := dot(d1, d2)
			denom := float32(a*e) - float32(b*b)
			if denom > segmentEpsilon {
				s = clampSegmentParam((float32(b*f) - float32(c*e)) / denom)
			}
			t = (float32(b*s) + f) / e
			if t < 0 {
				t, s = 0, clampSegmentParam(-c/a)
			} else if t > 1 {
				t, s = 1, clampSegmentParam((b-c)/a)
			}
		}
	}
	return madd(p1, d1, s), madd(p2, d2, t)
}

// Clamp a segment parameter to [0,1]. Comparisons avoid min/max in
// the usual case. Match max(+0, min(1, x)) for -0 and, on overflow in
// the projection, preserve the original handling of NaNs.
func clampSegmentParam(x float32) float32 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	if x > 0 {
		return x
	}
	// Only a NaN fails all three comparisons.
	return clamp(x, 0, 1)
}

// Match only the canonical identity. A negative zero in a quaternion
// component can change the signs of the zeros in the cross products.
func identityBoxRotation(rot quat) bool {
	return rot.W == 1 && math.Float32bits(rot.V[0])|math.Float32bits(rot.V[1])|math.Float32bits(rot.V[2]) == 0
}

// segmentBox returns the contact between the rounded segment p-q of radius
// r and a box.
func segmentBox(p, q vec3, r float32, center vec3, rot quat, half vec3) contact {
	lp, lq := sub(p, center), sub(q, center)
	// For finite coordinates both rotations by this identity leave every
	// nonzero value intact and turn -0 into +0. Adding zero reproduces
	// that rounding, including for the normal and point below.
	aligned := identityBoxRotation(rot)
	if aligned && finite3(lp) && finite3(lq) {
		lp, lq = add(lp, vec3{}), add(lq, vec3{})
	} else {
		lp, lq = unrotate(rot, lp), unrotate(rot, lq)
	}
	var n, c vec3
	var dist float32
	if segmentHitsBox(lp, lq, half) {
		best, bestAxis, bestSign := boxPush(lp, lq, half, r)
		n[bestAxis] = bestSign
		// The contact point: the deepest segment point, on the box face.
		deep := lp
		if (lq[bestAxis]-lp[bestAxis])*bestSign < 0 {
			deep = lq
		}
		deep[bestAxis] = bestSign * half[bestAxis]
		c = clampBox(deep, half)
		dist = -best
	} else {
		x := closestBoxPoint(lp, sub(lq, lp), half)
		c = clampBox(x, half)
		n, dist = normalize(sub(x, c))
		dist -= r
	}
	if aligned && finite3(n) && finite3(c) {
		return contact{dist: dist, normal: add(n, vec3{}), point: add(center, add(c, vec3{}))}
	}
	return contact{dist: dist, normal: rotate(rot, n), point: add(center, rotate(rot, c))}
}

func boxPush(lp, lq, half vec3, r float32) (float32, int, float32) {
	best, bestAxis, bestSign := float32(0), 0, float32(1)
	for i := range 3 {
		lo, hi := min(lp[i], lq[i]), max(lp[i], lq[i])
		if push := half[i] + r - lo; i == 0 || push < best {
			best, bestAxis, bestSign = push, i, 1
		}
		if push := hi + half[i] + r; push < best {
			best, bestAxis, bestSign = push, i, -1
		}
	}
	return best, bestAxis, bestSign
}

func closestBoxPoint(lp, d, half vec3) vec3 {
	// Apart: the squared distance from the segment to the box is convex in
	// the segment parameter; a fixed number of golden-section steps finds
	// its minimum the same way every time.
	if d == (vec3{}) {
		// A sphere: the segment is one point, which madd(lp, d, t) gives
		// bit for bit for every t the search could end on.
		return madd(lp, d, 0)
	}
	// Each axis starts inside its slab or moves away from it. No
	// coordinate can get closer, even after rounding. The search prefers
	// t=0 on ties. At t=1 we must rule out ties first.
	if startsClosest(lp[0], d[0], half[0]) && startsClosest(lp[1], d[1], half[1]) &&
		startsClosest(lp[2], d[2], half[2]) && finite3(d) {
		return madd(lp, d, 0)
	}
	f := func(t float32) float32 {
		x := slabGap(lp[0]+float32(d[0]*t), half[0])
		y := slabGap(lp[1]+float32(d[1]*t), half[1])
		z := slabGap(lp[2]+float32(d[2]*t), half[2])
		return float32(x*x) + float32(y*y) + float32(z*z)
	}
	// From the other end, the same slab test means every squared gap
	// is nonincreasing as t approaches 1, even with float32 rounding.
	// Beating the previous representable t then beats every earlier t.
	// On a tie, keep the search below to recover the original point.
	const beforeEnd float32 = 1 - 0x1p-24
	last := madd(lp, d, 1)
	if startsClosest(last[0], -d[0], half[0]) && startsClosest(last[1], -d[1], half[1]) &&
		startsClosest(last[2], -d[2], half[2]) && f(1) < f(beforeEnd) {
		return last
	}
	lo, hi := float32(0), float32(1)
	const g = 0.618034
	m1, m2 := hi-float32(g*(hi-lo)), lo+float32(g*(hi-lo))
	f1, f2 := f(m1), f(m2)
	for range 40 {
		if f1 <= f2 {
			hi, m2, f2 = m2, m1, f1
			m1 = hi - float32(g*(hi-lo))
			f1 = f(m1)
		} else {
			lo, m1, f1 = m1, m2, f2
			m2 = lo + float32(g*(hi-lo))
			f2 = f(m2)
		}
	}
	t := (lo + hi) / 2
	best := f(t)
	if first := f(0); first <= best {
		t, best = 0, first
	}
	if f(1) < best {
		t = 1
	}
	return madd(lp, d, t)
}

func startsClosest(p, d, half float32) bool {
	return !(p > half && d < 0 || p < -half && d > 0)
}

// The distance to [-half, half] is the magnitude of x-clamp(x,-half,half).
// Clear the sign bit before subtracting so only one face needs testing.
func slabGap(x, half float32) float32 {
	gap := math.Float32frombits(math.Float32bits(x)&0x7fffffff) - half
	if gap < 0 {
		return 0
	}
	return gap
}

// Boolean queries need neither a world-space normal nor a contact point.
// Keep the same float32 square root and tiny-length rule as normalize.
func withinRadius(d2, r float32) bool {
	d := sqrt(d2)
	if d < 1e-12 {
		d = 0
	}
	return d < r
}

func roundedBoxOverlap(box, rounded *shape) bool {
	p := unrotate(box.rot, sub(rounded.a, box.center))
	q := p
	if !sameVector(&rounded.a, &rounded.b) {
		q = unrotate(box.rot, sub(rounded.b, box.center))
	}
	half, r := box.half, rounded.radius
	if segmentHitsBox(p, q, half) {
		push, _, _ := boxPush(p, q, half, r)
		return push > 0
	}
	d := sub(q, p)
	if d == (vec3{}) {
		return withinRadius(dist2Box(p, half), r)
	}
	// The contact search always considers both endpoints. Reconstruct
	// its rounded endpoint rather than using q: p+(q-p) can differ.
	last := madd(p, d, 1)
	if finite3(last) && finite3(d) {
		if withinRadius(dist2Box(p, half), r) || withinRadius(dist2Box(last, half), r) {
			return true
		}
		// For 0 <= t <= 1 every rounded coordinate lies between the
		// endpoints. The distance between the two AABBs is a lower bound.
		gap := vec3{
			intervalGap(p[0], last[0], half[0]),
			intervalGap(p[1], last[1], half[1]),
			intervalGap(p[2], last[2], half[2]),
		}
		if !withinRadius(dot(gap, gap), r) {
			return false
		}
	}
	return withinRadius(dist2Box(closestBoxPoint(p, d, half), half), r)
}

func clampBox(x, half vec3) vec3 {
	return vec3{clamp(x[0], -half[0], half[0]), clamp(x[1], -half[1], half[1]), clamp(x[2], -half[2], half[2])}
}

func dist2Box(x, half vec3) float32 {
	gx, gy, gz := slabGap(x[0], half[0]), slabGap(x[1], half[1]), slabGap(x[2], half[2])
	return float32(gx*gx) + float32(gy*gy) + float32(gz*gz)
}

// intervalGap returns the separation between finite endpoints a and b
// taken as an interval and the box slab [-half,half].
func intervalGap(a, b, half float32) float32 {
	if a > b {
		a, b = b, a
	}
	if a > half {
		return a - half
	}
	if b < -half {
		return -half - b
	}
	return 0
}

// segmentHitsBox reports whether the segment p-q meets the box [-half,
// half] (slab test).
func segmentHitsBox(p, q, half vec3) bool {
	d := sub(q, p)
	t0, t1 := float32(0), float32(1)
	for i := range 3 {
		if abs(d[i]) < 1e-12 {
			if p[i] < -half[i] || p[i] > half[i] {
				return false
			}
			continue
		}
		inv := 1 / d[i]
		a, b := (-half[i]-p[i])*inv, (half[i]-p[i])*inv
		if a > b {
			a, b = b, a
		}
		t0, t1 = max(t0, a), min(t1, b)
		if t0 > t1 {
			return false
		}
	}
	return true
}

// rayCast returns where a ray from o along the unit direction d first
// meets s, within maxDist. A ray starting inside hits at 0, with the
// normal facing back along the ray.
func (s *shape) rayCast(o, d vec3, maxDist float32) (float32, vec3, bool) {
	if s.parts != nil {
		return s.partsRay(o, d, maxDist)
	}
	return s.rayOne(o, d, maxDist)
}

// rayOne is rayCast for any shape but a compound.
func (s *shape) rayOne(o, d vec3, maxDist float32) (float32, vec3, bool) {
	if s.cvx != nil {
		return rayHull(o, d, maxDist, s)
	}

	if s.box {
		return rayBox(o, d, maxDist, s.center, s.rot, s.half)
	}
	if s.tri {
		return rayTriangle(o, d, maxDist, s.a, s.b, s.c)
	}
	return rayCapsule(o, d, maxDist, s.a, s.b, s.radius)
}

func rayBox(o, d vec3, maxDist float32, center vec3, rot quat, half vec3) (float32, vec3, bool) {
	lo, ld := unrotate(rot, sub(o, center)), unrotate(rot, d)
	t0, t1 := float32(0), maxDist
	axis, sign := -1, float32(0)
	for i := range 3 {
		if abs(ld[i]) < 1e-12 {
			if lo[i] < -half[i] || lo[i] > half[i] {
				return 0, vec3{}, false
			}
			continue
		}
		inv := 1 / ld[i]
		a, b := (-half[i]-lo[i])*inv, (half[i]-lo[i])*inv
		sg := float32(-1) // entering through the -i face
		if a > b {
			a, b, sg = b, a, 1
		}
		if a > t0 {
			t0, axis, sign = a, i, sg
		}
		t1 = min(t1, b)
		if t0 > t1 {
			return 0, vec3{}, false
		}
	}
	if axis < 0 { // inside
		return 0, neg(d), true
	}
	var n vec3
	n[axis] = sign
	return t0, rotate(rot, n), true
}

func rayCapsule(o, d vec3, maxDist float32, a, b vec3, r float32) (float32, vec3, bool) {
	r2 := float32(r * r)
	c1, c2 := closestSegments(o, o, a, b)
	if w := sub(c1, c2); dot(w, w) <= r2 {
		return 0, neg(d), true
	}
	best, bestN, hit := maxDist, vec3{}, false
	// Far away the square of the distance leaves no room for that of the
	// radius: solve from where the ray passes the middle.
	mid := dot(sub(scale(add(a, b), 0.5), o), d)
	near := madd(o, d, mid)
	sphere := func(c vec3) {
		if dot(sub(o, c), d) > 0 {
			return // going away from it
		}
		m := sub(near, c)
		bb := dot(m, d)
		disc := float32(bb*bb) - (dot(m, m) - r2)
		if disc < 0 {
			return
		}
		at := -bb - sqrt(disc)
		if t := mid + at; t >= 0 && t <= best {
			best, bestN, hit = t, scale(madd(m, d, at), 1/r), true
		}
	}
	sphere(a)
	sphere(b)
	u, l := normalize(sub(b, a))
	if l > 0 {
		m := sub(near, a)
		dp := madd(d, u, -dot(d, u))
		mp := madd(m, u, -dot(m, u))
		A, B, C := dot(dp, dp), dot(mp, dp), dot(mp, mp)-r2
		if A > 1e-12 {
			if disc := float32(B*B) - float32(A*C); disc >= 0 {
				at := (-B - sqrt(disc)) / A
				x := madd(m, d, at)
				if t, s := mid+at, dot(x, u); t >= 0 && t <= best && s >= 0 && s <= l {
					best, bestN, hit = t, scale(madd(x, u, -s), 1/r), true
				}
			}
		}
	}
	return best, bestN, hit
}

// What a shape of a mesh is.
const (
	meshHull  = 1
	meshParts = 2
)

// unbuilt reports whether s is a hull or a compound of a mesh that the
// plugin has not built: its mesh is loading, missing or flat.
func (s *shape) unbuilt() bool { return s.fromMesh != 0 && s.cvx == nil && s.parts == nil }

// equal reports whether the shapes are the same.
func (s *shape) equal(o *shape) bool {
	if *s == *o {
		return true
	}
	if !s.sameSolid(o) {
		return false
	}
	c := *o
	c.cvx, c.parts = s.cvx, s.parts
	return *s == c
}

// sameSolid reports whether both have the same hull or compound, or none.
// One of a mesh may have been built twice: a restored world has the one
// from then, and the mesh's cache does not keep every scale.
func (s *shape) sameSolid(o *shape) bool {
	if s.cvx == o.cvx && s.parts == o.parts {
		return true
	}
	return s.fromMesh != 0 && s.fromMesh == o.fromMesh && s.mesh == o.mesh && s.rev == o.rev && s.half == o.half &&
		s.unbuilt() == o.unbuilt()
}

// fromCollider builds a shape from a collider at a global transform. A
// mesh collider becomes a record (isMesh) with no bounds; rev is left 0.
func fromCollider(s *shape, c *physics.Collider, pos vec3, rot quat, scl vec3) {
	if rot != (quat{W: 1}) {
		rot = normQuat(rot)
	}
	*s = shape{trigger: c.Trigger, layer: c.Layer, mask: c.Mask}
	center := add(pos, rotate(rot, mul(c.Center, scl)))
	switch c.Shape {
	case physics.ShapeMesh:
		s.isMesh, s.mesh, s.center, s.rot, s.half = true, c.Mesh, center, rot, scl
		s.lo, s.hi = center, center
		return
	case physics.ShapeHull, physics.ShapeCompound:
		s.fromMesh, s.mesh, s.center, s.rot, s.half = meshHull, c.Mesh, center, rot, scl
		if c.Shape == physics.ShapeCompound {
			s.fromMesh = meshParts
		}
		s.lo, s.hi = center, center
		return
	case physics.ShapeBox:
		s.box, s.center, s.rot, s.half = true, center, rot, vec3{abs(c.HalfExtents[0] * scl[0]), abs(c.HalfExtents[1] * scl[1]), abs(c.HalfExtents[2] * scl[2])}
		s.radius = 0
	default:
		m := max(abs(scl[0]), abs(scl[1]), abs(scl[2]))
		s.radius = c.Radius * m
		s.a, s.b = center, center
		if c.Shape == physics.ShapeCapsule {
			h := rotate(rot, vec3{0, float32(c.Height*m) / 2, 0})
			s.a, s.b = sub(center, h), add(center, h)
		}
	}
	s.bounds()
}

// characterShape builds the capsule of a character body whose feet are at
// pos.
func characterShape(s *shape, c *physics.CharacterBody, pos vec3) {
	*s = shape{char: true, layer: c.Layer, mask: c.Mask}
	s.radius = c.Radius
	s.a = add(pos, vec3{0, c.Radius, 0})
	s.b = add(s.a, vec3{0, c.Height, 0})
	s.bounds()
}

// shapesOverlap reports whether two shapes overlap; touching does not
// count. Rounded shapes use the same distance test as sweeps. For two
// oriented boxes the separating axes are their six face normals and the
// nine pairwise edge cross products. A triangle is a surface: a shape
// wholly on one side of it, or inside a closed mesh, does not overlap it.
func shapesOverlap(a, b *shape) bool {
	if a.parts != nil || b.parts != nil {
		return partsOverlap(a, b)
	}
	return overlapOne(a, b)
}

// overlapOne is shapesOverlap where neither shape is a compound.
func overlapOne(a, b *shape) bool {
	switch {
	case a.cvx != nil:
		return hullOverlap(a, b)
	case b.cvx != nil:
		return hullOverlap(b, a)
	}

	if a.tri {
		if b.tri {
			return trianglesOverlap(a, b)
		}
		a, b = b, a
	}
	if b.tri {
		if !a.box {
			return b.distance(a.a, a.b, a.radius).dist < 0
		}
		return triangleInBox(a, b)
	}
	if !b.box {
		if a.box {
			return roundedBoxOverlap(a, b)
		}
		return a.distance(b.a, b.b, b.radius).dist < 0
	}
	if !a.box {
		return roundedBoxOverlap(b, a)
	}
	var ax, bx [3]vec3
	for i := range 3 {
		var v vec3
		v[i] = 1
		ax[i], bx[i] = rotate(a.rot, v), rotate(b.rot, v)
	}
	d := sub(b.center, a.center)
	separated := func(n vec3) bool {
		if dot(n, n) == 0 {
			return false
		}
		var radius float32
		for i := range 3 {
			radius += float32(a.half[i] * abs(dot(n, ax[i])))
			radius += float32(b.half[i] * abs(dot(n, bx[i])))
		}
		return abs(dot(d, n)) >= radius
	}
	for i := range 3 {
		if separated(ax[i]) || separated(bx[i]) {
			return false
		}
		for j := range 3 {
			if separated(cross(ax[i], bx[j])) {
				return false
			}
		}
	}
	return true
}

// triangleInBox tests the three box axes, the face normal and each
// triangle edge crossed with each box axis, all in the box frame.
func triangleInBox(box, tri *shape) bool {
	local := func(p vec3) vec3 { return unrotate(box.rot, sub(p, box.center)) }
	a, b, c := local(tri.a), local(tri.b), local(tri.c)
	separated := func(n vec3) bool {
		if dot(n, n) == 0 {
			return false
		}
		r := dot(box.half, vec3{abs(n[0]), abs(n[1]), abs(n[2])})
		x, y, z := dot(n, a), dot(n, b), dot(n, c)
		return min(x, y, z) >= r || max(x, y, z) <= -r
	}
	edges := [3]vec3{sub(b, a), sub(c, b), sub(a, c)}
	if separated(cross(edges[0], edges[1])) {
		return false
	}
	for i := range 3 {
		var axis vec3
		axis[i] = 1
		if separated(axis) {
			return false
		}
		for _, edge := range edges {
			if separated(cross(axis, edge)) {
				return false
			}
		}
	}
	return true
}

// trianglesOverlap tests the two face normals, the nine edge pairs' cross
// products and each edge crossed with its own face normal (which separates
// coplanar triangles). Coplanar triangles only touch: a surface has no
// thickness.
func trianglesOverlap(s, t *shape) bool {
	p := [3]vec3{s.a, s.b, s.c}
	q := [3]vec3{t.a, t.b, t.c}
	separated := func(n vec3) bool {
		if dot(n, n) == 0 {
			return false
		}
		pl, ph := dot(n, p[0]), dot(n, p[0])
		ql, qh := dot(n, q[0]), dot(n, q[0])
		for i := 1; i < 3; i++ {
			x, y := dot(n, p[i]), dot(n, q[i])
			pl, ph, ql, qh = min(pl, x), max(ph, x), min(ql, y), max(qh, y)
		}
		return ph <= ql || qh <= pl
	}
	pe := [3]vec3{sub(p[1], p[0]), sub(p[2], p[1]), sub(p[0], p[2])}
	qe := [3]vec3{sub(q[1], q[0]), sub(q[2], q[1]), sub(q[0], q[2])}
	pn, qn := cross(pe[0], pe[1]), cross(qe[0], qe[1])
	if separated(pn) || separated(qn) {
		return false
	}
	for i := range 3 {
		for j := range 3 {
			if separated(cross(pe[i], qe[j])) {
				return false
			}
		}
		if separated(cross(pn, pe[i])) || separated(cross(qn, qe[i])) {
			return false
		}
	}
	return true
}
