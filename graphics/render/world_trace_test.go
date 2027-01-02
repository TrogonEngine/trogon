package render

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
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
	far := board(s.mesh(shapes.SphereMesh(200, 200)), s.unlit(mgl32.Vec4{0, 0, 0, 1}), 0)
	far.Transform = mgl32.Translate3D(80, 0, -1)
	s.p.Instances = append(s.p.Instances, far)
	a := measure()
	slices.Reverse(s.p.Instances)
	b := measure()
	stats := s.r.WorldTraceStats()
	t.Log("overflow before and after reversing", stats, a, b)
	if stats.Faces != worldFaces || stats.Omitted == 0 || a != b || a != flip {
		t.Error("submission order changed the reflection")
	}
}

func TestWorldMask(t *testing.T) {
	uv := [3]mgl32.Vec2{{0, 0}, {1, 0}, {0, 1}}
	half := rayAlpha{2, 1, []byte{0, 255}}
	if got := worldMask(half, uv, false, .5, 1); got != 0xf0f0f0f0f0f0f0f0 {
		t.Fatalf("mask %016x", got)
	}
	if got := worldMask(half, uv, false, .5, .25); got != 0 {
		t.Fatalf("opacity below the cutoff: %016x", got)
	}
	// One period further, a repeated picture is the same and a clamped one
	// continues its last column.
	for i := range uv {
		uv[i][0]++
	}
	if a, b := worldMask(half, uv, false, .5, 1), worldMask(half, uv, true, .5, 1); a != 0xf0f0f0f0f0f0f0f0 || b != ^uint64(0) {
		t.Fatalf("repeated %016x, clamped %016x", a, b)
	}
}

// More pictures than tiles leave the last cutout with a coarse mask.
func TestVulkanLiquidWorldMask(t *testing.T) {
	s := liquidFireStage(t)
	quad := s.mesh(boardMesh())
	for i := range worldMaps {
		tex, err := s.r.UploadTexture(&gfx.TextureData{Label: "speck", Width: 1, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{byte(i), 0, 0, 255}}})
		if err != nil {
			t.Fatal(err)
		}
		mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1}, Textures: gfx.MaterialTextures{BaseColor: tex}})
		if err != nil {
			t.Fatal(err)
		}
		speck := board(quad, mat, 0)
		speck.Transform = mgl32.Translate3D(50, float32(i), 0).Mul4(mgl32.Scale3D(.01, .01, .01))
		s.p.Instances = append(s.p.Instances, speck)
	}
	lamp := board(quad, s.unlit(mgl32.Vec4{16, 16, 16, 1}), 0)
	lamp.Transform = mgl32.Translate3D(0, 2.65, -3.5).Mul4(mgl32.Scale3D(1.35, .62, 1))
	near := board(quad, s.mirrorPattern(true), 0)
	near.Transform = mgl32.Translate3D(0, 2.38, -3.2).Mul4(mgl32.Scale3D(1.45, .85, 1))
	s.p.Instances = append(s.p.Instances, lamp, near)
	measure := func() (energy [2]float32) {
		s.p.Revision++
		for i, c := range s.settle(3) {
			if i >= 64*20 {
				energy[i%64/32] += c[0]
			}
		}
		return
	}
	masked := measure()
	if n := len(s.r.worldTrace.maps); n != worldMaps {
		t.Fatal("tiles", n)
	}
	s.p.Instances[worldMaps+1].Transform[0] *= -1
	flipped := measure()
	s.p.Instances = s.p.Instances[:worldMaps+1]
	open := measure()
	t.Log("mask, flipped, none", masked, flipped, open)
	if masked[0] > .2*open[0] || masked[1] < .8*open[1] || flipped[1] > .2*open[1] || flipped[0] < .8*open[0] {
		t.Error("wrong coarse coverage")
	}
}

// The tree of what stands still outlives everything else that happens.
func TestVulkanWorldTraceRest(t *testing.T) {
	s := liquidFireStage(t)
	quad, ball := s.mesh(boardMesh()), s.mesh(shapes.SphereMesh(24, 24))
	wall := board(quad, s.unlit(mgl32.Vec4{0, 0, 16, 1}), 0)
	wall.Transform = mgl32.Translate3D(0, 2.65, -3.9).Mul4(mgl32.Scale3D(1.35, .62, 1))
	mover := board(ball, s.unlit(mgl32.Vec4{16, 0, 0, 1}), 0)
	place := func(x float32) {
		s.p.Instances[1].Transform = mgl32.Translate3D(x, 2.65, -3.2).Mul4(mgl32.Scale3D(.4, .4, .4))
	}
	s.p.Instances = []gfx.Instance{wall, mover, wall}
	s.p.Instances[2].Transform[13]++
	place(-.6)
	draw := func() []mgl32.Vec3 { s.p.Revision++; return s.settle(1) }
	fresh := func() []mgl32.Vec3 {
		s.r.worldTrace.ready = false
		for i := range s.r.worldTrace.parts {
			s.r.worldTrace.parts[i].rest = math.MaxUint8
		}
		return draw()
	}
	s.settle(3)
	draw()
	all := s.r.WorldTraceStats().Faces
	check := func(what string, want int) {
		t.Helper()
		got := s.r.WorldTraceStats()
		if got.Rebuilt != want || got.Faces != all || got.Omitted != 0 {
			t.Errorf("%s: %+v, want %d sorted", what, got, want)
		}
		kept := draw()
		if b := fresh(); !slices.Equal(kept, b) {
			t.Errorf("%s: the kept table shows another picture", what)
		}
	}
	draw()
	check("nothing moved", 0)
	place(0)
	draw()
	check("first move", all)
	place(.2)
	draw()
	place(.6)
	draw()
	check("moving", all-4)
	draw()
	s.p.Instances[0].Color = mgl32.Vec4{0, 1, 0, 1}
	draw()
	check("colour at rest", 0)
	place(.5)
	draw()
	s.p.Instances[1].Color = mgl32.Vec4{1, 1, 0, 1}
	draw()
	check("colour of the moving part", 0)
	s.p.Sun.Direction = mgl32.Vec3{0, -.6, -.8}
	s.p.Sun.Color = mgl32.Vec3{1, 1, 1}
	draw()
	check("sun", 0)
	// After a rest it returns to the others with the next change.
	place(.1)
	for range worldRests + 5 {
		draw()
	}
	s.p.Instances = s.p.Instances[:2]
	draw()
	all -= 2
	check("one part less", all)
}

func BenchmarkWorldTrace(b *testing.B) {
	r, dev := newRenderer(b, null.Config{}, Config{})
	defer closeAll(b, r, dev)
	s := &r.worldTrace
	id, err := r.CreateMesh(shapes.SphereMesh(50, 50))
	if err != nil {
		b.Fatal(err)
	}
	old := r.shared.ltc
	defer func() { r.shared.ltc = old }()
	if r.shared.ltc, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "table", Size: 16 * worldRows, Usage: gfx.BufferStorage | gfx.BufferCopyDst}); err != nil {
		b.Fatal(err)
	}
	defer r.Defer(r.shared.ltc.Resource())
	for len(r.rt.meshes) == 0 {
		r.collectBVHs()
		time.Sleep(time.Millisecond)
	}
	p := &gfx.FramePacket{}
	for i := range 13 {
		p.Instances = append(p.Instances, gfx.Instance{Mesh: id, Transform: mgl32.Translate3D(float32(i)*3, 0, 0), Color: mgl32.Vec4{1, 1, 1, 1}})
	}
	for _, mode := range []string{"still", "sun", "one moves", "all"} {
		b.Run(mode, func(b *testing.B) {
			for i := range b.N {
				switch mode {
				case "sun":
					p.Sun.Color[0] = float32(i)
				case "one moves":
					p.Instances[3].Transform[13] = float32(i%100) * .01
				case "all":
					s.ready = false
				}
				if err := s.update(r, p); err != nil {
					b.Fatal(err)
				}
				s.ready = true
			}
			b.ReportMetric(float64(s.stats.Faces), "faces")
		})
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
