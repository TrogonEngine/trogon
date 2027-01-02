package procedural_test

import (
	"testing"

	. "github.com/trogonengine/trogon/environment/procedural"
)

// bigForest is forest over a kilometre with trees every four units.
func bigForest() Layout {
	l := forest()
	l.Nodes[0].Value = box(-512, 0, -512, 512, 512)
	l.Nodes[1].Value = scalar(4)
	return l
}

func BenchmarkPlanRun(b *testing.B) {
	p, err := CompileLayout(bigForest())
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := p.Run(b.Context(), 42); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCellsUpdate(b *testing.B) {
	p, err := CompileLayout(bigForest())
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		c, err := p.Cells(42, 32, box(-512, 0, -512, 512, 512).Box)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := c.Update(b.Context(), 1); err != nil {
			b.Fatal(err)
		}
		c.Result()
	}
}

// BenchmarkCellsFixedPoints places a hand-made list of points, a constant that
// every cell reads.
func BenchmarkCellsFixedPoints(b *testing.B) {
	v, err := Scatter.Eval(Context{Seed: 1}, []Value{box(-512, 0, -512, 512, 512), scalar(10)})
	if err != nil {
		b.Fatal(err)
	}
	p, err := CompileLayout(Layout{
		Ops:     []Op{Place("pines", "pine")},
		Nodes:   []Call{{ID: "points", Value: v}, {ID: "trees", Op: "pines", Inputs: []string{"points"}}},
		Outputs: []string{"trees"},
	})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		c, err := p.Cells(42, 32, box(-512, 0, -512, 512, 512).Box)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := c.Update(b.Context(), 1); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkGraphWalk is a small terrain graph: value noise read by several
// nodes, on a 64 by 64 region.
func BenchmarkGraphWalk(b *testing.B) {
	g, err := Compile(terrain(), "height", "tile", "wet")
	if err != nil {
		b.Fatal(err)
	}
	emit := func(int32, int32, []int64) error { return nil }
	b.ReportAllocs()
	for b.Loop() {
		if err := g.Walk(b.Context(), 42, Region{MinX: -32, MinZ: -32, MaxX: 32, MaxZ: 32}, emit); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkGraphOverhead leaves only the cost of the walk itself.
func BenchmarkGraphOverhead(b *testing.B) {
	add := func(_ Sample, v []int64) (int64, error) { return v[0] + v[1], nil }
	one := func(s Sample, _ []int64) (int64, error) { return int64(s.X), nil }
	g, err := Compile([]Node{
		{ID: "a", Eval: one}, {ID: "b", Eval: one},
		{ID: "c", Inputs: []string{"a", "b"}, Eval: add}, {ID: "d", Inputs: []string{"c", "a"}, Eval: add},
		{ID: "e", Inputs: []string{"d", "c"}, Eval: add}, {ID: "f", Inputs: []string{"e", "b"}, Eval: add},
	}, "f")
	if err != nil {
		b.Fatal(err)
	}
	emit := func(int32, int32, []int64) error { return nil }
	b.ReportAllocs()
	for b.Loop() {
		if err := g.Walk(b.Context(), 42, Region{MaxX: 64, MaxZ: 64}, emit); err != nil {
			b.Fatal(err)
		}
	}
}

func terrain() []Node {
	noise := func(s Sample, _ []int64) (int64, error) {
		const cell = 8
		x, z := s.X>>3, s.Z>>3
		fx, fz := int64(s.X&(cell-1)), int64(s.Z&(cell-1))
		at := func(x, z int32) int64 { return int64(s.RandomAt(x, z, 0) % 1000) }
		top := at(x, z)*(cell-fx) + at(x+1, z)*fx
		bottom := at(x, z+1)*(cell-fx) + at(x+1, z+1)*fx
		return (top*(cell-fz) + bottom*fz) / (cell * cell), nil
	}
	return []Node{
		{ID: "hills", Eval: noise},
		{ID: "moisture", Eval: noise},
		{ID: "height", Inputs: []string{"hills", "moisture"}, Eval: func(_ Sample, v []int64) (int64, error) { return v[0] - v[1]/4, nil }},
		{ID: "wet", Inputs: []string{"moisture", "height"}, Eval: func(_ Sample, v []int64) (int64, error) { return max(0, v[0]-v[1]), nil }},
		{ID: "tile", Inputs: []string{"height", "wet"}, Eval: func(s Sample, v []int64) (int64, error) {
			return v[0]/100*8 + v[1]/200 + int64(s.RandomAt(s.X, s.Z, 0)%4), nil
		}},
	}
}
