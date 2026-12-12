The README's Event-Driven Rendering example calls `StartAnimation` immediately after `NewApp`. This panics before any window opens. I hit this while switching an editor to on-demand drawing and reproduced it with just the public API.

Reproduced on Linux/amd64, Go 1.27.1, CGO_ENABLED=0, github.com/gogpu/gogpu v0.56.0. Run the following with `go run .` in a module using that version.

```go
package main

import "github.com/gogpu/gogpu"

func main() {
    app := gogpu.NewApp(gogpu.DefaultConfig())
    token := app.StartAnimation()
    token.Stop()
}
```

Expected the token to be usable as shown in the README. Instead I get a nil pointer dereference in `AnimationController.StartAnimation` (animation.go:18), called from `App.StartAnimation` (app.go:1545). The controller is initialized later inside Run. Calling StartAnimation from the first OnUpdate callback works around the crash.

Could the controller be initialized in NewApp and preserved across startup, or could the example and API docs specify the earliest safe callback? The example also says that a token alone renders continuously, though the loop now requires RequestRedraw for OnDraw in animation mode.

Written with AI-assisted tools.
