package procedural_test

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	. "github.com/trogonengine/trogon/environment/procedural"
)

// crowd keeps a point unless a lower-ranked neighbour lies within r on X
// and Z, so each output depends on the points around it.
func crowd(r int32) Op {
	abs := func(v int32) int32 { return max(v, -v) }
	return Op{Name: "crowd", In: []Pin{{"points", Points}}, Out: Points, Reach: r, Eval: func(c Context, in []Value) (Value, error) {
		rank := func(p Point) uint64 { return c.RandomAt(p.X, p.Z, 0) }
		var out []Point
		for _, p := range in[0].Points {
			if !slices.ContainsFunc(in[0].Points, func(q Point) bool {
				return q != p && abs(q.X-p.X) <= r && abs(q.Z-p.Z) <= r && rank(q) < rank(p)
			}) {
				out = append(out, p)
			}
		}
		return Value{Type: Points, Points: out}, nil
	}}
}

// crowded is the forest with a spacing pass between the trees and the pines.
func crowded(reach int32) Layout {
	l := forest()
	l.Ops = append(l.Ops, crowd(reach))
	l.Nodes[1].Value = scalar(4)
	l.Nodes[5].Inputs = []string{"spaced"}
	l.Nodes = append(l.Nodes, Call{ID: "spaced", Op: "crowd", Inputs: []string{"trees"}})
	return l
}

var region = Box{Min: [3]int32{-64, 0, -64}, Max: [3]int32{64, 1, 64}}

func cells(t *testing.T, l Layout, workers int, first ...Cell) *Cells {
	t.Helper()
	p, err := CompileLayout(l)
	if err != nil {
		t.Fatal(err)
	}
	c, err := p.Cells(7, 16, region)
	if err != nil {
		t.Fatal(err)
	}
	if done, err := c.Update(t.Context(), workers, first...); err != nil || len(done) != 64 {
		t.Fatal(len(done), err)
	}
	return c
}

func hash(v []Value) string { return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%+v", v))) }

func sorted(v []Instance) []Instance {
	return slices.SortedFunc(slices.Values(v), func(a, b Instance) int {
		return cmp.Or(cmp.Compare(a.Z, b.Z), cmp.Compare(a.X, b.X), cmp.Compare(a.Yaw, b.Yaw))
	})
}

func every() []Cell {
	var all []Cell
	for z := int32(-4); z < 4; z++ {
		for x := int32(-4); x < 4; x++ {
			all = append(all, Cell{X: x, Z: z})
		}
	}
	return all
}

func TestCellsMatchTheWholeRunInAnySchedule(t *testing.T) {
	for _, l := range []Layout{forest(), crowded(6), crowded(40)} {
		whole := run(t, l, 7)[0].Instances
		want := hash(cells(t, l, 1).Result())
		got := cells(t, l, 1).Result()[0].Instances
		if len(got) == 0 || !reflect.DeepEqual(sorted(got), sorted(whole)) {
			t.Fatalf("cells give %d instances, the whole run %d", len(got), len(whole))
		}
		order := every()
		for i, workers := range []int{1, 2, 8, 0} {
			rand.New(rand.NewPCG(uint64(i), 1)).Shuffle(len(order), func(a, b int) { order[a], order[b] = order[b], order[a] })
			if got := hash(cells(t, l, workers, order...).Result()); got != want {
				t.Fatalf("%d workers: %s, want %s", workers, got, want)
			}
		}
	}
}

func TestCellsKeepSharedOutputsInsideTheirOwnCell(t *testing.T) {
	l := crowded(6)
	l.Outputs = []string{"trees", "forest"}
	c := cells(t, l, 4)
	got, want := c.Result(), run(t, l, 7)
	if len(got[0].Points) != len(want[0].Points) || !reflect.DeepEqual(sorted(got[1].Instances), sorted(want[1].Instances)) {
		t.Fatalf("got %d points and %d trees, want %d and %d", len(got[0].Points), len(got[1].Instances), len(want[0].Points), len(want[1].Instances))
	}
	for _, cell := range every() {
		for _, p := range c.At(cell)[0].Points {
			if p.X < cell.X*16 || p.X >= (cell.X+1)*16 || p.Z < cell.Z*16 || p.Z >= (cell.Z+1)*16 {
				t.Fatalf("cell %v includes neighbour's point %v", cell, p)
			}
		}
	}
}

func TestEditJustOutsideRegionReachesEdgeCell(t *testing.T) {
	shift := Op{Name: "shift", In: []Pin{{"points", Points}}, Out: Points, Reach: 1,
		Eval: func(_ Context, in []Value) (Value, error) {
			out := Value{Type: Points}
			for _, p := range in[0].Points {
				p.X++
				out.Points = append(out.Points, p)
			}
			return out, nil
		}}
	l := Layout{
		Ops: []Op{shift},
		Nodes: []Call{
			{ID: "raw", Value: Value{Type: Points, Points: []Point{{X: -65, Z: 8}}}},
			{ID: "shifted", Op: "shift", Inputs: []string{"raw"}},
		},
		Outputs: []string{"shifted"},
	}
	c := cells(t, l, 2)
	if got := c.Result()[0].Points; !slices.Equal(got, []Point{{X: -64, Z: 8}}) {
		t.Fatalf("initial points %v", got)
	}
	if err := c.Set("raw", Value{Type: Points}); err != nil {
		t.Fatal(err)
	}
	done, err := c.Update(t.Context(), 2)
	if err != nil || !slices.Equal(done, []Cell{{X: -4, Z: 0}}) || len(c.Result()[0].Points) != 0 {
		t.Fatalf("updated %v, remaining points %v, err %v", done, c.Result()[0].Points, err)
	}
}

func TestEditRegeneratesOnlyReachedCells(t *testing.T) {
	block := func(x0, x1, z0, z1 int32) []Cell {
		var out []Cell
		for _, c := range every() {
			if c.X >= x0 && c.X <= x1 && c.Z >= z0 && c.Z <= z1 {
				out = append(out, c)
			}
		}
		return out
	}
	wider := box(-16, 0, -16, 32, 16)
	for _, tc := range []struct {
		name  string
		l     Layout
		id    string
		value Value
		want  []Cell
	}{
		// The clearing spans cells -1..0 and grows into cell 1 on X.
		{"clearing", forest(), "clearing", wider, block(-1, 1, -1, 0)},
		// A reach of 6 pulls in the ring of neighbours.
		{"clearing with reach", crowded(6), "clearing", wider, block(-2, 2, -2, 1)},
		{"spacing", forest(), "spacing", scalar(8), every()},
		{"keep", crowded(6), "keep", scalar(500), every()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := cells(t, tc.l, 4)
			before := c.At(Cell{X: 3, Z: 3})
			if err := c.Set(tc.id, tc.value); err != nil {
				t.Fatal(err)
			}
			done, err := c.Update(t.Context(), 4)
			if err != nil || !slices.Equal(done, tc.want) {
				t.Fatalf("regenerated %v, want %v (%v)", done, tc.want, err)
			}
			if again, err := c.Update(t.Context(), 4); len(again) != 0 || err != nil {
				t.Fatal(again, err)
			}
			if len(tc.want) < 64 && !reflect.DeepEqual(before, c.At(Cell{X: 3, Z: 3})) {
				t.Fatal("untouched cell changed")
			}
			edited := tc.l
			edited.Nodes = slices.Clone(edited.Nodes)
			for i := range edited.Nodes {
				if edited.Nodes[i].ID == tc.id {
					edited.Nodes[i].Value = tc.value
				}
			}
			if got, want := hash(c.Result()), hash(cells(t, edited, 4).Result()); got != want {
				t.Fatal("incremental result differs from a fresh one")
			}
		})
	}
}

func TestCancelledUpdateKeepsThePreviousResult(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var calls atomic.Int64
	l := crowded(6)
	l.Ops = append(l.Ops, Op{Name: "gate", In: []Pin{{"points", Points}}, Out: Points, Eval: func(_ Context, in []Value) (Value, error) {
		if calls.Add(1) == 70 {
			cancel()
		}
		return in[0], nil
	}})
	l.Nodes[5].Inputs = []string{"gated"}
	l.Nodes = append(l.Nodes, Call{ID: "gated", Op: "gate", Inputs: []string{"spaced"}})
	c := cells(t, l, 8)
	before := hash(c.Result())
	if err := c.Set("clearing", box(-64, 0, -64, 64, 64)); err != nil {
		t.Fatal(err)
	}
	if done, err := c.Update(ctx, 8); !errors.Is(err, context.Canceled) || done != nil {
		t.Fatal(done, err)
	}
	if got := hash(c.Result()); got != before {
		t.Fatal("cancelled update changed the result")
	}
	if done, err := c.Update(t.Context(), 8); err != nil || len(done) != 64 || len(c.Result()[0].Instances) != 0 {
		t.Fatal(len(done), err)
	}

	// A failing cell discards the cells that finished.
	stop := errors.New("stop")
	l.Ops[len(l.Ops)-1].Eval = func(c Context, in []Value) (Value, error) {
		if w, _ := c.Window(); w.Min[0] == 32 && w.Min[2] == 32 {
			return Value{}, stop
		}
		return in[0], nil
	}
	p, _ := CompileLayout(l)
	fresh, _ := p.Cells(7, 16, region)
	if _, err := fresh.Update(t.Context(), 2); !errors.Is(err, stop) || !strings.HasPrefix(err.Error(), "cell 2,2: ") {
		t.Fatal(err)
	}
	if fresh.At(Cell{}) != nil || len(fresh.Result()[0].Instances) != 0 {
		t.Fatal("failed update left cells behind")
	}
}

func TestCellsRejectsWhatItCannotSplit(t *testing.T) {
	count := Op{Name: "count", In: []Pin{{"points", Points}}, Out: Scalar, Eval: func(_ Context, in []Value) (Value, error) {
		return scalar(int64(len(in[0].Points))), nil
	}}
	l := forest()
	l.Ops = append(l.Ops, count)
	l.Nodes = append(l.Nodes, Call{ID: "n", Op: "count", Inputs: []string{"trees"}})
	l.Outputs = []string{"n"}
	p, err := CompileLayout(l)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := CompileLayout(forest())
	if err != nil {
		t.Fatal(err)
	}
	c, err := ok.Cells(1, 16, region)
	if err != nil {
		t.Fatal(err)
	}
	// Use the unsplittable plan so skipping the size check cannot allocate the whole grid.
	huge := Box{Min: [3]int32{math.MinInt32, 0, math.MinInt32}, Max: [3]int32{math.MaxInt32, 1, math.MaxInt32}}
	if _, err := p.Cells(1, 1, huge); err == nil || !strings.Contains(err.Error(), "more than 65536") {
		t.Fatalf("expected cell limit error, got %v", err)
	}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{func() error { _, err := p.Cells(1, 16, region); return err }(), `node "n": cells cannot split points into scalar`},
		{func() error { _, err := ok.Cells(1, 0, region); return err }(), `cell size 0 below 1`},
		{func() error { _, err := ok.Cells(1, 16, Box{}); return err }(), `empty region`},
		{func() error { _, err := ok.Cells(1, 1, Box{Max: [3]int32{257, 1, 256}}); return err }(), `65792 cells, more than 65536`},
		{c.Set("ghost", scalar(1)), `no constant "ghost" in the plan`},
		{c.Set("trees/grid", scalar(1)), `no constant "trees/grid" in the plan`},
		{c.Set("spacing", box(0, 0, 0, 1, 1)), `constant "spacing" holds scalar, got bounds`},
		{func() error {
			_, err := CompileLayout(Layout{Ops: []Op{{Name: "x", Out: Scalar, Reach: -1, Eval: Thin.Eval}}})
			return err
		}(), `invalid op "x"`},
	} {
		if got := fmt.Sprint(tc.err); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestEditingPointsDirtiesTheirCells(t *testing.T) {
	pts := func(p ...Point) Value { return Value{Type: Points, Points: p} }
	l := Layout{
		Ops: []Op{Place("rocks", "rock")},
		Nodes: []Call{
			{ID: "at", Value: pts(Point{X: 1, Z: 1}, Point{X: 40, Z: -3})},
			{ID: "rocks", Op: "rocks", Inputs: []string{"at"}},
			{ID: "bounds", Value: box(0, 0, 0, 1, 1)},
			{ID: "props", Value: Value{Type: Instances, Instances: []Instance{{Asset: "a"}, {Point: Point{X: 63, Z: 63}, Asset: "b"}}}},
		},
		Outputs: []string{"rocks", "bounds", "props"},
	}
	c := cells(t, l, 2)
	if err := c.Set("at", pts(Point{X: -20, Z: 1}, Point{X: 40, Z: -3})); err != nil {
		t.Fatal(err)
	}
	want := []Cell{{X: 2, Z: -1}, {X: -2, Z: 0}, {X: 0, Z: 0}}
	if done, err := c.Update(t.Context(), 2); err != nil || !slices.Equal(done, want) {
		t.Fatal(done, err)
	}
	v := c.Result()
	if len(v[0].Instances) != 2 || v[0].Instances[0].X != 40 || v[0].Instances[1].X != -20 || v[1].Box != box(0, 0, 0, 1, 1).Box {
		t.Fatalf("%+v", v)
	}
	if err := c.Set("props", Value{Type: Instances, Instances: []Instance{{Asset: "c"}}}); err != nil {
		t.Fatal(err)
	}
	if done, err := c.Update(t.Context(), 2); err != nil || !slices.Equal(done, []Cell{{X: 0, Z: 0}, {X: 3, Z: 3}}) {
		t.Fatal(done, err)
	}
	if got := c.Result()[2].Instances; len(got) != 1 || got[0].Asset != "c" {
		t.Fatalf("%+v", got)
	}
	// Bounds read by every cell dirty them all.
	if err := c.Set("bounds", box(0, 0, 0, 2, 2)); err != nil {
		t.Fatal(err)
	}
	if done, err := c.Update(t.Context(), 2); err != nil || len(done) != 64 || c.Result()[1].Box.Max[0] != 2 {
		t.Fatal(len(done), err)
	}
}
