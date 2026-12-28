//god3:sim

package nav

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

// MeshLink joins two places of a Mesh that no ground does, such as the
// ends of a ladder, a jump down or a closed door. Cost is in metres of
// plain ground. Nobody takes a link while it is Disabled, or while the mesh
// has no ground at either end.
type MeshLink struct {
	Kind     string
	From, To Vec3
	Cost     float64
	TwoWay   bool
	Disabled bool
}

func (l MeshLink) check(b Bounds) error {
	for _, p := range [...]Vec3{l.From, l.To} {
		if !(p.X >= b.Min.X && p.X <= b.Max.X && p.Y >= b.Min.Y && p.Y <= b.Max.Y && p.Z >= b.Min.Z && p.Z <= b.Max.Z) {
			return fmt.Errorf("%v lies outside the mesh", p)
		}
	}
	if l.From == l.To {
		return fmt.Errorf("both ends at %v", l.From)
	}
	return checkCost(l.Cost)
}

// linkEdge is one direction of a MeshLink, in voxels. It leads nowhere
// while from is NoPoly.
type linkEdge struct {
	from, to PolyRef
	a, b     Vec3
	cost     int64
}

type meshLinks struct {
	links []MeshLink
	edges []linkEdge // two per link, there and back
	order []int32    // the edges that lead somewhere, by from, then index
	// slope is the least that an edge costs per voxel it covers, at most
	// that of plain ground. Searches need it for a safe estimate.
	slope int32
}

// leaving returns the edges that leave a polygon.
func (s *meshLinks) leaving(r PolyRef) []int32 {
	find := func(r PolyRef) int {
		i, _ := slices.BinarySearchFunc(s.order, r, func(e int32, r PolyRef) int { return cmp.Compare(s.edges[e].from, r) })
		return i
	}
	i := find(r)
	j := i
	for j < len(s.order) && s.edges[s.order[j]].from == r {
		j++
	}
	return s.order[i:j]
}

// WithLinks replaces the links of the mesh. A link is later named by its
// index in links. Its ends snap to the mesh as those of a query do, but
// only half the agent's height up or down, so never to another floor. An
// end may have no ground for now: Rebake looks again.
func (m Mesh) WithLinks(links []MeshLink) (Mesh, error) {
	if m.st == nil {
		return m, fmt.Errorf("links on a zero mesh")
	}
	for i, l := range links {
		if err := l.check(m.st.cfg.Bounds); err != nil {
			return m, fmt.Errorf("link %d (%q): %w", i, l.Kind, err)
		}
	}
	n := m
	n.links = nil
	if len(links) > 0 {
		n.links = n.join(slices.Clone(links))
	}
	// Cached corridors name links by index, so none may outlive this.
	n.tiles = slices.Clone(m.tiles)
	for i := range n.tiles {
		n.touch(int32(i))
	}
	return n, nil
}

// WithLink enables or disables one link. Like Rebake it leaves the mesh it
// is called on as it was; it bakes nothing.
func (m Mesh) WithLink(link int, enabled bool) (Mesh, error) {
	if m.links == nil || link < 0 || link >= len(m.links.links) {
		return m, fmt.Errorf("no link %d", link)
	}
	if m.links.links[link].Disabled == !enabled {
		return m, nil
	}
	s := *m.links
	s.links = slices.Clone(s.links)
	s.links[link].Disabled = !enabled
	m.links = &s
	m.tiles = slices.Clone(m.tiles)
	for _, e := range s.edges[2*link : 2*link+2] {
		if e.from != NoPoly {
			m.touch(e.from.tile())
		}
	}
	return m, nil
}

// Links returns a copy of the links, as WithLinks took them and WithLink
// changed them.
func (m Mesh) Links() []MeshLink {
	if m.links == nil {
		return nil
	}
	return slices.Clone(m.links.links)
}

// LinkCount returns the number of links.
func (m Mesh) LinkCount() int {
	if m.links == nil {
		return 0
	}
	return len(m.links.links)
}

// LinkEnds returns where the ends of a link lie on the mesh. It is false
// when an end has no ground, or when both lie in one polygon, which an
// agent crosses on foot.
func (m Mesh) LinkEnds(link int) (from, to Vec3, ok bool) {
	if m.links == nil || link < 0 || link >= len(m.links.links) {
		return Vec3{}, Vec3{}, false
	}
	e := &m.links.edges[2*link]
	if e.from == NoPoly {
		return Vec3{}, Vec3{}, false
	}
	return m.st.world(e.a), m.st.world(e.b), true
}

// WayOut returns where an agent at p, in the middle of a link, gets back to
// the mesh: at the nearer end, or at the far one if the link only goes there.
// It is false where no link passes within the agent's radius.
func (m Mesh) WayOut(p Vec3) (Vec3, bool) {
	if m.links == nil || !p.finite() {
		return Vec3{}, false
	}
	out, found := Vec3{}, false
	least := m.st.cfg.AgentRadius + m.st.cs
	for i := range m.links.links {
		a, b, ok := m.LinkEnds(i)
		if !ok {
			continue
		}
		d := b.sub(a)
		t := min(max(p.sub(a).dot(d)/d.dot(d), 0), 1)
		off := p.sub(a.add(d.scale(t)))
		if side := math.Sqrt(off.dot(off)); side < least {
			out, least, found = b, side, true
			if m.links.links[i].TwoWay && t < .5 {
				out = a
			}
		}
	}
	return out, found
}

// touch gives a tile a new revision.
func (m *Mesh) touch(tile int32) { m.tiles[tile].rev = m.line.last.Add(1) }

// join finds the polygons at the ends of the links.
func (m *Mesh) join(links []MeshLink) *meshLinks {
	st := m.st
	s := &meshLinks{links: links, edges: make([]linkEdge, 0, 2*len(links)), slope: unit}
	reach := float64(2*st.cfg.AgentRadius)/st.cs + 1
	half := Vec3{reach, st.cfg.AgentHeight / 2 / st.ch, reach}
	for i := range links {
		l := &links[i]
		there := linkEdge{from: NoPoly, to: NoPoly}
		back := there
		from, a, okA := m.nearest(st.voxel(l.From), half)
		to, b, okB := m.nearest(st.voxel(l.To), half)
		if okA && okB && from != to {
			there = linkEdge{from, to, a, b, max(1, int64(math.Round(min(l.Cost/st.cs*unit, 1<<50))))}
			if l.TwoWay {
				back = linkEdge{to, from, b, a, there.cost}
			}
			if d := st.cost(a, b, unit); d > 0 {
				s.slope = int32(min(int64(s.slope), there.cost*unit/d))
			}
		}
		s.edges = append(s.edges, there, back)
	}
	for i := range s.edges {
		if s.edges[i].from != NoPoly {
			s.order = append(s.order, int32(i))
		}
	}
	slices.SortFunc(s.order, func(a, b int32) int {
		return cmp.Or(cmp.Compare(s.edges[a].from, s.edges[b].from), cmp.Compare(a, b))
	})
	return s
}

// rejoin finds the ends of the links again after a rebake, and touches the
// tiles that a link now leaves in another way.
func (m *Mesh) rejoin() {
	if m.links == nil {
		return
	}
	old := m.links
	m.links = m.join(old.links)
	for i, e := range m.links.edges {
		if was := old.edges[i]; was != e {
			for _, r := range [...]PolyRef{was.from, e.from} {
				if r != NoPoly {
					m.touch(r.tile())
				}
			}
		}
	}
}
