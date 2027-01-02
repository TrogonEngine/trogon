//god3:sim

package flat

import (
	"math"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// The space shows every collider where it ends this step. Kinematic
// colliders that moved get there in two passes over a character: ride
// moves it with its floor, and shove then runs each collider along its way
// against the character's, in the collider's frame, so neither can pass
// the other at any speed. Until its turn, a collider is in nobody's way:
// the front of a wall of tiles does not stop what the back pushes. Bodies
// have moved before the characters, and stopped at them: the character rides
// on one, and all are obstacles where they ended.

// ride moves the character with the point of the floor under its feet.
// What stands in the way stops it: the floor then slips away below, or
// pushes it, see shove.
func (m *mover) ride(floor uuid.UUID) {
	i, ok := m.s.byID[floor]
	if !ok || !m.s.items[i].moved || m.s.items[i].Trigger {
		return
	}
	m.rank = -1
	it := &m.s.items[i]
	motion := sub(it.pos, it.prior)
	if it.angle != it.was {
		arm := sub(m.foot(), it.prior)
		motion = add(motion, sub(rotate(turn(it.was, it.angle)).apply(arm), arm))
	}
	var prev vec
	for range slides {
		d, l := normalize(motion)
		if l < 1e-9 {
			return
		}
		h := m.sweep(d, l, i)
		m.pos = madd(m.pos, d, h.t)
		if !h.hit {
			return
		}
		motion = corner(clip(scale(d, l-h.t), h.n), prev)
		prev = h.n
	}
}

// shove runs every kinematic collider that moved against the character,
// which went from start to its position in the same time, and pushes it
// out of the way.
func (m *mover) shove(start vec) {
	for k, i := range m.s.moved {
		it := &m.s.items[i]
		m.rank = k
		if i == m.self || it.Trigger || it.Layer&m.c.Mask == 0 {
			continue
		}
		total := sub(m.pos, start)
		if it.angle != it.was {
			m.shoveTurning(i, start, total)
			continue
		}
		d, l := normalize(sub(total, sub(it.pos, it.prior)))
		if l < 1e-9 {
			continue
		}
		m.p.between(&it.hull, it.prior, m.hull, start)
		im := m.p.cast(d, l, skin, m.slop)
		into := -dot(d, im.n)
		// What it was already inside of is left to part.
		if !im.hit || im.sep < 0 || into <= 1e-9 || (it.OneWay && !m.lands(it, im.sep, im.n)) {
			continue
		}
		// Past the contact, a push along its normal by the approach keeps
		// the plane between the two, so it is enough for convex shapes.
		if depth := into * (l - im.t); depth > 1e-9 {
			m.touch(im.n)
			m.push(i, im.n, depth)
		}
	}
}

// shoveTurning is shove for collider i that also turns. It advances in
// time by what the gap allows, and once in contact by small pushes.
func (m *mover) shoveTurning(i int32, start, total vec) {
	it := &m.s.items[i]
	move, angle := sub(it.pos, it.prior), turn(it.was, it.angle)
	speed := length(sub(total, move)) + float64(it.hull.reach()*math.Abs(angle))
	// No point of the two closes more than a quarter of the character per
	// push, so a push never comes out on the far side.
	least := clamp(m.c.Shape.inradius()/4/max(speed, 1e-9), 1.0/4096, 1.0/8)
	var h hull
	shift := vec{}
	solid := false
	for t := 0.0; ; {
		rot := rotate(it.was + float64(angle*t))
		h.place(&it.Shape, rot)
		m.p.between(&h, madd(it.prior, move, t), m.hull, add(madd(start, total, t), shift))
		sep, n := m.p.separation()
		if t == 0 && sep < 0 {
			return
		}
		if sep < skin-m.slop {
			if it.OneWay && !solid && (m.drop || dot(n, rot.apply(vec{0, 1})) <= 0.5) {
				return
			}
			solid = true
			m.touch(n)
			before := m.pos
			if !m.push(i, n, skin-sep) {
				return
			}
			shift = add(shift, sub(m.pos, before))
		}
		if t >= 1 {
			return
		}
		t = min(1, t+max((sep-skin+m.slop)/max(speed, 1e-9), least))
	}
}

// push moves the character by depth along n, away from collider i. When
// something stops it, it slides along that as long as it still gets away.
// It reports false for a character that stays inside, and records a crush.
func (m *mover) push(i int32, n vec, depth float64) bool {
	d, l := n, depth
	obstacle := int32(-1)
	for range 4 {
		h := m.sweep(d, l, i)
		m.pos = madd(m.pos, d, h.t)
		depth -= float64(dot(d, n) * h.t)
		if !h.hit {
			return true
		}
		obstacle = h.item
		var away vec
		if away, _ = normalize(clip(n, h.n)); dot(away, n) < 0.2 {
			break
		}
		d, l = away, depth/dot(away, n)
	}
	if depth <= skin {
		return true
	}
	if it := &m.s.items[i]; it.Motion == Kinematic && !it.character && it.body == 0 {
		m.crush(it.ID, m.s.items[obstacle].ID)
	}
	return false
}

// crush records a blocked push, once per collider that pushes.
func (m *mover) crush(pusher, obstacle uuid.UUID) {
	all := m.s.crushed
	for k := len(all) - 1; k >= 0 && all[k].Character == m.c.ID; k-- {
		if all[k].Pusher == pusher {
			return
		}
	}
	m.s.crushed = append(all, physics.Crushed{Character: m.c.ID, Pusher: pusher, Obstacle: obstacle})
}

// part moves the character out of what it is in, or closer to than a
// skin: deepest first, each once, and never into something else. Between
// two walls that leave no room it stays where it is, without jitter.
func (m *mover) part() {
	var done [8]int32
	const pad = skin
	for k := range done {
		deepest, at, n := math.Inf(1), int32(-1), vec{}
		var w walk
		w.over(&m.s.tree, add(m.pos, sub(m.hull.lo, vec{pad, pad})), add(m.pos, add(m.hull.hi, vec{pad, pad})))
	next:
		for i, ok := w.next(); ok; i, ok = w.next() {
			it := &m.s.items[i]
			if i == m.self || it.Trigger || it.Layer&m.c.Mask == 0 {
				continue
			}
			for _, j := range done[:k] {
				if i == j {
					continue next
				}
			}
			m.p.between(&it.hull, it.pos, m.hull, m.pos)
			sep, normal := m.p.separation()
			if sep >= skin-m.slop || (it.OneWay && !m.lands(it, sep, normal)) {
				continue
			}
			if sep < deepest || (sep == deepest && it.ID.Compare(m.s.items[at].ID) < 0) {
				deepest, at, n = sep, i, normal
			}
		}
		if at < 0 {
			return
		}
		done[k] = at
		m.push(at, n, skin-deepest)
		m.mark()
	}
}
