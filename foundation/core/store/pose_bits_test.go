package store

import (
	"math"
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Comparing raw bits must distinguish a sign flip at zero and changes to a
// NaN's payload. XOR differences of equal magnitude must never cancel.
func TestPoseComparisonBits(t *testing.T) {
	// The AMD64 implementation reads exactly ten contiguous floats.
	if size := reflect.TypeFor[world.GlobalTransform]().Size(); size != 40 {
		t.Fatalf("pose layout changed to %d bytes, check the assembly comparison", size)
	}
	var a, b world.Transform
	fields := func(x *world.Transform) []*float32 {
		return []*float32{
			&x.Position[0], &x.Position[1], &x.Position[2],
			&x.Rotation.V[0], &x.Rotation.V[1], &x.Rotation.V[2], &x.Rotation.W,
			&x.Scale[0], &x.Scale[1], &x.Scale[2],
		}
	}
	global := func(x world.Transform) world.GlobalTransform {
		return world.GlobalTransform{Position: x.Position, Rotation: x.Rotation, Scale: x.Scale}
	}
	check := func(want bool) {
		t.Helper()
		x, y := global(a), global(b)
		if sameLocal(&a, &b) != want || sameBits(&x, &y) != want {
			t.Fatalf("unexpected comparison %v vs %v", a, b)
		}
	}
	for _, v := range []uint32{0, 0x80000000, 0x7fc00017, 0x7f800000, 1, 0x3f800000} {
		for _, p := range fields(&a) {
			*p = math.Float32frombits(v)
		}
		b = a
		check(true)
		for i := range fields(&a) {
			for j := i; j < 10; j++ {
				b = a
				m := uint32(1)
				if v == 0 || v == 0x80000000 {
					m = 1 << 31
				}
				*fields(&b)[i] = math.Float32frombits(v ^ m)
				*fields(&b)[j] = math.Float32frombits(v ^ m)
				check(false)
			}
		}
	}
}
