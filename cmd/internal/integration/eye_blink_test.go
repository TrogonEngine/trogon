package integration

import (
	"bytes"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/actors/characters/appearance"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

// A rectangular softbox crosses the cornea and the waterline. Compare
// wet and dry renders at the same pose, including full eyelid closure.
func TestVulkanWetEye(t *testing.T) {
	r := graphicsDevice(t, render.Config{DisableRayTracing: true, NoBackgroundPrewarm: true, AntiAliasing: render.AAOff})
	const w, h = 192, 144
	white := mgl32.Vec4{1, 1, 1, 1}
	p := &gfx.FramePacket{Environment: gfx.Environment{Exposure: .2, Intensity: .00001, NoBloom: true, NoAO: true, NoContactShadows: true}, Views: []gfx.View{{Width: w, Height: h, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(.52, float32(w)/h, .001)}},
		Lights: []gfx.Light{{Type: gfx.LightRect, Position: mgl32.Vec3{.008, .005, -.012}, Direction: mgl32.Vec3{-.2, -.1, -1}.Normalize(), Up: mgl32.Vec3{0, 1, 0}, Width: .019, Height: .008, Range: 1, Color: white.Vec3(), Intensity: .003}}}
	materials := map[string]gfx.MaterialID{}
	for name, d := range appearance.FacialMaterials() {
		id, err := r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		materials[name] = id
	}
	add := func(mesh *gfx.MeshData) {
		if len(mesh.Indices) == 0 {
			return
		}
		id, err := r.CreateMesh(mesh)
		if err != nil {
			t.Fatal(err)
		}
		p.Instances = append(p.Instances, gfx.Instance{Mesh: id, Material: materials[mesh.Label], Transform: mgl32.Translate3D(0, 0, -.05), Color: white})
	}
	eye, err := appearance.BuildEye(.012, 48)
	if err != nil {
		t.Fatal(err)
	}
	add(&eye.Sclera)
	add(&eye.Iris)
	add(&eye.Cornea)
	if err := r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	var first []byte
	previous := w * h
	for _, frame := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 0} {
		lid, err := appearance.BuildWetEye(.012, 48, float32(frame)/8)
		if err != nil {
			t.Fatal(err)
		}
		p.Instances = p.Instances[:3]
		add(&lid.Lids)
		p.Revision++
		dry := graphicsFrame(t, r, p)
		add(&lid.Film)
		add(&lid.Meniscus)
		p.Revision++
		wet := graphicsFrame(t, r, p)
		changes, bright, peak := 0, 0, 0
		for y := 24; y < 120; y++ {
			for x := 28; x < 164; x++ {
				a, b := int(dry.NRGBAAt(x, y).G), int(wet.NRGBAAt(x, y).G)
				if a-b > 2 || b-a > 2 {
					changes++
				}
				peak = max(peak, b-a)
				if b-a > 7 {
					bright++
				}
			}
		}
		t.Logf("blink %d/8, changed %d pixels, highlights %d peak %d", frame, changes, bright, peak)
		if frame < 8 && (changes < 10 || bright < 10) || frame == 8 && changes != 0 || frame > 0 && (bright >= previous || previous-bright > 700) {
			t.Fatal("tear layer does not track blink")
		}
		previous = bright
		if frame == 0 {
			if first != nil && !bytes.Equal(first, wet.Pix) {
				t.Fatal("highlight changed after reopening")
			}
			first = append([]byte(nil), wet.Pix...)
		}
	}
}
