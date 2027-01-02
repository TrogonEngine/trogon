# Trogon UI styles

Draw controls on RGBA images with the Go standard library. The host handles input, layout and text.

Import `github.com/trogonengine/trogon/presentation/ui/style` and `github.com/trogonengine/trogon/presentation/ui/style/studio`. This example draws a focused primary button with the [Studio theme](studio/).

```go
theme := studio.Default()
look := theme.Button(true, style.Hovered|style.Focused).Scale(1.5)
err := style.Draw(dst, buttonBounds, parentClip, look, nil)
```

The [game theme](game/) is the default look of HUDs and menus: `game.Default().Style(game.Panel, false, 0)`.

A style is painted in layers, from the back: a blurred `Shadow` and a closer `Ambient` one, the `Fill` gradient, an `Inset` shadow for wells such as text fields and meters, and the `Border`. `Border.Low` fades the rim towards the bottom, as if lit from above. `Blur` is twice the standard deviation, as in CSS and Flutter. Gradients are dithered, so they do not band.

Use physical pixel rectangles and scale the style once. Clip shadows to the parent and text to the button. For textures or trusted CPU shaders, pass named [materials](paint.go) instead of `nil`.

From the SDK root, run `go test ./presentation/ui/style/...` and `go vet ./presentation/ui/style/...`.

[MIT license](LICENSE) · Andrey Kolkov and GoGPU Contributors
