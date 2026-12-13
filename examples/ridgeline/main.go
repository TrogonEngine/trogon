// Command ridgeline prints a deterministic terrain preview or JSON Lines for a
// tile or mesh consumer. One cell is one metre, height is in centimetres.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/trogonengine/trogon/switchyard"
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
func elevation(s switchyard.Sample, _ []int64) (int64, error) {
	x, z := s.X>>3, s.Z>>3
	ax, az := int64(s.X&7), int64(s.Z&7)
	at := func(i, j int32) int64 { return int64(s.RandomAt(i, j, 0)%801) - 240 }
	lerp := func(a, b, t int64) int64 { return a*(8-t) + b*t }
	return lerp(lerp(at(x, z), at(x+1, z), ax), lerp(at(x, z+1), at(x+1, z+1), ax), az) / 64, nil
}

func terrain() (*switchyard.Graph, error) {
	// The raised path stays clear through every seed, including over water.
	return switchyard.Compile([]switchyard.Node{
		{ID: "surface", Inputs: []string{"height", "corridor"}, Eval: func(s switchyard.Sample, v []int64) (int64, error) {
			switch {
			case v[1] != 0:
				return path, nil
			case v[0] <= 0:
				return water, nil
			case v[0] > 350:
				return rock, nil
			case s.RandomAt(s.X, s.Z, 1)%100 < 16:
				return tree, nil
			default:
				return grass, nil
			}
		}},
		{ID: "terrain", Eval: elevation},
		{ID: "corridor", Eval: func(s switchyard.Sample, _ []int64) (int64, error) {
			if s.Z == 0 {
				return 1, nil
			}
			return 0, nil
		}},
		{ID: "height", Inputs: []string{"terrain", "corridor"}, Eval: func(_ switchyard.Sample, v []int64) (int64, error) {
			if v[1] != 0 {
				return 80, nil
			}
			return v[0], nil
		}},
	}, "height", "surface")
}

type cell struct {
	X        int32  `json:"x"`
	Z        int32  `json:"z"`
	Height   int64  `json:"height_cm"`
	Material string `json:"material"`
}

func render(w io.Writer, seed uint64, asJSON bool) error {
	g, err := terrain()
	if err != nil {
		return err
	}
	b := bufio.NewWriter(w)
	enc := json.NewEncoder(b)
	r := switchyard.Region{MinX: -32, MaxX: 32, MinZ: -10, MaxZ: 11}
	err = g.Walk(context.Background(), seed, r, func(x, z int32, v []int64) error {
		if asJSON {
			return enc.Encode(cell{x, z, v[0], materials[v[1]]})
		}
		if err := b.WriteByte("~.T^="[v[1]]); err != nil {
			return err
		}
		if x == r.MaxX-1 {
			return b.WriteByte('\n')
		}
		return nil
	})
	if err != nil {
		return err
	}
	return b.Flush()
}

func main() {
	seed := flag.Uint64("seed", 42, "world seed")
	jsonl := flag.Bool("json", false, "emit JSON Lines instead of text")
	flag.Parse()
	if err := render(os.Stdout, *seed, *jsonl); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
