package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

func TestGlassDepths(t *testing.T) {
	const n = 128
	for _, paged := range []bool{false, true} {
		s := newStage(t, n, n, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, DisableRayTracing: true, TransparentShadows: true, VirtualSunShadows: paged})
		p := s.p
		s.looksDown(6)
		p.Environment = gfx.Environment{NoAO: true, NoContactShadows: true, NoBloom: true, Intensity: .00001}
		sun := gfx.DirectionalLight{Direction: mgl32.Vec3{1, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1, ShadowDistance: 20}
		p.Sun = sun
		white := mgl32.Vec4{1, 1, 1, 1}
		q := s.mesh(plate())
		piece := func(height, z, w, h float32, mat gfx.MaterialID) gfx.Instance {
			return gfx.Instance{Mesh: q, Material: mat, Color: white, Transform: mgl32.Translate3D(-height, height, z).Mul4(mgl32.Scale3D(w, 1, h))}
		}
		// The two receivers share the x+y=0 light plane but occupy
		// separate strips so neither occludes the other.
		receivers := []gfx.Instance{piece(0, .5, 1, .7, 0), piece(1, -.5, .6, .7, 0)}
		p.Instances = receivers
		read := func() [2]mgl32.Vec3 {
			px := s.settle(1)
			return [2]mgl32.Vec3{around(px, s.floorPixel(-1.2, -.6), n, 2), around(px, s.floorPixel(0, .5), n, 2)}
		}
		clear := read()
		const absorption = math.Ln2 / (.1 * math.Sqrt2)
		upper := piece(2, 0, .58, 2.5, s.surface(gfx.MaterialParams{BaseColor: white, GlassIOR: 1, Thickness: .1, Absorption: mgl32.Vec3{absorption, 0, 0}}))
		lower := piece(.6, 0, .58, 2.5, s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{1, .25, 1, 1}, GlassIOR: 1}))
		check := func(want [2]mgl32.Vec3) {
			t.Helper()
			px := read()
			var measured [2]mgl32.Vec3
			for j, c := range px {
				for k, b := range c {
					if clear[j][k] < .05 {
						t.Fatal("unlit reference", clear)
					}
					measured[j][k] = b / clear[j][k]
				}
			}
			t.Logf("paged %v tiles %v between %v behind %v", paged, s.r.frame.GlassInfo, measured[0], measured[1])
			for j, c := range measured {
				if !(c.Sub(want[j]).Len() < .02) {
					t.Fatalf("want %v", want)
				}
			}
		}
		want := [2]mgl32.Vec3{{.5, 1, 1}, {.5, .25, 1}}
		p.Instances = append(receivers, upper, lower)
		check(want)
		p.Instances[2], p.Instances[3] = p.Instances[3], p.Instances[2]
		check(want)
		p.Sun, p.Moon = gfx.DirectionalLight{}, sun
		check(want)
		p.Sun = sun
		p.Sun.Color, p.Moon.Color = sun.Color.Mul(.5), sun.Color.Mul(.5)
		side := lower
		side.Transform = mgl32.Translate3D(3, 0, 0).Mul4(lower.Transform)
		p.Instances = append(p.Instances, side)
		check(want)
		if info := s.r.frame.GlassInfo; info[0] != 3 || info[1] != 3 || info[3] != 4 {
			t.Fatal("sun and moon tiles overlap", info)
		}
		p.Instances = p.Instances[:4]
		p.Sun, p.Moon = gfx.DirectionalLight{}, sun
		p.Instances[2].Color[3] = .5
		want[1][1] = .625
		check(want)
		p.Instances[2].Transform = mgl32.Translate3D(3, 0, 0).Mul4(lower.Transform)
		want[1][1] = 1
		check(want)
		p.Instances = append(p.Instances, upper, upper, upper)
		read()
		if s.r.frame.GlassInfo[1] != 0 {
			t.Fatal("partial glass stack on overflow")
		}
	}
}
