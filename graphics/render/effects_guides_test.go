//go:build !nullbackend

package render

import (
	"image"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func guideFlame(t *testing.T, s *stage, at mgl32.Vec3) gfx.Volume {
	grid, err := gfx.NewVolumeData("guide flame", [3]uint32{1, 1, 1}, mgl32.Vec3{-.24, -.3, -.12}, mgl32.Vec3{.24, .3, .12},
		func(_ [3]uint32, pts *[gfx.VolumeBrickPoints]gfx.VolumePoint) bool {
			for k := range pts {
				pts[k].Emission = 1
			}
			return true
		})
	if err != nil {
		t.Fatal(err)
	}
	return gfx.Volume{Volume: s.volume(grid), Transform: mgl32.Translate3D(at[0], at[1], at[2]), Emission: mgl32.Vec3{32, 6, .1}}
}

func TestEffectGuides(t *testing.T) {
	const w, h = 128, 80
	s := guideStage(t, w, h)
	p := s.p
	p.Elapsed = 1. / 60
	p.Looks = []gfx.ParticleLook{{Blend: gfx.ParticleAdditive}}
	spark := gfx.Billboard{MotionID: 5, Look: 1, Position: mgl32.Vec3{-.9, 0, -2}, HalfSize: mgl32.Vec2{.12, .12}, Color: mgl32.Vec4{5, 3, 1, .17}}
	p.Billboards = []gfx.Billboard{spark}
	p.Volumes = []gfx.Volume{guideFlame(t, s, mgl32.Vec3{0, 0, -2})}
	frame := func() (mgl32.Vec4, mgl32.Vec4, mgl32.Vec4) {
		p.Frame++
		s.draw()
		v := s.r.fidelity.views[0]
		g := readGuide(t, s.r, s.r.views[0].taa.effects.guide, w, h)
		a := readGuide(t, s.r, v.images[7], w, h)
		mid := w*h/2 + w/2
		for i, c := range g {
			if !(mgl32.Abs(c[3]+a[i][3]-1) < .002 && c[2] >= 0 && c[2] <= 1.001 && c[3] >= 0 && c[3] <= 1.001) {
				t.Fatalf("invalid guide or bias %v %v", c, a[i])
			}
		}
		return g[mid], g[mid-16], g[mid-33]
	}
	for range 4 {
		frame()
	}
	stable, _, first := frame()
	p.Billboards[0].Position[0] = -.44
	flame, moved, trail := frame()
	want := -.46 * p.Views[0].Proj[0] / 2
	t.Logf("stable %v spark %v moving %v (expected %.4f) vacated %v", stable, first, moved, want, trail)
	if stable[2] < .5 || stable[3] < .97 || flame[3] < .97 || first[2] < .16 || moved[2] < .16 || moved[3] < .95 || mgl32.Abs(moved[0]-want) > .005 || trail[2] != 0 || trail[3] > .85 {
		t.Fatal("bad emission or particle reprojection")
	}
	p.Volumes[0].Emission = mgl32.Vec3{3, 1, .1}
	p.Billboards[0].Color[3] = .025
	dim, faint, _ := frame()
	if dim[3] > .75 || faint[2] >= moved[2] || faint[3] > .95 {
		t.Fatal("did not reject dimming", dim, faint)
	}
	p.Volumes = nil
	p.Billboards = nil
	off, _, _ := frame()
	clean, _, _ := frame()
	t.Logf("dim %.3f off %.3f recovered %.3f", dim, off, clean)
	if off[2] != 0 || off[3] > .95 || clean != (mgl32.Vec4{0, 0, 0, 1}) {
		t.Fatal("failed to retire effects")
	}
}

func TestEffectDLSSD(t *testing.T) {
	path := os.Getenv("TROGON_DLSSD")
	if testing.Short() || path == "" {
		t.Skip("set TROGON_DLSSD to a trusted bridge")
	}
	const w, h = 640, 384
	var trail, retained [2]float64
	for k := range 2 {
		t.Run([]string{"baseline", "guided"}[k], func(t *testing.T) {
			s := newStage(t, w, h, Config{AntiAliasing: AATemporal, ResolutionScale: .5, NoBackgroundPrewarm: true})
			if err := s.r.SetDLSSRayReconstruction(path); err != nil {
				t.Fatal(err)
			}
			s.r.adapter.EffectGuides = k == 1
			s.look(mgl32.Vec3{0, 1.35, 1.3}, mgl32.Vec3{0, 0, -2})
			p := s.p
			p.Environment.RayTracing = true
			p.Environment.Intensity = .00001
			p.Elapsed = 1. / 60
			cfg := LiquidConfig{Min: mgl32.Vec3{-1.5, -.24, -3.8}, Max: mgl32.Vec3{1.5, .6, -.2}, Particles: 50000, Spacing: .05}
			l := s.liquid(cfg)
			t.Cleanup(func() { _ = l.Close() })
			if err := l.Step(LiquidStep{Seconds: 1. / 60, Reset: true, Blocks: []LiquidBlock{{Min: cfg.Min, Max: mgl32.Vec3{1.5, 0, -.2}}}}); err != nil {
				t.Fatal(err)
			}
			l.Append(p)
			advance := func() *image.NRGBA { p.Frame++; return s.draw() }
			patch := func(img *image.NRGBA, at mgl32.Vec3, r int) float64 {
				v := p.Views[0]
				q := v.Proj.Mul4(v.View).Mul4x1(at.Vec4(1))
				x, y := int(w/2*(1+q[0]/q[3])), int(h/2*(1-q[1]/q[3]))
				sum := 0
				for j := y - r; j < y+r; j++ {
					for i := x - r; i < x+r; i++ {
						sum += int(img.NRGBAAt(i, j).R)
					}
				}
				return float64(sum) / float64(4*r*r)
			}
			for range 6 {
				advance()
			}
			at := mgl32.Vec3{0, .92, -3}
			base := patch(advance(), at, 10)
			p.Volumes = []gfx.Volume{guideFlame(t, s, at)}
			p.Looks = []gfx.ParticleLook{{Blend: gfx.ParticleAdditive}}
			p.Billboards = []gfx.Billboard{{MotionID: 16, Look: 1, Position: mgl32.Vec3{-.6, .27, -1.7}, HalfSize: mgl32.Vec2{.026, .026}, Color: mgl32.Vec4{8, 4, 1, .6}}}
			for range 6 {
				advance()
			}
			full := patch(advance(), p.Billboards[0].Position, 3)
			for i := range 12 {
				p.Billboards[0].Position[0] = float32(i-5) * .1
				retained[k] += patch(advance(), p.Billboards[0].Position, 3) / (12 * full)
			}
			p.Billboards = nil
			lit := patch(advance(), at, 10)
			p.Volumes = nil
			trail[k] = math.Abs(patch(advance(), at, 10) - base)
			t.Logf("flame %.2f -> %.2f first residual %.2f, spark %.2f moving/still %.3f", lit, base, trail[k], full, retained[k])
			if lit-base < 80 || full < 90 || !(retained[k] > .45) || trail[k] > 80 {
				t.Fatal("missing effect or large residual")
			}
		})
	}
	if trail[1] > trail[0]+5 || retained[1] < retained[0]-.05 {
		t.Fatal("guided reconstruction regressed", trail, retained)
	}
}
