package procedural_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	. "github.com/trogonengine/trogon/environment/procedural"
)

func run(t *testing.T, l Layout, seed uint64) []Value {
	t.Helper()
	p, err := CompileLayout(l)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.Run(t.Context(), seed)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSharedNodesAreSeededPerLayout(t *testing.T) {
	trees, books := run(t, forest(), 7)[0].Instances, run(t, shelf(), 7)[0].Instances
	if !reflect.DeepEqual(trees, run(t, forest(), 7)[0].Instances) || reflect.DeepEqual(trees, run(t, forest(), 8)[0].Instances) {
		t.Fatal("forest is not a function of its seed")
	}
	for _, tree := range trees {
		if tree.Asset != "pine" || tree.Y != 0 || tree.X < -64 || tree.X >= 64 || tree.Z < -64 || tree.Z >= 64 ||
			tree.X >= -16 && tree.X < 16 && tree.Z >= -16 && tree.Z < 16 || tree.Yaw < 0 || tree.Yaw >= 360 {
			t.Fatalf("tree out of place: %+v", tree)
		}
	}
	for _, b := range books {
		if b.Asset != "book" || b.Y != 120 || b.X < 0 || b.X >= 90 || b.Z < 0 || b.Z >= 3 || b.X >= 40 && b.X < 52 {
			t.Fatalf("book out of place: %+v", b)
		}
	}
	if len(trees) == 0 || len(books) == 0 {
		t.Fatal(len(trees), len(books))
	}
	// Each call of the shared subgraph draws its own stream.
	l := forest()
	l.Nodes = append(l.Nodes,
		Call{ID: "more", Op: "spread", Inputs: []string{"area", "spacing", "keep", "clearing"}},
		Call{ID: "again", Op: "pines", Inputs: []string{"more"}})
	l.Outputs = []string{"forest", "again"}
	v := run(t, l, 7)
	if !reflect.DeepEqual(v[0].Instances, trees) || reflect.DeepEqual(v[1].Instances, trees) {
		t.Fatal("subgraph calls share a stream")
	}
}

func TestScatterAgreesAcrossOverlappingAreas(t *testing.T) {
	area := func(x0, x1 int32) Layout {
		return Layout{
			Ops: []Op{Scatter},
			Nodes: []Call{
				{ID: "area", Value: Value{Type: Bounds, Box: Box{Min: [3]int32{x0, 0, -9}, Max: [3]int32{x1, 1, 9}}}},
				{ID: "step", Value: Value{Type: Scalar, Scalar: 4}},
				{ID: "grid", Op: "scatter", Inputs: []string{"area", "step"}},
			},
			Outputs: []string{"grid"},
		}
	}
	whole := map[Point]bool{}
	for _, p := range run(t, area(-21, 21), 3)[0].Points {
		whole[p] = true
	}
	n := 0
	for _, part := range []Layout{area(-21, 2), area(2, 21)} {
		for _, p := range run(t, part, 3)[0].Points {
			if !whole[p] {
				t.Fatalf("partial point %+v missing from the whole", p)
			}
			n++
		}
	}
	if n != len(whole) {
		t.Fatal(n, len(whole))
	}
}

func layoutErr(l Layout) string {
	_, err := CompileLayout(l)
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestCompileLayoutChecksForwardSubgraphReferences(t *testing.T) {
	outer := Subgraph{Name: "outer", Nodes: []Call{{ID: "nested", Op: "inner"}}, Output: "nested"}
	for _, tc := range []struct {
		inner Subgraph
		want  string
	}{
		{Subgraph{Name: "inner", Output: "missing"}, `subgraph "inner": missing output "missing"`},
		{Subgraph{Name: "inner", Output: "a", Nodes: []Call{{ID: "a"}, {ID: "a"}}}, `duplicate node "outer/nested/a"`},
	} {
		l := Layout{Subgraphs: []Subgraph{outer, tc.inner}, Nodes: []Call{{ID: "root", Op: "outer"}}, Outputs: []string{"root"}}
		if got := layoutErr(l); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestCompileLayoutNamesNodes(t *testing.T) {
	ops := []Op{Scatter, Thin, Exclude, Place("pines", "pine")}
	num := Value{Type: Scalar, Scalar: 1}
	for want, l := range map[string]Layout{
		`node "trees" pin "keep" wants scalar, but node "area" gives bounds`: {
			Ops: ops, Subgraphs: []Subgraph{spread},
			Nodes: []Call{
				{ID: "area", Value: box(0, 0, 0, 4, 4)}, {ID: "n", Value: num},
				{ID: "trees", Op: "spread", Inputs: []string{"area", "n", "area", "area"}},
			},
			Outputs: []string{"trees"},
		},
		`node "p" pin "points" wants points, but node "n" gives scalar`: {
			Ops: ops, Nodes: []Call{{ID: "n", Value: num}, {ID: "p", Op: "pines", Inputs: []string{"n"}}}, Outputs: []string{"p"},
		},
		`node "p": got 0 inputs, want 1`: {
			Ops: ops, Nodes: []Call{{ID: "p", Op: "pines"}}, Outputs: []string{"p"},
		},
		`cycle: a -> b -> a`: {
			Ops: ops, Nodes: []Call{{ID: "n", Value: num}, {ID: "a", Op: "thin", Inputs: []string{"b", "n"}}, {ID: "b", Op: "thin", Inputs: []string{"a", "n"}}}, Outputs: []string{"n"},
		},
		`cycle: loop/x -> loop/x`: {
			Ops: ops, Subgraphs: []Subgraph{{Name: "loop", In: []Pin{{"k", Scalar}}, Nodes: []Call{{ID: "x", Op: "thin", Inputs: []string{"x", "k"}}}, Output: "x"}},
			Nodes: []Call{{ID: "n", Value: num}}, Outputs: []string{"n"},
		},
		`node "grove/ring/back": cyclic subgraph grove -> ring -> grove`: {
			Ops: ops, Subgraphs: []Subgraph{
				{Name: "grove", Nodes: []Call{{ID: "ring", Op: "ring"}}, Output: "ring"},
				{Name: "ring", Nodes: []Call{{ID: "back", Op: "grove"}}, Output: "back"},
			},
			Nodes: []Call{{ID: "n", Value: num}}, Outputs: []string{"n"},
		},
		`node "a": missing input "ghost"`: {
			Ops: ops, Nodes: []Call{{ID: "a", Op: "pines", Inputs: []string{"ghost"}}}, Outputs: []string{"a"},
		},
		`node "a": unknown op "ghost"`: {
			Ops: ops, Nodes: []Call{{ID: "n", Value: num}, {ID: "a", Op: "ghost"}}, Outputs: []string{"n"},
		},
		`node "a": a constant needs a typed value and no inputs`: {
			Ops: ops, Nodes: []Call{{ID: "a"}}, Outputs: []string{"a"},
		},
		`duplicate node "s/a"`: {
			Ops: ops, Subgraphs: []Subgraph{{Name: "s", In: []Pin{{"a", Scalar}}, Nodes: []Call{{ID: "a", Value: num}}, Output: "a"}},
			Nodes: []Call{{ID: "n", Value: num}}, Outputs: []string{"n"},
		},
		`invalid node "a/b"`: {
			Ops: ops, Nodes: []Call{{ID: "a/b", Value: num}}, Outputs: []string{"a/b"},
		},
		`duplicate node "n"`: {
			Ops: ops, Nodes: []Call{{ID: "n", Value: num}, {ID: "n", Value: num}}, Outputs: []string{"n"},
		},
		`subgraph "s": missing output "z"`: {
			Subgraphs: []Subgraph{{Name: "s", Output: "z"}}, Nodes: []Call{{ID: "n", Value: num}}, Outputs: []string{"n"},
		},
		`duplicate output "n"`: {
			Nodes: []Call{{ID: "n", Value: num}, {ID: "m", Value: num}}, Outputs: []string{"n", "n"},
		},
		`missing output "z"`: {
			Nodes: []Call{{ID: "n", Value: num}}, Outputs: []string{"z"},
		},
		`expected at least one distinct output`: {
			Nodes: []Call{{ID: "n", Value: num}},
		},
		`duplicate op "thin"`:    {Ops: []Op{Thin, Thin}},
		`duplicate op "s"`:       {Subgraphs: []Subgraph{{Name: "s", Output: "x"}, {Name: "s", Output: "x"}}},
		`invalid op ""`:          {Ops: []Op{{}}},
		`invalid subgraph "a/b"`: {Subgraphs: []Subgraph{{Name: "a/b", Output: "x"}}},
		`"thin": duplicate pin "p"`: {
			Ops: []Op{{Name: "thin", In: []Pin{{"p", Scalar}, {"p", Scalar}}, Out: Scalar, Eval: Thin.Eval}},
		},
		`"s": invalid pin "p"`: {Subgraphs: []Subgraph{{Name: "s", In: []Pin{{"p", 0}}, Output: "p"}}},
	} {
		if got := layoutErr(l); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	// Doubling subgraphs must hit the expansion budget, not exhaust memory.
	subs := []Subgraph{{Name: "s0", Nodes: []Call{{ID: "c", Value: Value{Type: Scalar}}}, Output: "c"}}
	for i := 1; i < 16; i++ {
		prev := subs[i-1].Name
		subs = append(subs, Subgraph{Name: "s" + string(rune('a'+i)), Nodes: []Call{
			{ID: "x", Op: prev}, {ID: "y", Op: prev},
			{ID: "sum", Op: "add", Inputs: []string{"x", "y"}},
		}, Output: "sum"})
	}
	add := Op{Name: "add", In: []Pin{{"a", Scalar}, {"b", Scalar}}, Out: Scalar, Eval: func(_ Context, v []Value) (Value, error) {
		return Value{Type: Scalar, Scalar: v[0].Scalar + v[1].Scalar}, nil
	}}
	if got := layoutErr(Layout{Ops: []Op{add}, Subgraphs: subs, Nodes: []Call{{ID: "n", Value: num}}, Outputs: []string{"n"}}); !strings.Contains(got, "expanded nodes") {
		t.Fatal(got)
	}
}

func TestRunSkipsUnusedAndReportsFailures(t *testing.T) {
	stop := errors.New("stop")
	ops := []Op{
		{Name: "fail", Out: Scalar, Eval: func(Context, []Value) (Value, error) { return Value{}, stop }},
		{Name: "liar", Out: Scalar, Eval: func(Context, []Value) (Value, error) { return Value{Type: Points}, nil }},
		{Name: "id", In: []Pin{{"v", Scalar}}, Out: Scalar, Eval: func(c Context, v []Value) (Value, error) {
			if c.Node() != "pass" {
				return Value{}, errors.New(c.Node())
			}
			return v[0], nil
		}},
		Scatter, Thin,
	}
	nodes := []Call{
		{ID: "fail", Op: "fail"}, {ID: "liar", Op: "liar"},
		{ID: "n", Value: Value{Type: Scalar, Scalar: 5}}, {ID: "pass", Op: "id", Inputs: []string{"n"}},
		{ID: "huge", Value: Value{Type: Bounds, Box: Box{Min: [3]int32{math.MinInt32, 0, math.MinInt32}, Max: [3]int32{math.MaxInt32, 1, math.MaxInt32}}}},
		{ID: "flat", Value: Value{Type: Bounds}},
		{ID: "zero", Value: Value{Type: Scalar}},
		{ID: "wide", Op: "scatter", Inputs: []string{"huge", "n"}},
		{ID: "empty", Op: "scatter", Inputs: []string{"flat", "n"}},
		{ID: "still", Op: "scatter", Inputs: []string{"flat", "zero"}},
	}
	// The unused argument is valid, but evaluating it would fail the run.
	first := Subgraph{Name: "first", In: []Pin{{"a", Scalar}, {"b", Scalar}}, Output: "a"}
	v := run(t, Layout{Ops: ops, Subgraphs: []Subgraph{first},
		Nodes:   append(nodes, Call{ID: "choose", Op: "first", Inputs: []string{"pass", "fail"}}),
		Outputs: []string{"choose", "n"}}, 1)
	if v[0].Scalar != 5 || v[1].Scalar != 5 {
		t.Fatalf("wrong outputs with an unused argument: %v", v)
	}
	for out, want := range map[string]string{
		"pass":  "",
		"fail":  `node "fail": stop`,
		"liar":  `node "liar" returned points, want scalar`,
		"wide":  `node "wide": empty or oversized area`,
		"empty": `node "empty": empty or oversized area`,
		"still": `node "still": spacing 0 outside 1..1048576`,
	} {
		p, err := CompileLayout(Layout{Ops: ops, Nodes: nodes, Outputs: []string{out}})
		if err != nil {
			t.Fatal(err)
		}
		v, err := p.Run(t.Context(), 1)
		if got := ""; err != nil {
			got = err.Error()
			if got != want || v != nil {
				t.Errorf("%s: got %q, want %q", out, got, want)
			}
		} else if want != "" || v[0].Scalar != 5 {
			t.Errorf("%s: got %v, want %q", out, v, want)
		}
	}
	thin := Value{Type: Points, Points: []Point{{}}}
	if _, err := Thin.Eval(Context{}, []Value{thin, {Type: Scalar, Scalar: 1001}}); err == nil {
		t.Fatal("accepted keep 1001")
	}
	p, err := CompileLayout(Layout{Ops: ops, Nodes: nodes, Outputs: []string{"pass"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.Run(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if s := Instances.String() + Type(9).String(); s != "instancestype(9)" {
		t.Fatal(s)
	}
}
