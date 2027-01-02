package render

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestVulkanLiquidBubbles(t *testing.T) {
	s := liquidStage(t, Config{AntiAliasing: AAOff})
	s.looksDown(2)
	s.p.Environment.Intensity = 1
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}}
	const n = 8192
	const capacity = 1024
	cfg := LiquidConfig{Min: mgl32.Vec3{-.5, 0, -.5}, Max: mgl32.Vec3{.5, 1.5, .5}, Spacing: .05, Particles: n, Bubbles: capacity, Viscosity: .12}
	l := s.liquid(cfg)
	reader := s.r.dev.(readableStorage).Device.(gfx.BufferReader)
	start := LiquidStep{Reset: true, Blocks: []LiquidBlock{{Min: cfg.Min, Max: mgl32.Vec3{.5, .45, .5}}}}
	jet := LiquidStep{Sources: []LiquidSource{{Position: mgl32.Vec3{0, 1.25, 0}, Velocity: mgl32.Vec3{0, -2.4, 0}, Radius: .085}}}
	type result struct {
		live                    int
		lowest, mean, age, foam float32
	}
	measure := func() result {
		raw := make([]byte, 16*capacity)
		vel := make([]byte, len(raw))
		for _, item := range []struct {
			id   gfx.BufferID
			data []byte
		}{{l.place, raw}, {l.buffers[1], vel}} {
			if err := reader.ReadBuffer(item.id, 16*n, item.data); err != nil {
				t.Fatal(err)
			}
		}
		out := result{lowest: 2}
		for i := range capacity {
			w := math.Float32frombits(binary.LittleEndian.Uint32(raw[16*i+12:]))
			if w < 0 {
				continue
			}
			y := math.Float32frombits(binary.LittleEndian.Uint32(raw[16*i+4:]))
			age := math.Float32frombits(binary.LittleEndian.Uint32(vel[16*i+12:]))
			if !finite(y, age) || y < 0 || y > cfg.Max[1] {
				t.Fatal(i, y, age)
			}
			out.lowest = min(out.lowest, y)
			out.mean += y
			out.age = max(out.age, age)
			out.live++
		}
		out.mean /= float32(max(1, out.live))
		for _, p := range l.particles(t) {
			out.foam += p[3]
		}
		return out
	}
	s.run(l, start, LiquidStep{}, 40)
	if calm := measure(); calm.live != 0 {
		t.Fatal("air in calm water", calm)
	}
	s.run(l, jet, jet, 30)
	plunge := measure()
	l.Append(s.p)
	on := s.settle(2)
	l.cfg.Bubbles = 0 // draw the identical liquid without the air contribution
	s.r.viewCache.valid = false
	off := s.settle(2)
	l.cfg.Bubbles = capacity
	t.Logf("mean with air %v, without %v, drawn %d", meanColor(on), meanColor(off), s.r.stats.Liquids.Drawn)
	var change float32
	for i, v := range on {
		change += v.Sub(off[i]).Len()
	}
	s.run(l, LiquidStep{}, LiquidStep{}, 20)
	rising := measure()
	s.run(l, LiquidStep{}, LiquidStep{}, 48)
	after := measure()
	s.run(l, LiquidStep{}, LiquidStep{}, 200)
	late := measure()
	t.Logf("jet %+v rising %+v after %+v late %+v, colour delta %.5f", plunge, rising, after, late, change)
	if !(plunge.live > 0 && plunge.lowest < .39 && change > 0 && rising.age > .25 && rising.mean > plunge.mean && after.foam > 1 && late.foam < after.foam*.25 && late.live < plunge.live/4) {
		t.Error("entrainment, surfacing or foam decay")
	}
	s.run(l, start, LiquidStep{}, 1)
	if fresh := measure(); fresh.live != 0 || fresh.foam > .01 {
		t.Error("air survived reset", fresh)
	}
}
