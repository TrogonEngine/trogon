package render

import (
	"bytes"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestVulkanStereo(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s := newStage(t, 160, 128, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Views = append(p.Views, p.Views[0])
	for i := range p.Views {
		v := &p.Views[i]
		sign := float32(2*i - 1)
		v.View = mgl32.LookAtV(mgl32.Vec3{sign * .55, 0, 0}, mgl32.Vec3{0, 0, -12}, mgl32.Vec3{0, 1, 0})
		v.Proj = gfx.PerspectiveReverseZ(math.Pi/2, 1.25, .1)
		v.Proj[8] += sign * .011
	}
	quad := s.mesh(virtualPlane(1, 0))
	put := func(mat gfx.MaterialID, x, y, z, scale float32) {
		model := mgl32.Translate3D(x, y, z+3*scale).Mul4(mgl32.Scale3D(scale, scale, scale))
		p.Instances = append(p.Instances, gfx.Instance{Mesh: quad, Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: model})
	}
	// Several independent batches and a wide background crossing the seam.
	put(s.unlit(mgl32.Vec4{.02, .08, .18, 1}), 0, 0, -6, 3)
	for k := range 10 {
		put(s.unlit(mgl32.Vec4{.03 + .08*float32(k), .18, .03, 1}), float32(k%5)-2, float32(k/5)*2-1, -3, .145)
	}
	// Only the right eye sees this instance. Its sibling in the same
	// batch is visible to both eyes.
	marker := s.unlit(mgl32.Vec4{.04, 1, .05, 1})
	put(marker, 3.83, 0, -3, .042)
	put(marker, 1.8, 0, -3, .042)
	put(s.unlit(mgl32.Vec4{.1, .1, .8, 1}), -1.55, 0, -2.2, .085)
	p.Instances[len(p.Instances)-1].Transform[0] *= -1
	put(s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{1, .6, .2, 1}, Roughness: .32}), 0, 1, -2.55, .22)
	p.Lights = []gfx.Light{{Type: gfx.LightPoint, Position: mgl32.Vec3{.4, 1, -1}, Range: 6, Intensity: 5, Color: mgl32.Vec3{1, 1, 1}}}
	// The cameras converge, reversing the centres' transparent sort order.
	for i, c := range []mgl32.Vec4{{1, 0, 0, .6}, {0, 0, 1, .6}} {
		mat, err := r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: c, Roughness: 1}})
		if err != nil {
			t.Fatal(err)
		}
		put(mat, float32(i)*.36-.18, 0, -1.9, .24)
	}
	draws := func() int {
		count := 0
		for _, cmd := range r.cmds.Cmds {
			if cmd.Op == gfx.OpDraw || cmd.Op == gfx.OpDrawIndexed {
				count++
			}
		}
		return count
	}
	read := func(eye int) []byte {
		v := p.Views[eye]
		pix := make([]byte, v.Width*v.Height*4)
		if err := r.ReadView(eye, pix); err != nil {
			t.Fatal(err)
		}
		return pix
	}
	for _, width := range []uint32{160, 173} {
		for i := range p.Views {
			p.Views[i].Width = width
		}
		s.finish()
		separate := draws()
		want := [2][]byte{read(0), read(1)}
		if bytes.Equal(want[0], want[1]) {
			t.Fatal("identical reference views")
		}
		// Red and blue exchange their frontmost position at the centre.
		mid := (64*int(width) + int(width)/2) * 4
		if (want[0][mid] > want[0][mid+2]) == (want[1][mid] > want[1][mid+2]) {
			t.Fatal("transparent overlaps did not swap", want[0][mid:mid+3], want[1][mid:mid+3])
		}
		if err := r.RenderStereo(p); err != nil {
			t.Fatal(err)
		}
		stats := r.StereoStats()
		t.Log("width", width, "stereo", stats, "draw commands", separate, "to", draws())
		if stats.SharedDraws < 12 || stats.Visible[1] != stats.Visible[0]+1 || draws() >= separate || r.lastIncomp {
			t.Fatal("missing sharing or eye-specific visibility")
		}
		for eye, ref := range want {
			got := read(eye)
			if !bytes.Equal(got, ref) {
				n, first, peak := 0, len(got), 0
				for i, v := range got {
					if v != ref[i] {
						n++
						first = min(first, i)
						peak = max(peak, int(v)-int(ref[i]), int(ref[i])-int(v))
					}
				}
				t.Fatalf("eye %d differs in %d channels, peak %d, first (%d,%d) got %d want %d", eye, n, peak, first/4%int(width), first/4/int(width), got[first], ref[first])
			}
		}
	}
	p.Views[1].Width = 130
	if err := r.RenderStereo(p); err != nil || r.StereoStats() != (StereoStats{}) {
		t.Fatal("mismatched pair did not fall back", err)
	}
	p.Views = p.Views[:1]
	if r.RenderStereo(p) == nil {
		t.Fatal("accepted a single camera")
	}
	s.finish()
}

// BenchmarkStereo measures CPU scene processing, recording and validated
// submission. The null backend excludes raster time and driver stalls.
func BenchmarkStereo(b *testing.B) {
	s := newStageOnDevice(b, null.New(null.Config{}), 160, 128, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	p, r := s.p, s.r
	p.Views = append(p.Views, p.Views[0])
	p.Views[1].View = mgl32.Translate3D(-.065, 0, 0)
	quad := s.mesh(virtualPlane(1, 0))
	for i := range 512 {
		scale := float32(.012)
		x, y := float32(i%32-16)*.09, float32(i/32-8)*.09
		p.Instances = append(p.Instances, gfx.Instance{Mesh: quad, Material: s.unlit(mgl32.Vec4{float32(i) / 512, .5, 1, 1}), Color: mgl32.Vec4{1, 1, 1, 1},
			Transform: mgl32.Translate3D(x, y, -3).Mul4(mgl32.Scale3D(scale, scale, scale))})
	}
	s.finish()
	for _, tc := range []struct {
		name string
		draw func(*gfx.FramePacket) error
	}{
		{"separate", r.Render}, {"paired", r.RenderStereo},
	} {
		b.Run(tc.name, func(b *testing.B) {
			if err := tc.draw(p); err != nil {
				b.Fatal(err)
			}
			if tc.name == "paired" && r.StereoStats().SharedDraws != 512 {
				b.Fatal(r.StereoStats())
			}
			b.ReportAllocs()
			for b.Loop() {
				p.Frame++
				if err := tc.draw(p); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
