package alembic_test

import (
	"encoding/binary"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake/alembic"
	"github.com/trogonengine/trogon/content/assets/bake/alembic/abctest"
)

func TestSamples(t *testing.T) {
	v := func(x ...float32) []byte { return abctest.F32(x...) }
	same := abctest.Prop{Name: "held", Type: abctest.Float32, Extent: 1, Sampling: 1,
		Samples: [][]byte{v(1), v(1), v(2), v(3), v(3), v(3)}}
	still := abctest.Prop{Name: "still", Type: abctest.Float32, Extent: 1, Sampling: 1, Samples: [][]byte{v(5), v(5), v(5)}}
	each := abctest.Prop{Name: "each", Array: true, Type: abctest.Float32, Extent: 2, Sampling: 2, Samples: [][]byte{v(1, 2), v(3, 4, 5, 6), nil}}
	b := abctest.Write([]abctest.Times{{Start: 1, Step: .5}, {Times: []float64{0, .1, 2}}},
		abctest.Object{Name: "a", Metadata: "schema=X", Props: []abctest.Prop{{Name: "set", Children: []abctest.Prop{same, still, each}}}, Children: []abctest.Object{{Name: "b"}, {Name: "c"}}})
	a, err := alembic.Open(b)
	if err != nil {
		t.Fatal(err)
	}
	if a.Metadata["_ai_Application"] != "abctest" || len(a.Root.Children) != 1 {
		t.Fatalf("read %+v", a.Root)
	}
	o := a.Root.Children[0]
	if o.Schema() != "X" || len(o.Children) != 2 || o.Children[1].Path != "/a/c" {
		t.Errorf("read %+v", o)
	}
	p := o.Property("set", "held")
	for i, want := range []float32{1, 1, 2, 3, 3, 3} {
		if got, err := p.Floats(nil, i); err != nil || len(got) != 1 || got[0] != want {
			t.Errorf("sample %d is %v, %v, want %v", i, got, err, want)
		}
	}
	if p.Constant() || !p.Same(3, 5) || p.Same(1, 2) || p.Sampling.At(3) != 2.5 {
		t.Error("the samples are at the wrong times")
	}
	if i, share := p.Around(2.25); i != 2 || share != .5 {
		t.Errorf("halfway is %d and %v", i, share)
	}
	if p = o.Property("set", "still"); !p.Constant() {
		t.Error("a value that stays is not constant")
	}
	p = o.Property("set", "each")
	if got, err := p.Floats(nil, 1); err != nil || len(got) != 4 || got[3] != 6 {
		t.Errorf("an array is %v, %v", got, err)
	}
	if got, err := p.Floats(nil, 2); err != nil || len(got) != 0 {
		t.Errorf("an empty array is %v, %v", got, err)
	}
	if i, share := p.Around(1.05); i != 1 || math.Abs(share-.5) > 1e-6 {
		t.Errorf("between uneven times: %d and %v", i, share)
	}
}

func TestXform(t *testing.T) {
	// Move, turn about Y, turn about an axis, then scale.
	vals := func(deg float64) []byte { return abctest.F64(1, 2, 3, deg, 0, 0, 2, 90, 2, 2, 2) }
	b := abctest.Write([]abctest.Times{{Step: 1}}, abctest.Xform("x", 1, []byte{0x10, 0x50, 0x20, 0x00}, 11, [][]byte{vals(0), vals(180)}))
	a, err := alembic.Open(b)
	if err != nil {
		t.Fatal(err)
	}
	x, err := a.Root.Children[0].Xform()
	if err != nil {
		t.Fatal(err)
	}
	for seconds, want := range map[float64][3]float64{0: {1, 4, 3}, .5: {1, 4, 3}, 1: {1, 4, 3}} {
		m, err := x.At(seconds)
		if err != nil {
			t.Fatal(err)
		}
		// (1,0,0) is scaled to (2,0,0), turned about Z to (0,2,0); the turn
		// about Y leaves that alone.
		for k := range 3 {
			if got := m[k] + m[12+k]; math.Abs(got-want[k]) > 1e-9 {
				t.Errorf("at %v s: axis %d is at %v, want %v", seconds, k, got, want[k])
			}
		}
		// (0,0,1) turns with Y: to +X after a quarter.
		sin, cos := math.Sincos(seconds * math.Pi)
		if got := m[8] + m[12]; math.Abs(got-(1+2*sin)) > 1e-9 {
			t.Errorf("at %v s: Z goes to x %v, want %v", seconds, got, 1+2*sin)
		}
		if got := m[10] + m[14]; math.Abs(got-(3+2*cos)) > 1e-9 {
			t.Errorf("at %v s: Z goes to z %v, want %v", seconds, got, 3+2*cos)
		}
	}
}

func TestRefuses(t *testing.T) {
	if _, err := alembic.Open([]byte("\x89HDF\r\n\x1a\n and more of it")); !errors.Is(err, alembic.ErrHDF5) {
		t.Errorf("HDF5: %v", err)
	}
	good, err := os.ReadFile("../testdata/alembic/blender.abc")
	if err != nil {
		t.Fatal(err)
	}
	open := func(b []byte) error {
		a, err := alembic.Open(b)
		if err == nil {
			err = visit(a.Root)
		}
		return err
	}
	if err := open(good); err != nil {
		t.Fatal(err)
	}
	unfinished := append([]byte(nil), good...)
	unfinished[5] = 0
	if err := open(unfinished); !errors.Is(err, alembic.ErrFormat) {
		t.Errorf("an unfinished file: %v", err)
	}
	// A group that is its own child.
	loop := append([]byte(nil), good...)
	root := binary.LittleEndian.Uint64(loop[8:])
	binary.LittleEndian.PutUint64(loop[root+8+2*8:], root)
	if err := open(loop); err == nil {
		t.Error("a loop was read")
	}
	// Whatever is wrong with a file, reading it ends without a panic.
	rng := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		bad := append([]byte(nil), good...)
		for range 1 + rng.IntN(8) {
			i := rng.IntN(len(bad))
			if rng.IntN(2) == 0 {
				i = len(bad) - 1 - rng.IntN(4000)
			}
			bad[i] = byte(rng.Uint32())
		}
		_ = open(bad[:len(bad)-rng.IntN(2)*rng.IntN(len(bad))])
	}
}

func visit(o *alembic.Object) error {
	if _, err := o.Xform(); err != nil {
		return err
	}
	var each func(list []*alembic.Property) error
	each = func(list []*alembic.Property) error {
		for _, p := range list {
			for i := range min(p.Samples, 100) {
				if _, err := p.Bytes(i); err != nil {
					return err
				}
				p.Around(p.Sampling.At(i))
			}
			if err := each(p.Children); err != nil {
				return err
			}
		}
		return nil
	}
	if err := each(o.Properties); err != nil {
		return err
	}
	for _, c := range o.Children {
		if err := visit(c); err != nil {
			return err
		}
	}
	return nil
}
