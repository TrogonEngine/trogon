package tour

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// CrossingTerrain provides two levels at the same XZ coordinates. The
// open bank beyond the bridge lets the character walk down to the floor.
func CrossingTerrain() terrain.Config {
	c := Terrain()
	c.Crossings = []worlds.Crossing{{
		Floor:   procedural.Region{MinX: -5, MaxX: 5, MinZ: -20, MaxZ: 28},
		FloorCM: 100, TopCM: 500, ThicknessCM: 60, BankM: 8, ApproachM: 6,
		Covers: []worlds.Cover{{Start: -6, End: 6}, {Start: 12, End: 16}},
	}}
	return c
}

func (p *Plugin) crossing(w *core.World, s world.Store) (*terrain.Map, error) {
	t, err := spawn[terrain.Terrain](s, id(0), terrain.TerrainComponentID)
	if err != nil {
		return nil, err
	}
	t.Seed, t.Roads, t.PatchSize = p.cfg.Seed, false, 8
	t.PhysicsDistance, t.ViewDistance = 8, 64
	m, ok := terrain.Of(w)
	if !ok {
		return nil, fmt.Errorf("tour: missing terrain")
	}
	if err := m.Err(); err != nil {
		return nil, err
	}
	// The route visits each upper crossing in both directions, descends
	// the graded bank, then walks the length of the lower passage and back.
	p.route = []Waypoint{
		{-16, 0, false}, {16, 0, true}, {-16, 0, true},
		{-16, 14, false}, {16, 14, true}, {-16, 14, true},
	}
	down, err := bankRoute(m)
	if err != nil {
		return nil, err
	}
	p.route = append(p.route, down...)
	p.route = append(p.route, Waypoint{0, 22, true})
	p.names = []string{"roof east", "roof west", "bridge east", "bridge west", "south portal", "north portal"}
	return m, nil
}

// Keep the camera on the character's side of a roof or bank. The cast
// follows the original view ray so the look direction remains valid.
func clippedEye(sp physics.Space, feet, eye mgl32.Vec3) mgl32.Vec3 {
	target := feet.Add(mgl32.Vec3{0, 1.2, 0})
	delta := eye.Sub(target)
	sq := float32(delta[0]*delta[0]) + float32(delta[1]*delta[1]) + float32(delta[2]*delta[2])
	dist := float32(math.Sqrt(float64(sq)))
	if hit, ok := sp.SphereCast(target, .15, delta, dist, 1); ok && dist > 0 {
		k := max(0, hit.Distance-.02) / dist
		for i := range target {
			target[i] += float32(k * delta[i])
		}
		return target
	}
	return eye
}

// bankRoute connects the bridge to the lower passage. Model two west/east
// approaches, leaving the space above the open floor out of the deck grid.
// Sample the actual banks every half metre to price a safe descent.
func bankRoute(m *terrain.Map) ([]Waypoint, error) {
	top, floor := nav.LevelID{Region: "river", Level: "deck"}, nav.LevelID{Region: "river", Level: "floor"}
	point := func(id nav.LevelID, x, z int) nav.LevelPoint {
		return nav.LevelPoint{Surface: id, Cell: nav.Cell{X: x, Z: z}}
	}
	q := nav.LevelQuery{Start: point(top, -16, 14), Goal: point(floor, 0, -14), HeightCM: 180, MaxStepCM: 35}
	c := CrossingTerrain().Crossings[0]
	var links []nav.Access
	for _, side := range []int{-1, 1} {
		var step, prev int32
		for i := 0; i <= 32; i++ {
			h, ok := m.Height(float32(side*i)/2, 22)
			if !ok {
				return nil, fmt.Errorf("tour: missing bank sample")
			}
			y := int32(math.Round(float64(h) * 100))
			if i > 0 {
				step = max(step, prev-y, y-prev)
			}
			prev = y
		}
		links = append(links, nav.Access{
			From: point(top, side*16, 22), To: point(floor, 0, 22), Kind: "bank", Cost: 16, TwoWay: true,
			ClearanceCM: c.TopCM - c.FloorCM - c.ThicknessCM, StepCM: step,
		})
	}
	plan, err := nav.NewLevelPlan(q, links)
	if err != nil {
		return nil, err
	}
	// One-metre centres in [-16,16] × [14,22]. Beyond the deck
	// keep only the flat approaches outside the two banks.
	upper, err := nav.Bake(33, 9, 0, []nav.Rect{{Min: nav.Cell{X: 3, Z: 2}, Max: nav.Cell{X: 29, Z: 8}}})
	if err != nil {
		return nil, err
	}
	lower, err := nav.Bake(1, 37, 0, nil)
	if err != nil {
		return nil, err
	}
	if err := plan.SetRoom(top, nav.Room{Origin: q.Start.Cell, Grid: upper}); err != nil {
		return nil, err
	}
	if err := plan.SetRoom(floor, nav.Room{Origin: q.Goal.Cell, Grid: lower}); err != nil {
		return nil, err
	}
	route := plan.Find()
	if route.Reason != nav.Complete {
		return nil, fmt.Errorf("tour: no safe descent: %v", route.Reason)
	}
	var path []Waypoint
	for _, leg := range route.Legs {
		for _, cell := range leg.Path.Cells {
			if leg.Surface == top && cell == q.Start.Cell {
				continue
			}
			path = append(path, Waypoint{float32(cell.X), float32(cell.Z), false})
		}
	}
	path[len(path)-1].Landmark = true
	return path, nil
}
