//god3:sim

package physics

import "slices"

// Where a registered compound meets a hull or compound collider, the
// collider's hulls take part as ConvexHulls of one part each.

// asPart returns the hull as a compound of itself. It keeps the hull's own
// faces, in triangles, and its edges.
func (c *convex) asPart() Compound {
	h := &ConvexHull{points: c.verts}
	for i := range c.faces {
		f := &c.faces[i]
		loop := c.loop[f.at : f.at+f.count]
		for k := 2; k < len(loop); k++ {
			h.faces = append(h.faces, convexFace{int(loop[0]), int(loop[k-1]), int(loop[k]), f.n})
		}
	}
	for _, e := range c.edges {
		h.segments = append(h.segments, [2]int{int(e.a), int(e.b)})
		dir, _ := normalize(sub(c.verts[e.b], c.verts[e.a]))
		if !slices.Contains(h.edges, dir) && !slices.Contains(h.edges, neg(dir)) {
			h.edges = append(h.edges, dir)
		}
	}
	return Compound{{Hull: h, Rotation: quat{W: 1}}}
}

// pieces is how many shapes s is made of: more than one for a compound
// collider only.
func (s *shape) pieces() int {
	if s.parts != nil {
		return len(s.parts.parts)
	}
	return 1
}

func (s *shape) piece(i int) shape {
	if s.parts != nil {
		return s.partOf(i)
	}
	return *s
}

// solids returns the convex parts of one piece: those registered for it,
// or its hull. A box or a rounded segment has none.
func (sp *space) solids(s *shape) Compound {
	if s.cvx != nil {
		return s.cvx.solid
	}
	return sp.parts(s)
}
