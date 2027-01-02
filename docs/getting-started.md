# Make a game

From an empty machine to a program you can give away. Every command below was run on Linux amd64. Windows and macOS are [built but untested](guides/platforms.md).

## Set up

Install Git and [Go 1.27.1](https://go.dev/dl/). On Linux the window needs X11 or Wayland and a Vulkan driver. Without a graphics card, Mesa's lavapipe works, slowly. No C compiler is needed.

```sh
git clone https://github.com/TrogonEngine/trogon.git
export CGO_ENABLED=0
cd trogon
go run ./cmd/window    # optional, opens a test scene
```

## Create a project

```sh
go run ./cmd/newgame -module example.com/mygame ../mygame
cd ../mygame
git init
go test ./...          # play the route without a display
go run .               # open the game window
```

Walk to the three beacons with W, A, S and D. The project is a module of its own:

| Path | What it is |
| --- | --- |
| `game/` | The rules. They run 60 times a second whatever the frame rate, and never see the window. |
| `scenes/level.scene` | The level, as JSON. |
| `main.go`, `view.go` | The window, and what each entity looks like. |
| `go.mod` | The engine's version and those of its dependencies. |
| `go.work` | Uses the local SDK checkout. Git ignores it. Run `go env GOWORK` to check which workspace is active. |

Use `newgame -pinned` to omit the workspace. For a project without its
local SDK checkout, run `GOWORK=off go mod tidy` to resolve the published
version and its checksums. Then run `GOWORK=off go test ./...` and review
the manifest changes before committing. A local checkout can contain
features that have yet to ship.

## Edit the level

Run Studio from `mygame`. The `-C` flag changes directories for this command
only, so the test and build commands below still run in your game.

```sh
go -C ../trogon run ./authoring/editor/cmd/studio -project ../mygame -scene scenes/level.scene
```

Select an entity with Tab or a click, change its position in the inspector, press F5 to try it, then Ctrl+S. Studio previews the scene. To play with your own rules, close Studio and return to the game directory.

```sh
cd ../mygame
go run .
```

[Waterworks](https://github.com/TrogonEngine/waterworks/tree/main/cmd/editor) shows how to build an editor that runs your rules inside its preview.

### Recover

Studio writes each edit to a journal next to the scene. After a crash, start it with `-recover` to replay the edits that were not saved. If Git reports a conflict in a `.scene`, use the [scene merge driver](guides/scene-merge.md) rather than editing the markers.

## Run a scenario

```sh
go test ./...
```

`game/game_test.go` plays a route with no window, and compares the world's state hash at every tick of two runs. Add a route for each bug you fix. When `TestRouteRepeats` fails, the first tick it names is where the runs part. Common causes are map iteration order, the wall clock and `math/rand`; take random numbers from `core.NewRand`. For fault injection, seeds and shareable failures, see the [playtest lab](plans/playtest-lab.md).

## Package

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o mygame .
```

The result is one file: the level is embedded. For Windows, run `CGO_ENABLED=0 GOOS=windows go build -trimpath -ldflags="-s -w -H=windowsgui" -o mygame.exe .`. [Release a game](../packaging/README.md) builds archives and installers for both systems. Large assets belong in a `.pak` written by `cmd/assetbake`. Waterworks' [`cmd/release`](https://github.com/TrogonEngine/waterworks/tree/main/cmd/release) shows a reproducible Linux archive with a desktop entry and an icon.

## Try the mod manager

Build the executable first. From the generated project, run
`go run ./cmd/cubeplayer`, then `./mygame mods install examples/quickstep`.
Launch `./mygame -mod-menu`. Press F1 to toggle the menu, or hold Left
Shift while walking to sprint. Restart after changing mods. The
[starter game guide](../cmd/newgame/template/README.md#mods) covers
controls, scripting and recovery.

Use the local SDK, assets and mods modules together until these changes ship.
The generated workspace follows the local assets and mods checkouts when
they are part of the SDK workspace. With
`-pinned`, only published modules are available.

## Update the engine

Nothing is stable before 1.0. A release may change an API or a file format in place, and there are no converters for old files. Before you update:

1. Commit, and keep a copy of what `go test ./...` prints.
2. Read the [changelog](../CHANGELOG.md) from your version to the new one. Look for *Breaking changes* first.
3. Pull the engine checkout, or change the version in `go.mod` and run `go mod tidy`.
4. Run `go vet ./...` and `go test ./...`. If a state hash changed, the simulation changed: play the route before you accept it.

[sdkverify](guides/versions.md#verify-an-update-on-the-consumers) does the same for Waterworks and the Playtest example before an engine release.

## When something is wrong

| Symptom | Do |
| --- | --- |
| `go: updates to go.mod needed` or a missing sum | `go mod tidy` in the project |
| A type has no method the guide mentions | `go list -m all` shows the versions in use. A `go.work` in a parent directory may win: check `go env GOWORK`. |
| "the adapter is a software driver" | No graphics driver was found. Install the one for your card. |
| A system "conflicts" at start | Two systems write the same component. Order them with `After` or `Before`. |
| The window opens and closes | Run it from a terminal and read the last lines. |

## Go further

- Start from an empty program with [NewSimulation](../trogon.go) and its [test](../trogon_test.go), or pick single packages from the [folder map](../README.md#find-your-way).
- Write a plugin with `core.Plugin` and compile it into the game. The [platforms example](../examples/platforms) moves entities on the fixed tick and renders the result.
- Call a separate Go, Rust, C++ or other program with [process plugins](../content/plugin/README.md).
- Run the [demos](../examples/README.md) for terrain, crowds and two players.
