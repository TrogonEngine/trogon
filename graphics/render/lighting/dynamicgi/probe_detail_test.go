package dynamicgi

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestVulkanProbeDetail(t *testing.T) {
	dev := openProbeDevice(t, gfx.BackendVulkan)
	p, src := room()
	// The left probe sees a small bright panel. The other is far out
	// to the side and sees almost no light. Both start with 128 rays.
	p.Instances[0].Transform = mgl32.Translate3D(0, 0, 2).Mul4(mgl32.Scale3D(.75, .75, .01))
	src.AdaptiveRays, src.Quadratic, src.Sweeps = true, true, 4
	const count, rays = 2, 128
	s, err := NewScene(gfx.IrradianceVolume{Max: vec{100, 0, 0}, Res: [3]int{2, 1, 1}}, rays, 1)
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
	word := func(offset int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(data[offset:])) }
	const terms = FilteredProbeBytes * count
	const banks = terms + 64*count
	for sweep := range src.Sweeps {
		if _, _, err := s.ComputeFiltered(dev, out, &p, src, count, false); err != nil {
			t.Fatal(err)
		}
		if err := dev.ReadBuffer(out, 0, data); err != nil {
			t.Fatal(err)
		}
		i := banks + (sweep%2)*count*16
		left, right := word(i+8), word(i+24)
		t.Logf("sweep %d rays %g + %g, variance %.5f %.5f, Z2 %.5f", sweep, left, right, word(i), word(i+16), word(terms+8))
		if left+right != 2*rays || right < rays/2 || left < rays/2 || sweep == 0 && left != rays || sweep > 0 && left <= right {
			t.Fatal("bad ray split")
		}
		if word(i+4)+word(i+20) != float32(sweep+1)*2*rays {
			t.Fatal("lost sample history")
		}
		// Zonal l=2 is positive about Z and negative for both transverse axes.
		z := word(terms + 8)
		if !finite(z) || z < .01 || z > .2 || abs(word(terms+64+8)) > .001 {
			t.Fatal("wrong angular distribution")
		}
	}
	// An edit resets both the sequence and the priority statistics.
	src.Materials[2].Params.Emissive = vec{}
	if _, _, err := s.ComputeFiltered(dev, out, &p, src, count, false); err != nil {
		t.Fatal(err)
	}
	if err := dev.ReadBuffer(out, 0, data); err != nil {
		t.Fatal(err)
	}
	if word(banks+4) != rays || word(banks+20) != rays || word(terms+8) != 0 {
		t.Fatal("stale lighting or variance after edit")
	}
}
