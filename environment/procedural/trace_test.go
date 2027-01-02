package procedural_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	. "github.com/trogonengine/trogon/environment/procedural"
)

func TestTraceSharedLayouts(t *testing.T) {
	for _, layout := range []Layout{forest(), shelf()} {
		p, err := CompileLayout(layout)
		if err != nil {
			t.Fatal(err)
		}
		for _, seed := range []uint64{0, 1, 42, 99, ^uint64(0)} {
			before, err := p.Run(t.Context(), seed)
			if err != nil {
				t.Fatal(err)
			}
			if len(before[0].Instances) == 0 {
				t.Fatal("empty layout")
			}
			var digest [32]byte
			for i, item := range before[0].Instances {
				trace, err := p.Trace(t.Context(), seed, TraceQuery{Output: layout.Outputs[0], Index: i, Limit: 64})
				if err != nil || trace.UnknownAt != "" || trace.Seed != seed || trace.Cell != nil {
					t.Fatal(trace, err)
				}
				var path []string
				for _, n := range trace.Nodes {
					if n.Point != nil {
						path = append(path, n.Op)
						if *n.Point != item.Point {
							t.Fatalf("%s item %d moved at %s", trace.Output, i, n.ID)
						}
					}
				}
				last := trace.Nodes[len(trace.Nodes)-1]
				if len(path) != 4 || !slices.Equal(path[:3], []string{"scatter", "thin", "exclude"}) || last.Item != i || last.Asset != item.Asset {
					t.Fatal(path, last)
				}
				if last.Hash != before[0].Hash() || i != 0 && last.Hash != digest {
					t.Fatal("tracking a different item changed the output hash")
				}
				digest = last.Hash
			}
			after, err := p.Run(t.Context(), seed)
			if err != nil || hash(before) != hash(after) {
				t.Fatal("tracing changed output", err)
			}
			t.Logf("%s seed %d: %d placements, output %x", layout.Outputs[0], seed, len(before[0].Instances), digest)
		}
	}
}

func TestTraceFirstMove(t *testing.T) {
	l := forest()
	l.Nodes[2].Value = scalar(1000)
	l.Nodes[3].Value = box(80, 0, 80, 90, 90)
	otherCalls := 0
	l.Ops = append(l.Ops, Op{Name: "other", Out: Points, Eval: func(Context, []Value) (Value, error) {
		otherCalls++
		return Value{Type: Points}, nil
	}})
	l.Nodes = append(l.Nodes, Call{ID: "other", Op: "other"})
	l.Outputs = []string{"other", "forest", "trees"}
	p, err := CompileLayout(l)
	if err != nil {
		t.Fatal(err)
	}
	c, err := p.Cells(42, 16, region)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Update(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	before := hash(c.Result())
	otherCalls = 0
	cell := Cell{X: -1, Z: 1}
	q := TraceQuery{Output: "forest", Limit: 16}
	a, err := c.Trace(t.Context(), cell, q)
	if err != nil || *a.Cell != cell || *a.Nodes[len(a.Nodes)-1].Point != c.At(cell)[1].Instances[0].Point {
		t.Fatal(a, err)
	}
	fork := c.Fork()
	if err := fork.Set("area", box(-64, 5, -64, 64, 64)); err != nil {
		t.Fatal(err)
	}
	b, err := fork.Trace(t.Context(), cell, q)
	if err != nil {
		t.Fatal(err)
	}
	first, err := a.FirstMove(b)
	if err != nil || first != "trees/grid" || otherCalls != 0 || hash(fork.Result()) != before {
		t.Fatal(first, err, otherCalls)
	}
	t.Logf("cell %v seed %d: first changed placement %s", cell, a.Seed, first)
	if got, err := fork.Trace(t.Context(), cell, TraceQuery{Output: "trees", Limit: 64}); err != nil || got.Output != "trees" {
		t.Fatal(got, err)
	}
	q.Limit = 2
	if _, err = c.Trace(t.Context(), cell, q); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatal(err)
	}
	if _, err = c.Trace(t.Context(), Cell{X: 7}, q); err == nil {
		t.Fatal("invalid cell")
	}
	if _, err = fork.Update(t.Context(), 1); err != nil || hash(c.Result()) != before || hash(fork.Result()) == before {
		t.Fatal(err)
	}
	if done, err := c.Update(t.Context(), 1); err != nil || len(done) != 0 {
		t.Fatal(done, err)
	}
}

func TestTraceDuplicatesAndUnknown(t *testing.T) {
	a, b := Point{X: -1}, Point{X: 3}
	l := Layout{Nodes: []Call{
		{ID: "raw", Value: Value{Type: Points, Points: []Point{a, b, b}}},
		{ID: "clear", Value: box(-2, 0, -1, 0, 1)},
		{ID: "filter", Op: "exclude", Inputs: []string{"raw", "clear"}},
		{ID: "books", Op: "place", Inputs: []string{"filter"}},
	}, Ops: []Op{Exclude, Place("place", "book")}, Outputs: []string{"books"}}
	trace := func() (Trace, error) {
		p, err := CompileLayout(l)
		if err != nil {
			t.Fatal(err)
		}
		return p.Trace(t.Context(), 7, TraceQuery{Output: "books", Index: 1, Limit: 16})
	}
	a1, err := trace()
	if err != nil || a1.Nodes[0].Item != 2 || a1.Nodes[2].Item != 1 {
		t.Fatal(a1, err)
	}
	l.Ops[0].Origin = nil
	a2, err := trace()
	if err != nil || a2.UnknownAt != "filter" || a2.Nodes[0].Point != nil {
		t.Fatal(a2, err)
	}
	if _, err = a1.FirstMove(a2); err == nil {
		t.Fatal("inferred an unknown source")
	}
	l.Ops[0].Origin = func(Value, int, []Value) (int, int) { return 8, 0 }
	if _, err = trace(); err == nil {
		t.Fatal("accepted invalid custom origin")
	}
}

func TestCellEditBoundaries(t *testing.T) {
	for _, seed := range []uint64{0, 7, 42, 999} {
		for _, tc := range []struct {
			x, z int32
			want []Cell
		}{
			{7, 7, []Cell{{0, 0}}},
			{15, 7, []Cell{{0, 0}, {1, 0}}},
			{15, 15, []Cell{{0, 0}, {1, 0}, {0, 1}, {1, 1}}},
			{-1, -1, []Cell{{-1, -1}, {0, -1}, {-1, 0}, {0, 0}}},
		} {
			l := crowded(2)
			l.Nodes[3].Value = box(tc.x, 0, tc.z, tc.x+1, tc.z+1)
			p, err := CompileLayout(l)
			if err != nil {
				t.Fatal(err)
			}
			c, err := p.Cells(seed, 16, region)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = c.Update(t.Context(), 1); err != nil {
				t.Fatal(err)
			}
			before := hash(c.Result())
			l.Nodes[3].Value = box(tc.x-1, 0, tc.z-1, tc.x+1, tc.z+1)
			if err = c.Set("clearing", l.Nodes[3].Value); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if done, err := c.Update(ctx, 4); done != nil || !errors.Is(err, context.Canceled) || hash(c.Result()) != before {
				t.Fatal("cancel published", done, err)
			}
			reverse := slices.Clone(tc.want)
			slices.Reverse(reverse)
			done, err := c.Update(t.Context(), 4, reverse...)
			if err != nil || !slices.Equal(done, tc.want) {
				t.Fatal(seed, done, tc.want, err)
			}
			if !reflect.DeepEqual(sorted(c.Result()[0].Instances), sorted(run(t, l, seed)[0].Instances)) {
				t.Fatal("whole run differs", seed, tc)
			}
			t.Logf("seed %d at (%d,%d): %v", seed, tc.x, tc.z, done)
		}
	}
}
