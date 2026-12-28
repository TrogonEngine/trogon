package render

import (
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/null"
)

func TestReferenceDeformedSurface(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{DisableRayTracing: true})
	defer closeAll(t, r, d)
	m := motionTriangle(true)
	id, err := r.CreateMesh(m)
	if err != nil {
		t.Fatal(err)
	}
	_, packed, err := packMorphs(m, 3)
	if err != nil {
		t.Fatal(err)
	}
	r.rt.meshes = map[gfx.MeshID]*rtMesh{id: {deform: newRTDeform(m, packed, nil), parts: []rtPart{{corners: []uint32{2, 0, 1}}}}}
	v := gfx.View{View: mgl32.Ident4(), Proj: mgl32.Ident4()}
	prev := &gfx.FramePacket{Views: []gfx.View{v}}
	pal, joints := prev.AddPalette(1)
	joints[0] = mgl32.Translate3D(.125, .25, 0)
	in := gfx.Instance{Mesh: id, MotionID: 42, Palette: pal, Transform: mgl32.Ident4()}
	prev.Instances = []gfx.Instance{in}
	prev.Instances[0].Morphs = prev.AddMorphs([]float32{.25})
	// Current pose has returned to rest. The previous hit has barycentrics
	// (.25,.5,.25) in the BLAS corner order, followed by morph and skin.
	prev.Instances[0].Transform = mgl32.Translate3D(-.125, 0, 0)
	now := []gfx.Instance{in}
	s := r.previousSurfaces(prev, now, v)
	got, depth := s[0].vector(mgl32.Vec3{}, 0, .5, .25, 8, 8, 27)
	if depth != 1 || !got.ApproxEqualThreshold(mgl32.Vec2{2.5, -1.5}, 1e-4) {
		t.Fatal("previous projected hit", got)
	}
	v.Lens.Cut = true
	if r.previousSurfaces(prev, now, v) != nil {
		t.Fatal("motion across cut")
	}
}

func TestVulkanReferenceAnimatedMotion(t *testing.T) {
	checkReferenceAnimatedMotion(t, gfx.BackendVulkan)
}
func TestDX12ReferenceAnimatedMotion(t *testing.T) { checkReferenceAnimatedMotion(t, gfx.BackendDX12) }
func TestMetalReferenceAnimatedMotion(t *testing.T) {
	checkReferenceAnimatedMotion(t, gfx.BackendMetal)
}

func checkReferenceAnimatedMotion(t *testing.T, backend gfx.Backend) {
	if os.Getenv("GOD3_GFX_BACKEND") != string(backend) {
		t.Skipf("select GOD3_GFX_BACKEND=%s", backend)
	}
	s, d := newParityStage(t, 48, 48, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	mesh := solid()
	n := len(mesh.Vertices) / mesh.Format.Floats()
	mesh.Skin = make([]gfx.Influence, n)
	var target gfx.MorphTarget
	for i := range n {
		mesh.Skin[i].Weights[0] = 1
		target.Vertices = append(target.Vertices, uint32(i))
		target.Position = append(target.Position, [3]float32{1, 0, 0})
	}
	mesh.Morphs = []gfx.MorphTarget{target}
	p := s.p
	palette, j := p.AddPalette(1)
	j[0] = mgl32.Ident4()
	p.Instances = []gfx.Instance{{Mesh: s.mesh(mesh), MotionID: 9, Transform: mgl32.Translate3D(-.5, -.5, -3), Color: mgl32.Vec4{1, 1, 1, 1}, Palette: palette}}
	prev := *p
	prev.Joints = []mgl32.Mat4{mgl32.Translate3D(.1, 0, 0)}
	prev.Instances = []gfx.Instance{p.Instances[0]}
	prev.Instances[0].Morphs = prev.AddMorphs([]float32{.1})
	frame := parityTrace(t, s, d, ReferenceSettings{Previous: &prev, Samples: 1, Bounces: 1})
	hit := frame.Pixels[24*48+24]
	expected := .2 * p.Views[0].Proj[0] * 24 / 2
	if hit.Object != 1 || mgl32.Abs(hit.Motion[0]-expected) > .01 || mgl32.Abs(hit.Motion[1]) > .01 {
		t.Fatal("motion", hit.Motion, "want", expected, "at", hit.Position)
	}
}

func TestOrthoGlassMotion(t *testing.T) {
	s := newIndirectStage(t, 48, 48, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	p := s.p
	proj := mgl32.Ident4()
	proj[0], proj[5], proj[10], proj[14] = .5, .5, 1/float32(9.9), 10/float32(9.9)
	p.Views[0].Proj = proj
	white := mgl32.Vec4{1, 1, 1, 1}
	pane := s.surface(gfx.MaterialParams{BaseColor: white, GlassIOR: 1.5, Thickness: .1, Roughness: .1})
	wall := s.surface(gfx.MaterialParams{BaseColor: white, Emissive: mgl32.Vec3{1, .2, .1}, Roughness: 1})
	mesh := s.mesh(solid())
	p.Instances = []gfx.Instance{
		{Mesh: mesh, Material: wall, Transform: mgl32.Translate3D(-.5, -.5, -6), Color: white, MotionID: 1},
		{Mesh: mesh, Material: pane, Transform: mgl32.Translate3D(-.5, -.5, -3), Color: white, MotionID: 2},
		{Mesh: mesh, Material: pane, Transform: mgl32.Translate3D(-.5, -.5, -4), Color: white, MotionID: 3},
	}
	prev := *p
	prev.Instances = append([]gfx.Instance(nil), p.Instances...)
	prev.Instances[1].Transform[12] += .25
	f, err := s.r.TraceReference(t.Context(), p, ReferenceSettings{Samples: 1, Previous: &prev, Bounces: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Glass) != len(f.Pixels) {
		t.Fatal("missing glass pass")
	}
	i := 24*48 + 24
	a, b := f.Pixels[i], f.Glass[i]
	t.Log("opaque", a.Object, a.Depth, a.Motion, "glass", b)
	if a.Object != 1 || b.Object != 2 || mgl32.Abs(a.Depth-5) > .001 || mgl32.Abs(a.PreviousDepth-5) > .001 || mgl32.Abs(b.Depth-2) > .001 || a.Motion.Len() > .001 || mgl32.Abs(b.Motion[0]-3) > .001 || b.Normal[2] < .99 {
		t.Fatal("incorrect projection or guides")
	}
	var back, front int
	for x := range 48 {
		if f.Pixels[24*48+x].Object != 0 {
			back++
		}
		if f.Glass[24*48+x].Object != 0 {
			front++
		}
	}
	if back != 12 || front != back {
		t.Fatal("orthographic width", back, front)
	}
	p.Environment.RayTracing = true
	p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 2}
	image := s.traced(gfx.TracedFull, 2)
	if image[i][0] < .1 || image[i][0] <= image[i][1] {
		t.Fatal("orthographic path", image[i])
	}
}
