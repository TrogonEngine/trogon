//god3:sim

package physics

import "slices"

// The dynamic and trigger lists are replaced at the start of each step.
// Build each grid only when enough local queries will use it. The grids
// are scratch, so a checkpoint can discard them. Results must match a
// scan in stable-ID order.
const dynamicThreshold = 128

type dynamicGrid struct {
	probes int
	heads  []int32 // one-based link indices; bucket zero holds large shapes
	links  []gridLink
}

type gridLink struct {
	x, z               int32
	bucket, prev, next int32
}

// Quantization need only be monotone. Truncation gives a wider central
// cell. Outside this range use the scan to keep int conversions defined.
func gridRange(lo, hi vec3) (x, z, maxX, maxZ int32, ok bool) {
	if !(lo[0] >= -1e9 && lo[0] <= hi[0] && hi[0] <= 1e9 &&
		lo[2] >= -1e9 && lo[2] <= hi[2] && hi[2] <= 1e9) {
		return
	}
	return int32(lo[0] / 4), int32(lo[2] / 4), int32(hi[0] / 4), int32(hi[2] / 4), true
}

func (g *dynamicGrid) hash(x, z int32) int32 {
	// The R2 sequence increments (2^32 divided by the plastic constant
	// and its square) spread neighbouring cells across the table. Scale
	// by the bucket count using the high product so the mix also works
	// for non-power-of-two tables without division.
	h := uint32(x)*0xc13fa9a9 + uint32(z)*0x91e10da5
	return 1 + int32(uint64(h)*uint64(len(g.heads)-1)>>32)
}

// Keep each shape in exactly one bucket. A shape spanning more than
// two cells on either axis is tested for every query.
func (g *dynamicGrid) update(i int, sh *shape) {
	if len(g.links) == 0 {
		return
	}
	x, z, maxX, maxZ, ok := gridRange(sh.lo, sh.hi)
	var bucket int32
	if ok && maxX-x <= 1 && maxZ-z <= 1 {
		bucket = g.hash(x, z)
	}
	l := &g.links[i]
	if l.bucket == bucket && l.x == x && l.z == z {
		return
	}
	if l.bucket >= 0 {
		if l.prev != 0 {
			g.links[l.prev-1].next = l.next
		} else {
			g.heads[l.bucket] = l.next
		}
		if l.next != 0 {
			g.links[l.next-1].prev = l.prev
		}
	}
	*l = gridLink{x: x, z: z, bucket: bucket, next: g.heads[bucket]}
	if l.next != 0 {
		g.links[l.next-1].prev = int32(i + 1)
	}
	g.heads[bucket] = int32(i + 1)
}

func (g *dynamicGrid) reset() {
	g.links = g.links[:0]
	g.probes = 0
}

func (g *dynamicGrid) build(shapes []shape) {
	n := len(shapes)
	// The grid stores indices, not shape identities. When the count is
	// unchanged, update each slot in place even if IDs have changed.
	// The prior buckets stay valid until a shape crosses a cell boundary.
	if len(g.heads) == n+1 {
		g.links = g.links[:n]
		for i := range shapes {
			g.update(i, &shapes[i])
		}
		return
	}
	g.heads = slices.Grow(g.heads[:0], n+1)[:n+1]
	clear(g.heads)
	g.links = slices.Grow(g.links[:0], n)[:n]
	for i := range shapes {
		g.links[i].bucket = -1
		g.update(i, &shapes[i])
	}
}

// overlap appends the matching shape indices in list order, shifted by
// offset to follow any previous lists in the same query.
func (g *dynamicGrid) overlap(shapes []shape, lo, hi vec3, mask uint32, offset int, out []int32) []int32 {
	if len(shapes) >= dynamicThreshold {
		if hits, indexed := g.indexedCandidates(shapes, lo, hi, &mask, offset, out); indexed {
			return hits
		}
	}
	for i := range shapes {
		s := &shapes[i]
		if s.layer&mask != 0 && s.overlapsBounds(&lo, &hi) {
			out = append(out, int32(offset+i))
		}
	}
	return out
}

// Read the bounds in place during linear scans. Reject on the ground
// plane first, since nearby characters often share the same height.
func (s *shape) overlapsBounds(lo, hi *vec3) bool {
	return lo[2] <= s.hi[2] && s.lo[2] <= hi[2] &&
		lo[0] <= s.hi[0] && s.lo[0] <= hi[0] &&
		lo[1] <= s.hi[1] && s.lo[1] <= hi[1]
}

// A local query also checks the preceding cell on each axis, since a
// shape may start there. Match coordinates exactly to reject collisions.
// Sort just the new suffix to retain the original order of prior hits.
// A nil mask selects by bounds alone, including shapes on layer zero.
// This lets a caller apply a single layer test to a whole collider.
func (g *dynamicGrid) indexedCandidates(shapes []shape, lo, hi vec3, mask *uint32, offset int, out []int32) ([]int32, bool) {
	x, z, maxX, maxZ, ok := gridRange(lo, hi)
	if !ok || maxX-x >= 8 || maxZ-z >= 8 {
		return out, false // scan broad queries instead of enumerating cells
	}
	if len(g.links) == 0 {
		g.probes++
		// Wait for repeated queries. Refreshing an existing grid is
		// cheaper than allocating and linking one for the first time.
		threshold := 8
		if len(g.heads) == len(shapes)+1 {
			threshold = 2
		}
		if g.probes < threshold {
			return out, false
		}
		g.build(shapes)
	}
	start := len(out)
	visit := func(bucket, u, v int32) {
		for i := g.heads[bucket]; i != 0; i = g.links[i-1].next {
			l := &g.links[i-1]
			if bucket != 0 && (l.x != u || l.z != v) {
				continue
			}
			s := &shapes[i-1]
			if overlaps(lo, hi, s.lo, s.hi) && (mask == nil || s.layer&*mask != 0) {
				out = append(out, int32(offset)+i-1)
			}
		}
	}
	visit(0, 0, 0)
	for u := x - 1; u <= maxX; u++ {
		for v := z - 1; v <= maxZ; v++ {
			visit(g.hash(u, v), u, v)
		}
	}
	if len(out) > start+1 {
		slices.Sort(out[start:])
	}
	return out, true
}
