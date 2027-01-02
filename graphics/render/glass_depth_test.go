package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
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

// A tilted pane must not find itself between its own surface and the light.
func TestGlassSelfShadow(t *testing.T) {
	const n = 128
	s := newStage(t, n, n, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, DisableRayTracing: true, TransparentShadows: true})
	p := s.p
	s.looksDown(3)
	p.Environment = gfx.Environment{NoAO: true, NoContactShadows: true, NoBloom: true, Intensity: .00001}
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{.3, .6, .3, 1}, Roughness: .9, GlassIOR: 1.5, Thickness: .01}
	glass.Optics.Transmission = .3
	p.Instances = []gfx.Instance{{Mesh: s.mesh(plate()), Material: s.surface(glass), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Ident4()}}
	for _, moon := range []bool{false, true} {
		for _, tilt := range []float64{0, .5, 1, 1.3} {
			var mean [2]float32
			for k := range mean {
				light := gfx.DirectionalLight{Direction: mgl32.Vec3{float32(.6 * math.Sin(tilt)), -float32(math.Cos(tilt)), float32(.8 * math.Sin(tilt))}, Color: mgl32.Vec3{2, 2, 2}, Shadows: k == 1, Angle: -1, ShadowDistance: 20}
				p.Sun, p.Moon = light, gfx.DirectionalLight{}
				if moon {
					p.Sun, p.Moon = p.Moon, p.Sun
				}
				px := s.settle(1)
				lo, hi := float32(math.Inf(1)), float32(0)
				for y := 44; y < 84; y++ {
					for x := 44; x < 84; x++ {
						v := px[y*n+x][1]
						lo, hi, mean[k] = min(lo, v), max(hi, v), mean[k]+v/1600
					}
				}
				if info := s.r.frame.GlassInfo; k == 1 && info[0]+info[1] != 1 {
					t.Fatal("the pane has no tile", info)
				}
				t.Logf("moon %v tilt %.1f shadows %v: %.4f to %.4f, mean %.4f", moon, tilt, k == 1, lo, hi, mean[k])
			}
			if mean[0] < .05 || mgl32.Abs(mean[1]-mean[0]) > .01*mean[0] {
				t.Errorf("moon %v tilt %.1f: the pane shades itself, %.4f without shadows and %.4f with", moon, tilt, mean[0], mean[1])
			}
		}
	}
}

func TestGlassLampSelfShadow(t *testing.T) {
	const n = 128
	s := newStage(t, n, n, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, DisableRayTracing: true, TransparentShadows: true})
	p := s.p
	s.looksDown(3)
	p.Environment = gfx.Environment{NoAO: true, NoContactShadows: true, NoBloom: true, Intensity: .00001}
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{.3, .6, .3, 1}, Roughness: .9, GlassIOR: 1.5, Thickness: .01}
	glass.Optics.Transmission = .3
	p.Instances = []gfx.Instance{{Mesh: s.mesh(plate()), Material: s.surface(glass), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Ident4()}}
	for _, tilt := range []float64{0, .5, 1, 1.3} {
		var px [2][]mgl32.Vec3
		for k := range px {
			p.Lights = []gfx.Light{{Position: mgl32.Vec3{float32(-4 * math.Sin(tilt)), float32(4 * math.Cos(tilt)), .5}, Color: mgl32.Vec3{1, 1, 1}, Intensity: 60, Range: 20, Shadows: k == 1, Radius: -1}}
			px[k] = s.settle(1)
		}
		if s.r.frame.GlassLamps[0] == ([4]uint32{}) {
			t.Fatal("the pane has no tile")
		}
		for y := 44; y < 84; y++ {
			for x := 44; x < 84; x++ {
				if a, b := px[0][y*n+x][1], px[1][y*n+x][1]; a < .02 || mgl32.Abs(a-b) > .01*a {
					t.Fatalf("tilt %.1f: the pane shades itself at %d,%d, %.4f without shadows and %.4f with", tilt, x, y, a, b)
				}
			}
		}
	}
}

// Panes colour the light of a lamp by its order along the ray, not by the
// order in the packet, and only up to their edges.
func TestVulkanGlassShadows(t *testing.T) {
	const n = 96
	white := mgl32.Vec4{1, 1, 1, 1}
	for _, kind := range []gfx.LightType{gfx.LightSpot, gfx.LightPoint} {
		for _, paged := range []bool{false, true} {
			s := newStage(t, n, n, Config{VirtualShadows: paged, TransparentShadows: true, AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
			s.looksDown(5)
			p := s.p
			p.Environment.Intensity = .00001
			p.Lights = []gfx.Light{{Type: kind, Position: mgl32.Vec3{0, 8, 0}, Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Intensity: 80, Range: 16, Shadows: true, Radius: -1}}
			floor := gfx.Instance{Mesh: s.mesh(shapes.QuadMesh()), Transform: mgl32.Scale3D(4, 1, 4), Color: white}
			low := gfx.Instance{Mesh: floor.Mesh, Transform: mgl32.Translate3D(.6, 2, 0).Mul4(mgl32.Scale3D(.3, 1, .3)), Color: white}
			pane := func(x, y, size float32, a mgl32.Vec3) gfx.Instance {
				mat := s.surface(gfx.MaterialParams{BaseColor: white, GlassIOR: 1.5, Thickness: 1, Absorption: a, Roughness: .1})
				return gfx.Instance{Mesh: floor.Mesh, Material: mat, Transform: mgl32.Translate3D(x, y, 0).Mul4(mgl32.HomogRotate3DY(.4)).Mul4(mgl32.Scale3D(size, 1, size)), Color: white}
			}
			var px []mgl32.Vec3
			read := func(panes ...gfx.Instance) mgl32.Vec3 {
				p.Instances = append([]gfx.Instance{floor}, panes...)
				px = s.settle(3)
				return around(px, s.floorPixel(0, 0), n, 3)
			}
			red, blue := pane(0, 6, .5, mgl32.Vec3{0, 3, 3}), pane(0, 7, .5, mgl32.Vec3{3, 3, 0})
			clear, far := read(), px[s.floorPixel(1.8, 0)]
			a, b := read(red), read(blue)
			both := read(red, blue)
			swapped := read(blue, red)
			small := red
			small.Transform = mgl32.Translate3D(0, 6, 0).Mul4(mgl32.Scale3D(.25, 1, .25))
			under, beside := read(small), px[s.floorPixel(1.8, 0)]
			// A fifth pane sends the whole stack back to coverage.
			read(red, red, red, red, red)
			stack := s.r.frame.GlassLamps[0]
			again := read(red)
			// A receiver between two panes sees the upper one only.
			under2 := pane(.6, 1, .5, mgl32.Vec3{3, 0, 3})
			p.Instances = []gfx.Instance{floor, low, blue, under2}
			between := s.settle(3)
			c := p.Views[0].Proj.Mul4(p.Views[0].View).Mul4x1(mgl32.Vec4{.6, 2, 0, 1})
			at := int((.5-.5*c[1]/c[3])*n)*n + int((.5+.5*c[0]/c[3])*n)
			p.Instances = []gfx.Instance{floor, low}
			open := s.settle(3)
			t.Logf("%v paged %v: clear %.3v red %.3v blue %.3v both %.3v swapped %.3v small %.3v beside %.3v of %.3v again %.3v between %.3v of %.3v", kind, paged, clear, a, b, both, swapped, under, beside, far, again, between[at], open[at])
			if clear[0] < .05 || a[0] < .7*clear[0] || a[2] > .3*a[0] || b[2] < .7*clear[2] || b[0] > .3*b[2] || both[0] > .3*a[0] || both[2] > .3*b[2] {
				t.Error("transmission")
			}
			if both.Sub(swapped).Len() > .003 || under.Sub(a).Len() > .003 || again.Sub(a).Len() > .003 {
				t.Error("the order, the size or an earlier frame changes a colour")
			}
			if beside.Sub(far).Len() > .003 {
				t.Error("a shadow outside the pane")
			}
			if stack != [4]uint32{} {
				t.Error("part of a stack has tiles", stack)
			}
			if got, want := between[at], open[at]; got[2] < .7*want[2] || got[0] > .3*want[0] {
				t.Error("the pane below shades the receiver above")
			}
		}
	}
}

// The depth of a sheet is the same all over its tile, however the lamp sees
// it, and everything behind the sheet is farther.
func TestLampSheet(t *testing.T) {
	m := &mesh{half: mgl32.Vec3{2, 0, 1}, center: mgl32.Vec3{.5, 0, 0}}
	model := mgl32.Translate3D(40, 3, -7).Mul4(mgl32.HomogRotate3D(.8, mgl32.Vec3{1, 2, 3}.Normalize())).Mul4(mgl32.Scale3D(1, 1, 3))
	lamp := mgl32.Vec3{42, 7, -3}
	vp, toward, bias, ok := lampSheet(lamp, m, &model, 128)
	if !ok || bias > .0001 {
		t.Fatal("no view", bias)
	}
	middle := lamp.Add(toward)
	for _, x := range []float32{-1.5, 2.5} {
		for _, z := range []float32{-1, 1} {
			at := model.Mul4x1(mgl32.Vec4{x, 0, z, 1})
			c := vp.Mul4x1(at)
			if d := c[2]/c[3] - .5; c[3] <= 0 || mgl32.Abs(d) > bias {
				t.Error("corner depth", c[2]/c[3])
			}
			if a := mgl32.Abs(c[0] / c[3]); a > 1 || a < .9 {
				t.Error("corner across", a)
			}
			if a := mgl32.Abs(c[1] / c[3]); a > 1 || a < .9 {
				t.Error("corner up", a)
			}
			// On along the ray the place stays and the depth falls.
			on := at.Vec3().Add(at.Vec3().Sub(lamp).Mul(.01))
			d := vp.Mul4x1(on.Vec4(1))
			if mgl32.Abs(d[0]/d[3]-c[0]/c[3]) > .001 || d[2]/d[3] > .5-.004 {
				t.Error("behind the corner", d)
			}
		}
	}
	if _, _, _, ok := lampSheet(middle.Add(model.Col(0).Vec3().Mul(5)), m, &model, 128); ok {
		t.Error("a view of the sheet's edge")
	}
}

func TestInCone(t *testing.T) {
	l := &gfx.Light{Type: gfx.LightSpot, Direction: mgl32.Vec3{0, -1, 0}, Outer: .5}
	for _, c := range []struct {
		at   mgl32.Vec4
		want bool
	}{{mgl32.Vec4{0, -3, 0, .1}, true}, {mgl32.Vec4{3, -3, 0, .1}, false}, {mgl32.Vec4{3, -3, 0, 2}, true}, {mgl32.Vec4{0, 3, 0, .1}, false}} {
		if inCone(l, c.at) != c.want {
			t.Error(c.at, "in the cone", !c.want)
		}
	}
}

// With rays switched off, the left half of the footprint transmits red
// and a hole in the other half transmits the full spectrum.
func TestTexturedGlassShadow(t *testing.T) {
	const n = 128
	s := newStage(t, n, n, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, DisableRayTracing: true, TransparentShadows: true})
	needsCompute(t, s.r)
	s.looksDown(6)
	p := s.p
	p.Environment = gfx.Environment{NoAO: true, NoContactShadows: true, NoBloom: true, Intensity: .00001}
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{1, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1, ShadowDistance: 20}
	white := mgl32.Vec4{1, 1, 1, 1}
	p.Instances = []gfx.Instance{{Mesh: s.mesh(plate()), Color: white, Transform: mgl32.Scale3D(2, 1, 3)}}
	clear := s.settle(1)
	pixels := make([]byte, 128*4)
	for i := range 64 {
		pixels[i*4], pixels[i*4+3] = 255, 255
	}
	tex, err := s.r.UploadTexture(&gfx.TextureData{Label: "stained glass", Width: 128, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{pixels}})
	if err != nil {
		t.Fatal(err)
	}
	mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{GlassIOR: 1, BaseColor: white}, Textures: gfx.MaterialTextures{BaseColor: tex}})
	if err != nil {
		t.Fatal(err)
	}
	src := plate()
	mapped := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: src.Indices}
	for j := 0; j < len(src.Vertices); j += 6 {
		q := src.Vertices[j:]
		mapped.Vertices = append(mapped.Vertices, q[:6]...)
		mapped.Vertices = append(mapped.Vertices, q[2]+.5, q[0]+.5, 0, 0, 1, 1)
	}
	p.Instances = append(p.Instances, gfx.Instance{Mesh: s.mesh(mapped), Color: white, Material: mat, Transform: mgl32.Translate3D(-2, 2, 0).Mul4(mgl32.Scale3D(1.2, 1, 2.5))})
	// Toggle after the mesh upload, as in the Studio viewport.
	opts := s.r.SceneOptions()
	opts.DeepTransparency = true
	if err := s.r.SetSceneOptions(opts); err != nil {
		t.Fatal(err)
	}
	tinted := s.settle(2)
	if s.r.frame.GlassInfo[0] != 1 || s.r.frame.GlassUv[0][3] == 0 {
		t.Fatal("missing projected glass", s.r.frame.GlassInfo)
	}
	for i, z := range []float32{-.55, .55} {
		at := s.floorPixel(0, z)
		a, b := around(clear, at, n, 1), around(tinted, at, n, 1)
		if i == 0 {
			a[1], a[2] = 0, 0
		}
		if a[0] < .1 || a.Sub(b).Len() > .045 {
			t.Fatalf("glass shadow at %f, got %v want %v", z, b, a)
		}
	}
}
