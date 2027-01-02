package render

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestDepthLookup(t *testing.T) {
	check := func(d float32) {
		t.Helper()
		var want int32
		if d > clusterNear {
			want = min(max(int32(math.Log(float64(d/clusterNear))*clusterScale), 0), clusterSlices-1)
		}
		if got := sliceOf(d); got != want {
			t.Fatalf("depth %.10g: got %d want %d", d, got, want)
		}
	}
	for i := range clusterSlices + 1 {
		d := float32(clusterNear * math.Exp(float64(i)/clusterScale))
		for j := -8; j <= 8; j++ {
			check(math.Float32frombits(math.Float32bits(d) + uint32(j)))
		}
	}
	for i := range 15 {
		d := float32(uint32(1)<<i) * clusterNear
		check(d)
		check(math.Nextafter32(d, 0))
		check(math.Nextafter32(d, math.MaxFloat32))
	}
	check(math.MaxFloat32)
	check(-1)
	check(0)
}

func TestProjectedLightBounds(t *testing.T) {
	rng := rand.New(rand.NewPCG(21, 78))
	for i := range 20000 {
		view := mgl32.Ident4()
		proj := gfx.PerspectiveReverseZ(.3+2*rng.Float32(), .25+3*rng.Float32(), .1)
		if i%4 == 0 {
			proj[8] = .15
		}
		if i%7 == 0 {
			proj[5] = -proj[5]
		}
		r := .05 + 10*rng.Float32()
		d := r + .101 + rng.Float32()*400
		c := mgl32.Vec3{(rng.Float32()*4 - 2) * d, (rng.Float32()*4 - 2) * d, -d}
		l := gfx.Light{Type: gfx.LightPoint, Position: c, Range: r, Intensity: 1}
		reach := lightReach(&l)
		s := clusterSpan{z0: sliceOf(d - reach), z1: sliceOf(d + reach), x1: clusterTilesX - 1, y1: clusterTilesY - 1}
		want := projectCorners(s, c, reach, proj)
		if got := lightSpan(&l, view, proj, .1); got != want {
			t.Fatalf("case %d got %v want %v", i, got, want)
		}
	}
}

func TestExactPQTable(t *testing.T) {
	for i, v := range pqLinear {
		p := math.Pow(float64(i)/1023, 1/78.84375)
		want := float32(125 * math.Pow(max(0, p-.8359375)/(18.8515625-18.6875*p), 1/.1593017578125))
		if math.Float32bits(v) != math.Float32bits(want) {
			t.Fatalf("PQ code %d", i)
		}
	}
}
