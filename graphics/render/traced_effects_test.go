package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestReferenceEffects(t *testing.T) {
	const w = 32
	s := causticStage(t, w, w, Config{})
	p := s.p
	p.Sun = gfx.DirectionalLight{}
	p.Views[0].View = mgl32.Ident4()
	p.Views[0].Proj = gfx.PerspectiveReverseZ(1, 1, .1)
	s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{0, 0, -4}, mgl32.Vec3{3, 3, .1})
	sample := func(connect bool) mgl32.Vec3 {
		f := captureCaustics(t, s, ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, ResetHistory: true, Bidirectional: connect})
		return f.Pixels[w*w/2+w/2].Beauty()
	}
	base := sample(false)
	p.Billboards = []gfx.Billboard{{Position: mgl32.Vec3{0, 0, -2}, HalfSize: mgl32.Vec2{.6, .6}, Color: mgl32.Vec4{1, 0, 0, 1}}}
	red := sample(false)
	if got := sample(true); got != red {
		t.Fatalf("lost billboard with bidirectional sampling: %v", got)
	}
	p.Billboards = nil
	if err := AppendGaussians(p, []Gaussian{{Position: mgl32.Vec3{0, 0, -2}, Scale: mgl32.Vec3{.3, .3, .1}, Color: mgl32.Vec4{0, 1, 0, 1}}}); err != nil {
		t.Fatal(err)
	}
	green := sample(false)
	if got := sample(true); got != green {
		t.Fatalf("lost splat with bidirectional sampling: %v", got)
	}
	t.Logf("control %v, card %v, splat %v", base, red, green)
	if red[0] < .65 || green[1] < .65 || red[1] > .05 || green[0] > .05 || base.Len() > .05 {
		t.Fatal("wrong film effect coverage")
	}
}

func TestEightShadowPanes(t *testing.T) {
	s := newStage(t, 32, 32, Config{AntiAliasing: AAOff, DisableRayTracing: true, DeepTransparency: true, TransparentShadows: true, OrderIndependentTransparency: true})
	s.looksDown(8)
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{1, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1, ShadowDistance: 20}
	q := s.mesh(plate())
	glass := s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{1, .8, .8, 1}, GlassIOR: 1})
	for i := range 8 {
		s.p.Instances = append(s.p.Instances, gfx.Instance{Mesh: q, Material: glass, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, float32(i)*.2, 0)})
	}
	s.settle(1)
	if s.r.frame.GlassInfo[0] != 8 {
		t.Fatal(s.r.frame.GlassInfo)
	}
}

func TestDeepPanes(t *testing.T) {
	s := causticStage(t, 48, 48, Config{PixelGI: true, DeepTransparency: true, OrderIndependentTransparency: true})
	s.looksDown(4)
	mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, .35}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	q := s.mesh(shapes.QuadMesh())
	s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{0, -1, 0}, mgl32.Vec3{2, .05, 2})
	for i := range 8 {
		s.p.Instances = append(s.p.Instances, gfx.Instance{Mesh: q, Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, float32(i)*.2, 0)})
	}
	s.settle(3)
	v := &s.r.views[0]
	if v.indirect.layers != 8 || v.panes.capacity < 8 {
		t.Fatalf("GI layers %d, pane capacity %d", v.indirect.layers, v.panes.capacity)
	}
	opts := s.r.SceneOptions()
	opts.DeepTransparency = false
	if err := s.r.SetSceneOptions(opts); err != nil {
		t.Fatal(err)
	}
	s.settle(2)
	if n := s.r.views[0].indirect.layers; n != 4 {
		t.Fatalf("retained %d GI layers after switching back", n)
	}
}

func TestRayGraphOpacity(t *testing.T) {
	const w = 32
	s := causticStage(t, w, w, Config{})
	s.p.Sun = gfx.DirectionalLight{}
	s.p.Views[0].View = mgl32.Ident4()
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(1, 1, .1)
	q := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, p := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		q.Vertices = append(q.Vertices, p[0], p[1], -2, 0, 0, 1, (p[0]+1)*.5, (1-p[1])*.5, 1, 0, 0, 1)
	}
	mask := &gfx.SurfaceGraph{Nodes: []gfx.PixelNode{{Op: "u"}, {Op: "parameter", Value: .5}, {Op: "step", Inputs: []int{2, 1}}}, Outputs: map[string]int{"opacity": 3}}
	m := matte(0)
	m.Emissive[0] = 1
	id, err := s.r.CreateMaterial(&gfx.MaterialDesc{Surface: mask, Alpha: gfx.AlphaMask, Params: m})
	if err != nil {
		t.Fatal(err)
	}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(q), Material: id, Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}}}
	f := captureCaustics(t, s, ReferenceSettings{Samples: 1, Bounces: 1, Centred: true})
	left, right := f.Pixels[w*w/2+w/4].Beauty(), f.Pixels[w*w/2+3*w/4].Beauty()
	if left[0] > .1 || right[0] < .7 {
		t.Fatal("ray cutout", left, right)
	}
	// Changing a live mask must reach the tracer even when the geometry
	// and the material's table slot stay the same.
	tex, err := s.r.CreateDynamicTexture("ray mask", 4, 4)
	if err != nil {
		t.Fatal(err)
	}
	graph := &gfx.SurfaceGraph{Nodes: []gfx.PixelNode{{Op: "mask_a"}}, Outputs: map[string]int{"opacity": 1}}
	id, err = s.r.CreateMaterial(&gfx.MaterialDesc{Surface: graph, Alpha: gfx.AlphaMask, Params: m, Textures: gfx.MaterialTextures{Occlusion: tex}})
	if err != nil {
		t.Fatal(err)
	}
	s.p.Instances[0].Material = id
	for _, a := range []byte{255, 0, 255} {
		pixels := make([]byte, 4*4*4)
		for i := range 16 {
			pixels[i*4+3] = a
		}
		if err = s.r.WriteDynamicTexture(tex, pixels); err != nil {
			t.Fatal(err)
		}
		s.p.Frame++
		f = captureCaustics(t, s, ReferenceSettings{Samples: 1, Bounces: 1, Centred: true})
		c := f.Pixels[w*w/2+w/2].Beauty()
		if (c[0] > .5) != (a == 255) {
			t.Fatalf("opacity %d gave %v", a, c)
		}
	}
}

func TestMeshEmitterSnapshot(t *testing.T) {
	const w = 32
	s := causticStage(t, w, w, Config{})
	s.p.Views[0].View = mgl32.Ident4()
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(1, 1, .1)
	s.p.Sun = gfx.DirectionalLight{}
	m := matte(0)
	m.Emissive[1] = 1
	e := gfx.GPUEmitter{Count: 1, Lifetime: 60, Mesh: s.mesh(shapes.CubeMesh()), Material: s.surface(m), Burst: true, Origin: mgl32.Vec3{0, -.5, -3}, Velocity: mgl32.Vec3{0, 1, 0}, Start: mgl32.Vec2{1, 1}, End: mgl32.Vec2{1, 1}, Color: mgl32.Vec4{1, 1, 1, 1}, PreserveOpacity: true}
	s.p.GPUEmitters = []gfx.GPUEmitter{e}
	s.p.Tick = 30
	snap, err := s.r.SnapshotMeshEmitters(s.p)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Instances) != 1 || len(snap.GPUEmitters) != 0 || len(s.p.GPUEmitters) != 1 || len(s.p.Instances) != 0 || snap.Instances[0].Transform.Col(3)[1] != 0 {
		t.Fatal("wrong snapshot")
	}
	f := captureCaustics(t, s, ReferenceSettings{Samples: 1, Bounces: 1, Centred: true})
	if c := f.Pixels[w*w/2+w/2].Beauty(); c[1] < .7 || c[0] > .1 {
		t.Fatal("mesh particle", c)
	}
}
