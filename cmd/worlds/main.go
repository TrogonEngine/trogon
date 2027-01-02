// Command worlds prints a deterministic terrain preview or JSON Lines for a
// tile or mesh consumer, or a map of the generated roads and landmarks.
// One cell is one metre, height is in centimetres.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
)

var symbols = map[string]byte{"water": '~', "grass": '.', "tree": 'T', "rock": '^', "path": '='}

func render(w io.Writer, seed uint64, asJSON bool) error {
	g, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		return err
	}
	b := bufio.NewWriter(w)
	enc := json.NewEncoder(b)
	r := procedural.Region{MinX: -32, MaxX: 32, MinZ: -10, MaxZ: 11}
	err = g.Walk(context.Background(), seed, r, func(cell worlds.Cell) error {
		if asJSON {
			return enc.Encode(cell)
		}
		if err := b.WriteByte(symbols[cell.Material]); err != nil {
			return err
		}
		if cell.X == r.MaxX-1 {
			return b.WriteByte('\n')
		}
		return nil
	})
	if err != nil {
		return err
	}
	return b.Flush()
}

// renderRoads maps the default road network: '~' water, '.' grass, ','
// forest, '^' rock, '=' path and roads, 'T' trees, '@' the hub and digits
// the landmarks.
func renderRoads(w io.Writer, seed uint64) error {
	t, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		return err
	}
	g, err := t.Roads(worlds.DefaultRoadConfig())
	if err != nil {
		return err
	}
	n, err := g.Generate(context.Background(), seed, 0)
	if err != nil {
		return err
	}
	marks := map[procedural.Cell]byte{}
	for _, p := range n.Props {
		marks[procedural.Cell{X: p.X, Z: p.Z}] = 'T'
	}
	for i, l := range n.Landmarks {
		marks[l.Cell] = "@0123456789"[min(i, 10)]
	}
	b := bufio.NewWriter(w)
	r := n.Region
	for z := r.MinZ; z < r.MaxZ; z++ {
		for x := r.MinX; x < r.MaxX; x++ {
			c := procedural.Cell{X: x, Z: z}
			m, ok := marks[c]
			if !ok {
				_, biome, _ := n.Ground(c)
				m = "~.,^="[biome]
			}
			b.WriteByte(m)
		}
		b.WriteByte('\n')
	}
	return b.Flush()
}

func main() {
	seed := flag.Uint64("seed", 42, "world seed")
	jsonl := flag.Bool("json", false, "emit JSON Lines instead of text")
	roads := flag.Bool("roads", false, "map roads and landmarks instead")
	flag.Parse()
	var err error
	if *roads {
		err = renderRoads(os.Stdout, *seed)
	} else {
		err = render(os.Stdout, *seed, *jsonl)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
