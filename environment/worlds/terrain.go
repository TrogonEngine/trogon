// Package worlds generates tile and height samples for procedural terrain.
package worlds

import (
	"context"
	"fmt"

	"github.com/trogonengine/trogon/environment/procedural"
)

const (
	water = iota
	grass
	tree
	rock
	path
)

var materials = [...]string{"water", "grass", "tree", "rock", "path"}

// nodeElevation scopes the random numbers of the elevation, so both graphs
// name it.
const nodeElevation = "terrain"

// Ranges of the random corner values: the elevation in centimetres, and the
// moisture from 0 (dry) to 1000 (wet).
const (
	lowest, highest = -240, 560
	driest, wettest = 0, 1000
)

// corner is the random value of a lattice corner. Lattice cells span eight
// metres, including at negative coordinates.
func corner(s procedural.Sample, i, j int32, lo, hi int64) int64 {
	return int64(s.RandomAt(i, j, 0)%uint64(hi-lo+1)) + lo
}

// blend interpolates between the corners of a lattice cell, from the lower
// on X and Z, at ax, az metres from the first.
func blend(v00, v10, v01, v11, ax, az int64) int64 {
	lerp := func(a, b, t int64) int64 { return a*(8-t) + b*t }
	return lerp(lerp(v00, v10, ax), lerp(v01, v11, ax), az) / 64
}

// lattice interpolates random corner values in lo..hi without using
// chunk-local coordinates.
func lattice(lo, hi int64) func(procedural.Sample, []int64) (int64, error) {
	return func(s procedural.Sample, _ []int64) (int64, error) {
		x, z := s.X>>3, s.Z>>3
		return blend(corner(s, x, z, lo, hi), corner(s, x+1, z, lo, hi), corner(s, x, z+1, lo, hi), corner(s, x+1, z+1, lo, hi),
			int64(s.X&7), int64(s.Z&7)), nil
	}
}

// corners evaluates to the corner value at the sample's own coordinates.
func corners(lo, hi int64) func(procedural.Sample, []int64) (int64, error) {
	return func(s procedural.Sample, _ []int64) (int64, error) { return corner(s, s.X, s.Z, lo, hi), nil }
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

// Terrain can be shared by independent Walk and Patches calls.
type Terrain struct {
	paint map[procedural.Cell]PaintedSample
	cfg   Config
	graph *procedural.Graph // height and surface, for Walk
	// field gives the lattice corners of the elevation and the moisture, for
	// patches: blending a patch from its few corners gives what the graph
	// gives at each sample, some forty times faster.
	field *procedural.Graph
}

// New validates the settings once and compiles the generation graph.
func New(c Config) (*Terrain, error) {
	if c.TreePercent < 0 || c.TreePercent > 100 || c.PathHeightCM <= 0 {
		return nil, fmt.Errorf("expected a tree percentage of 0..100 and a positive path height")
	}
	// The raised path stays clear through every seed, including over water.
	nodes := []procedural.Node{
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
		{ID: nodeElevation, Eval: lattice(lowest, highest)},
		{ID: "corridor", Eval: func(s procedural.Sample, _ []int64) (int64, error) {
			if s.Z == c.PathZ {
				return 1, nil
			}
			return 0, nil
		}},
		{ID: "height", Inputs: []string{nodeElevation, "corridor"}, Eval: func(_ procedural.Sample, v []int64) (int64, error) {
			if v[1] != 0 {
				return c.PathHeightCM, nil
			}
			return v[0], nil
		}},
	}
	g, err := procedural.Compile(nodes, "height", "surface")
	if err != nil {
		return nil, err
	}
	f, err := procedural.Compile([]procedural.Node{
		{ID: nodeElevation, Eval: corners(lowest, highest)},
		{ID: "moisture", Eval: corners(driest, wettest)},
	}, nodeElevation, "moisture")
	if err != nil {
		return nil, err
	}
	return &Terrain{cfg: c, graph: g, field: f}, nil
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
