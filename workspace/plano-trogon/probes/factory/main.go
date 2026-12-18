// Run only against the instrumented Platform copy. No factory in the SDK.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"

	"github.com/gogpu/gputypes"
	gpu "github.com/trogonengine/gpu"
	platform "github.com/trogonengine/platform"
	"github.com/trogonengine/platform/gpu/types"
)

var rejected = errors.New("deliberate device rejection")

type result struct {
	Path, Case, Adapter, Driver                             string
	Vendor, Device                                          uint32
	Caller, Creator, DrawThread, CloseThread, Calls, Frames int
}

func experiment(path, stage string) (result, error) {
	row := result{Path: path, Case: stage, Caller: syscall.Gettid()}
	f := func(a *gpu.Adapter, d *gpu.DeviceDescriptor) (*gpu.Device, error) {
		row.Calls++
		row.Creator = syscall.Gettid()
		info := a.Info()
		row.Adapter, row.Driver, row.Vendor, row.Device = info.Name, info.DriverInfo, info.VendorID, info.DeviceID
		if info.Backend != gputypes.BackendVulkan {
			return nil, fmt.Errorf("unexpected backend %v", info)
		}
		if stage == "before" {
			return nil, rejected
		}
		dev, err := a.RequestDevice(d)
		if err != nil {
			return nil, err
		}
		if stage == "after" {
			return dev, rejected
		}
		return dev, nil
	}
	draw := func(dc *platform.Context) {
		row.DrawThread = syscall.Gettid()
		row.Frames++
		dc.Clear(1, 0, 0, 1)
	}
	var err error
	if path == "headless" {
		var r *platform.Renderer
		r, err = platform.NewHeadlessWithFactory(types.GraphicsAPIVulkan, f)
		if r != nil {
			if err == nil {
				im, readErr := r.RenderToImage(32, 32, draw)
				if readErr != nil {
					err = readErr
				} else if col := im.RGBAAt(16, 16); col.R != 255 || col.G != 0 || col.B != 0 || col.A != 255 {
					err = fmt.Errorf("unexpected pixel %v", col)
				}
			}
			row.CloseThread = syscall.Gettid()
			r.Destroy()
			r.Destroy()
			r.ReleaseInstance()
			r.ReleaseInstance()
		}
	} else {
		cfg := platform.DefaultConfig().WithTitle("Factory exercise").WithContinuousRender(true).WithSize(160, 128).WithGraphicsAPI(types.GraphicsAPIVulkan).WithPowerPreference(gputypes.PowerPreferenceHighPerformance)
		cfg.DeviceFactory = f
		app := platform.NewApp(cfg)
		app.OnDraw(func(dc *platform.Context) {
			draw(dc)
			if row.Frames >= 3 {
				app.Quit()
			}
		})
		app.OnClose(func() { row.CloseThread = syscall.Gettid() })
		err = app.Run()
	}
	if row.Calls != 1 || row.Adapter == "" || row.Creator == 0 {
		return row, fmt.Errorf("unexpected calls, err=%v", err)
	}
	if stage == "before" || stage == "after" {
		if !errors.Is(err, rejected) || row.Frames != 0 {
			return row, fmt.Errorf("expected rejection before first draw, got %v", err)
		}
		return row, nil
	}
	if err != nil {
		return row, err
	}
	if row.Frames == 0 || row.DrawThread != row.Creator || row.CloseThread != row.Creator {
		return row, errors.New("device thread or draw mismatch")
	}
	return row, nil
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	stream := json.NewEncoder(os.Stdout)
	var first result
	for _, path := range []string{"headless", "window"} {
		for _, stage := range []string{"start", "before", "after", "recover"} {
			row, err := experiment(path, stage)
			if e := stream.Encode(row); e != nil {
				panic(e)
			}
			if err != nil {
				panic(err)
			}
			if first.Adapter == "" {
				first = row
			}
			if first.Adapter != row.Adapter || first.Device != row.Device || first.Driver != row.Driver || first.Vendor != row.Vendor {
				panic("adapter changed")
			}
		}
	}
}
