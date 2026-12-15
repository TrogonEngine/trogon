# Make a game

From an empty machine to a program you can give away. Every command below was run on Linux amd64. Windows and macOS are [built but untested](platforms.md).

## Set up

Install Git and [Go 1.27.1](https://go.dev/dl/). On Linux the window needs X11 or Wayland and a Vulkan driver. Without a graphics card, Mesa's lavapipe works, slowly. No C compiler is needed.

```sh
git clone https://github.com/TrogonEngine/trogon.git
git clone https://github.com/TrogonEngine/editor.git
export CGO_ENABLED=0
cd trogon && go run ./cmd/window    # a test scene in a window
```

## Create a project

```sh
go run ./cmd/newgame -module example.com/mygame ../mygame
cd ../mygame
git init
go run .
```

Walk to the three beacons with W, A, S and D. The project is a module of its own:

| Path | What it is |
| --- | --- |
| `game/` | The rules. They run 60 times a second whatever the frame rate, and never see the window. |
| `scenes/level.scene` | The level, as JSON. |
| `main.go`, `view.go` | The window, and what each entity looks like. |
| `go.mod` | The engine's version and its [fork replacements](modules.md#fork-dependencies). |
| `go.work` | Uses the engine checkout on this machine. Git ignores it. Delete it, or pass `-pinned` to `newgame`, to build with the released engine. |

## Edit the level

```sh
cd ../editor
go run ./cmd/editor -project ../mygame -scene scenes/level.scene
```

Select an entity with Tab or a click, change its position in the inspector, press F5 to try it, then Ctrl+S. `go run .` in the project plays the edited level. Studio's own Play knows nothing of your rules: [Waterworks](https://github.com/TrogonEngine/waterworks/tree/main/cmd/editor) shows how to build an editor that does.

### Recover

Studio writes each edit to a journal next to the scene. After a crash, start it with `-recover` to replay the edits that were not saved. If Git reports a conflict in a `.scene`, use the [scene merge driver](scene-merge.md) rather than editing the markers.

## Run a scenario

```sh
go test ./...
```

`game/game_test.go` plays a route with no window, and compares the world's state hash at every tick of two runs. Add a route for each bug you fix. When `TestRouteRepeats` fails, the first tick it names is where the runs part. Common causes are map iteration order, the wall clock and `math/rand`; take random numbers from `core.NewRand`. For fault injection, seeds and shareable failures, see the [playtest lab](playtest-lab.md).

## Package

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o mygame .
```

The result is one file: the level is embedded. For Windows, add `GOOS=windows` and `-ldflags="-s -w -H=windowsgui"`. Large assets belong in a `.pak` written by `cmd/assetbake`. Waterworks' [`cmd/release`](https://github.com/TrogonEngine/waterworks/tree/main/cmd/release) shows a reproducible Linux archive with a desktop entry and an icon.

## Update the engine

Nothing is stable before 1.0. A release may change an API or a file format in place, and there are no converters for old files. Before you update:

1. Commit, and keep a copy of what `go test ./...` prints.
2. Read the [changelog](../CHANGELOG.md) from your version to the new one. Look for *Breaking changes* first.
3. Pull the engine checkout, or change the version in `go.mod` and copy the new `replace` block from the engine's [go.mod](../go.mod).
4. Run `go vet ./...` and `go test ./...`. If a state hash changed, the simulation changed: play the route before you accept it.

[sdkverify](versions.md#verify-an-update-on-the-consumers) does the same for Waterworks and the Playtest example before an engine release.

## When something is wrong

| Symptom | Do |
| --- | --- |
| `go: updates to go.mod needed` or a missing sum | `go mod tidy` in the project |
| A type has no method the guide mentions | `go list -m all` shows the versions in use. A `go.work` in a parent directory may win: check `go env GOWORK`. |
| "the adapter is a software driver" | No graphics driver was found. Install the one for your card. |
| A system "conflicts" at start | Two systems write the same component. Order them with `After` or `Before`. |
| The window opens and closes | Run it from a terminal and read the last lines. |
