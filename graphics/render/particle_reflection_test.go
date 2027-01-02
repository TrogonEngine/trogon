package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestReflectedFlipbook(t *testing.T) {
	const n = 160
	s := causticStage(t, n, n, Config{})
	s.p.Sun = gfx.DirectionalLight{}
	p := s.p
	p.Views[0].View = mgl32.Ident4()
	p.Views[0].Proj = gfx.PerspectiveReverseZ(1, 1, .1)
	white := mgl32.Vec4{1, 1, 1, 1}
	s.put(shapes.CubeMesh(), gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .04}, mgl32.Vec3{0, 0, -4}, mgl32.Vec3{3, 3, .1})
	data := make([]byte, 128*128*4)
	colors := [4][4]byte{{255, 0, 0, 255}, {0, 255, 0, 128}, {0, 0, 255, 255}, {255, 255, 0, 255}}
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			dx, dy := x%64-32, y%64-32
			if dx*dx+dy*dy < 25*25 {
				copy(data[4*(128*y+x):], colors[x/64+2*(y/64)][:])
			}
		}
	}
	id, err := s.r.UploadTexture(&gfx.TextureData{Label: "flame", Width: 128, Height: 128, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{data}})
	if err != nil {
		t.Fatal(err)
	}
	p.Looks = []gfx.ParticleLook{{Texture: id, Atlas: [2]uint16{2, 2}, Flipbook: gfx.Flipbook{Rate: 1, Loop: true, Blend: true}}}
	card := func(z, d, sign float32) gfx.Billboard {
		size := d / p.Views[0].Proj[0]
		return gfx.Billboard{Look: 1, Color: white, Position: mgl32.Vec3{sign * .5 * size, 0, z}, Right: mgl32.Vec3{1, 0, 0}, Up: mgl32.Vec3{0, 1, 0}, HalfSize: mgl32.Vec2{.4 * size, .4 * size}}
	}
	p.Billboards = []gfx.Billboard{card(-2, 2, 1), card(1, 8.8, -1)}
	read := func(seconds, age, seed float32, want mgl32.Vec3) {
		t.Helper()
		for j := range p.Billboards {
			q := &p.Billboards[j]
			q.Seconds, q.Age, q.Seed = seconds, age, seed
		}
		px := s.settle(2)
		reflected, direct := around(px, 80*n+40, n, 2), around(px, 80*n+120, n, 2)
		rc, dc := around(px, 58*n+18, n, 1), around(px, 58*n+98, n, 1)
		t.Logf("%.2fs age %.2f seed %.2f direct %.4v reflected %.4v corners %.4f %.4f", seconds, age, seed, direct, reflected, dc.Len(), rc.Len())
		if !(direct.Sub(want).Len() < .03 && reflected.Sub(direct).Len() < .06 && rc.Len() < .015 && dc.Len() < .015) {
			t.Error("flipbook mismatch")
		}
	}
	read(0, 0, 0, mgl32.Vec3{1, 0, 0})
	read(1, 0, 0, mgl32.Vec3{0, 128. / 255, 0})
	read(2, 0, 0, mgl32.Vec3{0, 0, 1})
	read(3.5, 0, 0, mgl32.Vec3{1, .5, 0})
	read(4, 0, 0, mgl32.Vec3{1, 0, 0})
	p.Looks[0].Flipbook = gfx.Flipbook{Random: true}
	read(0, .25, .5, mgl32.Vec3{1, 1, 0})
	// A GPU emitter uses the same atlas from its analytic age. At
	// half life it shows frame two with half opacity.
	p.Billboards = nil
	b := card(1, 8.8, -1)
	p.GPUEmitters = []gfx.GPUEmitter{{Look: 1, Count: 1, Lifetime: 60, Burst: true, Start: b.HalfSize, End: b.HalfSize, Origin: b.Position, Color: white}}
	p.Looks[0].Flipbook = gfx.Flipbook{}
	p.Tick = 30
	if got := around(s.settle(2), 80*n+40, n, 2); got.Sub(mgl32.Vec3{0, 0, .5}).Len() > .06 {
		t.Fatal("emitter frame", got)
	}
}
