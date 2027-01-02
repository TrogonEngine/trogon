package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func skinTestParams() gfx.MaterialParams {
	return gfx.MaterialParams{BaseColor: mgl32.Vec4{.75, .75, .75, 1}, Roughness: .34, Thickness: .008, Subsurface: mgl32.Vec3{.0035, .0014, .00065}}
}

func TestSkinPigmentRanges(t *testing.T) {
	p := skinTestParams()
	for _, v := range []float32{-1, 1.01, float32(math.NaN()), float32(math.Inf(1))} {
		p.Optics = gfx.MaterialOptics{Melanin: v}
		if p.ValidSurface() {
			t.Fatal("accepted melanin", v)
		}
		p.Optics = gfx.MaterialOptics{Blood: v}
		if p.ValidSurface() {
			t.Fatal("accepted blood", v)
		}
	}
}

// The authored thickness stays fixed. Only actual mesh thickness changes.
// A second slab separated by fifty micrometres blocks the light completely,
// even though a typical scattering step could span both slabs.
func TestSkinRandomWalk(t *testing.T) {
	const n = 13
	s := causticStage(t, n, n, Config{HardwareRayQueries: true})
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.04, 1, .01)
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, 0, 1}, Color: mgl32.Vec3{1, 1, 1}, Angle: -1, Shadows: true}
	mesh := s.mesh(shapes.CubeMesh())
	read := func(mm, blood float32, layer, spectral bool) mgl32.Vec3 {
		p := skinTestParams()
		p.Optics.Blood = blood
		half := mm * .0005
		shape := gfx.Instance{Color: mgl32.Vec4{1, 1, 1, 1}, Mesh: mesh, Material: s.surface(p), Transform: mgl32.Translate3D(0, 0, -.2-half).Mul4(mgl32.Scale3D(.05, .05, half))}
		s.p.Instances = []gfx.Instance{shape}
		if layer {
			shape.Transform = mgl32.Translate3D(0, 0, -.2-3*half-.00005).Mul4(mgl32.Scale3D(.05, .05, half))
			s.p.Instances = append(s.p.Instances, shape)
		}
		s.p.Frame++
		out, err := s.r.TraceReference(t.Context(), s.p, ReferenceSettings{RandomWalk: true, Centred: true, Spectral: spectral, Samples: 192, Bounces: 1})
		if err != nil {
			t.Fatal(err)
		}
		var avg mgl32.Vec3
		for _, px := range out.Pixels {
			avg = avg.Add(px.Direct)
		}
		return avg.Mul(1.0 / (n * n))
	}
	thin := read(.65, 0, false, false)
	thick := read(5, 0, false, false)
	red := read(5, 1, false, false)
	blocked := read(.65, 0, true, false)
	spectral := read(.65, 0, false, true)
	t.Logf("0.65 mm %v, 5 mm %v, blood %v, blocked %v, spectral %v", thin, thick, red, blocked, spectral)
	if !(thin[0] > .08 && thin[0] > thin[2] && thin[1] > thick[1]*2 && thick[0] > thick[2]*3 && red[0] > 0 && red[1] < thick[1]*.5 && spectral[0] > spectral[2] && blocked.Len() < .0001) {
		t.Error("incorrect subsurface path or light leak")
	}
}

// Subtract the image with a black dielectric body to isolate the diffuse
// contribution. The highlight should be unchanged when only pigments vary.
func TestSkinPigments(t *testing.T) {
	s := characterStage(t)
	mesh := s.mesh(shapes.SphereMesh(48, 64))
	s.p.Instances = []gfx.Instance{{Mesh: mesh, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, 0, -.36).Mul4(mgl32.Scale3D(.09, .12, .10))}}
	for _, light := range []mgl32.Vec3{{1, 1, 1}, {1, .72, .42}} {
		s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, 0, -1}, Color: light}
		measure := func(melanin, blood float32, black bool) mgl32.Vec3 {
			p := skinTestParams()
			p.Optics.Melanin, p.Optics.Blood = melanin, blood
			if black {
				p.BaseColor = mgl32.Vec4{0, 0, 0, 1}
			}
			s.p.Instances[0].Material = s.surface(p)
			return around(s.settle(1), 64*128+64, 128, 2)
		}
		spec := measure(0, 0, true)
		base := measure(0, 0, false).Sub(spec)
		dark := measure(.8, 0, false).Sub(spec)
		flushed := measure(0, .9, false).Sub(spec)
		compare := measure(.8, .9, true)
		t.Logf("lamp %v, base %v, melanin %v, blood %v, gloss %v vs %v", light, base, dark, flushed, spec, compare)
		if !(base[0] > .15 && dark[0] < base[0]*.5 && dark[2] < base[2]*.2 && flushed[0]/base[0] > flushed[1]/base[1]+.1 && spec[0] > .05 && spec.Sub(compare).Len() < .002) {
			t.Error("pigment or specular response")
		}
	}
}
