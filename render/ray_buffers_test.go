package render

import (
	"bytes"
	"math"
	"math/rand/v2"
	"sync/atomic"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestRayBoxExtrema(t *testing.T) {
	lo, hi := mgl32.Vec3{-1, -2, -3}, mgl32.Vec3{2, 4, 6}
	for i := range 1024 {
		m := mgl32.Translate3D(float32(i), -1, 5).Mul4(mgl32.HomogRotate3DY(float32(i) * .1)).Mul4(mgl32.Scale3D(-2, 3, 1))
		m[4] = float32(i%7) - 3
		switch i {
		case 0:
			m[0] = float32(math.Inf(1))
		case 1:
			m[8] = math.MaxFloat32
		case 2:
			m[5] = float32(math.NaN())
		}
		l, h := transformBox(m, lo, hi)
		a, b := transformBoxCorners(m, lo, hi)
		for k := range 3 {
			if math.Float32bits(l[k]) != math.Float32bits(a[k]) || math.Float32bits(h[k]) != math.Float32bits(b[k]) {
				t.Fatalf("case %d axis %d: got %v %v want %v %v", i, k, l, h, a, b)
			}
		}
	}
}

// Reflections and shear can select different corners on every output axis.
func TestRayBoxAffine(t *testing.T) {
	rng := rand.New(rand.NewPCG(310, 455))
	for i := range 4096 {
		var m mgl32.Mat4
		for j := range m {
			m[j] = rng.Float32()*8 - 4
		}
		m[3], m[7], m[11], m[15] = 0, 0, 0, 1
		var lo, hi mgl32.Vec3
		for j := range lo {
			lo[j] = rng.Float32()*20 - 10
			hi[j] = lo[j] + rng.Float32()*20
		}
		l, h := transformBox(m, lo, hi)
		a, b := transformBoxCorners(m, lo, hi)
		for k := range 3 {
			if math.Float32bits(l[k]) != math.Float32bits(a[k]) || math.Float32bits(h[k]) != math.Float32bits(b[k]) {
				t.Fatalf("case %d axis %d got %v %v want %v %v", i, k, l, h, a, b)
			}
		}
	}
}

func TestPackedRayNodes(t *testing.T) {
	nodes := []bvhNode{{lo: mgl32.Vec3{1, 2, 3}, hi: mgl32.Vec3{4, 5, 6}, count: 3}, {leftOrFirst: 91}}
	for _, capacity := range []int{1, 128} {
		dst := make([]byte, 1, capacity)
		dst[0] = 17
		got := appendNodes(dst, nodes, nil)
		want := []byte{17}
		for _, n := range nodes {
			g := gpuBvhNode{Bmin: n.lo, LeftOrFirst: n.leftOrFirst, Bmax: n.hi, Count: n.count}
			var raw [gpuBvhNodeSize]byte
			g.Encode(raw[:])
			want = append(want, raw[:]...)
		}
		if !bytes.Equal(got, want) {
			t.Fatal("node packing changed")
		}
	}
	var stop atomic.Bool
	stop.Store(true)
	if appendNodes(nil, nodes, &stop) != nil {
		t.Fatal("ignored cancellation")
	}
}

func BenchmarkRayBuffers(b *testing.B) {
	b.Run("Nodes", func(b *testing.B) {
		nodes := make([]bvhNode, 65536)
		for b.Loop() {
			appendNodes(nil, nodes, nil)
		}
	})
	b.Run("Boxes", func(b *testing.B) {
		ms := make([]mgl32.Mat4, 16384)
		for i := range ms {
			ms[i] = mgl32.HomogRotate3DY(float32(i) * .1)
		}
		for b.Loop() {
			for _, m := range ms {
				transformBox(m, mgl32.Vec3{-1, -2, -3}, mgl32.Vec3{2, 4, 6})
			}
		}
	})
}
