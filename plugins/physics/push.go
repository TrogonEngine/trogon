//god3:sim

package physics

import (
	"github.com/trogonengine/trogon/contracts/physics"
	"slices"
	"uuid"
)

type translation struct {
	id         uuid.UUID
	first, end int
	dir        vec3
	distance   float32
}

func (sp *space) collectPushes() {
	slices.SortFunc(sp.kin, byID)
	sp.pushes = sp.pushes[:0]
	for i := range sp.kin {
		now := &sp.kin[i]
		n, ok := slices.BinarySearchFunc(sp.prior, *now, byID)
		if !ok {
			continue
		}
		prev := &sp.prior[n]
		if prev.rot != now.rot || prev.half != now.half || prev.mesh != now.mesh || prev.rev != now.rev || prev.box != now.box || prev.radius != now.radius {
			continue
		}
		delta := sub(now.center, prev.center)
		if !now.box && !now.isMesh {
			delta = sub(now.a, prev.a)
		}
		dir, l := normalize(delta)
		if l < 1e-6 {
			continue
		}
		start, ok := slices.BinarySearchFunc(sp.dyn, *now, byID)
		if !ok {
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
		best := p.distance
		var normal vec3
		for i := p.first; i < p.end; i++ {
			sh := &sp.dyn[i]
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
