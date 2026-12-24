package meshopt

import (
	"cmp"
	"math"
	"slices"
)

// Meshlet is a cluster of triangles: a range of the reordered index list,
// with culling data.
//
// The normal cone follows meshoptimizer's convention. The meshlet is
// back-facing for a viewer at eye, so every triangle faces away from eye,
// when
//
//	dot(normalize(ConeApex-eye), ConeAxis) >= ConeCutoff
//
// The apex is the point on the line through Center along -ConeAxis that
// lies behind every triangle's plane; it equals Center when Center is
// already behind all of them, as for any convex cluster, and then the
// test above reads dot(normalize(Center-eye), ConeAxis) >= ConeCutoff.
// Without the apex, a conservative test from the bounding sphere is
//
//	dot(Center-eye, ConeAxis) >= ConeCutoff*length(Center-eye) + Radius
//
// ConeCutoff is 1 and ConeAxis zero when no cone culling is possible (the
// normals spread too far); neither test then culls.
type Meshlet struct {
	FirstIndex, IndexCount uint32 // into the reordered list
	VertexCount            uint32 // distinct vertices referenced

	Center [3]float32 // bounding sphere center
	Radius float32    // bounding sphere radius

	ConeAxis   [3]float32 // unit average normal, or zero
	ConeCutoff float32    // sine of the normal cone's half-angle; 1 for no culling
	ConeApex   [3]float32 // apex of the culling cone
}

// BuildMeshlets groups triangles into meshlets of at most maxVerts
// distinct vertices and maxTris triangles (typical 64 and 124), greedily
// by adjacency and spatial locality, and returns the indices reordered so
// each meshlet's triangles are contiguous, plus the meshlets in order.
// Every input triangle appears once, with its winding kept. maxVerts
// below 3 counts as 3 and maxTris below 1 as 1.
//
// A meshlet grows from a seed by adding, each step, the candidate
// triangle that needs the fewest new vertices, then the one whose
// vertices have the fewest unused triangles left (finishing a vertex's
// fan saves repeating it in another meshlet), then the one whose centroid
// is nearest the meshlet's. The next seed is the unused
// neighbor nearest the finished meshlet, or else the first unused
// triangle in Morton order of centroids.
//
// BuildMeshlets panics on the malformed meshes [Simplify] panics on.
func BuildMeshlets(pos []float32, stride int, indices []uint32, maxVerts, maxTris int) (reordered []uint32, meshlets []Meshlet) {
	nv := checkInput(pos, stride, indices)
	maxVerts, maxTris = max(maxVerts, 3), max(maxTris, 1)
	nt := len(indices) / 3

	// Vertex -> triangles, each triangle listed once per distinct corner.
	start := make([]int32, nv+1)
	corners := func(t int) []uint32 {
		a, b, c := indices[3*t], indices[3*t+1], indices[3*t+2]
		switch {
		case a == b && b == c:
			return []uint32{a}
		case a == b || a == c:
			return []uint32{a, b ^ c ^ a}
		case b == c:
			return []uint32{a, b}
		}
		return indices[3*t : 3*t+3]
	}
	for t := range nt {
		for _, v := range corners(t) {
			start[v+1]++
		}
	}
	for v := range nv {
		start[v+1] += start[v]
	}
	vt := make([]int32, start[nv])
	fill := append([]int32(nil), start[:nv]...)
	for t := range nt {
		for _, v := range corners(t) {
			vt[fill[v]] = int32(t)
			fill[v]++
		}
	}

	cent := make([]vec3, nt)
	for t := range nt {
		c := at(pos, stride, indices[3*t]).add(at(pos, stride, indices[3*t+1])).add(at(pos, stride, indices[3*t+2]))
		cent[t] = c.scale(1.0 / 3)
	}
	order := mortonOrder(cent)

	used := make([]bool, nt)
	liveTris := make([]int32, nv) // unused triangles at each vertex
	for v := range nv {
		liveTris[v] = start[v+1] - start[v]
	}
	inMeshlet := make([]int32, nv) // meshlet number + 1 holding the vertex
	listed := make([]int32, nt)    // meshlet number + 1 that listed the candidate
	reordered = make([]uint32, 0, len(indices))
	var verts []uint32
	var cands, prevCands []int32
	var prevCenter vec3
	next := 0
	for remaining := nt; remaining > 0; {
		id := int32(len(meshlets) + 1)
		seed := int32(-1)
		best := math.Inf(1)
		for _, t := range prevCands {
			if d := cent[t].sub(prevCenter); !used[t] && d.dot(d) < best {
				seed, best = t, d.dot(d)
			}
		}
		if seed < 0 {
			for used[order[next]] {
				next++
			}
			seed = order[next]
		}

		m := Meshlet{FirstIndex: uint32(len(reordered))}
		verts, cands = verts[:0], cands[:0]
		var sum, center vec3
		ntri := 0
		reach := 0.0 // the largest squared distance of a corner from center
		add := func(t int32) {
			used[t] = true
			remaining--
			ntri++
			reordered = append(reordered, indices[3*t:3*t+3]...)
			for _, v := range corners(int(t)) {
				liveTris[v]--
				if inMeshlet[v] == id {
					continue
				}
				inMeshlet[v] = id
				verts = append(verts, v)
				for _, t2 := range vt[start[v]:start[v+1]] {
					if !used[t2] && listed[t2] != id {
						listed[t2] = id
						cands = append(cands, t2)
					}
				}
			}
			sum = sum.add(cent[t])
			center = sum.scale(1 / float64(ntri))
			for k := range 3 {
				d := at(pos, stride, indices[3*int(t)+k]).sub(center)
				reach = max(reach, d.dot(d))
			}
		}
		add(seed)
		for ntri < maxTris {
			bt, bextra, blive, bd := int32(-1), 4, int32(math.MaxInt32), math.Inf(1)
			w := 0
			for _, t := range cands {
				if used[t] {
					continue
				}
				cands[w] = t
				w++
				extra, live := 0, int32(0)
				for _, v := range corners(int(t)) {
					if inMeshlet[v] != id {
						extra++
					}
					live += liveTris[v]
				}
				if len(verts)+extra > maxVerts {
					continue
				}
				d := cent[t].sub(center)
				dd := d.dot(d)
				if extra < bextra || (extra == bextra && (live < blive || (live == blive && dd < bd))) {
					bt, bextra, blive, bd = t, extra, live, dd
				}
			}
			cands = cands[:w]
			if bt < 0 {
				// No neighbour fits, or none shares a vertex (a flat-shaded
				// mesh): the nearest of the next unused triangles in Morton
				// order, if within twice the meshlet's size, so it stays
				// compact.
				bd = 4 * reach
				for k, tries := next, 0; k < nt && tries < 32; k++ {
					t := order[k]
					if used[t] {
						continue
					}
					tries++
					extra := 0
					for _, v := range corners(int(t)) {
						if inMeshlet[v] != id {
							extra++
						}
					}
					if len(verts)+extra > maxVerts {
						continue
					}
					if d := cent[t].sub(center); d.dot(d) < bd {
						bt, bd = t, d.dot(d)
					}
				}
				if bt < 0 {
					break
				}
			}
			add(bt)
		}
		m.IndexCount = uint32(len(reordered)) - m.FirstIndex
		m.VertexCount = uint32(len(verts))
		meshletBounds(&m, pos, stride, reordered[m.FirstIndex:], verts)
		meshlets = append(meshlets, m)
		prevCands, cands = cands, prevCands
		prevCenter = center
	}
	return reordered, meshlets
}

// mortonOrder returns the triangles sorted by the Morton code of their
// centroids on a 1024³ grid over the centroids' bounds, ties by index.
func mortonOrder(cent []vec3) []int32 {
	lo := vec3{math.Inf(1), math.Inf(1), math.Inf(1)}
	hi := vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, c := range cent {
		for k := range 3 {
			lo[k], hi[k] = min(lo[k], c[k]), max(hi[k], c[k])
		}
	}
	spread := func(x uint32) uint32 { // 10 bits to every third of 30
		x &= 0x3ff
		x = (x | x<<16) & 0x030000ff
		x = (x | x<<8) & 0x0300f00f
		x = (x | x<<4) & 0x030c30c3
		x = (x | x<<2) & 0x09249249
		return x
	}
	code := make([]uint32, len(cent))
	for t, c := range cent {
		var q [3]uint32
		for k := range 3 {
			if ext := hi[k] - lo[k]; ext > 0 {
				f := (c[k] - lo[k]) / ext
				q[k] = uint32(min(max(mul(f, 1023), 0), 1023))
			}
		}
		code[t] = spread(q[0]) | spread(q[1])<<1 | spread(q[2])<<2
	}
	order := make([]int32, len(cent))
	for t := range order {
		order[t] = int32(t)
	}
	slices.SortFunc(order, func(a, b int32) int {
		if c := cmp.Compare(code[a], code[b]); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	return order
}

// meshletBounds fills m's bounding sphere and normal cone from its
// triangles (tris, m.IndexCount indices) and distinct vertices.
func meshletBounds(m *Meshlet, pos []float32, stride int, tris []uint32, verts []uint32) {
	tris = tris[:m.IndexCount]

	// Bounding sphere: the box center, then the farthest vertex from the
	// center as stored in float32, rounded up, so the sphere holds every
	// vertex exactly.
	lo := vec3{math.Inf(1), math.Inf(1), math.Inf(1)}
	hi := vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, v := range verts {
		p := at(pos, stride, v)
		for k := range 3 {
			lo[k], hi[k] = min(lo[k], p[k]), max(hi[k], p[k])
		}
	}
	m.Center = lo.add(hi).scale(0.5).f32()
	c := vec3{float64(m.Center[0]), float64(m.Center[1]), float64(m.Center[2])}
	r := 0.0
	for _, v := range verts {
		r = max(r, at(pos, stride, v).sub(c).length())
	}
	m.Radius = roundUp(r)

	// Normal cone, as meshoptimizer computes it: the axis is the mean of
	// the unit triangle normals, mindp the smallest cosine between a
	// normal and the axis. Zero-area triangles are invisible and skipped.
	type plane struct {
		n vec3
		p vec3
	}
	planes := make([]plane, 0, len(tris)/3)
	var sum vec3
	for i := 0; i+2 < len(tris); i += 3 {
		p0 := at(pos, stride, tris[i])
		n, _, ok := at(pos, stride, tris[i+1]).sub(p0).cross(at(pos, stride, tris[i+2]).sub(p0)).normalize()
		if !ok {
			continue
		}
		planes = append(planes, plane{n, p0})
		sum = sum.add(n)
	}
	m.ConeCutoff = 1
	m.ConeApex = m.Center
	axis, _, ok := sum.normalize()
	if !ok || len(planes) == 0 {
		return
	}
	// Round the axis first so the cone is built around the stored one.
	axis32 := axis.f32()
	axis = vec3{float64(axis32[0]), float64(axis32[1]), float64(axis32[2])}
	mindp := 1.0
	for _, pl := range planes {
		mindp = min(mindp, pl.n.dot(axis))
	}
	if mindp <= 0.1 {
		return
	}
	// The apex is center - axis*t for the smallest t >= 0 that puts it
	// behind (or on) every triangle's plane.
	maxt := 0.0
	for _, pl := range planes {
		t := c.sub(pl.p).dot(pl.n) / pl.n.dot(axis)
		maxt = max(maxt, t)
	}
	if maxt > 0 {
		// A little slack absorbs float32 rounding of the apex.
		maxt += mul(1e-5, max(float64(m.Radius), 1e-6))
	}
	m.ConeAxis = axis32
	m.ConeApex = c.sub(axis.scale(maxt)).f32()
	// The cone of view directions that sees only back faces: the normal
	// cone's half-angle a plus 90 degrees, so its cutoff is
	// -cos(a + 90°) = sin(a) = sqrt(1 - mindp²). Rounded up, plus slack,
	// to stay conservative.
	m.ConeCutoff = min(roundUp(math.Sqrt(1-mul(mindp, mindp))+1e-5), 1)
}

// roundUp converts x to float32, rounding toward +inf.
func roundUp(x float64) float32 {
	f := float32(x)
	if float64(f) < x {
		f = math.Nextafter32(f, float32(math.Inf(1)))
	}
	return f
}
