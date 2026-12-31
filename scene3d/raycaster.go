package scene3d

import (
	"cmp"
	"slices"
)

// Raycaster finds visible primitives in order of increasing distance.
// The zero value accepts all layers and distances and uses the rendered
// point and line sizes. All queries reuse dst, replacing its contents.
type Raycaster struct {
	// Near and Far clip along the normalized ray in world units, inclusive.
	// A zero Far has no upper bound. Viewport queries also clip to the camera.
	Near, Far float32
	// Layers selects meshes with at least one matching PickLayers bit.
	// Zero accepts all layers. Filter, if set, runs on matching leaves
	// before deformation. Do not change the scene during a query.
	Layers uint32
	Filter func(*Object) bool
	// Positive thresholds replace the screen-space test with a radius
	// in world units, including the endpoints of line segments.
	PointThreshold, LineThreshold float32
	// Limit keeps the nearest N hits. Zero returns every hit.
	Limit int
}

func (r Raycaster) valid() bool {
	return r.Limit >= 0 && finite(r.Near) && r.Near >= 0 &&
		finite(r.Far) && (r.Far == 0 || r.Far >= r.Near) &&
		finite(r.PointThreshold) && r.PointThreshold >= 0 &&
		finite(r.LineThreshold) && r.LineThreshold >= 0
}

func (r Raycaster) includes(o *Object) bool {
	mask := o.PickLayers
	if mask == 0 {
		mask = 1
	}
	return (r.Layers == 0 || mask&r.Layers != 0) && (r.Filter == nil || r.Filter(o))
}

func (s *Scene) pickHeight() float32 {
	if s.viewportHeight <= 0 {
		return 720
	}
	return float32(s.viewportHeight)
}

// Intersect uses normalized viewport coordinates and the last rendered
// frame height (720 before rendering). Equal distances keep traversal order.
func (r Raycaster) Intersect(s *Scene, x, y, aspect float32, dst []Hit) []Hit {
	h := s.pickHeight()
	return r.viewport(s, x, y, h*aspect, h, dst)
}

// IntersectViewport uses explicit framebuffer dimensions for pixel sizes.
func (r Raycaster) IntersectViewport(s *Scene, x, y float32, width, height int, dst []Hit) []Hit {
	return r.viewport(s, x, y, float32(width), float32(height), dst)
}

func (r Raycaster) viewport(s *Scene, x, y, width, height float32, dst []Hit) []Hit {
	if !r.valid() || width <= 0 || height <= 0 || !finite(width) || !finite(height) || !finite(x) || !finite(y) {
		return dst[:0]
	}
	s.syncCamera()
	origin, direction := s.Camera.Ray(x, y, width/height)
	return r.cast(s, &s.Camera, x, y, width, height, origin, direction, dst)
}

// IntersectRay casts a world-space ray. Direction need not be normalized.
// When a threshold is zero, screen-sized primitives use a square 90 degree
// projection with the last rendered height. LOD and billboards use s.Camera.
func (r Raycaster) IntersectRay(s *Scene, origin, direction Vec3, dst []Hit) []Hit {
	if !r.valid() {
		return dst[:0]
	}
	for i := range 3 {
		if !finite(origin[i]) || !finite(direction[i]) {
			return dst[:0]
		}
	}
	if n := direction.LenSqr(); !finite(n) || n < 1e-20 {
		return dst[:0]
	}
	height := s.pickHeight()
	ray := direction.Normalize()
	// Keep the direction independent of origin. Adding a unit direction
	// to a distant origin can round the target back to the origin.
	c := Camera{Target: ray, FOV: 90, Far: 1e20}
	return r.cast(s, &c, 0, 0, height, height, origin, ray, dst)
}

type intersections struct {
	Raycaster
	hits  []Hit
	bound float32
}

func (out *intersections) accepts(distance float32) bool {
	if !finite(distance) || distance <= 0 || distance < out.Near {
		return false
	}
	if out.Limit > 0 && len(out.hits) >= out.Limit {
		// Earlier hits at the cutoff win ties.
		return distance < out.bound
	}
	return out.Far == 0 || distance <= out.Far
}

func (out *intersections) add(h Hit) {
	if out.Limit == 1 {
		out.hits = append(out.hits[:0], h)
		out.bound = h.Distance
		return
	}
	out.hits = append(out.hits, h)
	// Tighten the BVH distance bound in batches. Even for a dense point
	// cloud a bounded query holds at most twice the requested hit count.
	if n, k := len(out.hits), out.Limit; k > 0 && (n == k || n-k >= k) {
		out.order()
		out.bound = out.hits[k-1].Distance
	}
}

func (out *intersections) order() {
	if len(out.hits) <= 1 {
		return
	}
	slices.SortStableFunc(out.hits, func(a, b Hit) int { return cmp.Compare(a.Distance, b.Distance) })
	if out.Limit > 0 && len(out.hits) > out.Limit {
		clear(out.hits[out.Limit:])
		out.hits = out.hits[:out.Limit]
	}
}

func (r Raycaster) cast(s *Scene, c *Camera, x, y, width, height float32, origin, ray Vec3, dst []Hit) []Hit {
	out := intersections{Raycaster: r, hits: dst[:0], bound: r.Far}
	f, _, _ := c.basis()
	cosine := ray.Dot(f)
	s.drawables(func(d drawItem) {
		if !r.includes(d.object) {
			return
		}
		if d.object.deformable() {
			d.geometry = d.object.posed()
		}
		g := d.geometry
		if g.primitive != TriangleList {
			threshold := r.LineThreshold
			if g.primitive == PointList {
				threshold = r.PointThreshold
			}
			if threshold > 0 {
				lo, hi := g.box(d.transform)
				pad := Vec3{threshold, threshold, threshold}
				if rayBox(origin, ray, lo.Sub(pad), hi.Add(pad), out.bound) {
					c.pickRadius(d, origin, ray, threshold, &out)
				}
			} else {
				c.pickPrimitive(d, x, y, width, height, origin, ray, &out)
			}
			return
		}
		lo, hi := g.box(d.transform)
		if !rayBox(origin, ray, lo, hi, out.bound) {
			return
		}
		mirrored := d.transform.Det() < 0
		pos := func(i uint32) Vec3 { return d.transform.Mul4x1(g.point(i).Vec4(1)).Vec3() }
		for i := range g.candidates(d, origin, ray, &out.bound) {
			a := pos(g.indices[i])
			e1, e2 := pos(g.indices[i+1]).Sub(a), pos(g.indices[i+2]).Sub(a)
			h := ray.Cross(e2)
			det := e1.Dot(h)
			if det == 0 || !d.mat.DoubleSided && (det < 0) != mirrored {
				continue
			}
			v := origin.Sub(a)
			b := v.Dot(h) / det
			if b < 0 || b > 1 {
				continue
			}
			q := v.Cross(e1)
			t := ray.Dot(q) / det
			if t < 0 || b+t > 1 {
				continue
			}
			dist := e2.Dot(q) / det
			depth := dist * cosine
			if !out.accepts(dist) || depth < c.Near || c.Far > 0 && depth > c.Far {
				continue
			}
			hit := Hit{Object: d.object, Distance: dist, Face: i / 3, Point: origin.Add(ray.Mul(dist)),
				Barycentric: Vec3{1 - b - t, b, t}, Indices: [3]uint32(g.indices[i:]), HasUV1: g.uv1 != nil}
			var normal Vec3
			for j, w := range hit.Barycentric {
				index := hit.Indices[j]
				vertex := g.vertices[int(index)*stride:]
				normal = normal.Add(Vec3(vertex[3:6]).Mul(w))
				hit.UV = hit.UV.Add(Vec2(vertex[6:8]).Mul(w))
				if hit.HasUV1 {
					hit.UV1 = hit.UV1.Add(g.uv1[index].Mul(w))
				}
			}
			hit.Normal = unit(d.transform.Inv().Transpose().Mul4x1(normal.Vec4(0)).Vec3(), unit(e1.Cross(e2), Vec3{0, 1, 0}))
			if hit.Normal.Dot(ray) > 0 {
				hit.Normal = hit.Normal.Mul(-1)
			}
			out.add(hit)
		}
	})
	out.order()
	if len(out.hits) < len(dst) {
		clear(dst[len(out.hits):])
	}
	return out.hits
}
