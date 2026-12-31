package physics

import (
	"math"
	"math/rand/v2"
	"testing"
)

// A rounding difference here feeds the next contact and can change the
// complete simulation. Compare against the original vector expressions.
func TestRotationBits(t *testing.T) {
	ref := func(q quat, v vec3) vec3 {
		tx := scale(cross(q.V, v), 2)
		return add(madd(v, tx, q.W), cross(q.V, tx))
	}
	rng := rand.New(rand.NewPCG(300, 41))
	value := func() float32 {
		switch rng.IntN(8) {
		case 0:
			return 0
		case 1:
			return math.Float32frombits(1 << 31)
		case 2:
			return math.SmallestNonzeroFloat32
		}
		return rng.Float32()*2 - 1
	}
	vector := func() vec3 { return vec3{value(), value(), value()} }
	for i := range 10000 {
		q := quat{W: value(), V: vector()}
		v, n := vector(), vector()
		if !same3(rotate(q, v), ref(q, v)) ||
			!same3(unrotate(q, v), ref(quat{W: q.W, V: neg(q.V)}, v)) ||
			!same(swingAlong(&q, &v, &n), dot(swing(q, v), n)) {
			t.Fatalf("case %d differs for q=%v v=%v n=%v", i, q, v, n)
		}
		h := [...]float32{1.0 / 240, 1.0 / 60, 0, math.SmallestNonzeroFloat32}[i%4]
		dq := mulQuat(quat{V: v}, q)
		want := normQuat(quat{W: q.W + float32(dq.W*h*.5), V: madd(q.V, dq.V, h*.5)})
		if got := spin(q, v, h); !same(got.W, want.W) || !same3(got.V, want.V) {
			t.Fatalf("spin %d for q=%v v=%v h=%v got %v, want %v", i, q, v, h, got, want)
		}
	}
}
