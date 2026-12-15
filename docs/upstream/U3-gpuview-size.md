# gpuview size, scale and origin (U3, local carry)

TrogonEngine/ui branch `feat/u3-gpuview-size` carries two commits on 588d65e. Neither exists in gogpu/ui `main`.

## Origin (e5229b9)

`recordBoundary` in `app/layer_tree.go` added a boundary's `bounds.Min` to its `ScreenOrigin`, which already includes it. Anything inside a boundary away from its parent's origin was drawn offset twice: a gpuview in a padded panel at (20,20) appeared at (50,50) instead of (30,30). `TestRecordBoundary_NestedBoundaryOrigin` and `TestRecordBoundary_OverlayChildOrigin` fail without the fix.

## Size and scale (5a9b1b2)

The texture follows the laid-out size times `ctx.Scale()` and is reallocated when either changes. `Size` becomes the preferred size. New: `OnResize(func(w, h int))` in physical pixels and `(*Widget).TextureSize()`. A zero-sized view holds no texture, and a failed allocation is retried. The texture contract (size, placement, BGRA8Unorm premultiplied format, ownership, when `OnRender` runs) is in `core/gpuview/doc.go`.

## Tests

Patch coverage is 42 of 42 lines, including scale 1.5 rounding and a scale 2 view in a padded boundary. Verified headless only.

## Editor use

Studio still cuts a transparent hole in its CPU overlay for the viewport. Rendering the scene into a gpuview needs the UI to share the renderer's device (U1).
