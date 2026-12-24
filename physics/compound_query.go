//god3:sim

package physics

// colliderOverlap tests a query shape or trigger against a world collider.
// Both paths accept the same individual hulls as Compound.Overlap.
func (sp *space) colliderOverlap(q, s *shape) bool {
	parts := sp.parts(s)
	if len(parts) == 0 {
		return shapesOverlap(q, s)
	}
	var scratch hullScratch
	for i := range parts {
		t := scratch.solid(s, parts, i, s.center)
		if len(t.points) != 0 && t.intersects(sp, q, s.center, t.h) {
			return true
		}
	}
	return false
}

// colliderRay returns the nearest part of a collider. Project the ray into
// each hull's local frame to clip it against the cached outward planes.
func (sp *space) colliderRay(s *shape, o, d vec3, maxDist float32) (float32, vec3, bool) {
	parts := sp.parts(s)
	if len(parts) == 0 {
		return s.rayCast(o, d, maxDist)
	}
	best, normal, hit := maxDist, vec3{}, false
	for _, part := range parts {
		rot := normQuat(mulQuat(s.rot, part.Rotation))
		from := unrotate(rot, sub(sub(o, s.center), rotate(s.rot, part.Position)))
		if t, n, ok := part.Hull.ray(from, unrotate(rot, d), best); ok && (!hit || t < best) {
			if t == 0 {
				return 0, neg(d), true
			}
			best, normal, hit = t, rotate(rot, n), true
		}
	}
	return best, normal, hit
}

func (h *ConvexHull) ray(origin, dir vec3, maxDist float32) (float32, vec3, bool) {
	enter, exit := float32(0), maxDist
	var normal vec3
	for _, f := range h.faces {
		offset := dot(sub(origin, h.points[f.a]), f.normal)
		speed := dot(dir, f.normal)
		switch {
		case abs(speed) < 1e-12:
			if offset > 0 {
				return 0, vec3{}, false
			}
		case speed > 0:
			exit = min(exit, -offset/speed)
		default:
			if t := -offset / speed; t > enter {
				enter, normal = t, f.normal
			}
		}
		if enter > exit {
			return 0, vec3{}, false
		}
	}
	return enter, normal, true
}
