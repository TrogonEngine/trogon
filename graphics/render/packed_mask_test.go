package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/vec"
)

func TestPackedShadowMask(t *testing.T) {
	if !vec.AVX2() {
		t.Skip("AVX2 mask unavailable")
	}
	const n = 521
	r := Renderer{order: make([]int32, n), spheres: make([]mgl32.Vec4, n)}
	for i := range r.order {
		r.order[i] = int32((i * 13) % n)
		r.spheres[i] = mgl32.Vec4{float32(i%9) - 4, 0, -.5, .25}
	}
	r.depthBatches = []batch{
		{first: 0, count: 19}, {first: 19, count: 257, casterSlot: 1},
		{first: 276, count: 3}, {first: 279, count: 48}, {first: 327, count: 11},
		{first: 338, count: 51}, {first: 389, count: n - 389},
	}
	r.gpuCasters.stats.Candidates = 257
	s := &r.packedShadows
	// Entries 0 and 3 are already in the GPU's counted list. Entry
	// 1 keeps a different pipeline but still has GPU visibility.
	for _, i := range []int{4, 1, 2, 5, 6} {
		s.keep(i, r.depthBatches[i])
	}
	if want := n - 257 - 19 - 48; s.cpuCount != want {
		t.Fatalf("tested %d slots, want %d", s.cpuCount, want)
	}
	for _, x := range []float32{0, 2, -3, 0} {
		planes := casterPlanes(mgl32.Translate3D(x, 0, 0))
		mask := s.directMask(&r, &planes)
		if len(mask) != (s.cpuCount+7)/8 {
			t.Fatal("incorrect mask length", len(mask))
		}
		for _, item := range s.remaining {
			b := r.depthBatches[item.batch]
			if b.casterSlot != 0 {
				continue
			}
			for k := range b.count {
				pos := item.maskFirst + k
				if got, want := mask[pos/8]&(1<<(pos%8)) != 0, planes.inside(r.spheres[r.order[b.first+k]]); got != want {
					t.Fatalf("projection %v, batch %d, slot %d: got %t, want %t", x, item.batch, k, got, want)
				}
			}
		}
		// A following masked projection still needs the complete stream.
		full := r.casterMask(&planes, false)
		for i, id := range r.order {
			if (full[i/8]&(1<<(i%8)) != 0) != planes.inside(r.spheres[id]) {
				t.Fatalf("incorrect full mask at slot %d", i)
			}
		}
	}
}

func BenchmarkPackedShadowMask(b *testing.B) {
	if !vec.AVX2() {
		b.Skip("AVX2 mask unavailable")
	}
	var r Renderer
	add := func(count, slot uint32, keep bool) {
		part := batch{first: uint32(len(r.order)), count: count, casterSlot: slot}
		if keep {
			r.packedShadows.keep(len(r.depthBatches), part)
		}
		r.depthBatches = append(r.depthBatches, part)
		for range count {
			i := len(r.order)
			r.order = append(r.order, int32(i))
			r.spheres = append(r.spheres, mgl32.Vec4{float32(i%9) - 4, 0, -.5, .25})
		}
	}
	for i := range 15 {
		add(160, uint32(i+1), true)
		for range 10 {
			add(11, 0, false)
			add(7, 0, true)
		}
	}
	r.gpuCasters.stats.Candidates = 2400
	planes := casterPlanes(mgl32.Ident4())
	for _, packed := range []bool{false, true} {
		name := "mixed"
		if packed {
			name = "direct"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				r.casters.bounds = r.casters.bounds[:0]
				r.packedShadows.cpuBounds = r.packedShadows.cpuBounds[:0]
				for range 33 {
					if packed {
						r.packedShadows.directMask(&r, &planes)
					} else {
						r.casterMask(&planes, true)
					}
				}
			}
		})
	}
}
