package gfx_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestAddPalette(t *testing.T) {
	var p gfx.FramePacket
	fill := func() {
		p.Reset()
		for i := range 40 {
			n, joints := p.AddPalette(i + 1)
			if n != uint32(i+1) || len(joints) != i+1 {
				t.Fatalf("palette %d is number %d with %d joints", i, n, len(joints))
			}
			for j := range joints {
				joints[j] = mgl32.Translate3D(float32(i), float32(j), 0)
			}
		}
	}
	fill()
	for i, pal := range p.Palettes {
		joints := p.Joints[pal.First:][:pal.Count]
		if len(joints) != i+1 {
			t.Fatalf("palette %d has %d joints", i, len(joints))
		}
		for j, m := range joints {
			if m != mgl32.Translate3D(float32(i), float32(j), 0) {
				t.Fatalf("joint %d of palette %d is %v", j, i, m)
			}
		}
	}
	if n := testing.AllocsPerRun(20, fill); n != 0 {
		t.Error("a packet used again allocates", n)
	}
	if p.Reset(); len(p.Palettes)+len(p.Joints) != 0 {
		t.Error("Reset keeps palettes")
	}
}
