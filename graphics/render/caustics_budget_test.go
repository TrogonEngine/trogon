package render

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestCausticAllocation(t *testing.T) {
	var c causticPipelines
	p := &gfx.FramePacket{}
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}}
	c.noteReceiver(mgl32.Vec3{0, 6, 0}, mgl32.Vec3{-1, -.1, -1}, mgl32.Vec3{1, 0, 1}, 0)
	for i := range causticMaxCasters {
		c.casters = append(c.casters, causticCaster{slot: uint32(i), glass: true, worth: 1, sphere: mgl32.Vec4{0, 2, 0, .2}})
	}
	for i := range causticMaxLamps {
		p.Lights = append(p.Lights, gfx.Light{Position: mgl32.Vec3{0, -1, 0}, Range: 10, Intensity: 9, Color: mgl32.Vec3{1, 1, 1}})
		c.lamps = append(c.lamps, causticLamp{index: i})
	}
	c.lamps = append(c.lamps, causticLamp{index: -1})
	for _, budget := range []uint32{256, 512, 2048, 1 << 20} {
		for _, spectral := range []bool{false, true} {
			g := causticTargets{budget: budget}
			g.allocatePairs(&c, p, spectral)
			if g.photons != budget || g.pairs != 120 {
				t.Fatal("partial allocation", g.photons, g.pairs)
			}
			var end, sun uint32
			for i := range g.pairs {
				b := g.head[4*(causticPairsAt+causticPairWords*i):]
				count := binary.LittleEndian.Uint32(b[4:])
				if binary.LittleEndian.Uint32(b) != end || count == 0 || spectral && budget >= 16*120 && count%16 != 0 {
					t.Fatal("invalid range", i, end, count)
				}
				end += count
				if binary.LittleEndian.Uint32(b[8:]) == math.MaxUint32 {
					sun += count
				}
			}
			if end != budget || sun <= budget/5 {
				t.Fatal("visible source underfunded", budget, sun)
			}
			if spectral && budget < 16*120 {
				var mask uint32
				for seed := range uint32(16) {
					mask |= 1 << g.bandOffset(seed)
				}
				if mask != 0xffff {
					t.Fatal("incomplete spectrum")
				}
			}
		}
	}
}
