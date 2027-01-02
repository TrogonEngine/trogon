// Package trail defines two stateless plugin operations for a tile map.
// Generate takes a JSON Request and returns row-major tile bytes. Route takes
// a JSON Board and returns a JSON array of waypoints including both endpoints.
package trail

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/trogonengine/trogon/content/plugin"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/simulation/navigation"
)

const (
	Generate = plugin.FirstOperation + iota
	Route
)

const (
	Grass byte = iota
	Pine
	Marsh
	Bridge
)

type Request struct {
	Width, Height int
	Seed          uint64
	Start, Goal   nav.Cell
}

type Board struct {
	Request
	Tiles []byte
}

func (r Request) Contains(c nav.Cell) bool {
	return c.X >= 0 && c.Z >= 0 && c.X < r.Width && c.Z < r.Height
}

func (r Request) valid() bool {
	return r.Width >= 8 && r.Width <= 96 && r.Height >= 8 && r.Height <= 96 && r.Contains(r.Start) && r.Contains(r.Goal)
}

// Grid checks the dimensions before allocating or indexing any map data.
func (b Board) Grid() (nav.Grid, error) {
	if !b.valid() || len(b.Tiles) != b.Width*b.Height {
		return nav.Grid{}, errors.New("invalid board dimensions or endpoints")
	}
	var trees []nav.Rect
	var water []nav.Area
	for i, t := range b.Tiles {
		c := nav.Cell{X: i % b.Width, Z: i / b.Width}
		rect := nav.Rect{Min: c, Max: c}
		switch t {
		case Grass, Bridge:
		case Pine:
			trees = append(trees, rect)
		case Marsh:
			water = append(water, nav.Area{Kind: "marsh", Rect: rect})
		default:
			return nav.Grid{}, errors.New("unknown tile")
		}
	}
	g, err := nav.Bake(b.Width, b.Height, 0, trees)
	if err != nil {
		return nav.Grid{}, err
	}
	if !g.Open(b.Start) || !g.Open(b.Goal) {
		return nav.Grid{}, errors.New("blocked endpoint")
	}
	return g.WithAreas(water)
}

// CheckRoute validates the entire smoothed path before play can use it.
func (b Board) CheckRoute(data []byte) ([]nav.Cell, error) {
	g, err := b.Grid()
	if err != nil {
		return nil, err
	}
	var path []nav.Cell
	if err := json.Unmarshal(data, &path); err != nil {
		return nil, err
	}
	if len(path) == 0 || len(path) > len(b.Tiles) || path[0] != b.Start || path[len(path)-1] != b.Goal {
		return nil, errors.New("incomplete route")
	}
	for i := 1; i < len(path); i++ {
		if path[i-1] == path[i] || !g.Clear(path[i-1], path[i]) {
			return nil, errors.New("invalid route segment")
		}
	}
	return path, nil
}

// Navigator uses the engine's weighted grid search. A cost of one makes
// wading as cheap as walking. Higher costs favour the bridge.
func Navigator(marshCost float64) plugin.Handler {
	return func(op uint32, data []byte) ([]byte, error) {
		if op != Route {
			return nil, errors.New("expected route request")
		}
		var b Board
		if err := json.Unmarshal(data, &b); err != nil {
			return nil, err
		}
		g, err := b.Grid()
		if err != nil {
			return nil, err
		}
		profile, err := nav.NewProfile([]nav.AreaCost{{Kind: "marsh", Cost: marshCost}})
		if err != nil {
			return nil, err
		}
		path := g.Query(nav.Query{Start: b.Start, Goal: b.Goal, Profile: profile})
		if path.Partial || len(path.Cells) == 0 {
			return nil, errors.New("no complete route")
		}
		return json.Marshal(path.Cells)
	}
}

// Generator scatters pines at density per thousand, then clears a crossing
// and its two approaches so even the densest forest has a playable route.
func Generator(density int64) plugin.Handler {
	return func(op uint32, data []byte) ([]byte, error) {
		var r Request
		if op != Generate || json.Unmarshal(data, &r) != nil || !r.valid() || density < 0 || density > 1000 {
			return nil, errors.New("invalid forest request or density")
		}
		plan, err := procedural.CompileLayout(procedural.Layout{
			Ops: []procedural.Op{procedural.Scatter, procedural.Thin},
			Nodes: []procedural.Call{
				{ID: "area", Value: procedural.Value{Type: procedural.Bounds, Box: procedural.Box{Max: [3]int32{int32(r.Width), 1, int32(r.Height)}}}},
				{ID: "step", Value: procedural.Value{Type: procedural.Scalar, Scalar: 1}},
				{ID: "keep", Value: procedural.Value{Type: procedural.Scalar, Scalar: density}},
				{ID: "grid", Op: "scatter", Inputs: []string{"area", "step"}},
				{ID: "trees", Op: "thin", Inputs: []string{"grid", "keep"}},
			}, Outputs: []string{"trees"},
		})
		if err != nil {
			return nil, err
		}
		v, err := plan.Run(context.Background(), r.Seed)
		if err != nil {
			return nil, err
		}
		tiles := make([]byte, r.Width*r.Height)
		put := func(x, z int, t byte) { tiles[z*r.Width+x] = t }
		for _, p := range v[0].Points {
			put(int(p.X), int(p.Z), Pine)
		}
		crossing := 1 + int(r.Seed%uint64(r.Height-2))
		for _, c := range []nav.Cell{r.Start, r.Goal} {
			for z := min(c.Z, crossing); z <= max(c.Z, crossing); z++ {
				put(c.X, z, Grass)
			}
		}
		for x := min(r.Start.X, r.Goal.X); x <= max(r.Start.X, r.Goal.X); x++ {
			put(x, crossing, Grass)
		}
		for z := range r.Height {
			left := r.Width/2 - 1 + int((uint64(z/3)+r.Seed)%3) - 1
			for x := left; x < left+3; x++ {
				if z == crossing {
					put(x, z, Bridge)
				} else {
					put(x, z, Marsh)
				}
			}
		}
		return tiles, nil
	}
}
