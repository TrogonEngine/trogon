package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// whiteWall puts a bright wall behind what dims it.
func (s *stage) whiteWall(z float32) {
	s.p.Environment.Intensity = .00001
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{1, 1, 1, 1}), Color: mgl32.Vec4{1, 1, 1, 1},
		Transform: mgl32.Translate3D(0, 0, z).Mul4(mgl32.Scale3D(30, 30, .1))}}
}

// View.Clip cuts a pool where it cuts everything else.
func TestVulkanLiquidClip(t *testing.T) {
	s := liquidStage(t, Config{AntiAliasing: AAOff})
	s.whiteWall(-12)
	see := func(clip mgl32.Vec4) mgl32.Vec3 {
		s.p.Views[0].Clip = clip
		return around(s.settle(3), 32*64+32, 64, 2)
	}
	fill := func(from, to float32) {
		lo, hi := mgl32.Vec3{-1, -1, -to}, mgl32.Vec3{1, 1, -from}
		l := s.liquid(LiquidConfig{Min: lo, Max: hi, Particles: 100000, Look: gfx.Liquid{Absorption: mgl32.Vec3{1, .3, .01}}})
		s.run(l, LiquidStep{Reset: true, Blocks: []LiquidBlock{{Min: lo, Max: hi}}}, LiquidStep{}, 30)
		s.p.Liquids = nil
		l.Append(s.p)
	}
	none := mgl32.Vec4{}
	wall := see(none)
	fill(8, 9)
	last := see(none)
	fill(5, 9)
	whole := see(none)
	// A tilted plane that crosses the axis 8 m away, too.
	for _, clip := range []mgl32.Vec4{{0, 0, -1, -8}, {.2, 0, -1, -8}} {
		if got := see(clip); !within(got[0], last[0], .06) || !within(got[1], last[1], .06) || last[0] < whole[0]+.2 {
			t.Errorf("clipped by %v the last metre of 4 m of water shows %v, want %v and not %v", clip, got, last, whole)
		}
	}
	if got := see(mgl32.Vec4{0, 0, -1, -10}); !within(got[0], wall[0], .01) {
		t.Errorf("water before the clip plane shows: %v, want %v", got, wall)
	}
	if got := see(mgl32.Vec4{0, 0, -1, -3}); !within(got[0], whole[0], .01) {
		t.Errorf("a plane in front of the water changes it: %v, want %v", got, whole)
	}
}

func TestVulkanLiquidBehindMirror(t *testing.T) {
	s := liquidStage(t, Config{AntiAliasing: AAOff})
	s.whiteWall(9)
	s.p.Portals = []gfx.Portal{{Transform: mgl32.Translate3D(0, 0, -3), Size: mgl32.Vec2{4, 4}}}
	clear := s.settle(3)[32*64+32]
	lo, hi := mgl32.Vec3{-1, -1, -5.5}, mgl32.Vec3{1, 1, -3.5}
	l := s.liquid(LiquidConfig{Min: lo, Max: hi, Particles: 60000, Look: gfx.Liquid{Absorption: mgl32.Vec3{3, .01, .01}}})
	s.run(l, LiquidStep{Reset: true, Blocks: []LiquidBlock{{Min: lo, Max: hi}}}, LiquidStep{}, 30)
	l.Append(s.p)
	if got := s.settle(3)[32*64+32]; clear[0] < .8 || !within(got[0], clear[0], .01) {
		t.Fatalf("a pool behind the mirror shows in it: %v, want %v", got, clear)
	}
}

// Smoke is dimmed by the length of the ray beyond the plane, not by all or
// nothing of the volume.
func TestVulkanVolumeClip(t *testing.T) {
	s := volumeStage(t, Config{AntiAliasing: AAOff})
	s.whiteWall(-12)
	see := func() float32 { return s.settle(3)[32*64+32][0] }
	clear := see()
	id := s.volume(block(t, 3, gfx.VolumePoint{Density: .5}))
	put := func(z float32) {
		s.p.Volumes = []gfx.Volume{{Volume: id, Albedo: mgl32.Vec3{1e-6, 1e-6, 1e-6}, Transform: mgl32.Translate3D(0, 0, z).Mul4(mgl32.Scale3D(1, 1, 2))}}
	}
	put(-7)
	for _, c := range []struct {
		clip   mgl32.Vec4
		metres float64
	}{{mgl32.Vec4{}, 4}, {mgl32.Vec4{0, 0, -1, -4}, 4}, {mgl32.Vec4{0, 0, -1, -6.5}, 2.5}, {mgl32.Vec4{0, 0, -1, -7.5}, 1.5}, {mgl32.Vec4{.3, 0, -2, -15}, 1.5}, {mgl32.Vec4{0, 0, -1, -9.5}, 0}} {
		s.p.Views[0].Clip = c.clip
		if got, want := see()/clear, float32(math.Exp(-.5*c.metres)); !within(got, want, .02) {
			t.Errorf("clip %v lets %.3f through, want %.3f", c.clip, got, want)
		}
	}
	// A plume across a mirror: the ray crosses the 2 m before it twice,
	// wherever the plume's middle is.
	s.p.Views[0].Clip = mgl32.Vec4{}
	s.p.Volumes = nil
	s.whiteWall(9)
	s.p.Portals = []gfx.Portal{{Transform: mgl32.Translate3D(0, 0, -3), Size: mgl32.Vec2{4, 4}}}
	clear = see()
	for _, z := range []float32{-2.95, -3.05} {
		put(z)
		if got, want := see()/clear, float32(math.Exp(-.5*2*float64(z+5))); !within(got, want, .02) {
			t.Errorf("a plume at %v across the mirror lets %.3f through, want %.3f", z, got, want)
		}
	}
}

// The rays of an orthographic view are parallel: a volume is as wide as it
// is, wherever it stands.
func TestVulkanVolumeOrthographic(t *testing.T) {
	s := volumeStage(t, Config{AntiAliasing: AAOff})
	s.whiteWall(-12)
	s.p.Views[0].Proj = orthoReverseZ(4, 4, .1, 50)
	clear := s.settle(3)
	id := s.volume(block(t, 3, gfx.VolumePoint{Density: .5}))
	s.p.Volumes = []gfx.Volume{{Volume: id, Albedo: mgl32.Vec3{1e-6, 1e-6, 1e-6}, Transform: mgl32.Translate3D(2, 0, -6)}}
	for _, clip := range []mgl32.Vec4{{}, {0, 0, -1, -6}} {
		s.p.Views[0].Clip = clip
		got := s.settle(3)
		inside := float32(math.Exp(-1))
		if clip != (mgl32.Vec4{}) {
			inside = float32(math.Exp(-.5))
		}
		for x := range 64 {
			at, want := (float32(x)+.5)/8-4, float32(1)
			if at > 1 && at < 3 {
				want = inside
			}
			if through := got[32*64+x][0] / clear[32*64+x][0]; !within(through, want, .02) {
				t.Errorf("clip %v: at x %.2f %.3f gets through, want %.3f", clip, at, through, want)
			}
		}
	}
}
