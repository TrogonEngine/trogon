# Optional window device features

Reproduced on Linux on 2026-12-12 with Go 1.27.1, CGO disabled,
gogpu v0.56.0, wgpu v0.35.6, gputypes v0.9.2, KWin XWayland and the
NVIDIA RTX 3070 Ti (Vulkan 1.4.357). The adapter advertises BC support.
The logical device behind GPUContextProvider does not enable it.
The existing [gogpu PR 510](https://github.com/gogpu/gogpu/pull/510)
covers this request. No duplicate filed.

```go
package main

import (
	"fmt"
	"runtime"

	"github.com/gogpu/gogpu"
	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

func main() {
	runtime.LockOSThread()
	app := gogpu.NewApp(gogpu.DefaultConfig())
	app.OnUpdate(func(float64) {
		p := app.GPUContextProvider()
		a := wgpu.AdapterFromHandle(p.Adapter())
		d := wgpu.DeviceFromHandle(p.Device())
		fmt.Printf("%s BC adapter=%t device=%t\n", a.Info().Name,
			a.Features().Contains(gputypes.FeatureTextureCompressionBC),
			d.Features().Contains(gputypes.FeatureTextureCompressionBC))
		app.Quit()
	})
	if err := app.Run(); err != nil {
		panic(err)
	}
}
```

The isolated window printed `NVIDIA GeForce RTX 3070 Ti BC adapter=true device=false`.
A directly opened wgpu device requested BC on the same card and sampled
the compressed textures in TestGoldenMapBudget. The adopted window device
uses the RGBA8 decode path. Count its expanded footprint before opening
the mip entries. Recheck both devices after the upstream feature lands.
