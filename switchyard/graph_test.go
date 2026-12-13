package switchyard

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
)

func constant(Sample, []int64) (int64, error) { return 7, nil }

func TestCompileRejectsInvalidGraphs(t *testing.T) {
	good := Node{ID: "ok", Eval: constant}
	for name, nodes := range map[string][]Node{
		"missing":   {good, {ID: "bad", Inputs: []string{"missing"}, Eval: constant}},
		"cycle":     {good, {ID: "a", Inputs: []string{"b"}, Eval: constant}, {ID: "b", Inputs: []string{"a"}, Eval: constant}},
		"duplicate": {good, good},
		"empty":     {good, {Eval: constant}},
		"no eval":   {good, {ID: "bad"}},
	} {
		if _, err := Compile(nodes, "ok"); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	for _, out := range [][]string{nil, {"missing"}, {"ok", "ok"}} {
		if _, err := Compile([]Node{good, {ID: "spare", Eval: constant}}, out...); err == nil {
			t.Errorf("accepted outputs %v", out)
		}
	}
}

func TestSharedInputsAndOrder(t *testing.T) {
	calls := 0
	nodes := []Node{
		{ID: "diff", Inputs: []string{"seven", "one"}, Eval: func(_ Sample, v []int64) (int64, error) { return v[0] - v[1], nil }},
		{ID: "one", Eval: func(Sample, []int64) (int64, error) { return 1, nil }},
		{ID: "seven", Eval: func(Sample, []int64) (int64, error) { calls++; return 7, nil }},
		{ID: "unused", Eval: func(Sample, []int64) (int64, error) { panic("unused node") }},
	}
	for range 2 {
		g, err := Compile(nodes, "diff", "seven")
		if err != nil {
			t.Fatal(err)
		}
		err = g.Walk(t.Context(), 1, Region{0, 0, 2, 1}, func(x, z int32, v []int64) error {
			if !slices.Equal(v, []int64{6, 7}) {
				t.Fatal(v)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		slices.Reverse(nodes)
	}
	if calls != 4 {
		t.Fatal(calls)
	}
}

func TestStopAndBudget(t *testing.T) {
	g, err := Compile([]Node{{ID: "a", Eval: constant}}, "a")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	region := Region{0, 0, 2, 2}
	n := 0
	emit := func(x, z int32, v []int64) error { n++; cancel(); return nil }
	for _, bad := range []Region{{}, {0, 0, -1, 1}, {math.MinInt32, math.MinInt32, math.MaxInt32, math.MaxInt32}} {
		if g.Walk(ctx, 42, bad, emit) == nil || n != 0 {
			t.Fatal(bad, n)
		}
	}
	if err := g.Walk(ctx, 42, region, emit); !errors.Is(err, context.Canceled) || n != 1 {
		t.Fatal(err, n)
	}
	stop := errors.New("stop")
	if err := g.Walk(t.Context(), 0, region, func(int32, int32, []int64) error { return stop }); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	g, err = Compile([]Node{{ID: "fail", Eval: func(Sample, []int64) (int64, error) { return 0, stop }}}, "fail")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Walk(t.Context(), 42, region, emit); !errors.Is(err, stop) || n != 1 {
		t.Fatal(err)
	}
}
