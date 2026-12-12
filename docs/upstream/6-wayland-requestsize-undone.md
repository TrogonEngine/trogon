Wayland: App.RequestSize is reverted by the next configure event

**Filed:** [gogpu/gogpu#608](https://github.com/gogpu/gogpu/issues/608), 2026-12-09.

## Summary

On Wayland, `App.RequestSize` changes the size gogpu draws at, but the compositor never learns the new size. Its next `xdg_toplevel.configure` still carries the old size, gogpu applies it, and the window snaps back. KWin sends a configure when the window gains or loses focus and when it is minimized, so the resize usually lasts only until the next focus change.

## Environment

- gogpu v0.56.0
- KDE Plasma (KWin) on Wayland
- Vulkan, on an NVIDIA GPU and on lavapipe
- Not tested on other compositors

## Steps to reproduce

1. Open a 960x540 window.
2. Call `app.RequestSize(720, 400)`. The next frames are drawn at 720x400.
3. Minimize the window, or move focus to another window.

**Expected:** the window stays at 720x400.
**Actual:** gogpu receives a configure with 960x540, pushes `EventResize` 960x540 and draws at the old size again.

Events printed by a small probe (the same in 8 of 8 runs):

```
16:07:54.057 focus true
16:07:55.055 RequestSize 720x400        frames are now drawn at 720x400
16:07:58.555 focus false                the window is minimized
16:07:58.555 resize event 960x540       the old size is back
```

When the configure arrives before the first 720x400 frame, the resize never appears at all. A scripted check that resizes and then reads the size 1.5 s later failed intermittently this way.

## Cause

[`waylandPlatformWindow.RequestSize`](https://github.com/gogpu/gogpu/blob/v0.56.0/internal/platform/platform_linux.go#L719) does two things:

1. It stores the new size in `wp.width` and `wp.height`. The next frame reconfigures the swapchain at that size, which is why the resize seems to work.
2. It sends `xdg_toplevel.set_min_size` and `set_max_size` with the new size, then immediately sends both again with `(0, 0)`. Min and max size are double-buffered state that takes effect on the next `wl_surface.commit`. No commit happens between the two pairs, so the compositor only ever sees `(0, 0)`. With `WAYLAND_DEBUG=1` the four requests appear back to back, before the next commit.

The [configure handler](https://github.com/gogpu/gogpu/blob/v0.56.0/internal/platform/platform_linux.go#L1727) then adopts any non-zero configure size that differs from the stored one and pushes `EventResize`. A configure sent only to report a state change, and still carrying the old size, therefore reverts the resize.

## Possible fixes

- Commit the surface between setting the bounds to the new size and clearing them, or keep the bounds until a configure with the new size arrives, so the compositor learns the size.
- Or, for a floating window (not maximized, fullscreen or tiled), where xdg-shell treats the configure size as a hint: keep the requested size pending, and ignore a configure that repeats the size from before the request.

`RequestSize` was added in [#397](https://github.com/gogpu/gogpu/issues/397).

## Effect on god3

`cmd/window -ci` records its resize check as soon as a frame is drawn at the new size, and prints the size at the check without requiring it. This bug only fails the check if it strikes before the first resized frame.
