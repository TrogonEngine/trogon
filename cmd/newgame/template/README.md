# My game

Walk to every beacon with W, A, S and D.

```sh
go run .            # play
go test ./...       # replay a route without a window
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o mygame .   # one file to give away
```

- `game/` holds the rules. It never sees the window, so a test plays the same game.
- `scenes/level.scene` is the level. Edit it in Studio, from a checkout of the [editor](https://github.com/TrogonEngine/editor): `go run ./cmd/editor -project /path/to/this/project -scene scenes/level.scene`.
- `view.go` and `main.go` draw it.

`go.mod` records the SDK version and the module paths of its dependencies.
When present, `go.work` points to your local SDK checkout. Git ignores this
file. Run `go env GOWORK` to see which workspace is active.

On a fresh checkout without the workspace, run `GOWORK=off go mod tidy` to
resolve the published SDK and its checksums, then `GOWORK=off go test ./...`.
A local SDK may contain features the published version lacks. Review changes
to `go.mod` and `go.sum` before committing them.
