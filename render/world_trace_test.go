package render

import (
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/testscene"
)

func (s *stage) mirrorPattern(mask bool) gfx.MaterialID {
	s.t.Helper()
	raw := make([]byte, 128*128*4)
	for i := range 128 * 128 {
		color := [4]byte{255, 0, 0, 255}
		if i%128 >= 64 {
			color = [4]byte{0, 255, 0, 255}
		}
		if mask {
			color[3] = color[0]
		}
		copy(raw[i*4:], color[:])
	}
	id, err := s.r.UploadTexture(&gfx.TextureData{Label: "mirror stripes", Width: 128, Height: 128, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{raw}})
	if err != nil {
		s.t.Fatal(err)
	}
	d := gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1, Emissive: mgl32.Vec3{18, 18, 18}}, Textures: gfx.MaterialTextures{Emissive: id}}
	if mask {
		d.Alpha = gfx.AlphaMask
		d.Params.BaseColor = mgl32.Vec4{0, 0, 0, 1}
		d.Params.AlphaCutoff = .5
		d.Params.Emissive = mgl32.Vec3{}
		d.Textures = gfx.MaterialTextures{BaseColor: id}
	}
	m, err := s.r.CreateMaterial(&d)
	if err != nil {
		s.t.Fatal(err)
	}
	return m
}

func TestVulkanLiquidWorldMaterials(t *testing.T) {
	s := liquidFireStage(t)
	s.p.Liquids[0].ReflectionSamples = 4
	quad := s.mesh(boardMesh())
	sign := board(quad, s.mirrorPattern(false), 0)
	sign.Transform = mgl32.Translate3D(0, 2.65, -3.5).Mul4(mgl32.Scale3D(1.35, .62, 1))
	s.p.Instances = []gfx.Instance{sign}
	project := func(x, y float32) mgl32.Vec2 {
		v := s.p.Views[0]
		q := v.Proj.Mul4(v.View).Mul4x1(mgl32.Vec4{x, y, -3.5, 1})
		return mgl32.Vec2{32 * (1 + q[0]/q[3]), 32 * (1 - q[1]/q[3])}
	}
	measure := func() (energy [2]float32) {
		s.p.Revision++
		img := s.settle(3)
		// Integrate each stripe over its half of the pool. Ripples and
		// the near meniscus bend the image away from a flat projection.
		for i, c := range img {
			if i < 64*20 {
				continue
			}
			side := i % 64 / 32
			energy[side] += max(0, c[side]-c[1-side])
		}
		return
	}
	// Two solid panels form an independent control for the textured
	// sign at each framing. The visible area of the reflection changes
	// substantially when the pan carries it over the near waterline.
	var panels []gfx.Instance
	for k, x := range []float32{-.675, .675} {
		light := mgl32.Vec3{}
		light[k] = 18
		material, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: sign.Color, Roughness: 1, Emissive: light}})
		if err != nil {
			t.Fatal(err)
		}
		panel := board(quad, material, 0)
		panel.Transform = mgl32.Translate3D(x, 2.65, -3.5).Mul4(mgl32.Scale3D(.675, .62, 1))
		panels = append(panels, panel)
	}
	for i, y := range []float32{.55, .32, .1, 0} {
		s.look(mgl32.Vec3{0, 1.35, 1.3}, mgl32.Vec3{0, y, -2})
		energy := measure()
		s.p.Instances = panels
		want := measure()
		s.p.Instances = []gfx.Instance{sign}
		t.Logf("sign lower edge %.2f, red and green reflected stripe totals %v, control %v", project(0, 2.03)[1], energy, want)
		for k, c := range energy {
			if c < 5 || mgl32.Abs(c-want[k]) > .08*want[k] {
				t.Errorf("stripe %d diverged from solid panels at pan %d", k, i)
			}
		}
	}
	near := board(quad, s.mirrorPattern(true), 0)
	near.Transform = mgl32.Translate3D(0, 2.38, -3.2).Mul4(mgl32.Scale3D(1.45, .85, 1))
	s.p.Instances = append(s.p.Instances, near)
	blocked := measure()
	s.p.Instances[1].Transform[0] *= -1
	flip := measure()
	t.Log("mask and flipped mask", blocked, flip)
	if blocked[0] > .03 || blocked[1] < .04 || flip[1] > .03 || flip[0] < .04 {
		t.Error("wrong cutout coverage")
	}
	// More than the entire shared tree can hold, with the nearest sign
	// and its blocker at opposite ends of the submission list.
	far := board(s.mesh(testscene.SphereMesh(100, 100)), s.unlit(mgl32.Vec4{0, 0, 0, 1}), 0)
	far.Transform = mgl32.Translate3D(80, 0, -1)
	s.p.Instances = append(s.p.Instances, far)
	a := measure()
	slices.Reverse(s.p.Instances)
	b := measure()
	t.Log("overflow before and after reversing", len(s.r.worldTrace.faces), a, b)
	if len(s.r.worldTrace.faces) != worldFaces || a != b || a != flip {
		t.Error("submission order changed the reflection")
	}
}

func TestVulkanLiquidWorldPose(t *testing.T) {
	s := liquidFireStage(t)
	m := boardMesh()
	m.Skin = make([]gfx.Influence, 4)
	target := gfx.MorphTarget{}
	for i := range m.Skin {
		m.Skin[i].Weights[0] = 1
		target.Vertices = append(target.Vertices, uint32(i))
		target.Position = append(target.Position, [3]float32{1.5, 0, 0})
	}
	m.Morphs = []gfx.MorphTarget{target}
	pal, joints := s.p.AddPalette(1)
	actor := board(s.mesh(m), s.unlit(mgl32.Vec4{16, 0, 0, 1}), 0)
	actor.Palette = pal
	actor.Transform = mgl32.Translate3D(0, 2.65, -3.5).Mul4(mgl32.Scale3D(.6, .5, 1))
	static := board(s.mesh(boardMesh()), actor.Material, 0)
	centroid := func(in gfx.Instance) float64 {
		s.p.Instances = []gfx.Instance{in}
		s.p.Revision++
		var total, x float64
		for i, c := range s.settle(3) {
			w := float64(max(0, c[0]-c[2]-.05))
			total += w
			x += w * float64(i%64)
		}
		if total < .1 {
			t.Fatal("no reflected pose")
		}
		return x / total
	}
	for i := range 3 {
		joints[0] = mgl32.Translate3D(float32(min(i, 1)-1)*1.5, 0, 0)
		if i == 2 {
			actor.Morphs = s.p.AddMorphs([]float32{1})
		}
		static.Transform = actor.Transform.Mul4(mgl32.Translate3D(float32(i-1)*1.5, 0, 0))
		got, want := centroid(actor), centroid(static)
		t.Logf("joint and morph %d: reflected centroid %.3f, rigid control %.3f", i, got, want)
		if math.Abs(got-want) > .1 {
			t.Fatal("stale animated pose")
		}
	}
	// Keep the upper corners fixed while the lower hem swings.
	cloth, err := s.r.NewCloth(ClothDesc{Mesh: boardMesh(), Pins: []ClothPin{{2, 0}, {3, 0}, {0, 1}, {1, 1}}})
	if err != nil {
		t.Fatal(err)
	}
	defer cloth.Close()
	top := mgl32.Translate3D(0, 2.9, -3.5)
	for i, x := range []float32{0, -.9, .9} {
		if err := cloth.Step(ClothFrame{Seconds: float64(i) / 30, Attachments: []mgl32.Mat4{top, mgl32.Translate3D(x, 2.9, -3.5)}}); err != nil {
			t.Fatal(err)
		}
		flag := board(cloth.Mesh(), actor.Material, 0)
		flag.Transform = cloth.Transform()
		hem := boardMesh()
		hem.Vertices[0] += x
		hem.Vertices[12] += x
		static.Mesh = s.mesh(hem)
		static.Transform = top
		got, want := centroid(flag), centroid(static)
		t.Logf("cloth %d GPU %v: centroid %.3f control %.3f", i, cloth.GPU(), got, want)
		if math.Abs(got-want) > .2 {
			t.Fatal("stale cloth")
		}
	}
}
