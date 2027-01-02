package dynamicgi

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestVulkanProbeDependencies(t *testing.T) {
	dev := openProbeDevice(t, gfx.BackendVulkan)
	p, src := room()
	src.SelectiveUpdates, src.Quadratic, src.AdaptiveRays, src.Sweeps = true, true, true, 3
	// An emitter eight metres from the left probe, behind an opening.
	// The right probe is sealed inside its own non-emissive room.
	p.Instances[0].Transform = mgl32.Translate3D(0, 0, 8).Mul4(mgl32.Scale3D(4, 4, .05))
	other := p.Instances[0]
	other.Material = 0
	other.Transform = mgl32.Translate3D(100, 0, 0)
	p.Instances = append(p.Instances, other)
	s, err := NewScene(gfx.IrradianceVolume{Max: vec{100, 0, 0}, Res: [3]int{2, 1, 1}}, 128, 2)
	if err != nil {
		t.Fatal(err)
	}
	data := make([]byte, s.FilteredSize(src))
	out, err := dev.CreateBuffer(&gfx.BufferDesc{Size: uint64(len(data)), Usage: gfx.BufferStorage | gfx.BufferCopySrc | gfx.BufferCopyDst})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Release(out.Resource())
	defer s.Close()
	if err := dev.WriteBuffer(out, 0, data); err != nil {
		t.Fatal(err)
	}
	run := func(n int) {
		t.Helper()
		for range n {
			if _, _, err := s.ComputeFiltered(dev, out, &p, src, 2, false); err != nil {
				t.Fatal(err)
			}
		}
		if err := dev.ReadBuffer(out, 0, data); err != nil {
			t.Fatal(err)
		}
	}
	word := func(i int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(data[i:])) }
	visits := func(k int) int { return int(word(96 + 48*k + 12)) }
	run(3)
	if word(0) <= 0 || visits(0) != 3 || visits(1) != 3 {
		t.Fatal("initial", word(0), visits(0), visits(1))
	}
	src.Materials[2].Params.Emissive = vec{0, 2, 0}
	run(1)
	t.Log("affected", s.gpu.affected, "visits", visits(0), visits(1), "red", word(0), "green", word(16))
	if visits(0) != 1 || visits(1) != 3 || word(0) != 0 || word(16) <= 0 {
		t.Fatal("refreshed wrong cells")
	}
	run(2)
	p.Instances[0].Transform[12]++
	run(1)
	if visits(0) != 1 || visits(1) != 1 {
		t.Fatal("geometry edit did not refresh both cells")
	}
}
