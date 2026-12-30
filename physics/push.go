//god3:sim

package physics

import (
	"github.com/trogonengine/trogon/core/contracts/physics"
	"uuid"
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
		if l < 1e-6 || l > maxCarry { // still, or it jumped, as for carry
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
		sp.pushes = append(sp.pushes, translation{now.id, start, end, dir, l})
	}
}

// Work in the moving collider's final frame. A stationary capsule starts
// displaced by the translation and sweeps backwards to its real position.
// Transfer only the remaining motion along the contact normal.
func (m *mover) push(pos vec3) vec3 {
	sp := m.sp
	for _, p := range sp.pushes {
		if p.id == m.id || sp.dyn[p.first].layer&m.b.Mask == 0 {
			continue
		}
		a, b := m.capsule(pos)
		// The capsule is tested at a+dir*s for s in [0, distance]. A
		// shape whose bounds stay clear of that swept capsule's bounds
		// cannot come within contact range, so it cannot change best.
		// The pad is the contact range plus a margin far above float32
		// rounding at these coordinates.
		r := vec3{m.b.Radius, m.b.Radius, m.b.Radius}
		lo, hi := sub(vmin(a, b), r), add(vmax(a, b), r)
		end := scale(p.dir, p.distance)
		lo, hi = vmin(lo, add(lo, end)), vmax(hi, add(hi, end))
		reach := max(abs(lo[0]), abs(lo[1]), abs(lo[2]), abs(hi[0]), abs(hi[1]), abs(hi[2]))
		e := float32(1.5*skin) + 0.01 + float32(1e-4*reach)
		pad := vec3{e, e, e}
		lo, hi = sub(lo, pad), add(hi, pad)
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
			continue
		}
		length := float32((p.distance - best) * dot(normal, p.dir))
		hit := sp.sweepExcept(a, b, m.b.Radius, normal, length, m.b.Mask, m.id, p.id)
		pos = madd(pos, normal, hit.dist)
		if hit.hit && length-hit.dist > skin {
			sp.crushed = append(sp.crushed, physics.Crushed{Character: m.id, Pusher: p.id, Obstacle: hit.id})
		}
	}
	return pos
}
