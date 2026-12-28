package render

import (
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/null"
	"github.com/trogonengine/trogon/render/testscene"
)

type pathLimitDevice struct{ gfx.Device }

func (pathLimitDevice) Caps() gfx.Caps { return gfx.Caps{Backend: gfx.BackendVulkan} }

func TestPathSegmentLimits(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{AntiAliasing: AAOff})
	defer closeAll(t, r, d)
	old := r.dev
	defer func() { r.dev = old }()
	r.dev = pathLimitDevice{old}
	r.limits.MaxBufferSize = 256 << 20
	r.limits.MaxStorageBufferBindingSize = 256 << 20
	r.limits.MaxStorageBuffersPerShaderStage = 11
	r.limits.MaxBindingsPerBindGroup = 19
	r.limits.MaxComputeWorkgroupsPerDimension = 65535
	v := &gfx.View{Proj: gfx.PerspectiveReverseZ(1, 1, .1)}
	for _, c := range []struct {
		w, h uint32
		want bool
	}{{1920, 1088, true}, {2560, 1472, true}, {3840, 2176, true}, {4096, 2304, false}} {
		g := viewTargets{bw: c.w, bh: c.h}
		err := r.checkPath(&g, v)
		if (err == nil) != c.want {
			t.Fatalf("%dx%d: %v", g.bw, g.bh, err)
		}
	}
	r.limits.MaxStorageBuffersPerShaderStage = 8
	if r.checkPath(&viewTargets{bw: 2560, bh: 1472}, v) == nil {
		t.Fatal("accepted too many storage bindings")
	}
}

// Force four segments on a small view. A non-row-aligned boundary exercises
// the address calculations in all filters without requiring a 4K allocation.
func TestPathSegmentPixels(t *testing.T) {
	s := newIndirectStage(t, 128, 128, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, TargetBucket: 1})
	if !s.r.pathSegments() {
		t.Skip("needs eleven storage bindings")
	}
	pathRoom(s)
	s.p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 2}
	s.r.limits.MaxStorageBufferBindingSize = 540016
	s.traced(gfx.TracedFull, 4)
	if s.r.views[0].path.span != 540016 {
		t.Fatal("segments not active")
	}
	for _, neural := range []bool{false, true} {
		s.p.Environment.LightTracing.Neural = neural
		s.traced(gfx.TracedFull, 3)
		s.p.Frame++
		img, err := s.r.CaptureTracedLight(s.p, true)
		if err != nil {
			t.Fatal(err)
		}
		lit := 0
		for _, p := range img.Light {
			if p.Diffuse != ([3]float32{}) {
				lit++
			}
		}
		t.Log("neural", neural, "lit", lit)
		if lit < 128*128/3 {
			t.Fatal("empty traced image")
		}
	}
}

// This test deliberately allocates more than a GiB of render targets.
func TestPathFullResolution(t *testing.T) {
	if os.Getenv("TROGON_HIGH_RES") != "1" {
		t.Skip("set TROGON_HIGH_RES=1 on a large GPU")
	}
	s := newIndirectStage(t, 64, 64, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff})
	s.looksDown(3)
	material := matte(.5)
	material.Emissive = mgl32.Vec3{1, .25, .125}
	s.put(testscene.QuadMesh(), material, mgl32.Vec3{}, mgl32.Vec3{20, 1, 20})
	s.p.Instances[0].MotionID = 1
	s.p.Environment.RayTracing = true
	s.p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 1}
	s.r.limits.MaxStorageBufferBindingSize = min(256<<20, s.r.limits.MaxStorageBufferBindingSize)
	s.traced(gfx.TracedFull, 1)
	for _, size := range [][2]uint32{{1920, 1080}, {2560, 1440}, {3840, 2160}} {
		w, h := size[0], size[1]
		s.p.Views[0].Width, s.p.Views[0].Height = w, h
		s.p.Views[0].Proj = gfx.PerspectiveReverseZ(1, float32(w)/float32(h), .1)
		raw := make([]byte, int(w*h)*8)
		for range 2 {
			s.p.Frame++
			s.p.Instances[0].Transform[12] += .05
			s.finish()
			v := &s.r.views[0]
			if s.r.LightTracingActive(0) != gfx.TracedFull || v.w != w || v.h != h {
				t.Fatalf("mode %v at %dx%d, actual %dx%d", s.r.LightTracingActive(0), w, h, v.w, v.h)
			}
			if err := s.r.dev.ReadTextureRegion(v.hdr, w, h, raw); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < len(raw); i += 8 {
				red := halfValue(raw[i:])
				if !(red >= .95 && red < 10) {
					t.Fatalf("bad red %v at %d,%d", red, i/8%int(w), i/8/int(w))
				}
			}
			t.Logf("TracedFull %dx%d, bucket %dx%d, %d buffers, centre red %g", w, h, v.bw, v.bh, (pathBytes(v.bw, v.bh)+v.path.span-1)/v.path.span, halfValue(raw[8*((h/2)*w+w/2):]))
		}
	}
}

func TestPathObjectHistory(t *testing.T) {
	s := newIndirectStage(t, 64, 64, Config{NoBackgroundPrewarm: true, AntiAliasing: AATemporal})
	s.looksDown(4)
	s.put(testscene.QuadMesh(), matte(.8), mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
	in := &s.p.Instances[0]
	in.MotionID = 123
	s.p.Environment.RayTracing = true
	s.p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 1}
	s.traced(gfx.TracedFull, 8)
	history := func() float32 {
		s.p.Frame++
		img, err := s.r.CaptureTracedLight(s.p, true)
		if err != nil {
			t.Fatal(err)
		}
		v := img.Surface[32*64+32]
		t.Log("depth, history, motion", v.Z, v.Frames, s.r.frame.MotionActive)
		return v.Frames
	}
	base := history()
	in.Transform[13] += .5
	followed := history()
	in.MotionID++
	fresh := history()
	if base <= 1 || followed <= 1 || fresh != 1 {
		t.Fatal("expected history only for the same moving receiver")
	}
	plane := testscene.QuadMesh()
	plane.Skin = make([]gfx.Influence, len(plane.Vertices)/plane.Format.Floats())
	for i := range plane.Skin {
		plane.Skin[i].Weights[0] = 1
	}
	pal, joints := s.p.AddPalette(1)
	joints[0] = mgl32.Ident4()
	in.Mesh, in.Palette = s.mesh(plane), pal
	s.traced(gfx.TracedFull, 5)
	static := history()
	joints[0] = mgl32.Translate3D(.1, .45, 0)
	deformed := history()
	if static <= 1 || deformed <= 1 {
		t.Fatal("joint motion lost history")
	}

}
