# Get started with Trogon Game UI


Lay out HUDs and menus and route input to them, without a window. Drawing, pointer input and keyboard navigation share one layout. The core package uses only the Go standard library.

[All modules](https://trogonengine.github.io/docs/modules/) · [Changelog](https://trogonengine.github.io/docs/changelogs/gameui/)

## Install

Use Go 1.27 or later. Run this command inside your Go module.

```sh
go get github.com/trogonengine/trogon@latest
```

## Try it

Run the pause menu example from the repository root.

```sh
go run ./examples/pause
```

The [pause menu](examples/pause/main.go) runs once with the keyboard and once with a gamepad. Both print `game.resume` and show that gameplay saw no input.

[HUD layout and menu input](GUIDE.md) · [Screen files](https://trogonengine.github.io/docs/ui/screens/)

## Test

```sh
go test ./...
```

[GPL v3](../LICENSE).
