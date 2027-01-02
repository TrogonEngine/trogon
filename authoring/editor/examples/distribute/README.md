# Distribute tool as a plugin

Run from the repository root. The example copies the fence scene, adds a `Distribute` plugin to the app, and uses it to space the three middle posts evenly between the first and the last. It then tests undo and redo, saves and reopens the copy, and prints each post's position before and after.

```sh
CGO_ENABLED=0 go run ./authoring/editor/examples/distribute -project ./authoring/editor/examples/distribute
CGO_ENABLED=0 go test ./authoring/editor/examples/distribute
```

The tool is a `core.Plugin` passed to `core.NewApp`. Its `Build` stores it as an app resource, so code that owns the app can fetch it with `app.Resource[*Distribute]()` and call `Apply`. `Build` also registers it as the command `example.distribute` with `extension.Commands(app).Register`. An editor lists the registered commands and runs one with its active document and selection.

Studio also ships the [five transform tools](tools) in this folder. Open **Transform tools (.tmod)** from the command palette to try them. The [authoring guide](../../../../docs/guides/studio-tools.md#write-a-tool) covers parameters and live previews.

## In Studio

```sh
CGO_ENABLED=0 go run ./authoring/editor/examples/distribute -project ./authoring/editor/examples/distribute -studio
```

This passes the plugin to `studio.Run`, which opens a scratch copy of the fence scene. The copy is deleted when the window closes. A **Distribute** button appears under Extensions at the bottom of the hierarchy.

1. Click Post A, then Ctrl+click Post B, Post C, Post D and Post E. The tool spaces entities in the order you pick them, and the first and last stay put.
2. Click **Distribute**. The three middle posts move onto the line from A to E.
3. Ctrl+Z puts all three back in one step.

With fewer than three posts selected, the status line at the bottom shows the tool's error. Commands are hidden during Play.

`Apply` sends every move in one `Document.Edit`, so a single undo restores all the posts. Positions are local to the parent, and `Apply` refuses entities that do not share one.
