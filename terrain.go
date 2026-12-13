// Package worlds generates tile and height samples for procedural terrain.
package worlds

import (
	"context"
	"fmt"

	"github.com/trogonengine/procedural"
)

const (
	water = iota
	grass
	tree
	rock
	path
)

var materials = [...]string{"water", "grass", "tree", "rock", "path"}

// Interpolate a lattice of heights without using chunk-local coordinates.
// Each lattice cell spans eight metres, including at negative coordinates.
func elevation(s procedural.Sample, _ []int64) (int64, error) {
	x, z := s.X>>3, s.Z>>3
	ax, az := int64(s.X&7), int64(s.Z&7)
	at := func(i, j int32) int64 { return int64(s.RandomAt(i, j, 0)%801) - 240 }
	lerp := func(a, b, t int64) int64 { return a*(8-t) + b*t }
	return lerp(lerp(at(x, z), at(x+1, z), ax), lerp(at(x, z+1), at(x+1, z+1), ax), az) / 64, nil
}

// Config uses world metres on X/Z and centimetres for height.
// TreePercent applies only to grass cells outside the path.
type Config struct {
	TreePercent  int
	PathZ        int32
	PathHeightCM int64
}

// DefaultConfig reproduces the original 64 by 21 terrain example.
func DefaultConfig() Config { return Config{TreePercent: 16, PathHeightCM: 80} }

// Terrain can be shared by independent Walk calls.
type Terrain struct{ graph *procedural.Graph }

// New validates the settings once and compiles the generation graph.
func New(c Config) (*Terrain, error) {
	if c.TreePercent < 0 || c.TreePercent > 100 || c.PathHeightCM <= 0 {
		return nil, fmt.Errorf("expected a tree percentage of 0..100 and a positive path height")
	}
	// The raised path stays clear through every seed, including over water.
	g, err := procedural.Compile([]procedural.Node{
		{ID: "surface", Inputs: []string{"height", "corridor"}, Eval: func(s procedural.Sample, v []int64) (int64, error) {
			switch {
			case v[1] != 0:
				return path, nil
			case v[0] <= 0:
				return water, nil
			case v[0] > 350:
				return rock, nil
			case s.RandomAt(s.X, s.Z, 1)%100 < uint64(c.TreePercent):
				return tree, nil
			default:
				return grass, nil
			}
		}},
		{ID: "terrain", Eval: elevation},
		{ID: "corridor", Eval: func(s procedural.Sample, _ []int64) (int64, error) {
			if s.Z == c.PathZ {
				return 1, nil
			}
			return 0, nil
		}},
		{ID: "height", Inputs: []string{"terrain", "corridor"}, Eval: func(_ procedural.Sample, v []int64) (int64, error) {
			if v[1] != 0 {
				return c.PathHeightCM, nil
			}
			return v[0], nil
		}},
	}, "height", "surface")
	if err != nil {
		return nil, err
	}
	return &Terrain{graph: g}, nil
}

// Cell describes a square metre of ground. Material is water, grass,
// tree, rock or path. Tree marks a placement, not an instantiated model.
type Cell struct {
	X        int32  `json:"x"`
	Z        int32  `json:"z"`
	HeightCM int64  `json:"height_cm"`
	Material string `json:"material"`
}

// Walk emits a half-open region in row order. Return an error to stop early.
func (t *Terrain) Walk(ctx context.Context, seed uint64, r procedural.Region, emit func(Cell) error) error {
	if t == nil || t.graph == nil || emit == nil {
		return fmt.Errorf("missing terrain or cell callback")
	}
	return t.graph.Walk(ctx, seed, r, func(x, z int32, v []int64) error {
		return emit(Cell{X: x, Z: z, HeightCM: v[0], Material: materials[v[1]]})
	})
}
