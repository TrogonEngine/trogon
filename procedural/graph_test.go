package procedural

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"strings"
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
	// The walk stops at the end of the row it was cancelled in.
	if err := g.Walk(ctx, 42, region, emit); !errors.Is(err, context.Canceled) || n != 2 {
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
	if err := g.Walk(t.Context(), 42, region, emit); !errors.Is(err, stop) || n != 2 {
		t.Fatal(err)
	}
}

// The random numbers are those of the first hash, for node IDs of any
// length: saved worlds depend on them.
func TestRandomIsStable(t *testing.T) {
	for _, node := range []string{"", "n", "terrain", strings.Repeat("x", 35), strings.Repeat("y", 36), strings.Repeat("z", 200)} {
		for _, at := range [][3]int32{{0, 0, 0}, {-2, 5, 1}, {math.MinInt32, math.MaxInt32, 7}} {
			var b [20]byte
			binary.LittleEndian.PutUint64(b[:], 99)
			binary.LittleEndian.PutUint32(b[8:], uint32(at[0]))
			binary.LittleEndian.PutUint32(b[12:], uint32(at[1]))
			binary.LittleEndian.PutUint32(b[16:], uint32(at[2]))
			d := sha256.Sum256(append(b[:], node...))
			if got, want := random(99, node, at[0], at[1], uint32(at[2])), binary.LittleEndian.Uint64(d[:]); got != want {
				t.Errorf("node of %d bytes at %v: %x, want %x", len(node), at, got, want)
			}
		}
	}
	if got := (Sample{Seed: 3, node: "terrain"}).RandomAt(-2, 5, 1); got != 0xe00b57a67fa6a676 {
		t.Errorf("RandomAt changed: %#x", got)
	}
	if n := testing.AllocsPerRun(10, func() { random(1, "terrain", 1, 2, 3) }); n != 0 {
		t.Errorf("random allocates %v times", n)
	}
}

func TestGridAndLayoutShareStreams(t *testing.T) {
	a, b := Sample{Seed: 3, node: "n"}.RandomAt(-2, 5, 1), Context{Seed: 3, node: "n"}.RandomAt(-2, 5, 1)
	if a != b || a == (Sample{Seed: 3, node: "m"}).RandomAt(-2, 5, 1) {
		t.Fatal(a, b)
	}
}

func BenchmarkRandomAt(b *testing.B) {
	s := Sample{Seed: 42, node: "terrain"}
	var sum uint64
	for i := 0; b.Loop(); i++ {
		sum += s.RandomAt(int32(i), int32(i>>8), 0)
	}
	_ = sum
}

// BenchmarkWalk is a 64 by 64 region of a node that draws one random
// number a sample.
func BenchmarkWalk(b *testing.B) {
	g, err := Compile([]Node{{ID: "noise", Eval: func(s Sample, _ []int64) (int64, error) {
		return int64(s.RandomAt(s.X, s.Z, 0) % 1000), nil
	}}}, "noise")
	if err != nil {
		b.Fatal(err)
	}
	emit := func(int32, int32, []int64) error { return nil }
	ctx, cancel := context.WithCancel(b.Context())
	defer cancel()
	b.ReportAllocs()
	for b.Loop() {
		if err := g.Walk(ctx, 42, Region{0, 0, 64, 64}, emit); err != nil {
			b.Fatal(err)
		}
	}
}
