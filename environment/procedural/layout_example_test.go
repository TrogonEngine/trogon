package procedural_test

import (
	"context"
	"fmt"
	"log"

	"github.com/trogonengine/trogon/environment/procedural"
)

// Spread is shared by the forest and the shelf: scatter, thin, then clear a zone.
var spread = procedural.Subgraph{
	Name: "spread",
	In: []procedural.Pin{
		{Name: "area", Type: procedural.Bounds},
		{Name: "spacing", Type: procedural.Scalar},
		{Name: "keep", Type: procedural.Scalar},
		{Name: "clear", Type: procedural.Bounds},
	},
	Nodes: []procedural.Call{
		{ID: "grid", Op: "scatter", Inputs: []string{"area", "spacing"}},
		{ID: "thin", Op: "thin", Inputs: []string{"grid", "keep"}},
		{ID: "open", Op: "exclude", Inputs: []string{"thin", "clear"}},
	},
	Output: "open",
}

func box(x0, y, z0, x1, z1 int32) procedural.Value {
	return procedural.Value{Type: procedural.Bounds, Box: procedural.Box{Min: [3]int32{x0, y, z0}, Max: [3]int32{x1, y + 1, z1}}}
}

func scalar(v int64) procedural.Value { return procedural.Value{Type: procedural.Scalar, Scalar: v} }

// forest scatters pines on terrain and keeps a clearing open.
func forest() procedural.Layout {
	return procedural.Layout{
		Ops:       []procedural.Op{procedural.Scatter, procedural.Thin, procedural.Exclude, procedural.Place("pines", "pine")},
		Subgraphs: []procedural.Subgraph{spread},
		Nodes: []procedural.Call{
			{ID: "area", Value: box(-64, 0, -64, 64, 64)},
			{ID: "spacing", Value: scalar(16)},
			{ID: "keep", Value: scalar(700)},
			{ID: "clearing", Value: box(-16, 0, -16, 16, 16)},
			{ID: "trees", Op: "spread", Inputs: []string{"area", "spacing", "keep", "clearing"}},
			{ID: "forest", Op: "pines", Inputs: []string{"trees"}},
		},
		Outputs: []string{"forest"},
	}
}

// shelf lays out books on a shelf board, away from terrain, with a gap for a lamp.
func shelf() procedural.Layout {
	return procedural.Layout{
		Ops:       []procedural.Op{procedural.Scatter, procedural.Thin, procedural.Exclude, procedural.Place("books", "book")},
		Subgraphs: []procedural.Subgraph{spread},
		Nodes: []procedural.Call{
			{ID: "board", Value: box(0, 120, 0, 90, 3)},
			{ID: "spacing", Value: scalar(3)},
			{ID: "keep", Value: scalar(800)},
			{ID: "lamp", Value: box(40, 120, 0, 52, 3)},
			{ID: "spines", Op: "spread", Inputs: []string{"board", "spacing", "keep", "lamp"}},
			{ID: "books", Op: "books", Inputs: []string{"spines"}},
		},
		Outputs: []string{"books"},
	}
}

func ExampleCompileLayout() {
	for _, l := range []procedural.Layout{forest(), shelf()} {
		p, err := procedural.CompileLayout(l)
		if err != nil {
			log.Fatal(err)
		}
		v, err := p.Run(context.Background(), 42)
		if err != nil {
			log.Fatal(err)
		}
		first := v[0].Instances[0]
		fmt.Println(len(v[0].Instances), first.Asset, first.X, first.Y, first.Z, first.Yaw)
	}
	_, err := procedural.CompileLayout(procedural.Layout{
		Ops:       []procedural.Op{procedural.Scatter, procedural.Thin, procedural.Exclude},
		Subgraphs: []procedural.Subgraph{spread},
		Nodes: []procedural.Call{
			{ID: "area", Value: box(0, 0, 0, 8, 8)},
			{ID: "bad", Op: "spread", Inputs: []string{"area", "area", "area", "area"}},
		},
		Outputs: []string{"bad"},
	})
	fmt.Println(err)
	// Output:
	// 43 pine -5 0 -55 38
	// 22 book 0 120 0 53
	// node "bad" pin "spacing" wants scalar, but node "area" gives bounds
}
