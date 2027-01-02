# Get started with Trogon UI

Use [Trogon Go](https://github.com/TrogonEngine/trogon-go/tree/trogon/trogon) for native builds. Run the examples below from the SDK root.

## Install

In an existing project, update the SDK once for the toolkit, styles and drivers. Use a local workspace while testing an unpublished checkout.

```sh
go get github.com/trogonengine/trogon@main
```

The [first application](docs/widgets.md) shows how to wire a window, widgets and theme together.

## Try it

The [gallery](../../examples/ui/gallery/) compares the Material 3, DevTools, Fluent and Cupertino themes. Start from the [hello example](../../examples/ui/hello/) or the [docking demo](../../examples/ui/ide/).

```sh
go run ./examples/ui/gallery
```

## Screen files

[Screen files](docs/SCREENS.md) describe a layout in text. Open one in the visual editor and save it to reload the preview.

```sh
go run ./cmd/uiscreen edit menu.screen
```

## Without a window

- [offscreen](offscreen/) renders widgets to an image. Select a theme explicitly.
- [style](style/) draws Studio and game controls onto RGBA images using only the standard library.

## Test

```sh
go test ./presentation/ui/...
```

[Architecture](docs/ARCHITECTURE.md) · [Render pipeline](docs/RENDER-PIPELINE.md) · [Custom widgets and themes](docs/EXTENSIONS.md)
