package integration_test

import (
	"errors"
	"log/slog"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

var errInjected = errors.New("injected rebuild failure")

// failingDevice wraps a real device: while fail is set, creating a
// renderer on it fails (its first call does). Rebuild destroys the real
// device and makes a new one on the same adapter, and is counted.
type failingDevice struct {
	*wgpu.Device
	fail     atomic.Bool
	rebuilds atomic.Int32
}

func (d *failingDevice) CreateBindGroupLayout(desc *gfx.BindGroupLayoutDesc) (gfx.BindGroupLayoutID, error) {
	if d.fail.Load() {
		return 0, errInjected
	}
	return d.Device.CreateBindGroupLayout(desc)
}

func (d *failingDevice) Rebuild() error {
	d.rebuilds.Add(1)
	return d.Device.Rebuild()
}

// lossDevice provides a device and adds one offscreen view to every packet.
type lossDevice struct {
	core.BasePlugin
	dev gfx.Device
}

func (*lossDevice) ID() string                     { return "test.device" }
func (*lossDevice) Provides() []core.Capability    { return []core.Capability{gfx.CapDevice} }
func (p *lossDevice) Init(app *core.App) error     { app.SetResource[gfx.Device](p.dev); return nil }
func (p *lossDevice) Shutdown(app *core.App) error { app.RemoveResource[gfx.Device](); return nil }
func (p *lossDevice) Build(app *core.App) error {
	return app.AddSystem(core.PostUpdate, core.System{
		Name:      "test.view",
		WritesRes: core.Types(core.T[*gfx.Packets]()),
		Before:    []string{render.SystemPublish},
		Run: func(ctx *core.SystemCtx) {
			back := ctx.MustResource[*gfx.Packets]().Back()
			back.Views = append(back.Views, gfx.View{Width: 24, Height: 12, View: mgl32.Ident4(),
				Proj: gfx.PerspectiveReverseZ(1, 2, 0.1), Clear: gfx.Color{B: 1, A: 1}})
		},
	})
}

// TestForcedDeviceLoss is the M1 "forced device loss" gate on a real
// device (§6, decision 0020): the device is destroyed and a new one made
// on the same adapter, the renderer is rebuilt on it and draws the same
// pixels again; then, with renderer creation failing, after two failed
// rebuilds every view shows the error screen, read back here pixel by
// pixel. Set GOD3_GFX_BACKEND=vulkan to run it on the GPU.
func TestForcedDeviceLoss(t *testing.T) {
	backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
	if backend == "" {
		backend = gfx.BackendSoftware
	}
	d, err := wgpu.Open(wgpu.Config{Backend: backend})
	if errors.Is(err, gfx.ErrNoAdapter) {
		t.Skipf("no %s adapter: %v", backend, err)
	}
	if err != nil {
		t.Fatal(err)
	}
	dev := &failingDevice{Device: d}
	rp := render.NewPlugin(render.Config{Logger: slog.New(slog.DiscardHandler)})
	app := core.NewApp(&lossDevice{dev: dev}, rp)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	frame := func() {
		t.Helper()
		if err := app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
		if err := rp.Err(); err != nil && rp.Lost() == nil {
			t.Fatalf("frame failed: %v", err)
		}
	}
	px := make([]byte, 24*12*4)
	frame()
	if err := rp.Renderer().ReadView(0, px); err != nil {
		t.Fatal(err)
	}
	drawn := string(px)

	// The device is destroyed and rebuilt; the renderer with it.
	first := rp.Renderer()
	rp.DeviceLost()
	frame()
	if dev.rebuilds.Load() != 1 || rp.Renderer() == first || rp.Lost() != nil || rp.RebuildFailures() != 0 {
		t.Fatalf("no recovery: %d device rebuilds, new renderer %t, lost %v", dev.rebuilds.Load(), rp.Renderer() != first, rp.Lost())
	}
	clear(px)
	if err := rp.Renderer().ReadView(0, px); err != nil {
		t.Fatal(err)
	}
	if string(px) != drawn {
		t.Fatalf("after the rebuild the view reads %v, before %v", px[:4], []byte(drawn[:4]))
	}

	// Renderer creation fails: two failed rebuilds, then the error screen.
	dev.fail.Store(true)
	rp.DeviceLost()
	frame()
	frame()
	if !errors.Is(rp.Lost(), render.ErrRendererLost) {
		t.Fatalf("after two failed rebuilds Lost = %v", rp.Lost())
	}
	frame()
	if err := rp.ReadErrorScreen(0, px); err != nil {
		t.Fatal(err)
	}
	want := [4]byte{153, 0, 51, 255} // render.ErrorScreenColor
	for i := 0; i < len(px); i += 4 {
		if [4]byte(px[i:i+4]) != want {
			t.Fatalf("error screen pixel %d = %v, want %v", i/4, px[i:i+4], want)
		}
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("device Close: %v", err)
	}
	t.Logf("on %s (%s): device destroyed and rebuilt, renderer redrew the same pixels; after two failed rebuilds %d error-screen frames",
		d.Caps().Backend, d.Caps().Adapter, rp.ErrorFrames())
}
