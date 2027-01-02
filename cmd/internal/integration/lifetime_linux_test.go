package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/window"
)

// Run each test in its own process. In particular, starting a headless
// device before the first window would mask a window-only loader regression.
func TestVulkanReopen(t *testing.T)       { reopen(t, false) }
func TestVulkanWindowReopen(t *testing.T) { reopen(t, true) }

func reopen(t *testing.T, windowed bool) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" || os.Getenv("TROGON_LIFETIME") != "1" {
		t.Skip("set GOD3_GFX_BACKEND=vulkan TROGON_LIFETIME=1")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("GOGPU_GRAPHICS_API", "vulkan")
	t.Setenv("GOGPU_POWER_PREFERENCE", "")
	var first gfx.Caps
	for i := 1; i <= 32; i++ {
		t.Logf("cycle %d", i)
		var caps gfx.Caps
		var stats window.Stats
		var err error
		if windowed {
			caps, stats, err = windowCycle(i)
		} else {
			caps, err = headlessCycle()
		}
		if err != nil {
			t.Fatalf("cycle %d: %v", i, err)
		}
		if i == 1 {
			first = caps
		}
		if caps.Backend != gfx.BackendVulkan || caps.Adapter == "" || caps.VendorID != first.VendorID || caps.DeviceID != first.DeviceID || caps.Adapter != first.Adapter || caps.Driver != first.Driver || caps.Features != first.Features || caps.Limits != first.Limits {
			t.Fatalf("cycle %d: unexpected caps %+v, first %+v", i, caps, first)
		}
		// Count retained Go objects separately from process RSS and driver caches.
		runtime.GC()
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		row := map[string]any{"heap_objects": mem.HeapObjects, "heap_bytes": mem.HeapAlloc, "goroutines": runtime.NumGoroutine(), "index": i, "pid": os.Getpid(), "caps": caps, "window": stats}
		raw, err := os.ReadFile("/proc/self/status")
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if key, value, ok := strings.Cut(line, ":"); ok && (key == "VmRSS" || key == "VmHWM" || key == "VmSize" || key == "Threads") {
				row[key] = strings.TrimSpace(value)
			}
		}
		fds, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Fatal(err)
		}
		row["fds"] = len(fds)
		data, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("released %s", data)
	}
}

func headlessCycle() (gfx.Caps, error) {
	d, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
	if err != nil {
		return gfx.Caps{}, err
	}
	caps := d.Caps()
	if d.Adopted() || d.FellBack() != nil || d.Stats().Live.Total() != 0 {
		return caps, errors.Join(errors.New("unexpected headless device state"), d.Close())
	}
	return caps, errors.Join(d.Close(), d.Close())
}

type presentProbe struct {
	core.BasePlugin
	win    *window.Plugin
	frames int
	err    error
	resize bool
}

func (*presentProbe) ID() string                  { return "test.present" }
func (*presentProbe) Requires() []core.Capability { return []core.Capability{gfx.CapDevice} }
func (p *presentProbe) Build(a *core.App) error {
	return a.AddSystem(core.Render, core.System{Name: "test.present", Run: func(*core.SystemCtx) {
		if p.err != nil {
			return
		}
		p.err = p.win.DrawFrame(func(frame window.FrameTarget) error {
			p.frames++
			if p.frames == 1 && p.resize {
				// The private X11 test host moves this exact window and confirms
				// its new root coordinates before we recreate the swapchain.
				if os.Getenv("TROGON_LIFETIME_MOVE") == "1" {
					fmt.Println("move-window")
					var reply string
					if _, err := fmt.Scanln(&reply); err != nil || reply != "moved" {
						return errors.New("no window move confirmation")
					}
				}
				p.win.RequestSize(240, 156)
			}
			if p.frames >= 3 && (!p.resize || (frame.Width == 240 && frame.Height == 156)) {
				a.RequestQuit()
			}
			return nil
		})
		if p.err != nil {
			a.RequestQuit()
		}
	}})
}

func windowCycle(i int) (gfx.Caps, window.Stats, error) {
	win := window.NewPlugin(window.Config{Title: "Trogon Vulkan lifetime", Width: 160, Height: 128, NoFallback: true, NoGamepads: true})
	dev := wgpu.NewPlugin(wgpu.Config{NoFallback: true})
	probe := &presentProbe{win: win, resize: i == 1 || i == 32}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	err := win.Drive(ctx, core.NewApp(win, dev, probe))
	s := win.Stats()
	if err = errors.Join(err, probe.err, win.FellBack()); err != nil {
		return gfx.Caps{}, s, err
	}
	d := dev.Device()
	if d == nil || !d.Adopted() || probe.frames < 3 || s.Presents == 0 || s.Scale <= 0 || probe.resize && (s.SurfaceW != 240 || s.SurfaceH != 156) {
		return gfx.Caps{}, s, fmt.Errorf("invalid adoption or presentation: %+v", s)
	}
	return d.Caps(), s, d.Close()
}

// Reject an adapter after the window has created its surface/device and
// before the app starts. A fresh owner must then be able to present.
func TestVulkanOpenRecovery(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" || os.Getenv("TROGON_LIFETIME") != "1" {
		t.Skip("set GOD3_GFX_BACKEND=vulkan TROGON_LIFETIME=1")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("GOGPU_GRAPHICS_API", "vulkan")
	t.Setenv("GOGPU_POWER_PREFERENCE", "")
	rules := []gfx.DriverRule{{Backend: gfx.BackendVulkan, Reason: "probe rejection"}}
	d, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true, Blocklist: rules})
	if d != nil || !errors.Is(err, gfx.ErrBlocked) {
		t.Fatalf("headless rejection: %v, %v", d, err)
	}
	want, err := headlessCycle()
	if err != nil {
		t.Fatal(err)
	}
	win := window.NewPlugin(window.Config{Width: 160, Height: 128, NoFallback: true, Blocklist: rules, NoGamepads: true})
	plugin := wgpu.NewPlugin(wgpu.Config{NoFallback: true})
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	err = win.Drive(ctx, core.NewApp(win, plugin, quitAfterInit{}))
	if !errors.Is(err, gfx.ErrBlocked) || plugin.Device() != nil || win.FellBack() != nil {
		t.Fatalf("window rejection: %v", err)
	}
	got, _, err := windowCycle(2)
	if err != nil || got.Adapter != want.Adapter || got.Backend != want.Backend || got.DeviceID != want.DeviceID || got.VendorID != want.VendorID || got.Driver != want.Driver || got.Limits != want.Limits || got.Features != want.Features {
		t.Fatalf("recovery: %v, %+v vs %+v", err, got, want)
	}
}
