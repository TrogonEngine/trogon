package integration

import (
	"bytes"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/actors/characters/appearance"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestVulkanCharacterTravel(t *testing.T) {
	r := graphicsDevice(t, render.Config{NoBackgroundPrewarm: true, HardwareRayQueries: true})
	mesh := func(m *gfx.MeshData) gfx.MeshID {
		id, err := r.CreateMesh(m)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	material := func(d gfx.MaterialDesc) gfx.MaterialID {
		id, err := r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	cube := mesh(shapes.CubeMesh())
	fine := mesh(shapes.SphereMesh(16, 24))
	medium := mesh(shapes.SphereMesh(8, 12))
	coarse := mesh(shapes.SphereMesh(4, 6))
	mats := map[string]gfx.MaterialID{}
	for k, d := range appearance.FacialMaterials() {
		mats[k] = material(d)
	}
	g, err := appearance.ImportGroom(strings.NewReader("v -.12 .21 .12\nv -.15 .09 .21\nv -.19 -.09 .17\nv .12 .21 .12\nv .15 .09 .21\nv .19 -.09 .17\nl 1 2 3\nl 4 5 6"), appearance.Hair, .022)
	if err != nil {
		t.Fatal(err)
	}
	tubes, cards := mesh(&g.Tubes), mesh(&g.Cards)
	part := func(id gfx.MeshID, name string, x, y, z, w, h, d float32) gfx.Instance {
		return gfx.Instance{Mesh: id, Material: mats[name], Transform: mgl32.Translate3D(x, y, z).Mul4(mgl32.Scale3D(w, h, d)), Color: white}
	}
	var w appearance.Wardrobe
	for i, m := range []gfx.MeshID{fine, medium, coarse} {
		w[i] = append(w[i], part(m, "skin", 0, 0, 0, .24, .28, .24))
		if i == 2 {
			continue
		}
		for _, x := range []float32{-.085, .085} {
			w[i] = append(w[i], part(m, "eye", x, .045, .224, .042, .028, .026), part(m, "iris", x, .045, .246, .017, .018, .009))
		}
		w[i] = append(w[i], part(cube, "teeth", 0, -.1, .224, .098, .025, .021), part([]gfx.MeshID{tubes, cards}[i], "hair", 0, 0, 0, 1, 1, 1))
	}
	p := &gfx.FramePacket{Environment: gfx.Environment{RayTracing: true, Exposure: 1, Intensity: .001, NoBloom: true, NoAO: true, NoContactShadows: true}, Views: []gfx.View{{Width: 160, Height: 160, Proj: gfx.PerspectiveReverseZ(1, 1, .1), View: mgl32.Ident4()}}}
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-.3, -.4, -1}.Normalize(), Color: mgl32.Vec3{1, .88, .75}, Shadows: true}
	var actors [25]appearance.Crowd
	var hair [25]*appearance.Motion
	for i := range hair {
		hair[i] = g.Rig.Bind()
	}
	var peak, heap uint64
	var levels [3]int
	var before []byte
	for i, d := range []float32{.63, .63, .85, 1.3, 2, 3, 4, 5.5, 8, 10, 7, 4, 2, 1, .65} {
		p.Tick = uint64(i)
		p.Instances = p.Instances[:0]
		p.Joints = p.Joints[:0]
		p.Palettes = p.Palettes[:0]
		p.Lights = []gfx.Light{{Position: mgl32.Vec3{.045*float32(i) - .3, .27, .1}, Range: 4, Intensity: .4, Color: mgl32.Vec3{.8, .86, 1}, Shadows: true}}
		if i == 1 {
			p.Sun.Color = mgl32.Vec3{}
			p.Lights[0].Intensity = .13
		}
		if i == 2 {
			p.Sun.Color = white.Vec3()
		}
		for j := range actors {
			x, y := float32(j%5-2)*.7, float32(j/5-2)*.72
			actors[j].Append(p, mgl32.Translate3D(x, y, -d), w, func(level appearance.Detail) {
				if level == appearance.Proxy {
					hair[j].Reset()
					return
				}
				if err := hair[j].Advance(1<<level, appearance.Forces{Wind: mgl32.Vec3{2, 0, 0}, Drag: .1, Stiffness: .04}); err != nil {
					t.Fatal(err)
				}
			}, func(level appearance.Detail, parts []gfx.Instance) {
				levels[level]++
				if level != appearance.Proxy {
					palette, err := hair[j].Palette(p)
					if err != nil {
						t.Fatal(err)
					}
					parts[len(parts)-1].Palette = palette
				}
			})
		}
		img := graphicsFrame(t, r, p)
		if i == 0 {
			before = img.Pix
			for _, xy := range [][2]int{{80, 80}, {53, 66}, {80, 116}} {
				if px := img.NRGBAAt(xy[0], xy[1]); px.R < 10 {
					t.Fatal("unlit face", xy, px)
				}
			}
		}
		if i == 1 && bytes.Equal(before, img.Pix) {
			t.Fatal("indoor light")
		}
		stats := r.Stats()
		if stats.JointOverflows != 0 {
			t.Fatal("missing joints")
		}
		peak = max(peak, stats.Device.Memory.Total())
		heap = max(heap, stats.Device.HeapUsage)
	}
	if peak == 0 || min(levels[0], levels[1], levels[2]) == 0 {
		t.Fatal(levels, peak)
	}
	p.Sun = gfx.DirectionalLight{}
	p.Lights = nil
	mirror := material(gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .04}})
	mirrorPart := part(cube, "skin", 0, 0, -2, 3, 3, .1)
	mirrorPart.Material = mirror
	p.Instances = []gfx.Instance{mirrorPart}
	for _, a := range w[1] {
		a.Transform = mgl32.Translate3D(0, 0, 2).Mul4(mgl32.HomogRotate3DY(3.14159265)).Mul4(mgl32.Scale3D(3, 3, 3)).Mul4(a.Transform)
		if a.Mesh == cards {
			a.Palette, err = hair[12].Palette(p)
			if err != nil {
				t.Fatal(err)
			}
		}
		p.Instances = append(p.Instances, a)
	}
	dark := graphicsFrame(t, r, p).NRGBAAt(80, 80)
	p.Lights = []gfx.Light{{Position: mgl32.Vec3{.6, 0, .2}, Color: white.Vec3(), Range: 4, Intensity: 8}}
	light := graphicsFrame(t, r, p).NRGBAAt(80, 80)
	if int(light.R)-int(dark.R) < 45 {
		t.Fatal("reflected face", dark, light)
	}
	t.Log("25 actors, near/card/proxy samples", levels, "peak tracked bytes", peak, "heap", heap, "mirror", dark, light, "native", r.HardwareRayQueriesActive())
}
