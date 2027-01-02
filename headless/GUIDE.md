# Run a capture

From the root of the SDK, render one frame to a temporary file.

```sh
go run ./cmd/headless -backend software -out /tmp/trogon-cubes.png
```

For a smoke test of the null backend, use the same command as the SDK checks.

```sh
go run -tags nullbackend ./cmd/headless -backend null -out /tmp/trogon-null.png
```

To host a game, populate `headless.Command.Scenes`, register any game flags with `AddFlags` and pass the arguments to `Command.Run`. See [the command tests](run_test.go) for flag validation. The [playtest guide](../playtest/GUIDE.md) explains how to replay input and verify the resulting state.
