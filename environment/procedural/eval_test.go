package procedural

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

// plainRandom is the definition of random, written the plain way.
func plainRandom(seed uint64, node string, x, z int32, channel uint32) uint64 {
	b := binary.LittleEndian.AppendUint64(nil, seed)
	b = binary.LittleEndian.AppendUint32(b, uint32(x))
	b = binary.LittleEndian.AppendUint32(b, uint32(z))
	b = binary.LittleEndian.AppendUint32(b, channel)
	h := sha256.New()
	h.Write(b)
	h.Write([]byte(node))
	return binary.LittleEndian.Uint64(h.Sum(nil))
}

// Every ID length up to several hash blocks, so each padding boundary and
// the switch to the long path are covered.
func TestRandomMatchesPlainHash(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for n := range 400 {
		id := make([]byte, n)
		for i := range id {
			id[i] = byte(rng.Uint32())
		}
		node := string(id)
		for range 8 {
			seed, x, z, channel := rng.Uint64(), int32(rng.Uint32()), int32(rng.Uint32()), rng.Uint32()
			if got, want := random(seed, node, x, z, channel), plainRandom(seed, node, x, z, channel); got != want {
				t.Fatalf("node of %d bytes: %x, want %x", n, got, want)
			}
		}
	}
	for _, n := range []int{7, 35, 36, 108, 109, 300} {
		node := strings.Repeat("n", n)
		if a := testing.AllocsPerRun(10, func() { random(1, node, 2, 3, 4) }); a != 0 {
			t.Errorf("node of %d bytes: %v allocations", n, a)
		}
	}
}

// The ops as first written, growing their results one point at a time.
func plainOps() []Op {
	filter := func(op Op, keep func(Context, Point, Value) bool) Op {
		op.Eval = func(c Context, in []Value) (Value, error) {
			var pts []Point
			for _, p := range in[0].Points {
				if keep(c, p, in[1]) {
					pts = append(pts, p)
				}
			}
			return Value{Type: Points, Points: pts}, nil
		}
		return op
	}
	scatter := Scatter
	scatter.Eval = func(c Context, in []Value) (Value, error) {
		b, step := in[0].Box, in[1].Scalar
		if win, ok := c.Window(); ok {
			for _, a := range []int{0, 2} {
				b.Min[a], b.Max[a] = max(b.Min[a], win.Min[a]), min(b.Max[a], win.Max[a])
			}
		}
		var pts []Point
		for cz := floorDiv(int64(b.Min[2]), step); cz*step < int64(b.Max[2]); cz++ {
			for cx := floorDiv(int64(b.Min[0]), step); cx*step < int64(b.Max[0]); cx++ {
				r := plainRandom(c.Seed, c.node, int32(cx), int32(cz), 0)
				x, z := cx*step+int64(r%uint64(step)), cz*step+int64(r>>32%uint64(step))
				if x >= int64(b.Min[0]) && x < int64(b.Max[0]) && z >= int64(b.Min[2]) && z < int64(b.Max[2]) {
					yaw := int32(plainRandom(c.Seed, c.node, int32(cx), int32(cz), 1) % 360)
					pts = append(pts, Point{X: int32(x), Y: b.Min[1], Z: int32(z), Yaw: yaw})
				}
			}
		}
		return Value{Type: Points, Points: pts}, nil
	}
	return []Op{
		scatter,
		filter(Thin, func(c Context, p Point, keep Value) bool {
			return int64(plainRandom(c.Seed, c.node, p.X, p.Z, 0)%1000) < keep.Scalar
		}),
		filter(Exclude, func(_ Context, p Point, zone Value) bool { return !inside(p.X, p.Z, zone.Box) }),
		Place("trees", "pine"),
	}
}

// Random plans give the same values as the plain ops, down to nil results,
// in one run and split into cells.
func TestPlansMatchPlainOps(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	area := func(least, most int32) Value {
		x, z := rng.Int32N(200)-100, rng.Int32N(200)-100
		return Value{Type: Bounds, Box: Box{
			Min: [3]int32{x, 5, z},
			Max: [3]int32{x + least + rng.Int32N(most-least), 6, z + least + rng.Int32N(most-least)},
		}}
	}
	empty, full := 0, 0
	for i := range 150 {
		l := Layout{
			Nodes: []Call{
				{ID: "area", Value: area(1, 150)},
				{ID: "step", Value: Value{Type: Scalar, Scalar: 1 + rng.Int64N(20)}},
				{ID: "keep", Value: Value{Type: Scalar, Scalar: []int64{0, 1, 500, 999, 1000, rng.Int64N(1001)}[rng.IntN(6)]}},
				{ID: "zone", Value: area(0, 100)},
				{ID: "grid", Op: "scatter", Inputs: []string{"area", "step"}},
				{ID: "thin" + strings.Repeat("-", rng.IntN(120)), Op: "thin", Inputs: []string{"grid", "keep"}},
				{ID: "open", Op: "exclude", Inputs: []string{"", "zone"}},
				{ID: "trees", Op: "trees", Inputs: []string{"open"}},
			},
		}
		l.Nodes[6].Inputs[0] = l.Nodes[5].ID
		l.Outputs = []string{"grid", l.Nodes[5].ID, "open", "trees"}
		seed, size := rng.Uint64(), 1+rng.Int32N(60)
		var whole, split [2][]Value
		for j, ops := range [][]Op{{Scatter, Thin, Exclude, Place("trees", "pine")}, plainOps()} {
			l.Ops = ops
			p, err := CompileLayout(l)
			if err != nil {
				t.Fatal(err)
			}
			if whole[j], err = p.Run(t.Context(), seed); err != nil {
				t.Fatal(err)
			}
			c, err := p.Cells(seed, size, l.Nodes[0].Value.Box)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.Update(t.Context(), 3); err != nil {
				t.Fatal(err)
			}
			for _, cell := range c.sorted(c.affected(0, l.Nodes[0].Value, l.Nodes[0].Value)) {
				split[j] = append(split[j], c.At(cell)...)
			}
			split[j] = append(split[j], c.Result()...)
		}
		if !reflect.DeepEqual(whole[0], whole[1]) || !reflect.DeepEqual(split[0], split[1]) {
			t.Fatalf("plan %d differs from the plain ops", i)
		}
		if whole[0][2].Points == nil {
			empty++
		} else {
			full++
		}
	}
	if empty == 0 || full == 0 {
		t.Fatal(empty, full)
	}
}

func TestClipMatchesPlainFilter(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	for range 2000 {
		w := Box{Min: [3]int32{-3, 0, -3}, Max: [3]int32{rng.Int32N(12) - 3, 0, rng.Int32N(12) - 3}}
		in, want := Value{Type: Points}, Value{Type: Points}
		for range rng.IntN(8) {
			p := Point{X: rng.Int32N(12) - 6, Z: rng.Int32N(12) - 6}
			in.Points = append(in.Points, p)
			if inside(p.X, p.Z, w) {
				want.Points = append(want.Points, p)
			}
		}
		before := slices.Clone(in.Points)
		instances := func(v Value) Value {
			out := Value{Type: Instances}
			for i, p := range v.Points {
				out.Instances = append(out.Instances, Instance{Point: p, Asset: fmt.Sprint(i % 2)})
			}
			return out
		}
		if got := clip(in, w); !reflect.DeepEqual(got, want) || !slices.Equal(in.Points, before) {
			t.Fatalf("%v in %v: got %v, want %v", in.Points, w, got, want)
		}
		placed, kept := instances(in), Value{Type: Instances}
		for _, p := range placed.Instances {
			if inside(p.X, p.Z, w) {
				kept.Instances = append(kept.Instances, p)
			}
		}
		if got := clip(placed, w); !reflect.DeepEqual(got, kept) {
			t.Fatalf("got %v, want %v", got, kept)
		}
	}
}

// The widest area scatter accepts: the reserved size must not overflow.
func TestScatterReservesForTheWidestArea(t *testing.T) {
	wide := Box{Min: [3]int32{math.MinInt32, 0, 0}, Max: [3]int32{math.MaxInt32, 1, 250 << 20}}
	in := []Value{{Type: Bounds, Box: wide}, {Type: Scalar, Scalar: maxPoints}}
	got, err := Scatter.Eval(Context{Seed: 1, node: "n"}, in)
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := plainOps()[0].Eval(Context{Seed: 1, node: "n"}, in); !reflect.DeepEqual(got, want) {
		t.Fatal(len(got.Points), len(want.Points))
	}
}

func TestGraphsAndPlansShareAcrossGoroutines(t *testing.T) {
	g, err := Compile([]Node{
		{ID: "a", Eval: func(s Sample, _ []int64) (int64, error) { return int64(s.RandomAt(s.X, s.Z, 0) % 100), nil }},
		{ID: strings.Repeat("b", 150), Inputs: []string{"a"}, Eval: func(s Sample, v []int64) (int64, error) {
			return v[0] + int64(s.RandomAt(s.X, s.Z, 1)%100), nil
		}},
	}, strings.Repeat("b", 150))
	if err != nil {
		t.Fatal(err)
	}
	p, err := CompileLayout(Layout{
		Ops: []Op{Scatter, Thin},
		Nodes: []Call{
			{ID: "area", Value: Value{Type: Bounds, Box: Box{Max: [3]int32{64, 1, 64}}}},
			{ID: "n", Value: Value{Type: Scalar, Scalar: 4}},
			{ID: "grid", Op: "scatter", Inputs: []string{"area", "n"}},
			{ID: "thin", Op: "thin", Inputs: []string{"grid", "n"}},
		},
		Outputs: []string{"grid", "thin"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var fields [4][]int64
	var values [4][]Value
	var wg sync.WaitGroup
	for i := range fields {
		wg.Go(func() {
			if err := g.Walk(t.Context(), 9, Region{-8, -8, 8, 8}, func(x, z int32, v []int64) error {
				want := int64(plainRandom(9, "a", x, z, 0)%100 + plainRandom(9, strings.Repeat("b", 150), x, z, 1)%100)
				if v[0] != want {
					return fmt.Errorf("(%d,%d): %d, want %d", x, z, v[0], want)
				}
				fields[i] = append(fields[i], v[0])
				return nil
			}); err != nil {
				t.Error(err)
			}
			var err error
			if values[i], err = p.Run(t.Context(), 9); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for i := range fields {
		if !slices.Equal(fields[i], fields[0]) || !reflect.DeepEqual(values[i], values[0]) {
			t.Fatal("goroutines disagree")
		}
	}
}
