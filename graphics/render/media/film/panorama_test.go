package film

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

func checkPanorama(t *testing.T, r *render.Renderer, mesh gfx.MeshID) {
	t.Helper()
	const w, h = 128, 64
	s, p := scene()
	s.Tracks = nil
	p.Views[0].Width, p.Views[0].Height = w, h
	p.Instances, p.Lights, p.GPUEmitters = nil, nil, nil
	white := mgl32.Vec4{1, 1, 1, 1}
	box := func(pos, size mgl32.Vec3, power float32) {
		id, err := r.CreateMaterial(&gfx.MaterialDesc{DoubleSided: true, Params: gfx.MaterialParams{BaseColor: white, Roughness: .7, Emissive: mgl32.Vec3{power, power * .5, 0}}})
		if err != nil {
			t.Fatal(err)
		}
		p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, MotionID: uint64(len(p.Instances) + 1), Material: id, Color: white, Transform: mgl32.Translate3D(pos[0], pos[1], pos[2]).Mul4(mgl32.Scale3D(size[0], size[1], size[2]))})
	}
	box(mgl32.Vec3{}, mgl32.Vec3{5, 4, 6}, .25)
	box(mgl32.Vec3{0, 0, 3}, mgl32.Vec3{.65, 2, .04}, 8)
	box(mgl32.Vec3{0, 3, 0}, mgl32.Vec3{1, .04, .5}, 4)
	box(mgl32.Vec3{0, -3, 0}, mgl32.Vec3{.5, .04, 1}, 2)
	defer func() {
		for _, in := range p.Instances {
			r.DestroyMaterial(in.Material)
		}
	}()
	s.Tracks = []Track{{Kind: Actor, Target: 1, Keys: []Key{{0, mgl32.Vec4{.35, 0, 3}, false}, {1, mgl32.Vec4{-.15, 0, 3}, false}}}}
	job := Job{First: 0, Last: 1, SceneKey: "spherical room", Panorama: true, Subframes: 1, Samples: 16, Sobol: true, Bounces: 2, DenoisePasses: 2, TemporalDenoise: true, CompressEXR: true}
	dir := t.TempDir()
	if err := s.Run(t.Context(), r, p, dir, job); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "00000001.exr"))
	if err != nil {
		t.Fatal(err)
	}
	if exrAttribute(t, data, "envmap", "envmap")[0] != 0 {
		t.Fatal("not a latitude-longitude image")
	}
	c := readChannels(t, data, w, h)
	if c["Raster.R"] != nil {
		t.Fatal("planar raster in panorama")
	}
	for _, x := range []int{0, w - 1} {
		i := w*(h/2) + x
		if c["Emission.R"][i] < 7.9 || c["Z"][i] < 2.95 || c["Z"][i] > 3 || mgl32.Abs(c["Motion.X"][i]) > 4 || mgl32.Abs(c["Motion.X"][i]) < 1 {
			t.Fatal("seam", x, c["Emission.R"][i], c["Z"][i], c["Motion.X"][i])
		}
	}
	// Compare against independent pinhole images aimed directly through
	// the wrap and each pole. Exclude mixed footprints at panel edges.
	const n = 80
	pose, _, err := s.Sample(p, 1.25)
	if err != nil {
		t.Fatal(err)
	}
	v := &pose.Views[0]
	v.Width, v.Height = n, n
	v.Proj = gfx.PerspectiveReverseZ(math.Pi/2, 1, .01)
	for face, axis := range []mgl32.Vec3{{0, 0, 1}, {0, 1, 0}, {0, -1, 0}} {
		up := mgl32.Vec3{0, 1, 0}
		if face > 0 {
			up = mgl32.Vec3{0, 0, 1}
		}
		v.View = mgl32.LookAtV(mgl32.Vec3{}, axis, up)
		frame, err := r.TraceReference(t.Context(), &pose, render.ReferenceSettings{Samples: 128, Bounces: 1, Sobol: true, ResetHistory: true})
		if err != nil {
			t.Fatal(err)
		}
		var sum float64
		lit, total := 0, 0
		for i, got := range c["Emission.R"] {
			yaw := ((float64(i%w)+.5)/w - .5) * 2 * math.Pi
			pitch := (.5 - (float64(i/w)+.5)/h) * math.Pi
			d := mgl32.Vec4{float32(math.Sin(yaw) * math.Cos(pitch)), float32(math.Sin(pitch)), float32(-math.Cos(yaw) * math.Cos(pitch)), 0}
			q := v.Proj.Mul4(v.View).Mul4x1(d)
			if q.W() <= 0 {
				continue
			}
			x, y := int((1+q[0]/q.W())*n/2), int((1-q[1]/q.W())*n/2)
			if x < 3 || x >= n-3 || y < 3 || y >= n-3 {
				continue
			}
			lo, hi := float32(100), float32(-1)
			for j := y - 3; j <= y+3; j++ {
				for k := x - 3; k <= x+3; k++ {
					a := frame.Pixels[j*n+k].Emission[0]
					lo, hi = min(lo, a), max(hi, a)
				}
			}
			if hi-lo > .001 {
				continue
			}
			sum += float64((got - lo) * (got - lo))
			if lo > 1 {
				lit++
			}
			total++
		}
		t.Logf("spherical direction %v: %d interior rays, %d lit, RMS %.6f", axis, total, lit, math.Sqrt(sum/float64(total)))
		if total < 400 || lit < 32 || sum > .001*float64(total) {
			t.Fatal("panoramic projection differs from directional view")
		}
	}
}
