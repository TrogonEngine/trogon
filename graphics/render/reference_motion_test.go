package render

import (
	"os"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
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
	s := r.previousSurfaces(prev, now, v, false)
	got, depth := s[0].vector(mgl32.Vec3{}, 0, .5, .25, 8, 8, 27, false)
	if depth != 1 || !got.ApproxEqualThreshold(mgl32.Vec2{2.5, -1.5}, 1e-4) {
		t.Fatal("previous projected hit", got)
	}
	v.Lens.Cut = true
	if r.previousSurfaces(prev, now, v, false) != nil {
		t.Fatal("motion across cut")
	}
}

// The previous surface comes from the clip and the tracks of its own frame.
// The packet's joints stay unwritten.
func TestReferencePlaybackMotion(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	p := posedShadowScene(t, r, 1)
	p.Instances[0].MotionID = 1
	p.Environment.RayTracing = true
	clear(p.Joints)
	samples := make([]mgl32.Mat4, 8)
	for i := range 4 {
		samples[2*i], samples[2*i+1] = mgl32.Ident4(), mgl32.Translate3D(0, float32(i), 0)
	}
	clip, err := NewPoseClip(2, samples)
	if err != nil {
		t.Fatal(err)
	}
	pose := func(tick uint64, tracks ...PoseTrack) {
		t.Helper()
		p.Tick = tick
		c := clip
		if len(tracks) == 0 {
			c = nil
		}
		if err := r.SetPosePlayback(c, tracks); err != nil {
			t.Fatal(err)
		}
		settle(t, r, p)
	}
	height := func(tick uint64) (float32, bool) {
		prev := *p
		prev.Tick = tick
		s := r.previousSurfaces(&prev, p.Instances, p.Views[0], false)
		if len(s[0].vertices) == 0 {
			return 0, false
		}
		return s[0].vertices[0][1], true
	}
	check := func(what string, tick uint64, want float32, known bool) {
		t.Helper()
		if y, ok := height(tick); ok != known || y != want {
			t.Errorf("%s: height %g, known %v, want %g, %v", what, y, ok, want, known)
		}
	}
	pose(1)
	base, _ := height(1)
	pose(2, PoseTrack{Frame: 1})
	check("held pose", 2, base+1, true)
	check("packet joints before the clip", 1, base, true)
	pose(3, PoseTrack{Frame: 3})
	check("pose of the last tick", 2, base+1, true)
	check("pose of this tick", 3, base+3, true)
	check("pose before a change that is forgotten", 1, 0, false)
	pose(4, PoseTrack{FramesPerTick: 1})
	pose(6, PoseTrack{FramesPerTick: 1})
	check("moving clip", 5, base+1, true)
	pose(7)
	check("clip before the packet joints", 6, base+2, true)
	check("packet joints after the clip", 7, base, true)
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

// Guides and rays belong to the stable camera, not to the raster passes'
// jittered one.
func TestReferenceStill(t *testing.T) {
	referenceCausticStage(t) // skips where there is no desktop GPU
	for _, ortho := range []bool{false, true} {
		s := newStage(t, 64, 64, Config{AntiAliasing: AATemporal, NoBackgroundPrewarm: true, HardwareRayQueries: true})
		if ortho {
			s.p.Views[0].Proj = orthoReverseZ(3, 3, .05, 50)
		}
		s.p.Instances = nil
		s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, 0, -4}, mgl32.Vec3{1, 1, 1})
		s.p.Instances[0].MotionID = 5
		var first *ReferenceFrame
		jittered := false
		for range 4 {
			prev := *s.p
			f := captureCaustics(t, s, ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, Previous: &prev})
			jittered = jittered || s.r.frame.TemporalJitter != mgl32.Vec4{}
			if first == nil {
				first = f
			}
			for i, p := range f.Pixels {
				q := first.Pixels[i]
				if p.Object != q.Object || p.Position.Sub(q.Position).Len() > 1e-4 || p.Motion.Len() > 1e-3 {
					t.Fatalf("ortho %t pixel %d: object %d at %v moves %v, first %d at %v", ortho, i, p.Object, p.Position, p.Motion, q.Object, q.Position)
				}
			}
		}
		if !jittered {
			t.Error("the camera had no jitter to leave out", ortho)
		}
	}
}

// The glass guides describe the nearest pane, the others the surface behind.
func TestReferenceGlass(t *testing.T) {
	s := newIndirectStage(t, 48, 48, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	p := s.p
	white := mgl32.Vec4{1, 1, 1, 1}
	pane := s.surface(gfx.MaterialParams{BaseColor: white, GlassIOR: 1.5, Thickness: .1, Roughness: .1})
	wall := s.surface(gfx.MaterialParams{BaseColor: white, Roughness: 1})
	mesh := s.mesh(solid())
	in := func(material gfx.MaterialID, z float32, id uint64) gfx.Instance {
		return gfx.Instance{Mesh: mesh, Material: material, Transform: mgl32.Translate3D(-.5, -.5, z), Color: white, MotionID: id}
	}
	const at = 24*48 + 24
	perspective := p.Views[0].Proj
	for _, ortho := range []bool{false, true} {
		p.Views[0].Proj = perspective
		if ortho {
			p.Views[0].Proj = orthoReverseZ(2, 2, .1, 10)
		}
		// A pane behind the wall does not show.
		p.Instances = []gfx.Instance{in(wall, -6, 1), in(pane, -3, 2), in(pane, -4, 3), in(pane, -8, 4)}
		prev := *p
		prev.Instances = slices.Clone(p.Instances)
		prev.Instances[1].Transform[12] += .25
		f := captureCaustics(t, s, ReferenceSettings{Samples: 1, Previous: &prev, Bounces: 2, DenoisePasses: 2})
		if len(f.Glass) != len(f.Pixels) {
			t.Fatal("no glass guides")
		}
		a, b := f.Pixels[at], f.Glass[at]
		// solid() is a cube of side 1 that starts at z.
		shift := .25 * p.Views[0].Proj[0] * 24
		if !ortho {
			shift /= 2
		}
		if a.Object != 1 || mgl32.Abs(a.Depth-5) > .001 || a.Motion.Len() > .001 {
			t.Error("ortho", ortho, "opaque", a.Object, a.Depth, a.Motion)
		}
		if b.Object != 2 || mgl32.Abs(b.Depth-2) > .001 || mgl32.Abs(b.Motion[0]-shift) > .01 || mgl32.Abs(b.Motion[1]) > .01 || b.Normal[2] < .99 {
			t.Error("ortho", ortho, "glass", b, "want motion", shift)
		}
		if f.Glass[0] != (ReferenceGlass{}) {
			t.Error("glass outside the pane", f.Glass[0])
		}
		p.Instances = []gfx.Instance{in(wall, -6, 1), in(pane, -8, 4)}
		if f := captureCaustics(t, s, ReferenceSettings{Samples: 1, Bounces: 1}); f.Glass[at].Object != 0 {
			t.Error("ortho", ortho, "glass behind the wall", f.Glass[at])
		}
		p.Instances = p.Instances[:1]
		// Confidence ends each record when no pane is present. Reading a
		// glass ID would overrun the final pixel of each strip.
		if f := captureCaustics(t, s, ReferenceSettings{Samples: 2, Bounces: 1, Confidence: true, DenoisePasses: 2}); f.Glass != nil {
			t.Error("glass guides without glass")
		}
	}
}

// A parallel view reports metres, and the first glass of a pixel has guides
// of its own.
func TestOrthoGlassMotion(t *testing.T) {
	const w, h = 48, 48
	s := newIndirectStage(t, w, h, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	p := s.p
	p.Views[0].Proj = orthoReverseZ(2, 2, .1, 10)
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
	prev.Instances = slices.Clone(p.Instances)
	prev.Instances[1].Transform[12] += .25
	prev.Instances[0].Transform[14] -= .5
	for _, c := range []ReferenceSettings{
		{Samples: 1, Bounces: 2},
		{Samples: 16, Bounces: 2, DenoisePasses: 1, Mattes: true, SeparatePasses: true},
		{Samples: 2, Bounces: 2, DenoisePasses: 2, Confidence: true, DeepSamples: 8},
	} {
		c.Previous = &prev
		f, err := s.r.TraceReference(t.Context(), p, c)
		if err != nil {
			t.Fatal(err)
		}
		if len(f.Glass) != len(f.Pixels) {
			t.Fatal("no guides of the glass")
		}
		i := h/2*w + w/2
		a, b := f.Pixels[i], f.Glass[i]
		t.Log("opaque", a.Object, a.Depth, a.PreviousDepth, a.Motion, "glass", b)
		near := func(a, b float32) bool { return mgl32.Abs(a-b) < .001 }
		if a.Object != 1 || !near(a.Depth, 5) || !near(a.PreviousDepth, 5.5) || a.Motion.Len() > .001 {
			t.Error("the surface behind the glass is misplaced")
		}
		if b.Object != 2 || !near(b.Depth, 2) || !near(b.Motion[0], 3) || !near(b.Motion[1], 0) || b.Normal[2] < .99 {
			t.Error("the glass is misplaced")
		}
		if f.Glass[0] != (ReferenceGlass{}) {
			t.Error("glass beside the pane")
		}
	}
	p.Instances = p.Instances[:1]
	f, err := s.r.TraceReference(t.Context(), p, ReferenceSettings{Samples: 1, Bounces: 1})
	if err != nil {
		t.Fatal(err)
	}
	if f.Glass != nil {
		t.Error("guides without glass")
	}
}
