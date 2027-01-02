package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestPhotonBeamClip(t *testing.T) {
	for _, reach := range []float32{.5, 1, 1.5, 3} {
		voxels := make([]beamVoxel, beamVoxels)
		depositBeam(voxels, mgl32.Vec3{.5, 2, .5}, mgl32.Vec3{0, -1, 0}, mgl32.Vec3{0, -1, 0}, reach, mgl32.Vec3{1, 2, 3})
		var total mgl32.Vec3
		for _, q := range voxels {
			total = total.Add(q.energy)
		}
		want := mgl32.Vec3{1, 2, 3}.Mul(min(1, max(0, reach-1)))
		if total.Sub(want).Len() > 1e-5 {
			t.Fatal(reach, total, want)
		}
	}
}

func TestReferenceCausticBeams(t *testing.T) {
	const w = 80
	s := causticStage(t, w, w, Config{})
	s.p.Views[0].View = mgl32.Translate3D(0, 0, -5)
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.8, 1, .05)
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1}
	lens := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.45, Optics: gfx.MaterialOptics{SolidGlass: true, AbbeNumber: 10}}
	s.put(shapes.PrismMesh(), lens, mgl32.Vec3{0, 1.65, 0}, mgl32.Vec3{.32, .32, .32})
	q := &s.p.Instances[0]
	q.Transform = q.Transform.Mul4(mgl32.HomogRotate3DX(-math.Pi / 2))
	c := ReferenceSettings{Samples: 16, Spectral: true, Bounces: 2, Seed: 47, ResetHistory: true, Centred: true, Caustics: ReferenceCaustics{Photons: 8192}}
	beam := func(b bool, n uint32) *ReferenceFrame {
		c.Caustics.Beams = b
		c.Caustics.Photons = n
		return captureCaustics(t, s, c)
	}
	off, on := beam(false, 8192), beam(true, 8192)
	for i, p := range on.Pixels {
		if p.Beauty() != off.Pixels[i].Beauty() {
			t.Fatal("vacuum changed", i)
		}
	}
	s.p.Volumes = []gfx.Volume{{Volume: s.volume(block(t, 3, gfx.VolumePoint{Density: 1})), Transform: mgl32.Translate3D(-.35, -.25, 0).Mul4(mgl32.Scale3D(1.65, 1.42, .55)), Albedo: mgl32.Vec3{1, 1, 1}, Density: .24}}
	bare := beam(false, 8192)
	sparse, dense := beam(true, 8192), beam(true, 131072)
	type shape struct{ red, blue, width, energy float64 }
	profile := func(img, base *ReferenceFrame, row int) shape {
		var red, blue, r, b, sum, x, xx float64
		for y := row - 1; y <= row+1; y++ {
			for i := range w {
				k := y*w + i
				d := img.Pixels[k].Beauty().Sub(base.Pixels[k].Beauty())
				a := float64(max(0, d[0]))
				z := float64(max(0, d[2]))
				v := float64(max(0, d[1]))
				red += a * float64(i)
				blue += z * float64(i)
				r += a
				b += z
				sum += v
				x += v * float64(i)
				xx += v * float64(i*i)
			}
		}
		if !(sum > 0 && r > 0 && b > 0) {
			return shape{}
		}
		return shape{red / r, blue / b, math.Sqrt(max(0, xx/sum-x*x/(sum*sum))), sum}
	}
	for _, row := range []int{26, 40, 60} {
		got, ref := profile(sparse, bare, row), profile(dense, bare, row)
		t.Logf("row %d, 8192 / 131072 photons, width %.3f / %.3f px, R-B offset %.3f / %.3f px, green flux %.5f / %.5f", row, got.width, ref.width, got.red-got.blue, ref.red-ref.blue, got.energy, ref.energy)
		if !(got.energy > 0 && math.Abs(got.energy/ref.energy-1) < .18 && math.Abs(got.width-ref.width) < .65 && math.Abs(got.red-ref.red) < .8 && math.Abs(got.blue-ref.blue) < .8) {
			t.Error("beam shape", row, got, ref)
		}
		if row == 60 && math.Abs(ref.red-ref.blue) < .3 {
			t.Error("lost dispersion")
		}
	}
	// The segment may end before the volume ends.
	s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{0, 0, 0}, mgl32.Vec3{3, .02, 2})
	stop, control := beam(true, 8192), beam(false, 8192)
	if v := profile(stop, control, 60); v.energy > .001 {
		t.Fatal("light past the blocker", v)
	}
}
