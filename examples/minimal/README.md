# Minimal project

Run the example from the module root.

```sh
CGO_ENABLED=0 go run ./examples/minimal -project ./examples/minimal
CGO_ENABLED=0 go test ./editor/project ./examples/minimal
CGO_ENABLED=0 go run ./cmd/scenefmt -check examples/minimal
```

The executable accepts an absolute project directory from any working
directory. It copies only `scenes/marker.scene` and its GUID sidecar to a
temporary directory. The example moves the marker, undoes and redoes the
command, runs one headless tick from the unsaved edit, then saves and
reopens the copy. The source files stay unchanged.

The application supplies the world plugin and owns its lifetime.
`project.Open` resolves the project root and opens a standalone scene.
`Scene.Play` clones its in-memory world for simulation. Destroy that
world when Play ends and close the document before app shutdown.
