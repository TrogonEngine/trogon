package geometrypages

import (
	"errors"
	"math"
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

const size = 64
const patchBytes = 4 * (4*gfx.MeshFullVertexFloats + 6)

func patch(x0, x1 float32) *gfx.MeshData {
	return &gfx.MeshData{Vertices: []float32{
		x0, -1, -3, 0, 0, 1, x1, -1, -3, 0, 0, 1, x1, 1, -3, 0, 0, 1, x0, 1, -3, 0, 0, 1,
	}, Indices: []uint32{0, 1, 2, 0, 2, 3}}
}

func fixture() Config {
	return Config{Slots: 5, PageBytes: patchBytes, PixelError: 1, Pages: []Page{
		{Parent: -1, Center: mgl32.Vec3{0, 0, -3}, Radius: 3, Error: 1},
		{Parent: 0, Center: mgl32.Vec3{-1, 0, -3}, Radius: 1.5, Error: .15},
		{Parent: 0, Center: mgl32.Vec3{1, 0, -3}, Radius: 1.5, Error: .15},
		{Parent: 1, Center: mgl32.Vec3{-1.5, 0, -3}, Radius: 1.2},
		{Parent: 1, Center: mgl32.Vec3{-.5, 0, -3}, Radius: 1.2},
		{Parent: 2, Center: mgl32.Vec3{.5, 0, -3}, Radius: 1.2},
		{Parent: 2, Center: mgl32.Vec3{1.5, 0, -3}, Radius: 1.2},
	}, Load: func(i int) (*gfx.MeshData, error) {
		bounds := [][2]float32{{-2, 2}, {-2, 0}, {0, 2}, {-2, -1}, {-1, 0}, {0, 1}, {1, 2}}
		return patch(bounds[i][0], bounds[i][1]), nil
	}}
}

func camera(x, z float32) *gfx.FramePacket {
	return &gfx.FramePacket{Views: []gfx.View{{Width: size, Height: size, View: mgl32.Translate3D(-x, 0, -z), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}}, Environment: gfx.Environment{NoBloom: true, NoAO: true, NoContactShadows: true}}
}

func device(t *testing.T, d gfx.Device) *render.Renderer {
	t.Helper()
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Error(err)
		}
	})
	r, err := render.New(d, render.Config{AntiAliasing: render.AAOff, ShadowSize: 256, ProbeSize: 16, DisableRayTracing: true, NoBackgroundPrewarm: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	})
	return r
}

func start(t *testing.T, r *render.Renderer, c Config) *Stream {
	t.Helper()
	s, err := New(r, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func TestStreamingAndEviction(t *testing.T) {
	s := start(t, device(t, null.New(null.Config{})), fixture())
	check := func(p *gfx.FramePacket, budget int, want ...int) Stats {
		t.Helper()
		st, err := s.Append(p, budget)
		if err != nil || st.Resident > 5 || st.Drawn != len(want) || st.UploadedBytes > budget {
			t.Fatal(st, err)
		}
		for j, i := range want {
			if s.nodes[i].mesh == 0 || p.Instances[j].Mesh != s.nodes[i].mesh {
				t.Fatal(st, want)
			}
		}
		return st
	}
	if st := check(camera(-3, 0), patchBytes+7, 0); st.UploadedBytes != patchBytes+4 || st.Pending != 3 {
		t.Fatal(st)
	}
	if st := check(camera(-3, 0), patchBytes-4, 1, 2); st.Pending != 2 {
		t.Fatal(st)
	}
	check(camera(-3, 0), patchBytes, 1, 2)
	check(camera(-3, 0), patchBytes, 3, 4, 2)
	if st := check(camera(3, 0), patchBytes, 1, 2); st.Evicted != 1 {
		t.Fatal(st)
	}
	if st := check(camera(3, 0), patchBytes, 1, 5, 6); st.Evicted != 1 {
		t.Fatal(st)
	}
	check(camera(0, 100), patchBytes, 0)
	check(camera(0, -12), patchBytes, 0)
	check(camera(3, 0), 0, 1, 5, 6)
	if st := check(camera(0, 0), 4*patchBytes, 3, 4, 2); st.Limited != 1 {
		t.Fatal(st)
	}
}

func TestFallbackAndRetry(t *testing.T) {
	c := fixture()
	load := c.Load
	fault := errors.New("page missing")
	c.Load = func(i int) (*gfx.MeshData, error) {
		if i == 2 {
			return nil, fault
		}
		return load(i)
	}
	s := start(t, device(t, null.New(null.Config{})), c)
	p := camera(-3, 0)
	st, err := s.Append(p, 2*patchBytes)
	if !errors.Is(err, fault) || st.Drawn != 1 || p.Instances[0].Mesh != s.nodes[0].mesh {
		t.Fatal(st, err)
	}
	s.cfg.Load = load
	// The page that failed comes last, after the detail beside it.
	if st, err = s.Append(camera(-3, 0), patchBytes+8); err != nil || st.Drawn != 1 || s.upload == nil || s.loading != 2 {
		t.Fatal(st, err)
	}
	if st, err = s.Append(camera(-3, 0), patchBytes); err != nil || st.Drawn != 3 || st.Pending != 0 {
		t.Fatal(st, err)
	}
	if st, err = s.Append(camera(3, 0), 2*patchBytes); err != nil || st.Pending != 0 || s.upload != nil || s.nodes[3].mesh != 0 {
		t.Fatal(st, err)
	}
	if _, err = s.Append(camera(-3, 0), 4); err != nil || s.upload == nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(camera(0, 0), 0); !errors.Is(err, gfx.ErrClosed) {
		t.Fatal(err)
	}
}

// A page that never loads leaves its own patch coarse and no other.
func TestFailedPagesHoldNothingBack(t *testing.T) {
	r := device(t, null.New(null.Config{}))
	h, err := Partition(grid(32), 4096, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, ahead := range []int{0, 4} {
		c := h.Config(len(h.Pages), .01)
		c.DecodeAhead = ahead
		load, bad := c.Load, map[int]bool{h.Roots: true, h.Roots + 3: true}
		fault := errors.New("damaged page")
		c.Load = func(i int) (*gfx.MeshData, error) {
			if bad[i] {
				return nil, fault
			}
			return load(i)
		}
		s := start(t, r, c)
		var st Stats
		failed := false
		for i := 0; i < 5000 && (i < 4 || st.Pending != len(bad)); i++ {
			p := camera(0, 2)
			st, err = s.AppendFullDetail(p, 1<<20)
			failed = failed || errors.Is(err, fault)
			if err := r.Render(p); err != nil {
				t.Fatal(err)
			}
			if ahead > 0 {
				time.Sleep(time.Millisecond) // the pages are read in the background
			}
		}
		if !failed || st.Pending != len(bad) || st.Resident != len(h.Pages)-len(bad) {
			t.Errorf("decode ahead %d: %d pages, %+v, last error %v", ahead, len(h.Pages), st, err)
		}
	}
}

func TestRejectInvalidPages(t *testing.T) {
	r := device(t, null.New(null.Config{}))
	for _, modify := range []func(*Config){
		func(c *Config) { c.Pages[1].Parent = 2 },
		func(c *Config) { c.Pages[0].Radius = -1 },
		func(c *Config) { c.PageBytes-- },
		func(c *Config) { c.Load = nil },
		func(c *Config) { c.PixelError = 0 },
	} {
		c := fixture()
		modify(&c)
		if s, err := New(r, c); err == nil {
			s.Close()
			t.Fatal("accepted invalid page")
		}
	}
}

func TestRenderedSiblingSwap(t *testing.T) {
	backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
	if backend == "" {
		backend = gfx.BackendSoftware
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: backend})
	if err != nil {
		t.Fatal(err)
	}
	r := device(t, dev)
	c := fixture()
	c.Slots = 3
	for j, col := range []mgl32.Vec4{{0, 0, 1, 1}, {1, 0, 0, 1}, {0, 1, 0, 1}} {
		c.Pages[j].Material, err = r.CreateMaterial(&gfx.MaterialDesc{Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: col}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err = r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	if err = r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	s := start(t, r, c)
	for step := range 2 {
		p := camera(0, 0)
		if _, err = s.Append(p, patchBytes); err != nil {
			t.Fatal(err)
		}
		if err = r.Render(p); err != nil {
			t.Fatal(err)
		}
		pix := make([]byte, size*size*4)
		if err = r.ReadView(0, pix); err != nil {
			t.Fatal(err)
		}
		for side, x := range []int{20, 44} {
			i := (size*32 + x) * 4
			channel := 2
			if step == 1 {
				channel = side
			}
			if pix[i+channel] < 180 || pix[i+(channel+1)%3] > 2 || pix[i+(channel+2)%3] > 2 {
				t.Fatalf("step %d at %d: %v", step, x, pix[i:i+4])
			}
		}
	}
}

func TestCombinedViewsAndPriorityChange(t *testing.T) {
	c := fixture()
	c.Slots = 7
	s := start(t, device(t, null.New(null.Config{})), c)
	both := func(x float32) *gfx.FramePacket {
		p := camera(x, 0)
		second := camera(-x, 0).Views[0]
		second.Width, second.Height = 32, 32
		p.Views = append(p.Views, second)
		return p
	}
	if st, err := s.Append(both(-3), 2*patchBytes+4); err != nil || st.Pending != 4 || s.loading != 3 {
		t.Fatal(st, err)
	}
	if st, err := s.Append(both(3), 4*patchBytes-4); err != nil || st.Pending != 0 || st.Drawn != 4 || st.Resident != 7 {
		t.Fatal(st, err)
	}
}

type heapDevice struct {
	*null.Device
	free uint64
}

func (d *heapDevice) Stats() gfx.DeviceStats {
	st := d.Device.Stats()
	st.HeapBudget = 1 << 32
	st.HeapUsage = st.HeapBudget - d.free
	return st
}

func TestGeometryHeadroom(t *testing.T) {
	d := &heapDevice{Device: null.New(null.Config{}), free: 1 << 30}
	r := device(t, d)
	c := fixture()
	c.Slots = 3
	s := start(t, r, c)
	d.free = patchBytes
	st, err := s.Append(camera(0, 0), 3*patchBytes)
	if err != nil || st.Denied != 2 || st.Resident != 1 || st.Drawn != 1 || st.UploadedBytes != 0 {
		t.Fatal("partial group under pressure", st, err)
	}
	d.free = 2 * patchBytes
	st, err = s.Append(camera(0, 0), 3*patchBytes)
	if err != nil || st.Denied != 0 || st.Drawn != 2 || st.Resident != 3 {
		t.Fatal("failed to recover", st, err)
	}
	d.free = 0
	st, err = s.Append(camera(0, 0), 3*patchBytes)
	if err != nil || st.Denied != 0 || st.Drawn != 2 || st.UploadedBytes != 0 {
		t.Fatal("charged twice", st, err)
	}
}

func TestIdleDetailReclamation(t *testing.T) {
	s := start(t, device(t, null.New(null.Config{})), fixture())
	if st, err := s.Append(camera(-3, 0), 4*patchBytes); err != nil || st.Resident != 5 {
		t.Fatal(st, err)
	}
	// The visible parent and its sibling are still required while the
	// opposite side waits for detail.
	for i := range 2 {
		p := camera(3, 0)
		if st, err := s.Append(p, 0); err != nil || st.Drawn != 2 {
			t.Fatal(st, err)
		}
		if n, err := s.TrimUnused(2); err != nil || n != i*2 || s.nodes[1].mesh != p.Instances[0].Mesh || s.nodes[2].mesh != p.Instances[1].Mesh {
			t.Fatalf("trim %d: %d, %v", i, n, err)
		}
	}
	if st, err := s.Append(camera(0, 100), 0); err != nil || st.Drawn != 1 {
		t.Fatal(st, err)
	}
	if n, err := s.TrimUnused(1); err != nil || n != 2 || len(s.live) != 1 || s.nodes[0].mesh == 0 {
		t.Fatal(n, err, s.live)
	}
	if st, err := s.Append(camera(-3, 0), 4*patchBytes); err != nil || st.Resident != 5 || st.Pending != 0 {
		t.Fatal(st, err)
	}
}

// A device may accept the hierarchy, then reject the frame's request
// when the viewport or the number of placements changes.
type rejectedFeedback struct {
	*null.Device
	attempts int
}

func (d *rejectedFeedback) Caps() gfx.Caps {
	c := d.Device.Caps()
	c.Backend = gfx.BackendMetal
	return c
}

func (d *rejectedFeedback) SubmitFeedback(*gfx.CommandList, gfx.BufferID, uint64) (gfx.SubmissionIndex, func([]byte) (bool, error), error) {
	d.attempts++
	return 0, nil, gfx.ErrUnsupported
}

func TestFeedbackFallback(t *testing.T) {
	d := &rejectedFeedback{Device: null.New(null.Config{})}
	r := device(t, d)
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	cfg := fixture()
	cfg.GPURequests, cfg.Slots = true, len(cfg.Pages)
	s := start(t, r, cfg)
	p := camera(0, 0)
	if st, err := s.Append(p, 0); err != nil || !st.FeedbackPending || st.Drawn != 1 {
		t.Fatal(st, err)
	}
	if err := r.Render(p); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		p = camera(0, 0)
		st, err := s.Append(p, 7*patchBytes)
		if err != nil || st.FeedbackPending || st.Pending != 0 || st.Drawn != 4 || d.attempts != 1 || s.feedback != nil {
			t.Fatal(st, err, d.attempts)
		}
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPlacementMotionRadii(t *testing.T) {
	cfg := fixture()
	cfg.MotionRadius = 10
	s := start(t, device(t, null.New(null.Config{})), cfg)
	instances := []gfx.Instance{{Transform: mgl32.Ident4()}, {Transform: mgl32.Translate3D(2000, 0, 0)}}
	for _, radii := range [][]float32{{}, {1}, {0, -1}, {float32(math.NaN()), 0}, {0, float32(math.Inf(1))}} {
		p := camera(0, 100)
		if _, err := s.AppendBoundedInstances(p, instances, radii, 0); err == nil || len(p.Instances) != 0 || s.frame != 0 {
			t.Fatal("accepted invalid radii or advanced the stream", radii, err)
		}
	}
	// An offscreen copy with a large pose must not inflate the visible one.
	radii := []float32{0, 10}
	st, err := s.AppendBoundedInstances(camera(0, 100), instances, radii, patchBytes)
	if err != nil || st.Drawn != 2 || st.Pending != 0 || st.UploadedBytes != 0 {
		t.Fatal("unexpected refinement for a distant rest pose", st, err)
	}
	radii[0], radii[1] = 10, 0
	st, err = s.AppendBoundedInstances(camera(0, 100), instances, radii, 0)
	if err != nil || st.Pending == 0 || st.Drawn != 2 {
		t.Fatal("missed the visible placement's motion", st, err)
	}
	st, err = s.AppendInstances(camera(0, 100), instances, 0)
	if err != nil || st.Pending == 0 || s.models[1].MotionRadius != cfg.MotionRadius {
		t.Fatal("configured radius did not resume", st, err)
	}
}

func TestAlternatingViewsFinishVisibleGroup(t *testing.T) {
	for _, budget := range []int{patchBytes / 2, patchBytes} {
		s := start(t, device(t, null.New(null.Config{})), fixture())
		if st, err := s.Append(camera(0, 0), 2*patchBytes); err != nil || st.Drawn != 2 {
			t.Fatal(st, err)
		}
		frames := 2 * patchBytes / budget
		for i := range frames {
			x := float32(-3 + 6*(i%2))
			p := camera(x, 0)
			second := camera(-x, 0).Views[0]
			second.Width, second.Height = 32, 32
			p.Views = append(p.Views, second)
			st, err := s.Append(p, budget)
			want := 2
			if i == frames-1 {
				want = 3
			}
			if err != nil || st.Drawn != want || st.UploadedBytes != budget || st.Resident > 5 || st.Evicted != 0 {
				t.Fatalf("budget %d, frame %d: %+v %v", budget, i, st, err)
			}
		}
		// A completed group yields the slots when priorities change.
		if st, err := s.Append(camera(3, 0), 2*patchBytes); err != nil || st.Drawn != 3 || st.Evicted != 2 {
			t.Fatal(st, err)
		}
	}
}
