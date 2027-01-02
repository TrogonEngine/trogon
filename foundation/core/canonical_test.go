package core

import (
	"math"
	"math/rand/v2"
	"testing"
)

// TestCanonicalLanes checks canonical against its definition, one float at
// a time, over random and special bits of every kind.
func TestCanonicalLanes(t *testing.T) {
	special := []uint32{0, 1 << 31, 1, 0x7f800000, 0xff800000, 0x7f800001, 0x7fc00000, 0xffffffff, 0x3f800000}
	r := rand.New(rand.NewPCG(1, 2))
	lane := func() uint32 {
		if r.IntN(2) == 0 {
			return special[r.IntN(len(special))]
		}
		return r.Uint32()
	}
	for range 200000 {
		v := Value{
			kind: ValueKind(r.IntN(int(kindCount) + 1)),
			a:    uint64(lane()) | uint64(lane())<<32,
			b:    uint64(lane()) | uint64(lane())<<32,
		}
		if r.IntN(8) == 0 {
			v.a = []uint64{1 << 63, 0x7ff0000000000001, 0xfff0000000000000, 0xffffffffffffffff}[r.IntN(4)]
		}
		want := v
		if n := v.kind.float32Lanes(); n > 0 {
			var lanes [4]uint32
			for i := range n {
				switch f := v.lane(i); {
				case math.IsNaN(float64(f)):
					lanes[i] = canonicalNaN32
				case f != 0:
					lanes[i] = math.Float32bits(f)
				}
			}
			want.a = uint64(lanes[0]) | uint64(lanes[1])<<32
			want.b = uint64(lanes[2]) | uint64(lanes[3])<<32
		} else if v.kind == KindFloat64 {
			switch f := math.Float64frombits(v.a); {
			case math.IsNaN(f):
				want.a = canonicalNaN64
			case f == 0:
				want.a = 0
			}
		}
		if got := v.canonical(); got != want {
			t.Fatalf("%#v: canonical %#v, want %#v", v, got, want)
		}
	}
}

func TestSchemaFieldLookup(t *testing.T) {
	for n := range 9 {
		s := ComponentSchema{}
		for i := range n {
			s.Fields = append(s.Fields, FieldSchema{ID: FieldID(3*i + 2)})
		}
		for id := range FieldID(3*n + 4) {
			f, ok := s.Field(id)
			want := id%3 == 2 && int(id/3) < n
			if ok != want || ok && f != &s.Fields[id/3] || !ok && f != nil {
				t.Fatalf("%d fields: Field(%d) = %v, %v", n, id, f, ok)
			}
		}
	}
}
