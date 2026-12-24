# Trogon Studio

Edit 3D scenes, 2D maps, game screens and characters. Play mode runs a copy of your project so you can try changes safely.

Open the example project from this checkout with Go 1.27.1 and a [desktop graphics driver](https://trogonengine.github.io/docs/guide/#run).

```sh
CGO_ENABLED=0 go run ./cmd/editor -project examples/minimal
```

Without `-project`, Studio shows your recent projects and can make a new one.

Select the marker in **Hierarchy** and press an arrow key to move it. Press **Ctrl+Z** to undo the move.

[Write gameplay in Go](docs/gameplay.md#start-with-go). The [lift example](examples/golift/lift.go) defines a scene, its behavior and tests in a single Go file. Run `CGO_ENABLED=0 go run ./cmd/editor -code ./examples/golift` and save changes to see the graph update. Use `go run ./cmd/logic test -code ./examples/golift` to run the tests without a window. Only open trusted Go packages with `-code`.

In **Checks**, click the ruler to inspect a tick between assertions. You can also [trace the same Go code](docs/gameplay.md#trace-a-go-scene) from a terminal and print the active path as a Mermaid graph.

[Watch characters move](docs/character-studio.md) in the Character Studio. The [sample cast](examples/cast/README.md) has six people with walks, idles and spoken lines.

[Preview your first scene](https://trogonengine.github.io/docs/tutorials/studio/) · [Design a game screen](https://trogonengine.github.io/docs/editor/screens/) · [Open your project](docs/getting-started.md#open-your-project)
