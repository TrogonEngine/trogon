# Physical key labels after a layout switch

## Using the SDK fork

The [platform fork](https://github.com/TrogonEngine/platform/blob/dbfb984020a686531c3ea1c46bd0a6f0ba6073ea/display.go#L73-L84)
provides `App.KeyLabel`. Keep the physical key in the binding and query its
label on the event loop while a shortcut is visible. If the result is empty,
show the key's usual name. This pin has no `OnKeyboardLayoutChanged`
callback. Polling for a label keeps a visible prompt up to date without
waiting for the player to type.

The Linux test changes the X server's keyboard layout. Run it on a private
display from the SDK root with Xvfb and `setxkbmap` installed.

```sh
env -u WAYLAND_DISPLAY -u WAYLAND_SOCKET GOWORK=off CGO_ENABLED=0 GOGPU_TEST_KEY_LABELS=us \
  xvfb-run -a go test -mod=readonly -count=1 -v -run '^TestKeyLabels$' github.com/trogonengine/platform/internal/platform
```

Look for `--- PASS: TestKeyLabels`. The test passed with French, German
and US layouts on X11 on 2026-12-16.

On Wayland, check that `WAYLAND_DISPLAY` points to a private compositor
with a keyboard. Set
`GOGPU_TEST_KEY_LABELS` to the active layout (`us`, `fr` or `de`). The test
reads the compositor's keymap. It does not switch the layout.

```sh
GOWORK=off CGO_ENABLED=0 GOGPU_TEST_KEY_LABELS=us \
  go test -mod=readonly -count=1 -v -run '^TestKeyLabels$' github.com/trogonengine/platform/internal/platform
```

The US layout passed on a private KWin 6.8.4 Wayland display with the
[platform revision tested](https://github.com/TrogonEngine/platform/blob/fbe4ac4a96467fa5227275eeaa1cea4eb77a238f/internal/platform/keylabels_linux_test.go).
Headless Mutter 50.6 exposed no keyboard and returned empty labels.
Check `wayland-info` for a keyboard before interpreting empty labels.
The editor menu still needs a live layout-switch check.

## Upstream status

On 2026-12-12 the upstream requests already existed. [gogpu#556](https://github.com/gogpu/gogpu/pull/556) proposes `App.KeyLabel` and `App.OnKeyboardLayoutChanged` for Windows, X11 and Wayland. [gogpu#557](https://github.com/gogpu/gogpu/pull/557) extends them to macOS. Both were open. No duplicate issue filed. Reviewed the [contribution policy](https://github.com/gogpu/gogpu/blob/v0.56.0/CONTRIBUTING.md) and [MIT licence](https://github.com/gogpu/gogpu/blob/v0.56.0/LICENSE).

## Reproduction on upstream v0.56.0

Linux amd64, Go 1.27.1, CGO_ENABLED=0, gogpu v0.56.0, gpucontext v0.32.1. Run this program under X11. In a separate terminal on the same isolated X server, use `setxkbmap us`, then `setxkbmap fr`, then `setxkbmap de`, then `setxkbmap us`. After each switch focus the window and press the physical US W, Q and Z positions in order, without modifiers. Escape quits.

```go
package main

import (
	"fmt"

	"github.com/gogpu/gogpu"
	"github.com/gogpu/gpucontext"
)

func main() {
	app := gogpu.NewApp(gogpu.DefaultConfig())
	es := app.EventSource()
	es.OnKeyPress(func(k gpucontext.Key, _ gpucontext.Modifiers) {
		fmt.Println("key", k.String())
		if k == gpucontext.KeyEscape {
			app.Quit()
		}
	})
	es.OnTextInput(func(s string) { fmt.Printf("text %q\n", s) })
	app.OnDraw(func(c *gogpu.Context) { c.Clear(0, 0, 0, 1) })
	if err := app.Run(); err != nil {
		panic(err)
	}
}
```

Observed on Xvfb (Vulkan lavapipe, LLVM 22.1.8). XTest injected X keycodes 25, 24 and 52 in a single process. An independent XKB query checked each unmodified keysym after switching.

| Layout | Key.String() | OnTextInput | XKB |
|---|---|---|---|
| US | W Q Z | w q z | w q z |
| French | W Q Z | z a w | z a w |
| German | W Q Z | w q y | w q y |
| US again | W Q Z | w q z | w q z |

Physical bindings should stay stable. Text input already follows the layout. The missing operation is to show the right shortcut **before** the user presses its key, and refresh an idle menu when the layout changes. Upstream v0.56.0 has no public query or change notification for this. On that release use US position names as a fallback. Do not derive labels by observing typed text, which also includes composition and modifier effects.

## Integration check

Repeat the switches with the menu already visible, with no key injected after each switch. The label for W should read Z on French, Q should read A, and Z should read Y on German within one frame. Verify physical bindings and recorded actions stay identical. Check a nonprinting key and the no-layout fallback. Repeat on Wayland before closing M6.5.

Written with AI-assisted tools.
