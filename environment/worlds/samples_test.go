package worlds

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
)

// samples steps along each lattice cell. Every sample must be what blending
// its four corners alone gives, under any mix of path, stamps and paint, and
// wherever the region starts and ends within the lattice.
func TestSamplesMatchBlend(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	for i := range 300 {
		r := procedural.Region{MinX: rng.Int32N(400) - 200, MinZ: rng.Int32N(400) - 200}
		switch i % 10 {
		case 0:
			r.MinX, r.MinZ = math.MaxInt32-60, math.MinInt32+rng.Int32N(9)
		case 1:
			r.MinX, r.MinZ = math.MinInt32+rng.Int32N(9), math.MaxInt32-60
		}
		r.MaxX, r.MaxZ = r.MinX+1+rng.Int32N(40), r.MinZ+1+rng.Int32N(40)
		at := func() procedural.Cell {
			return procedural.Cell{X: r.MinX + rng.Int32N(r.MaxX-r.MinX), Z: r.MinZ + rng.Int32N(r.MaxZ-r.MinZ)}
		}
		cfg := DefaultConfig()
		cfg.PathZ, cfg.PathHeightCM = at().Z, 1+rng.Int64N(900)
		g, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		stamped := map[procedural.Cell]Stamp{}
		var stamps []Stamp
		if i%3 > 0 {
			for range 60 {
				st := Stamp{Cell: at(), HeightCM: rng.Int32N(2000) - 1000, Path: rng.IntN(2) == 0}
				if _, ok := stamped[st.Cell]; !ok {
					stamps, stamped[st.Cell] = append(stamps, st), st
				}
			}
		}
		paint := map[procedural.Cell]PaintedSample{}
		if i%4 == 0 {
			for range 40 {
				paint[at()] = PaintedSample{HeightCM: rng.Int32N(2000) - 1000, Biome: Biome(rng.IntN(5))}
			}
			g = g.Painted(paint)
		}
		in, err := stampInstances(stamps)
		if err != nil {
			t.Fatal(err)
		}
		seed := rng.Uint64()
		height, biome, err := g.samples(t.Context(), seed, r, in)
		if err != nil {
			t.Fatal(err)
		}
		corners := map[procedural.Cell][2]int64{}
		c := procedural.Region{MinX: r.MinX >> 3, MinZ: r.MinZ >> 3, MaxX: (r.MaxX-1)>>3 + 2, MaxZ: (r.MaxZ-1)>>3 + 2}
		if err := g.field.Walk(t.Context(), seed, c, func(x, z int32, v []int64) error {
			corners[procedural.Cell{X: x, Z: z}] = [2]int64{v[0], v[1]}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		k := 0
		for z := r.MinZ; z < r.MaxZ; z++ {
			for x := r.MinX; x < r.MaxX; x++ {
				cell, i, j := procedural.Cell{X: x, Z: z}, x>>3, z>>3
				v00, v10 := corners[procedural.Cell{X: i, Z: j}], corners[procedural.Cell{X: i + 1, Z: j}]
				v01, v11 := corners[procedural.Cell{X: i, Z: j + 1}], corners[procedural.Cell{X: i + 1, Z: j + 1}]
				of := func(n int) int64 { return blend(v00[n], v10[n], v01[n], v11[n], int64(x&7), int64(z&7)) }
				h, path := of(0), z == cfg.PathZ
				if path {
					h = cfg.PathHeightCM
				}
				if s, ok := stamped[cell]; ok {
					h, path = int64(s.HeightCM), path || s.Path
				}
				want := PaintedSample{HeightCM: int32(h), Biome: classify(h, of(1), path)}
				if p, ok := paint[cell]; ok {
					want = p
				}
				if got := (PaintedSample{HeightCM: height[k], Biome: biome[k]}); got != want {
					t.Fatalf("seed %d, region %v, sample %v: %v, want %v", seed, r, cell, got, want)
				}
				k++
			}
		}
		if k != len(height) || k != len(biome) {
			t.Fatalf("%d heights and %d biomes for %d samples", len(height), len(biome), k)
		}
	}
}
