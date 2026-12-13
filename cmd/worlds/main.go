// Command worlds prints a deterministic terrain preview or JSON Lines for a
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

	"github.com/trogonengine/procedural"
	"github.com/trogonengine/worlds"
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

func main() {
	seed := flag.Uint64("seed", 42, "world seed")
	jsonl := flag.Bool("json", false, "emit JSON Lines instead of text")
	flag.Parse()
	if err := render(os.Stdout, *seed, *jsonl); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
