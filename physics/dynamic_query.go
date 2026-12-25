//god3:sim

package physics

import "slices"

// The dynamic list is replaced at the start of each step. Build a grid
// only when enough local queries will use it. The grid is scratch, so a
// checkpoint can discard it. Results must match a scan in stable-ID order.
const dynamicThreshold = 256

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
	return 1 + int32((uint32(x)*73856093^uint32(z)*19349663)%uint32(len(g.heads)-1))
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
	g.heads = slices.Grow(g.heads[:0], n+1)[:n+1]
	clear(g.heads)
	g.links = slices.Grow(g.links[:0], n)[:n]
	for i := range shapes {
		g.links[i].bucket = -1
		g.update(i, &shapes[i])
	}
}

// A local query also checks the preceding cell on each axis, since a
// shape may start there. Match coordinates exactly to reject collisions.
// Sort just the new suffix to retain the original order of static hits.
func (sp *space) indexedCandidates(lo, hi vec3, offset int) bool {
	x, z, maxX, maxZ, ok := gridRange(lo, hi)
	if !ok || maxX-x >= 8 || maxZ-z >= 8 {
		return false // scan broad queries instead of enumerating cells
	}
	g := &sp.grid
	if len(g.links) == 0 {
		g.probes++
		if g.probes < 8 {
			return false
		}
		g.build(sp.dyn)
	}
	out := sp.cand
	start := len(out)
	visit := func(bucket, u, v int32) {
		for i := g.heads[bucket]; i != 0; i = g.links[i-1].next {
			l := &g.links[i-1]
			if bucket != 0 && (l.x != u || l.z != v) {
				continue
			}
			s := &sp.dyn[i-1]
			if overlaps(lo, hi, s.lo, s.hi) {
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
	slices.Sort(out[start:])
	sp.cand = out
	return true
}
