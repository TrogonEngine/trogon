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

`go.mod` pins the engine and repeats its fork replacements, because Go ignores those of a dependency. `go.work`, when there is one, uses an engine checkout on this machine instead. Delete it to build with the pinned version.
