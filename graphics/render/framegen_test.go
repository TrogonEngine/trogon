//go:build trogon_framegen && !nullbackend

package render

import (
	"encoding/binary"
	"errors"
	"image"
	"math"
	"os"
	"testing"
	"unsafe"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/gpu/temporalsr"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestGenerationProjection(t *testing.T) {
	if unsafe.Sizeof(temporalsr.FrameGeneration{}) != 440 {
		t.Fatal("NGX layout")
	}
	v := fidelityView{view: mgl32.Ident4(), projection: mgl32.Perspective(1, 1.5, .1, 1000)}
	v.f.OutWidth, v.f.OutHeight = 600, 400
	v.f.Index, v.f.Reset = 1, 1
	g := v.generation()
	if g.ClipToPrev != mgl32.Ident4() || g.Aspect != 1.5 || g.Count != 1 || g.Step != 1 {
		t.Fatal("first frame")
	}
	v.view = mgl32.Translate3D(-.2, 0, 0)
	v.f.Index, v.f.Reset = 2, 0
	g = v.generation()
	a := mgl32.Mat4(g.ClipToPrev)
	if a == mgl32.Ident4() || !a.Mul4(g.PrevToClip).ApproxEqualThreshold(mgl32.Ident4(), .0001) {
		t.Fatal("previous clip projection")
	}
	v.f.Index, v.f.Reset = 3, 1
	if v.generation().ClipToPrev != mgl32.Ident4() {
		t.Fatal("cut")
	}
}

// The camera stands still in the world while its floating origin moves.
func TestGenerationOrigin(t *testing.T) {
	v := fidelityView{view: mgl32.Translate3D(-100, 0, 0), projection: mgl32.Perspective(1, 1.5, .1, 1000)}
	v.f.OutWidth, v.f.OutHeight = 600, 400
	v.f.Index, v.f.Reset = 1, 1
	v.generation()
	v.view, v.origin = mgl32.Ident4(), [3]float64{100, 0, 0}
	v.f.Index, v.f.Reset = 2, 0
	g := v.generation()
	p := mgl32.Mat4(v.projection).Mul4x1(mgl32.Vec4{1, 2, -10, 1})
	p = p.Mul(1 / p[3])
	q := mgl32.Mat4(g.ClipToPrev).Mul4x1(p)
	q = q.Mul(1 / q[3])
	if !q.ApproxEqualThreshold(p, .001) {
		t.Fatalf("a still point at %v was at %v", p, q)
	}
	v.f.Index = 3
	if m := mgl32.Mat4(v.generation().ClipToPrev); !m.ApproxEqualThreshold(mgl32.Ident4(), .001) {
		t.Fatal("the origin stands still again", m)
	}
}

// Capture the same GPU inputs on Vulkan, stopping immediately before the
// DX12-only copy to Intel. No synthetic frame or presentation is claimed.
type xeCapture struct{ xeGeneration }

func (x *xeCapture) encode(r *Renderer, ctx *gfx.PassContext, t *viewTargets, group gfx.BindGroupID, pipe gfx.PipelineID, style gfx.BindGroupID) error {
	if err := x.xeGeneration.encode(r, ctx, t, group, pipe, style); err != nil {
		return err
	}
	c := ctx.Cmds
	if c.Cmds[len(c.Cmds)-1].Op != gfx.OpNativeCompute || c.NativePasses[len(c.NativePasses)-1].Backend != gfx.BackendDX12 {
		panic("missing XeSS-FG handoff")
	}
	c.Cmds = c.Cmds[:len(c.Cmds)-1]
	c.NativePasses = c.NativePasses[:len(c.NativePasses)-1]
	return nil
}

// xeStage draws a window of n by n pixels with captured generation inputs.
func xeStage(t *testing.T, n int) (*stage, *xeCapture, gfx.TextureID) {
	t.Helper()
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan input capture")
	}
	s := newStage(t, n, n, Config{AntiAliasing: AATemporal, DisableRayTracing: true})
	r, capture := s.r, &xeCapture{}
	r.frameGeneration = capture
	const format = gfx.FormatRGBA8Unorm
	tex, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "window", Width: uint32(n), Height: uint32(n), Format: format, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Defer(tex.Resource()) })
	r.surf = hdrTestSurface{r.dev, tex, format}
	if err := r.PrewarmBuiltins(format); err != nil {
		t.Fatal(err)
	}
	s.p.Views[0].Target = gfx.TargetSurface
	return s, capture, tex
}

// A blended object must hand over its own motion and depth, as an opaque one.
func TestXeSSGlassInputs(t *testing.T) {
	const n = 96
	var motion, depth [2]float32
	for i, alpha := range []float32{1, .8} {
		s, capture, _ := xeStage(t, n)
		desc := gfx.MaterialDesc{Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 0, 0, alpha}}}
		if alpha < 1 {
			desc.Alpha = gfx.AlphaBlend
		}
		m, err := s.r.CreateMaterial(&desc)
		if err != nil {
			t.Fatal(err)
		}
		s.p.Instances = []gfx.Instance{{MotionID: 1, Mesh: s.mesh(shapes.CubeMesh()), Material: m, Color: mgl32.Vec4{1, 1, 1, 1}}}
		for k := range 4 {
			s.p.Instances[0].Transform = mgl32.Translate3D(-.4+.2*float32(k), 0, -4)
			s.p.Frame++
			s.finish()
		}
		data := make([]byte, n*n*4)
		at := data[(48*n+48)*4:]
		if err := s.r.dev.ReadTextureRegion(capture.images[2], n, n, data); err != nil {
			t.Fatal(err)
		}
		motion[i] = halfFloat(binary.LittleEndian.Uint16(at))
		if err := s.r.dev.ReadTextureRegion(capture.images[1], n, n, data); err != nil {
			t.Fatal(err)
		}
		depth[i] = math.Float32frombits(binary.LittleEndian.Uint32(at))
	}
	t.Log("motion", motion, "depth", depth)
	if motion[0] > -.01 || mgl32.Abs(motion[1]-motion[0]) > .002 || mgl32.Abs(depth[1]-depth[0]) > .002 {
		t.Fatalf("opaque and blended: motion %v, depth %v", motion, depth)
	}
}

// Frame generation needs temporal AA: leaving it must fail at once, not in
// every later frame.
func TestXeSSKeepsTemporal(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{AntiAliasing: AATemporal})
	defer closeAll(t, r, dev)
	if r.AntiAliasing() != AATemporal {
		t.Fatal("no temporal AA", r.AntiAliasing())
	}
	r.frameGeneration = &xeGeneration{}
	if err := r.SetAntiAliasing(AAOff); !errors.Is(err, gfx.ErrUnsupported) || r.AntiAliasing() != AATemporal {
		t.Fatalf("left temporal AA for %s: %v", r.AntiAliasing(), err)
	}
	if err := r.SetXeSSFrameGeneration(nil); err != nil {
		t.Fatal(err)
	}
	if err := r.SetAntiAliasing(AAOff); err != nil || r.AntiAliasing() != AAOff {
		t.Fatal("still held:", err)
	}
}

func TestXeSSFrameInputs(t *testing.T) {
	const n = 96
	s, capture, tex := xeStage(t, n)
	r, p := s.r, s.p
	hud := image.NewRGBA(image.Rect(0, 0, 28, 28))
	for i := 0; i < len(hud.Pix); i += 4 {
		hud.Pix[i+1] = 255
		hud.Pix[i+3] = 255
	}
	if err := r.SetSurfaceHUD(hud, 1); err != nil {
		t.Fatal(err)
	}
	p.Instances = []gfx.Instance{{MotionID: 1, Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{1, 0, 0, 1}), Transform: mgl32.Translate3D(-.15, 0, -4), Color: mgl32.Vec4{1, 1, 1, 1}}}
	s.finish()
	p.Frame++
	p.Instances[0].Transform[12] = .05
	s.finish()
	read := func(id gfx.TextureID) []byte {
		data := make([]byte, n*n*4)
		if err := r.dev.ReadTextureRegion(id, n, n, data); err != nil {
			t.Fatal(err)
		}
		return data[(48*n+48)*4:][:4]
	}
	out, plain := read(tex), read(capture.images[0])
	depth := math.Float32frombits(binary.LittleEndian.Uint32(read(capture.images[1])))
	velocity := binary.LittleEndian.Uint16(read(capture.images[2]))
	t.Logf("HUD %v, raw %v, depth %g, motion half %04x", out, plain, depth, velocity)
	if out[1] < 220 || plain[0] < 220 || plain[1] > 20 || !(depth > 0 && depth < 1) || velocity <= 0x8000 || velocity >= 0xbc00 {
		t.Fatal("incorrect generation inputs")
	}
	// It cannot tag the frames of another upscaler, so only one is taken.
	other := TemporalAdapter{Name: "other", Backend: r.Caps().Backend, Upscale: func(*gfx.CommandList, TemporalDispatch) error { return nil }}
	if err := r.SetTemporalAdapter(&other); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal("took a second provider:", err)
	}
	if err := errors.Join(r.SetXeSSFrameGeneration(nil), r.SetTemporalAdapter(&other), r.SetTemporalAdapter(nil)); err != nil {
		t.Fatal(err)
	}
}

type generationRecorder struct {
	last temporalsr.FrameGeneration
	fail error
}

func (g *generationRecorder) Close() error { return nil }

func (g *generationRecorder) Generate(frame *temporalsr.FrameGeneration) error {
	g.last = *frame
	if frame.Command == 0 {
		frame.State = 0
		return nil
	}
	frame.State = 53
	return g.fail
}

func TestGenerationDispatch(t *testing.T) {
	api := &generationRecorder{}
	g := dlssGenerator{api}
	v := &fidelityView{images: []gfx.TextureID{1, 2, 3, 4, 5}, view: mgl32.Ident4(), projection: mgl32.Perspective(1, 1.5, .1, 1000), hdr: true}
	v.f.GPU, v.f.Device, v.f.Width, v.f.Height = 101, 102, 300, 200
	v.f.Index, v.f.Reset, v.f.OutWidth, v.f.OutHeight = 1, 1, 600, 400
	var list gfx.CommandList
	r := &Renderer{}
	g.record(r, v, &list)
	if len(list.NativePasses) != 1 {
		t.Fatal("missing dispatch")
	}
	job := list.NativePasses[0]
	if job.Backend != gfx.BackendVulkan || len(job.Storage) != 4 || [4]gfx.TextureID(job.Storage) != [4]gfx.TextureID{4, 2, 3, 5} {
		t.Fatal("SR, depth, motion and generated output order", job.Storage)
	}
	record := func() error { return job.Record(101, 102, 103, []uintptr{11, 12, 13, 14}) }
	if err := record(); err != nil {
		t.Fatal(err)
	}
	a := api.last
	if a.Command != 103 || a.GPU != 101 || a.Device != 102 || a.State != 0 || v.genState != 53 || a.HDR != 1 || a.Reset != 1 || a.RenderWidth != 300 || a.Width != 600 || a.Images != [5]uint64{11, 12, 13, 11, 14} {
		t.Fatal("native arguments", a)
	}
	api.fail = gfx.ErrUnsupported
	v.f.Index, v.f.Reset = 2, 0
	if record() != nil || !r.FrameGenerationUnavailable() || v.failed || api.last.State != 53 || api.last.Reset != 0 {
		t.Fatal("generation loss discarded SR or failed to mark the provider")
	}
	v.f.Index++
	if record() != nil || api.last.Index != 2 {
		t.Fatal("retried unavailable generator")
	}
	if g.release(v) != nil || v.genState != 0 || api.last.Command != 0 || api.last.State != 53 {
		t.Fatal("release after failure")
	}
}
