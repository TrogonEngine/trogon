package anim

import "math"

// A cycle of immediate cuts can keep firing forever without another
// input. Ignore fades, minimum dwell times and consumed triggers. First
// find possible cycle entries without considering the guards. This keeps
// validation linear for acyclic chains of state-specific transitions.
func (c *compiler) checkCuts() {
	color := make([]uint8, len(c.nodes))
	start := make([]bool, len(c.nodes))
	var visit func(uint16)
	visit = func(id uint16) {
		color[id] = 1
		for _, list := range [2][]uint16{c.any, c.nodes[id].out} {
			for _, i := range list {
				l := &c.links[i]
				if l.exit != 0 || l.uses != 0 || l.fade != 0 || !l.applies(id, id, false) {
					continue
				}
				switch color[l.to] {
				case 0:
					visit(l.to)
				case 1:
					start[l.to] = true
				}
			}
		}
		color[id] = 2
	}
	for i := range color {
		if color[i] == 0 {
			visit(uint16(i))
		}
	}
	var all cutInputs
	for i := range all.lo {
		all.lo[i], all.hi[i] = -math.MaxFloat32, math.MaxFloat32
	}
	search := cutSearch{compiler: c, path: make([]bool, len(c.nodes)), remaining: 1 << 20}
	for i, candidate := range start {
		if candidate && search.follow(uint16(i), 0, all) {
			return
		}
	}
}

// Inclusive ranges of representable inputs that took the same path.
type cutInputs struct {
	lo, hi     [maxFloats]float32
	set, unset uint32
}

func (d *cutInputs) require(t test, pass bool) bool {
	i := t.index
	switch t.op {
	case Above:
		if pass {
			d.lo[i] = max(d.lo[i], math.Nextafter32(t.value, float32(math.Inf(1))))
		} else {
			d.hi[i] = min(d.hi[i], t.value)
		}
	case Below:
		if pass {
			d.hi[i] = min(d.hi[i], math.Nextafter32(t.value, float32(math.Inf(-1))))
		} else {
			d.lo[i] = max(d.lo[i], t.value)
		}
	default:
		if pass == (t.op == Set) {
			d.set |= 1 << i
		} else {
			d.unset |= 1 << i
		}
		return d.set&d.unset == 0
	}
	return d.lo[i] <= d.hi[i]
}

type cutSearch struct {
	*compiler
	path      []bool
	remaining int
}

// Walk the same priority order as next. Each way the first eligible
// guard can fail passes a disjoint range to the remaining transitions.
// A winning fade blocks all lower-priority cuts for those inputs.
func (s *cutSearch) follow(id uint16, first int, d cutInputs) bool {
	out := s.nodes[id].out
	for n := first; n < len(s.any)+len(out); n++ {
		s.remaining--
		if s.remaining < 0 {
			s.fail("too many input combinations to validate instantaneous transitions at %q", s.nodes[id].name)
			return true
		}
		var i uint16
		if n < len(s.any) {
			i = s.any[n]
		} else {
			i = out[n-len(s.any)]
		}
		l := &s.links[i]
		if l.exit != 0 || l.uses != 0 || !l.applies(id, id, false) {
			continue
		}
		win := d
		possible := true
		for _, t := range l.tests {
			if !win.require(t, true) {
				possible = false
				break
			}
		}
		if !possible {
			continue
		}
		if l.fade == 0 {
			if s.path[l.to] {
				s.fail("instantaneous transition cycle from %q back to %q: add exit time, fade or a trigger", s.nodes[id].name, s.nodes[l.to].name)
				return true
			}
			s.path[id] = true
			if s.follow(l.to, 0, win) {
				return true
			}
			s.path[id] = false
		}
		for _, t := range l.tests {
			fail := d
			if fail.require(t, false) && s.follow(id, n+1, fail) {
				return true
			}
			d.require(t, true)
		}
		return false
	}
	return false
}
