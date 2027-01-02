package act

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/exact"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// Ground finds routes. [Grid] and [Mesh] do.
type Ground interface {
	// Route appends the corners of a walk from one point to another, the end
	// included. It is not whole if it ends short of the goal, at the closest
	// place it found, and not ok if there is none.
	Route(from, to mgl32.Vec3, dst []mgl32.Vec3) (route []mgl32.Vec3, whole, ok bool)
}

// Grid finds routes on a navigation grid. A body walks straight across the
// links of a grid or mesh, which suits doors. Name other kinds in the Profile
// to keep off them.
type Grid struct {
	Grid    nav.Grid
	Origin  mgl32.Vec3 // the centre of cell 0, 0, on the ground
	Size    float64    // of a cell, in metres
	Profile nav.Profile
	// Limit bounds the cells a search expands, 0 for nav.MaxExpansions. An
	// action fails when its search runs out, so raise it for long detours on
	// large grids.
	Limit int
}

// Point converts a place in the world to cells.
func (g *Grid) Point(p mgl32.Vec3) nav.Point {
	return nav.Point{X: (float64(p[0]) - float64(g.Origin[0])) / g.Size, Z: (float64(p[2]) - float64(g.Origin[2])) / g.Size}
}

// World converts a place in cells to the world.
func (g *Grid) World(p nav.Point) mgl32.Vec3 {
	return mgl32.Vec3{float32(float64(g.Origin[0]) + float64(p.X*g.Size)), g.Origin[1], float32(float64(g.Origin[2]) + float64(p.Z*g.Size))}
}

// Route implements [Ground]. From the middle of a link, or from a cell that
// closed on the body, it first leads straight back to open ground.
func (g *Grid) Route(from, to mgl32.Vec3, dst []mgl32.Vec3) ([]mgl32.Vec3, bool, bool) {
	a, b := g.Point(from), g.Point(to)
	start, ok := g.Grid.WayOut(a, g.Profile)
	if !ok {
		return dst, false, false
	}
	path := g.Grid.Query(nav.Query{Start: start, Goal: b.Cell(), Profile: g.Profile, Closest: true, Limit: g.Limit})
	if len(path.Cells) == 0 {
		return dst, false, false
	}
	if path.Partial {
		b = path.Cells[len(path.Cells)-1].Center()
	}
	if start != a.Cell() {
		dst, a = append(dst, from), start.Center()
	}
	trail, err := g.Grid.Smooth(path, g.Profile, a, b)
	if err != nil {
		return dst, false, false
	}
	for _, p := range trail.Points {
		dst = append(dst, g.World(p))
	}
	return dst, !path.Partial, true
}

// crossing reports whether b is on its way across a link, or out of a blocked
// cell. It goes on to the far end first: a route from the cell of the near end
// would lead back to the middle of that cell.
func (g *Grid) crossing(b *Body) bool {
	at := g.Point(b.At).Cell()
	if !g.Grid.Open(at) {
		return true
	}
	if b.Next == 0 || int(b.Next) >= len(b.Route) {
		return false
	}
	from, to := g.Point(b.Route[b.Next-1]), g.Point(b.Route[b.Next])
	return at == from.Cell() && !g.Grid.ClearLine(from, to)
}

// RecheckDoors stops a body if a newly closed cell lies on its remaining
// walk. Call it for each body after replacing g.Grid with the result of
// before.WithDoor, before stepping the trees. The next action tick requests
// a new route under the usual Guide.Searches budget. A body without a
// search waits in place. This checks door cells, not changes to links.
func (g *Grid) RecheckDoors(before nav.Grid, b *Body) (nav.DoorBlock, bool) {
	from := g.Point(b.At)
	for i := b.Next; int(i) < len(b.Route); i++ {
		to := g.Point(b.Route[i])
		if block, hit := g.Grid.ClosedSince(before, from, to); hit {
			b.Halt()
			return block, true
		}
		from = to
	}
	return nav.DoorBlock{}, false
}

// Lead gives the route that b wants to an agent of a nav.Crowd, for bodies
// that walk around each other. In each tick, after the trees: Lead every body,
// step the crowd, advance its agents, and call Follow for every body instead
// of Body.Advance. Save the agents too.
//
// Lead gives the agent the profile and the top speed of the walk. It keeps its
// top speed while b stands still: it needs one to step aside for others and
// to walk out of a cell that closed on it.
func (g *Grid) Lead(b *Body, a *nav.Agent, now uint64) {
	a.Profile = g.Profile
	if b.Speed > 0 {
		a.MaxSpeed = b.Speed / g.Size
	} else if a.MaxSpeed == 0 {
		a.MaxSpeed = defaultSpeed / g.Size
	}
	switch {
	case len(b.Route) == 0:
		if a.State != nav.Idle {
			a.Follow(nav.Trail{})
		}
	case b.Planned == now || a.State == nav.Idle:
		trail := nav.Trail{Points: make([]nav.Point, len(b.Route))}
		for i, p := range b.Route {
			trail.Points[i] = g.Point(p)
			// Only the leg of a link spans blocked ground, and a crowd does
			// not walk there by itself.
			if i > 0 && !g.Grid.ClearLine(trail.Points[i-1], trail.Points[i]) {
				trail.Hops = append(trail.Hops, nav.Hop{Step: i - 1})
			}
		}
		a.Follow(trail)
	}
}

// Follow moves b to where the crowd took its agent. An agent at a link goes
// straight across it at its top speed, dt seconds in each call.
func (g *Grid) Follow(b *Body, a *nav.Agent, dt float64) {
	if a.State == nav.AtLink {
		cross(a, dt)
	}
	b.At = g.World(a.Position)
	b.Velocity = mgl32.Vec3{float32(a.Velocity.X * g.Size), 0, float32(a.Velocity.Z * g.Size)}
	if len(b.Route) > 0 {
		b.Next = uint32(a.Next)
		if a.State == nav.AtLink {
			b.Next++ // it is past the near end
		}
		if a.State == nav.Arrived {
			b.Next, b.Short = uint32(len(b.Route)), true // others may be in its place
		}
	}
}

// cross takes an agent one step towards the far end of its link.
func cross(a *nav.Agent, dt float64) {
	end := a.Route.Points[a.Next+1]
	x, z := end.X-a.Position.X, end.Z-a.Position.Z
	far := exact.Hypot(x, z)
	if far <= float64(a.MaxSpeed*dt) {
		a.Position, a.Velocity = end, nav.Point{}
		a.Resume()
		return
	}
	k := a.MaxSpeed / far
	a.Velocity = nav.Point{X: x * k, Z: z * k}
	a.Advance(dt)
}

// Mesh finds routes on a navigation mesh. Route sets Query.Bends, so that a
// body goes over hills and not through them.
type Mesh struct {
	Mesh  nav.Mesh
	Query nav.MeshQuery
}

// Route implements [Ground]. From the middle of a link with no ground in
// reach, it first leads straight to an end of the link.
func (m *Mesh) Route(from, to mgl32.Vec3, dst []mgl32.Vec3) ([]mgl32.Vec3, bool, bool) {
	m.Query.Bends = true
	path := m.Query.Find(m.Mesh, meshPoint(from), meshPoint(to))
	if path.Reason == nav.StartBlocked {
		if end, ok := m.Mesh.WayOut(meshPoint(from)); ok {
			dst = append(dst, from)
			path = m.Query.Find(m.Mesh, end, meshPoint(to))
		}
	}
	if len(path.Points) == 0 {
		return dst, false, false
	}
	for _, p := range path.Points {
		dst = append(dst, bodyPoint(p))
	}
	return dst, !path.Partial, true
}

func meshPoint(p mgl32.Vec3) nav.Vec3 {
	return nav.Vec3{X: float64(p[0]), Y: float64(p[1]), Z: float64(p[2])}
}

func bodyPoint(p nav.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{float32(p.X), float32(p.Y), float32(p.Z)}
}

// crossing reports whether b is on its way across a link. From inside of
// thick walls no ground is in reach, and near the first end a new route would
// lead back to it.
func (m *Mesh) crossing(b *Body) bool {
	if b.Next == 0 || int(b.Next) >= len(b.Route) {
		return false
	}
	from, to := b.Route[b.Next-1], b.Route[b.Next]
	for i := range m.Mesh.LinkCount() {
		a, z, ok := m.Mesh.LinkEnds(i)
		if p, q := bodyPoint(a), bodyPoint(z); ok && (p == from && q == to || p == to && q == from) {
			return true
		}
	}
	return false
}
