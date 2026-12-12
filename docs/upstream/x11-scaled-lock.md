At 150% scale a stationary mouse continuously turns the camera as soon as I enable cursor lock. I reproduced this in a standalone app on Linux amd64, Go 1.27.1, CGO_ENABLED=0, gogpu v0.56.0, Vulkan on NVIDIA RTX 3070 Ti.

### Reproduction

With WAYLAND_DISPLAY unset, run the program below in an isolated Xvfb session. I used `xvfb-run -a -s '-noreset -screen 0 4096x2320x24'` around a script containing these commands. No mouse input is needed.

```sh
for dpi in 96 144; do
  echo "Xft.dpi: $dpi" | xrdb -merge
  ./repro
done
```

```go
package main

import (
	"fmt"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/gpucontext"
	"runtime"
)

func main() {
	runtime.LockOSThread()
	cfg := gogpu.DefaultConfig().WithContinuousRender(true)
	cfg.Width, cfg.Height = 800, 600
	a := gogpu.NewApp(cfg)
	count, frames := 0, 0
	a.EventSource().(gpucontext.PointerEventSource).OnPointer(func(e gpucontext.PointerEvent) {
		if e.Type == gpucontext.PointerMove && a.CursorMode() == gpucontext.CursorModeLocked {
			count++
			if count <= 3 {
				fmt.Printf("delta %.2f %.2f\n", e.DeltaX, e.DeltaY)
			}
		}
	})
	a.OnUpdate(func(float64) {
		frames++
		if frames == 2 {
			w, h := a.PhysicalSize()
			fmt.Println("scale", a.ScaleFactor(), "size", w, h)
			a.SetCursorMode(gpucontext.CursorModeLocked)
		}
		if frames == 32 {
			fmt.Println("moves", count)
			a.Quit()
		}
	})
	if err := a.Run(); err != nil {
		panic(err)
	}
}
```

### Result

I expected zero relative motion at both scales. Actual output excluding adapter logs follows.

```text
scale 1 size 800 600
moves 0
scale 1.5 size 1200 900
delta -200.00 -150.00
delta -200.00 -150.00
delta -200.00 -150.00
moves 30
```

In `internal/platform/x11/platform.go`, the lock centre and WarpPointer target use physical coordinates. The motion handler converts the event to logical coordinates before subtracting that centre. With this window, the warp to (600, 450) arrives as (400, 300), so the zero-delta test fails and triggers another warp. Comparing in physical coordinates before converting the displacement to logical units should avoid that loop.

Written with AI-assisted tools.
