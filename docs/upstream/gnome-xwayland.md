I hit a startup failure when selecting X11 on GNOME Shell with Mutter 50.6. In the same isolated GNOME session, `xdpyinfo` connects to the public XWayland display, but a minimal gogpu program fails before its first update.

### Environment and steps

- Linux amd64, Go 1.27.1, CGO_ENABLED=0, github.com/gogpu/gogpu v0.56.0. NVIDIA RTX 3070 Ti, Vulkan.
- GNOME Shell running with `--headless --wayland --virtual-monitor 1920x1080` on an isolated D-Bus session.
- Use the session's public XWayland display and normal session X authority. In the test process leave DISPLAY and XAUTHORITY intact and unset WAYLAND_DISPLAY to select X11.
- Run `xdpyinfo` and the following program from that same environment.

```go
package main

import (
	"fmt"
	"runtime"

	"github.com/gogpu/gogpu"
)

func main() {
	runtime.LockOSThread()
	app := gogpu.NewApp(gogpu.DefaultConfig())
	app.OnUpdate(func(float64) { fmt.Println("update"); app.Quit() })
	fmt.Println(app.Run())
}
```

### Expected

The app connects and prints `update`. The standard client reports X11 protocol 11.0.

### Actual

```text
x11: failed to connect: x11: connection setup failed: Authorization required, but no authorization protocol specified
```

I reproduced this twice in the game and once with the standalone program. The game reaches its menu on native Wayland in GNOME, on both XWayland and native Wayland in virtual KWin, and on standalone Xvfb. This is a local XWayland session, whereas #204 addressed remote displays. I have not confirmed the underlying cause.

Written with AI-assisted tools.
