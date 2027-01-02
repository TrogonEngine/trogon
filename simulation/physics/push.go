//god3:sim

package physics

import (
	"sort"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

type translation struct {
	id         uuid.UUID
	first, end int
	dir        vec3
	distance   float32
}

func (sp *space) collectPushes(hasCharacters bool) {
	// Rigid bodies also need current and prior platforms in ID order.
	// Only character motion needs the list of pushes.
	sp.kinOrder = sp.sortShapes(sp.kin, sp.kinOrder)
	sp.pushes = sp.pushes[:0]
	sp.pushLo, sp.pushHi = vec3{}, vec3{}
	if !hasCharacters {
		return
	}
	// All three lists are ordered by ID. Advance to each platform once,
	// keeping the first matching dynamic shape (a mesh can have many).
	prior, start := 0, 0
	for i := range sp.kin {
		now := &sp.kin[i]
		for prior < len(sp.prior) && compareUUID(sp.prior[prior].id, now.id) < 0 {
			prior++
		}
		if prior == len(sp.prior) {
			break
		}
		prev := &sp.prior[prior]
		if prev.id != now.id {
			continue
		}
		if prev.rot != now.rot || prev.half != now.half || prev.mesh != now.mesh || prev.rev != now.rev || prev.box != now.box || prev.radius != now.radius ||
			!now.sameSolid(prev) {
			continue
		}
		delta := sub(now.center, prev.center)
		if now.round() {
			delta = sub(now.a, prev.a)
		}
		dir, l := normalize(delta)
		if !(l >= 1e-6 && l <= maxCarry) { // still, or it jumped, as for carry
			continue
		}
		for start < len(sp.dyn) && compareUUID(sp.dyn[start].id, now.id) < 0 {
			start++
		}
		if start == len(sp.dyn) {
			break
		}
		if sp.dyn[start].id != now.id {
			continue
		}
		end := start + 1
		for end < len(sp.dyn) && sp.dyn[end].id == now.id {
			end++
		}
		// Include the exact rounded displacement used by the sweep.
		step := scale(dir, l)
		sp.pushLo, sp.pushHi = vmin(sp.pushLo, step), vmax(sp.pushHi, step)
		sp.pushes = append(sp.pushes, translation{now.id, start, end, dir, l})
	}
}

// push visits platforms in stable ID order. A push can bring the character
// into reach of a later platform. Recompute the bounds at the new position
// and discard the candidate list after any sweep, which reuses sp.cand.
func (m *mover) push(pos vec3) vec3 {
	sp := m.sp
	ps := sp.pushes
	if m.b.Mask == 0 {
		return pos
	}
	useGrid := len(sp.dyn) >= dynamicThreshold
	// A short tail is cheaper to test directly than to query again.
	for len(ps) >= 8 {
		a, b := m.capsule(pos)
		lo, hi := pushBounds(a, b, m.b.Radius, sp.pushLo, sp.pushHi)
		var indexed bool
		if useGrid {
			// Filter by bounds only. pushOne applies the first shape's layer
			// to the whole ID, even to a character sharing that ID.
			sp.cand, indexed = sp.grid.indexedCandidates(sp.dyn, lo, hi, nil, 0, sp.cand[:0])
			if indexed && len(sp.cand) > len(ps)/4 {
				// Dense contacts are cheaper to visit once in order.
				useGrid, indexed = false, false
			}
		}
		hits := sp.cand
		for len(ps) > 0 {
			if indexed {
				if len(hits) == 0 {
					return pos
				}
				// Dynamic indices are sorted. Several triangles may
				// lead to the same platform, handled as one range.
				idx := int(hits[0])
				hits = hits[1:]
				if idx < ps[0].first {
					continue
				}
				k := sort.Search(len(ps), func(i int) bool { return ps[i].end > idx })
				ps = ps[k:]
				if len(ps) == 0 {
					return pos
				}
				if idx < ps[0].first {
					continue
				}
			}
			p := &ps[0]
			ps = ps[1:]
			if !indexed && p.end == p.first+1 {
				sh := &sp.dyn[p.first]
				if !overlaps(lo, hi, sh.lo, sh.hi) {
					continue
				}
			}
			var swept bool
			pos, swept = m.pushOne(pos, p)
			if swept {
				break
			}
		}
	}
	for i := range ps {
		pos, _ = m.pushOne(pos, &ps[i])
	}
	return pos
}

// pushBounds encloses the capsule translated by every vector between
// minStep and maxStep. Apply the contact and rounding margin after taking
// the union, so it is at least as wide as each individual sweep's margin.
func pushBounds(a, b vec3, radius float32, minStep, maxStep vec3) (vec3, vec3) {
	r := vec3{radius, radius, radius}
	lo, hi := add(sub(vmin(a, b), r), minStep), add(add(vmax(a, b), r), maxStep)
	reach := max(abs(lo[0]), abs(lo[1]), abs(lo[2]), abs(hi[0]), abs(hi[1]), abs(hi[2]))
	e := float32(1.5*skin) + 0.01 + float32(1e-4*reach)
	pad := vec3{e, e, e}
	return sub(lo, pad), add(hi, pad)
}

// Work in the moving collider's final frame. A stationary capsule starts
// displaced by the translation and sweeps backwards to its real position.
// Transfer only the remaining motion along the contact normal.
func (m *mover) pushOne(pos vec3, p *translation) (vec3, bool) {
	sp := m.sp
	if p.id == m.id || sp.dyn[p.first].layer&m.b.Mask == 0 {
		return pos, false
	}
	a, b := m.capsule(pos)
	end := scale(p.dir, p.distance)
	lo, hi := pushBounds(a, b, m.b.Radius, vmin(vec3{}, end), vmax(vec3{}, end))
	best := p.distance
	var normal vec3
	for i := p.first; i < p.end; i++ {
		sh := &sp.dyn[i]
		if !overlaps(lo, hi, sh.lo, sh.hi) {
			continue
		}
		if len(sp.parts(sh)) > 0 {
			if h := sp.castRound(sh, add(a, end), add(b, end), m.b.Radius, neg(p.dir), p.distance); h.hit && h.dist < best {
				best, normal = h.dist, h.normal
			}
			continue
		}
		t := float32(0)
		for range 32 {
			offset := scale(p.dir, p.distance-t)
			c := sh.distance(add(a, offset), add(b, offset), m.b.Radius)
			if c.dist <= 1.5*skin {
				if dot(c.normal, p.dir) > 1e-4 && t < best {
					best, normal = t, c.normal
				}
				break
			}
			t += c.dist - skin
			if t >= best {
				break
			}
		}
	}
	if best == p.distance {
		return pos, false
	}
	length := float32((p.distance - best) * dot(normal, p.dir))
	hit := sp.sweepExcept(a, b, m.b.Radius, normal, length, m.b.Mask, m.id, p.id)
	pos = madd(pos, normal, hit.dist)
	if hit.hit && length-hit.dist > skin {
		sp.crushed = append(sp.crushed, physics.Crushed{Character: m.id, Pusher: p.id, Obstacle: hit.id})
	}
	return pos, true
}
