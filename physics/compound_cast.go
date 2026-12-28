//god3:sim

package physics

// motion describes one tick, or one query cast, in normalized time.
// spin bounds the speed of any point due to rotation alone.
type hullMotion struct {
	sh       shape
	parts    Compound
	delta    vec3
	centroid vec3 // local offset from collider centre to the rotation pivot
	end      quat
	spin     float32
}

func (m *hullMotion) at(t float32) shape {
	s := m.sh
	step := scale(m.delta, t)
	if m.spin > 0 {
		q := normQuat(quat{W: s.rot.W + float32((m.end.W-s.rot.W)*t), V: madd(s.rot.V, sub(m.end.V, s.rot.V), t)})
		if s.round() {
			mid := scale(add(s.a, s.b), .5)
			arm := rotate(q, unrotate(s.rot, sub(s.b, mid)))
			s.a, s.b = sub(mid, arm), add(mid, arm)
		} else if m.centroid != (vec3{}) {
			s.center = add(s.center, sub(rotate(s.rot, m.centroid), rotate(q, m.centroid)))
		}
		s.rot = q
	}
	if !s.round() && !s.tri {
		s.center = add(s.center, step)
	} else {
		s.a, s.b = add(s.a, step), add(s.b, step)
	}
	return s
}

func (d *dynamics) motion(sp *space, i int) hullMotion {
	b := &d.bodies[i]
	m := hullMotion{sh: b.sh, parts: sp.parts(&b.sh), centroid: b.centroid}
	if b.fixed || b.asleep {
		return m
	}
	m.delta = d.slots[i].dp
	m.sh.rot = b.rot
	q := normQuat(mulQuat(d.slots[i].dq, b.rot))
	if float32(q.W*b.rot.W)+dot(q.V, b.rot.V) < 0 {
		q = quat{W: -q.W, V: neg(q.V)}
	}
	m.end = q
	// The shortest normalized chord has length at least sqrt(1/2)
	// before normalization, and quaternion angles are half angles.
	dw, dv := q.W-b.rot.W, sub(q.V, b.rot.V)
	m.spin = float32(3*b.large) * sqrt(float32(dw*dw)+dot(dv, dv))
	return m
}

// cast advances to the next possible crossing of the most separating
// plane. Translation has constant speed on that plane. Both angular
// bounds are added before dividing, so a rotating tip cannot skip a wall.
// Test every pair separately: a resting part cannot hide an incoming one.
func (m *hullMotion) cast(other *hullMotion, limit float32, solver bool) sweepHit {
	best := sweepHit{dist: limit}
	a, b := m, other
	flip := len(m.parts) == 0
	if flip {
		a, b = b, a
	}
	relative := sub(a.delta, b.delta)
	speed := length(relative) + a.spin + b.spin
	// Time has the precision of a share of the whole way.
	near := skin + 1e-5 + float32(2e-7*speed)
	along := float32(1e-6)
	if !solver {
		along = max(along, float32(1e-4*length(relative)))
	}
	var sa, sb hullScratch
	count := max(1, len(b.parts))
	if len(b.parts) == 0 {
		count = b.sh.pieces()
	}
	for i := range a.parts {
		for j := range count {
			t, goal := float32(0), near
			var touch sweepHit
			for range 64 {
				x, y := a.at(t), b.at(t)
				parts, k := b.parts, j
				if len(parts) == 0 {
					y, k = y.piece(j), 0
					if y.cvx != nil {
						parts = y.cvx.solid
					}
				}
				h := sa.solid(&x, a.parts, i, x.center)
				var c contact // normal towards b
				if y.round() {
					c = h.round(sub(y.a, x.center), sub(y.b, x.center), y.radius)
				} else {
					var target polytope
					if y.tri {
						target = trianglePoly(sub(y.a, x.center), sub(y.b, x.center), sub(y.c, x.center))
					} else {
						target = sb.solid(&y, parts, k, x.center).polytope
					}
					// A pair further apart than it can close in the time left
					// cannot meet: one such axis ends the search.
					reach := float32(float32(speed*max(best.dist-t, 0))*1.0001) + near + 1e-4
					n, d, ok := target.contact(h.polytope, reach)
					if !ok {
						break
					}
					c.normal, c.dist = n, -d
					if c.dist <= near {
						u, v := h.supportEdge(n)
						w, z := (&contactHull{polytope: target}).supportEdge(neg(n))
						c.point, _ = closestSegments(u, v, madd(w, n, d), madd(z, n, d))
					}
				}
				closing := dot(relative, c.normal)
				if c.dist <= goal && touch.hit {
					best = touch
					break
				}
				if c.dist <= goal {
					if t == 0 && (solver || closing <= along) {
						break
					}
					p, n := add(x.center, c.point), c.normal
					if !flip {
						p, n = madd(p, n, c.dist), neg(n)
					}
					if best.hit && t >= best.dist {
						break
					}
					touch = sweepHit{hit: true, id: other.sh.id, dist: t, gap: c.dist, point: p, normal: n}
					if goal -= graze; solver || c.dist <= goal {
						best = touch
						break
					}
					// A query goes on: it may only graze this one.
				}
				bound := closing + a.spin + b.spin
				if !(bound > 0) {
					break
				}
				aim := float32(skin)
				if touch.hit {
					aim -= graze
				}
				next := t + (c.dist-aim)/bound
				if !(next <= best.dist || touch.hit) || next <= t {
					break
				}
				t = next
			}
		}
	}
	return best
}

func (sp *space) castRound(s *shape, p, q vec3, r float32, dir vec3, dist float32) sweepHit {
	m := hullMotion{sh: shape{a: p, b: q, radius: r}, delta: scale(dir, dist)}
	h := m.cast(&hullMotion{sh: *s, parts: sp.parts(s)}, 1, false)
	h.dist *= dist
	return h
}

// compoundCCD is run before committing any time-of-impact corrections,
// so both moving partners see the same trajectories in either ID order.
func (d *dynamics) compoundCCD(sp *space) {
	if len(sp.compounds) == 0 {
		return
	}
	// Only a registered mover needs to consider every dynamic obstacle.
	// Ordinary movers only test the small list of registered targets.
	d.chars = d.chars[:0]
	for j := range sp.dyn {
		if len(sp.parts(&sp.dyn[j])) > 0 {
			d.chars = append(d.chars, int32(j))
		}
	}
	for i := range d.bodies {
		b := &d.bodies[i]
		b.fraction = 1
		if b.fixed || b.asleep {
			continue
		}
		m := d.motion(sp, i)
		if length(m.delta)+m.spin < skin {
			continue
		}
		pad := b.large + skin
		lo, hi := sweptBounds(b.com, b.com, pad, m.delta, 1)
		check := func(other hullMotion) {
			if len(m.parts)+len(other.parts) == 0 || d.apart(b, other.sh.id) {
				return
			}
			if hit := m.cast(&other, b.fraction, true); hit.hit {
				b.fraction = hit.dist
			}
		}
		d.one = sp.tree.overlap(sp.statics, lo, hi, d.one[:0])
		for _, k := range d.one {
			s := &sp.statics[k]
			if s.layer&b.sh.mask != 0 && (len(m.parts) > 0 || s.box) {
				check(hullMotion{sh: *s, parts: sp.parts(s)})
			}
		}
		if len(m.parts) > 0 {
			if len(sp.grounds) > 0 && sp.around(b.com, sub(lo, b.com), sub(hi, b.com), b.sh.mask, -1) {
				sp.gather()
				for _, f := range sp.soil.facets {
					if dot(f.n, m.delta) >= m.spin {
						continue
					}
					tri := shape{tri: true, id: sp.grounds[f.at].id, a: add(b.com, f.a), b: add(b.com, f.b), c: add(b.com, f.c)}
					check(hullMotion{sh: tri})
					if f.kind == wallFacet {
						tri.a, tri.b = tri.b, add(b.com, f.d)
						check(hullMotion{sh: tri})
					}
				}
			}
		}
		count := len(sp.dyn)
		if len(m.parts) == 0 {
			count = len(d.chars)
		}
		for j := range count {
			if len(m.parts) == 0 {
				j = int(d.chars[j])
			}
			s := &sp.dyn[j]
			if s.id == b.id || s.layer&b.sh.mask == 0 {
				continue
			}
			if k := int(d.index(s.id)); k >= 0 {
				o := &d.bodies[k]
				if o.sh.mask&b.sh.layer == 0 {
					continue
				}
				other := d.motion(sp, k)
				ol, oh := sweptBounds(o.com, o.com, o.large, other.delta, 1)
				if overlaps(lo, hi, ol, oh) {
					check(other)
				}
			} else if overlaps(lo, hi, s.lo, s.hi) {
				check(hullMotion{sh: *s, parts: sp.parts(s)})
			}
		}
	}
	for i := range d.bodies {
		b := &d.bodies[i]
		if b.fraction < 1 {
			m := d.motion(sp, i)
			b.place(sp, madd(b.com, m.delta, b.fraction), m.at(b.fraction).rot)
		}
	}
}
