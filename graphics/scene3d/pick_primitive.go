package scene3d

// Clip against both depth planes in homogeneous space. The line may
// start behind the eye, where projecting it directly would reverse it.
func clipSegment(a, b Vec4) (float32, float32, bool) {
	lo, hi := float32(0), float32(1)
	for _, sign := range [2]float32{1, -1} {
		u, v := a[3]+sign*a[2], b[3]+sign*b[2]
		if u < 0 && v < 0 {
			return 0, 0, false
		}
		if u < 0 {
			lo = max(lo, u/(u-v))
		}
		if v < 0 {
			hi = min(hi, u/(u-v))
		}
	}
	return lo, hi, lo <= hi
}

func (c *Camera) pickPrimitive(d drawItem, x, y, width, height float32, origin, ray Vec3, out *intersections) {
	g := d.geometry
	model := d.transform
	if c.OrthoHeight <= 0 {
		// World rays use a camera at zero looking along the ray.
		for i := range 3 {
			model[12+i] -= origin[i] - c.Position[i]
		}
	}
	matrix := c.projection(width/height, false).Mul4(c.view()).Mul4(model)
	radius := absSize(d.mat.screenSize) * .5
	pixel := func(p Vec4) Vec2 { return Vec2{(p[0]/p[3] - x) * width * .5, (p[1]/p[3] - y) * height * .5} }
	f, _, _ := c.basis()
	cosine := ray.Dot(f)
	for i := range g.Points() + g.Lines() {
		a, b := g.endpoints(i)
		p := matrix.Mul4x1(g.point(a).Vec4(1))
		var u float32
		if g.primitive == PointList {
			if p[3] <= 0 || absSize(p[2]) > p[3] {
				continue
			}
			delta := pixel(p)
			if absSize(delta[0]) > radius || absSize(delta[1]) > radius {
				continue
			}
		} else {
			q := matrix.Mul4x1(g.point(b).Vec4(1))
			lo, hi, ok := clipSegment(p, q)
			if !ok {
				continue
			}
			start, end := p.Add(q.Sub(p).Mul(lo)), p.Add(q.Sub(p).Mul(hi))
			if start[3] <= 0 || end[3] <= 0 {
				continue
			}
			at := pixel(start)
			axis := pixel(end).Sub(at)
			if axis.LenSqr() < 1e-14 {
				continue
			}
			t := -at.Dot(axis) / axis.LenSqr()
			if t < 0 || t > 1 || at.Add(axis.Mul(t)).LenSqr() > radius*radius {
				continue
			}
			// Undo perspective interpolation before sampling position and UV.
			u = lo + (hi-lo)*t*start[3]/((1-t)*end[3]+t*start[3])
		}
		v := g.point(a).Mul(1 - u).Add(g.point(b).Mul(u))
		pos := d.transform.Mul4x1(v.Vec4(1)).Vec3()
		dist := pos.Sub(origin).Dot(f) / cosine
		if out.accepts(dist) {
			out.add(d.primitiveHit(i, a, b, u, pos, ray, dist, pos.Sub(origin).Cross(ray).Len()))
		}
	}
}

func (d drawItem) primitiveHit(i int, a, b uint32, u float32, pos, ray Vec3, dist, gap float32) Hit {
	g := d.geometry
	uv := func(j uint32) Vec2 { k := int(j)*stride + 6; return Vec2(g.vertices[k : k+2]) }
	h := Hit{Object: d.object, Distance: dist, DistanceToRay: gap, Point: pos, Normal: ray.Mul(-1),
		Barycentric: Vec3{1 - u, u, 0}, UV: uv(a).Mul(1 - u).Add(uv(b).Mul(u)), Face: i, Primitive: g.primitive,
		Indices: [3]uint32{a, b}, HasUV1: g.uv1 != nil}
	if h.HasUV1 {
		h.UV1 = g.uv1[a].Mul(1 - u).Add(g.uv1[b].Mul(u))
	}
	if g.primitive == PointList {
		h.Indices[1] = 0
	}
	return h
}

// Intersect the segment's parameter interval with a slab in world units.
func clipInterval(lo, hi *float32, start, delta, near, far float32) bool {
	if delta == 0 {
		return start >= near && (far == 0 || start <= far)
	}
	t := (near - start) / delta
	if delta > 0 {
		*lo = max(*lo, t)
		if far != 0 {
			*hi = min(*hi, (far-start)/delta)
		}
	} else {
		*hi = min(*hi, t)
		if far != 0 {
			*lo = max(*lo, (far-start)/delta)
		}
	}
	return *lo <= *hi
}

// In world space use the actual posed endpoints. A nonuniformly scaled
// mesh still has a circular selection radius about each segment.
func (c *Camera) pickRadius(d drawItem, origin, ray Vec3, radius float32, out *intersections) {
	g := d.geometry
	forward, _, _ := c.basis()
	position := func(i uint32) Vec3 { return d.transform.Mul4x1(g.point(i).Vec4(1)).Vec3() }
	for i := range g.Points() + g.Lines() {
		a, b := g.endpoints(i)
		start := position(a)
		offset := start.Sub(origin)
		dist := offset.Dot(ray)
		u := float32(0)
		if a == b {
			depth := offset.Dot(forward)
			if depth < c.Near || c.Far > 0 && depth > c.Far {
				continue
			}
		} else {
			delta := position(b).Sub(start)
			along := delta.Dot(ray)
			lo, hi := float32(0), float32(1)
			if !clipInterval(&lo, &hi, dist, along, out.Near, out.Far) ||
				!clipInterval(&lo, &hi, offset.Dot(forward), delta.Dot(forward), c.Near, c.Far) {
				continue
			}
			// Project onto the plane normal to the ray. When the segment
			// projects to one point, choose the nearer endpoint.
			cross := delta.Cross(ray)
			if length := cross.LenSqr(); length > 0 {
				u = min(hi, max(lo, -offset.Cross(ray).Dot(cross)/length))
			} else if along < 0 {
				u = hi
			} else {
				u = lo
			}
			start = start.Add(delta.Mul(u))
			offset = offset.Add(delta.Mul(u))
			dist += along * u
		}
		if !out.accepts(dist) {
			continue
		}
		if gap := offset.Cross(ray).Len(); gap <= radius {
			out.add(d.primitiveHit(i, a, b, u, start, ray, dist, gap))
		}
	}
}
