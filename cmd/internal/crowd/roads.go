package crowd

import (
	"fmt"
	"math/rand/v2"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// maxStep is the step between neighbouring cells in centimetres that roads
// are made with.
const maxStep = 40

// places is where people walk: the roads of a world as a grid, and the spots
// around its landmarks that they go to. Nothing changes it.
type places struct {
	grid  nav.Grid
	minX  float64 // of the region: a cell is at its place in the grid plus this
	minZ  float64
	spots [][]nav.Cell // by landmark
	road  []nav.Cell   // in the middle of the roads
	trees []nav.Point
}

func newPlaces(roads *worlds.Network) (*places, error) {
	r := roads.Region
	t := nav.Terrain{Width: int(r.MaxX - r.MinX), Height: int(r.MaxZ - r.MinZ), MaxStep: maxStep}
	for z := r.MinZ; z < r.MaxZ; z++ {
		for x := r.MinX; x < r.MaxX; x++ {
			c := procedural.Cell{X: x, Z: z}
			h, _, _ := roads.Ground(c)
			t.Elevation = append(t.Elevation, h)
			t.Solid = append(t.Solid, !roads.Reserved(c))
			t.Keep = append(t.Keep, roads.Road(c))
		}
	}
	p := &places{minX: float64(r.MinX), minZ: float64(r.MinZ)}
	cell := func(c procedural.Cell) nav.Cell { return nav.Cell{X: int(c.X - r.MinX), Z: int(c.Z - r.MinZ)} }
	for _, tree := range roads.Props {
		c := cell(procedural.Cell{X: tree.X, Z: tree.Z})
		t.Solid[c.Z*t.Width+c.X] = true
		p.trees = append(p.trees, c.Center())
	}
	var err error
	if p.grid, err = nav.BakeTerrain(t); err != nil {
		return nil, err
	}
	seen := map[nav.Cell]bool{}
	for _, road := range roads.Roads {
		for _, c := range road.Cells {
			if at := cell(c); !seen[at] && p.grid.Open(at) {
				seen[at] = true
				p.road = append(p.road, at)
			}
		}
	}
	for _, l := range roads.Landmarks {
		const around = 3
		at := cell(l.Cell)
		var spots []nav.Cell
		for z := -around; z <= around; z++ {
			for x := -around; x <= around; x++ {
				c := nav.Cell{X: at.X + x, Z: at.Z + z}
				if x*x+z*z <= around*around && p.grid.Open(c) && !p.grid.Find(at, c).Partial {
					spots = append(spots, c)
				}
			}
		}
		if len(spots) == 0 {
			return nil, fmt.Errorf("nowhere to stand at %s", l.Name)
		}
		p.spots = append(p.spots, spots)
	}
	return p, nil
}

// world is the place of a point of the grid, in metres.
func (p *places) world(at nav.Point) (x, z float32) {
	return float32(at.X + p.minX), float32(at.Z + p.minZ)
}

// trail is the way from a point to a spot at another landmark, drawn from
// what dice give.
func (p *places) trail(from nav.Point, dice *rand.Rand) (nav.Trail, error) {
	if len(p.spots) == 0 {
		return nav.Trail{}, fmt.Errorf("no landmarks")
	}
	var err error
	try := func(to nav.Cell) (nav.Trail, bool) {
		if away(from, to.Center()) < 12 {
			return nav.Trail{}, false // it is there already
		}
		path := p.grid.Find(from.Cell(), to)
		if path.Partial {
			err = fmt.Errorf("no way from %v to %v: %s", from.Cell(), to, path.Failure.Reason)
			return nav.Trail{}, false
		}
		var t nav.Trail
		t, err = p.grid.PedestrianTrail(path, from, to.Center(), radius)
		return t, err == nil
	}
	for range 8 {
		spots := p.spots[dice.IntN(len(p.spots))]
		if t, ok := try(spots[dice.IntN(len(spots))]); ok {
			return t, nil
		}
	}
	// All eight draws can pick the landmark we just reached. Fall back
	// to landmark order: following an empty route would leave the walker idle.
	for _, spots := range p.spots {
		for _, to := range spots {
			if t, ok := try(to); ok {
				return t, nil
			}
		}
	}
	if err == nil {
		err = fmt.Errorf("no other landmark at least 12 cells from %v", from.Cell())
	}
	return nav.Trail{}, err
}

// starts are n places on the roads, apart from each other.
func (p *places) starts(n int, dice *rand.Rand) ([]nav.Point, error) {
	if n < 1 || n > len(p.road) {
		return nil, fmt.Errorf("the roads hold %d people, requested %d", len(p.road), n)
	}
	// The first pass leaves 1.4 cells between walkers. On integer road
	// cells only the four direct neighbours are that close. On the
	// second pass any unoccupied cell leaves at least 0.9 cells.
	taken := make(map[nav.Cell]bool, n)
	out := make([]nav.Point, 0, n)
	for pass := range 2 {
		for _, i := range dice.Perm(len(p.road)) {
			at := p.road[i]
			x, z := at.X, at.Z
			if taken[at] || pass == 0 && (taken[nav.Cell{X: x - 1, Z: z}] || taken[nav.Cell{X: x + 1, Z: z}] ||
				taken[nav.Cell{X: x, Z: z - 1}] || taken[nav.Cell{X: x, Z: z + 1}]) {
				continue
			}
			taken[at] = true
			out = append(out, at.Center())
			if len(out) == n {
				return out, nil
			}
		}
	}
	return nil, fmt.Errorf("the roads hold %d of %d people", len(out), n)
}

// recoverRoute checks the original destination against the current grid.
// Other agents are temporary obstacles. Only a confirmed loss of access
// permits a replacement destination.
func (p *Plugin) recoverRoute(at *State, i int) error {
	a := &at.Agents[i]
	goal := a.Route.Points[len(a.Route.Points)-1]
	path := p.places.grid.Query(nav.Query{Start: a.Position.Cell(), Goal: goal.Cell(), Profile: a.Profile})
	if path.Partial {
		switch path.Failure.Reason {
		case nav.Unreachable, nav.GoalBlocked, nav.Forbidden:
			return p.send(at, i)
		}
		// The search budget ran out or the walker has to step off
		// blocked ground. Neither is evidence against the destination.
		return nil
	}
	if a.Waiting > 0 || committed(a) {
		// A door closing farther along can make another route necessary.
		clear := true
		from := a.Position
		for _, next := range a.Route.Points[a.Next:] {
			if !p.places.grid.ClearLine(from, next) {
				clear = false
				break
			}
			from = next
		}
		if clear {
			return nil
		}
	}
	route, err := p.places.grid.PedestrianTrail(path, a.Position, goal, a.Radius)
	if err != nil {
		return err
	}
	a.Follow(route)
	return nil
}

// Once inside, finish the crossing before yielding the turn. A person
// pushed back before entering can safely approach the queue again.
func committed(a *nav.Agent) bool {
	if a.Batch == 0 {
		return false
	}
	for _, q := range a.Route.SingleFile {
		if a.Next == q+2 || a.Next == q+1 && away(a.Position, a.Route.Points[q+1]) <= 1 {
			return true
		}
	}
	return false
}
