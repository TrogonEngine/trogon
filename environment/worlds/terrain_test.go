package worlds

import (
	"errors"
	"maps"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
)

func TestPartitionedGeneration(t *testing.T) {
	g, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	for seed := range uint64(100) {
		run := func(parts ...procedural.Region) map[[2]int32]Cell {
			result := map[[2]int32]Cell{}
			for _, part := range parts {
				err := g.Walk(t.Context(), seed, part, func(c Cell) error {
					x, z := c.X, c.Z
					key := [2]int32{x, z}
					if _, exists := result[key]; exists {
						t.Fatalf("duplicate %v", key)
					}
					if z == 0 && (c.HeightCM != 80 || c.Material != "path") {
						t.Fatalf("blocked path %d %v", seed, key)
					}
					result[key] = c
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			return result
		}
		full := run(procedural.Region{MinX: -32, MinZ: -10, MaxX: 32, MaxZ: 11})
		parts := run(
			procedural.Region{MinX: 3, MinZ: -10, MaxX: 32, MaxZ: 11},
			procedural.Region{MinX: -32, MinZ: -1, MaxX: 3, MaxZ: 11},
			procedural.Region{MinX: -32, MinZ: -10, MaxX: 3, MaxZ: -1},
		)
		if len(full) != 1344 || !maps.Equal(full, parts) {
			t.Fatalf("partition mismatch at seed %d", seed)
		}
	}
}

func TestControls(t *testing.T) {
	for _, bad := range []Config{{TreePercent: -1, PathHeightCM: 1}, {TreePercent: 101, PathHeightCM: 1}, {PathHeightCM: 0}} {
		if _, err := New(bad); err == nil {
			t.Fatal(bad)
		}
	}
	r := procedural.Region{MinX: -32, MaxX: 32, MinZ: -10, MaxZ: 11}
	for _, density := range []int{0, 100} {
		g, err := New(Config{PathZ: -3, PathHeightCM: 135, TreePercent: density})
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		err = g.Walk(t.Context(), 42, r, func(c Cell) error {
			if c.Z == -3 {
				if c.Material != "path" || c.HeightCM != 135 {
					t.Fatal(c)
				}
				count++
			}
			if c.Material == "path" && c.Z != -3 || density == 0 && c.Material == "tree" || density == 100 && c.Material == "grass" {
				t.Fatal(c)
			}
			return nil
		})
		if err != nil || count != 64 {
			t.Fatal(err, count)
		}
		stop := errors.New("stop")
		if err := g.Walk(t.Context(), 42, r, func(Cell) error { return stop }); !errors.Is(err, stop) {
			t.Fatal(err)
		}
	}
}
