# Tune a Go game during Studio Play

Run these commands from the `trogon` checkout next to `forks`. Use trusted projects and sources. Studio builds and runs Go code with your account's permissions. These options come from Studio's launch command or an embedding application's `studio.Config`.

Studio built with Trogon Go uses the wrapper in its compiler's `GOROOT/trogon/go` when available. This includes Play, export and function workers. Set `TROGON_GO` to choose a specific executable, or set it to `go` to use the command on PATH. In the shared checkout you can also run the same wrapper directly.

```sh
export TROGON_GO="$PWD/../forks/trogon-go/trogon/go"
```

Generated function workers omit the symbol table and DWARF data to reduce link time. Set `TROGON_WORKER_DEBUG=1` before starting Studio to keep debug information. Custom `-gcflags` or `-ldflags` in `GOFLAGS` also disable automatic stripping. The preview host and release builds keep their own build settings.

## Record a gameplay CPU profile

```sh
"$TROGON_GO" run ./authoring/editor/cmd/studio \
  -project authoring/editor/examples/minimal -preview examples/livego \
  -train-pgo "$HOME/trogon-profiles"
```

Choose Play and exercise a representative level for at least a few seconds. Stop Play normally. Each Go preview records a separate `play-*.pprof` file. The Game log shows the path. A full source rebuild starts a new recording. The recorder starts after the app starts and stops before shutdown. A forced process kill may leave an unfinished hidden file.

The profile covers CPU work in the game process, including gameplay and drawing. The Studio UI, GPU time and child workers are outside its scope. Leave `-preview-functions` off for training so the game executes the same functions that ship. A process can use only one Go CPU recorder at a time. Keep the recordings private. They can contain source paths and function names.

## Build with the recording

Select the profile from a representative run. The following example finds the most recently completed one.

```sh
profile=$(ls -t "$HOME"/trogon-profiles/play-*.pprof | head -n 1)
"$TROGON_GO" tool pprof -top "$profile"
"$TROGON_GO" run ./authoring/editor/cmd/studio \
  -project authoring/editor/examples/minimal -preview examples/livego \
  -game-pgo "$profile"
```

Studio passes the selected file to Go's `-pgo` option for Play and the Build dialog. You can also select an existing CPU pprof file. The build reports missing, empty or malformed profiles. Omitting the flag preserves Go's usual `default.pgo` discovery. Project exports omit `.pgo` and `.pprof` files. In an embedded editor, set `studio.Config.TrainPGO` and `studio.Config.GamePGO`. The independent build API uses `project.Build.PGO`.

Measure the same level before and after training. Re-record when the workload changes.

## Check the first preview frames

The starter reports two startup times when diagnostics or an attached
agent are active. In an external MCP session, call `play` with
`{"op":"profile"}`. When `startup.preview` is true, `first_present_ns`
measures time from game startup through the first offscreen readback.
`scene_present_ns` appears when a frame has all its requested draws.
Both times exclude transfer to Studio and display. A scene change before
that frame leaves the launch marked `interrupted`.

While the driver prepares ray tracing, `ray_tracing.pipeline_pending`
is true and traversal can still be `off`. Wait for `startup.status` to
reach `complete` before checking `ray_tracing.traversal` for `hardware`
or `compute`. Hardware queries require the game build tag
`trogon_rayquery`, project support and a capable device.

## Keep game state during a full rebuild

Start Play with `-preview examples/livego`, steer the ship and change a color in [main.go](../../../examples/livego/main.go). Saving that file replaces the game process. The ship keeps its position, velocity and flight clock. This works with or without `-preview-functions`.

The game opts in with `preview.RunWithState(app, draw, handoff, workers...)`. Ordinary `preview.Run` starts each build with fresh game state. The `handoff` argument is a `preview.StateTransfer` with three required fields.

- `Schema` is a name for the meaning and encoding of the bytes. Use 1 to 255 UTF-8 bytes without NUL. Change it when the contract changes.
- `Capture` returns up to 1 MiB of game-owned data. Read the running game without mutating it. Keep process resources such as pointers, threads, GPU handles and worker processes out of the data.
- `Restore` runs after the new app starts and before its first frame. Decode into temporary values, validate all fields, then assign them. The example uses JSON for the flight data.

If the schema changes, the new game must supply `Upgrade(from string, data []byte) ([]byte, error)` to convert the incoming bytes. Handle only source schemas you understand and return an error for the rest. Studio calls `Restore` with the converted bytes, subject to the same size limit. Matching schema names bypass `Upgrade`. To start fresh after an incompatible edit, stop Play and start it again.

The current game runs while Studio compiles and initializes its replacement. Studio requests a capture between frames, even when paused. It holds that frame until the candidate restores and returns its first picture. A capture error, incompatible schema, missing opt-in, rejected restore or failed first frame keeps the previous game active. Checkpoints travel over the process pipes only during a rebuild and expire with the session.

Studio waits up to three seconds for capture, then up to ten seconds for restore and the first frame together. Keep callbacks short. A blocked capture callback runs in the old game and must return before that game can resume. Only data your game explicitly transfers survives the swap. Core and plugin initialization still run for each new process.

## Reload one function

```sh
"$TROGON_GO" run ./authoring/editor/cmd/studio \
  -project authoring/editor/examples/minimal -preview examples/livego \
  -preview-functions examples/livego/rules
```

1. Choose Play. Steer with A and D. Hold Space to climb.
2. Open the worker inspector. Wait for `live.steer` and `live.lift` to reach generation 1.
3. Change `Speed` in [tuning/flight.go](../../../examples/livego/tuning/flight.go) from `.006` to `.012` and save. The [steering rule](../../../examples/livego/rules/flight.go) uses it through [controls.HorizontalSpeed](../../../examples/livego/controls/steering.go). Only the steering worker changes its PID and generation. The flight, vertical velocity and world clock continue.
4. In `rules/flight.go`, find `clamp` and replace the return expression with `min(high, max(low, value))`. Both rules use this helper, so both workers update.
5. Try returning a motion with `X = 2` from `Steer`. The worker panel reports the failed check and the previous rule keeps running. Restore the accepted source and save again. The diagnostic clears without restarting either worker.

The [game](../../../examples/livego/main.go) binds two ordinary functions, attaches their workers before app startup and passes them to `preview.RunWithState`. The game owns [the state](../../../examples/livego/state/motion.go). A candidate receives the current value on the next call to `Step`. The host checks the type and validates the result before applying it once. If the first call fails, the accepted implementation handles that same input. A worker that exceeds its 350 ms call limit is terminated. A later error in the active implementation returns the original value and an error to the caller.

### Integrate your own rules

- Bind top-level, non-generic `func(T) T` functions. A file can contain several rules and pure helper functions. Helpers may call other helpers. Keep them in the same file or in an imported package. Put shared state types in an imported package.
- Use ordinary or explicitly aliased imports. The worker generator excludes unused imports. Rule files reject dot and blank imports, globals, methods and package initializers. Keep side effects out of the functions and their dependencies. These are trusted native workers.
- Use exported state fields, fixed-width integers, booleans, floats, arrays and structs. Keep the binary value plus its 32-byte schema identifier within the 1 MiB worker payload limit. Keep handles and world objects in the game. A state layout change requires a full rebuild.
- Call `livego.Bind` for each function and `livego.Attach` once, then call each function's `Step` from a single simulation thread. Pass a validator for game-specific invariants. Use Studio's `-preview-functions` or `studio.Config.LiveFunctions` only for the dedicated directory. Normal builds call the function directly.
- Use an untrimmed preview build. The host locates each source file using Go runtime metadata. Keep the rule directory dedicated to live rules. Rebuild the whole preview after changing the set of rules or the state layout. A worker rejects a mismatched state schema even when its binary size stays the same.

### What gets rebuilt

Studio watches the main package tree and follows the game’s imports into other local packages. This includes packages outside the preview directory, other modules in the Go workspace, and local module replacements reached through several imports. Editing a package used by the game itself rebuilds the whole preview. Keep shared state in such a package.

For example, a game in `cmd/game` can import a sibling package in `gameplay`, which in turn imports a local module through `replace`. Saving a source file in either dependency starts a build. The previous game keeps running if compilation or startup fails. Correcting a file or restoring a missing package from the previous graph retries the build. After a successful replacement, Studio drops watches for packages the game no longer imports.

Outside the configured watch tree, Studio uses a single notification stream for the imported package directories, their module and workspace files, and directories needed by embed patterns. It polls individual directories if native events are unavailable. Test files, unrelated sibling packages and unrelated assets do not trigger a rebuild.

If a local import has never existed, Studio checks the module path, workspace members and local `replace` directives to find its expected directory. Creating the missing Go files retries the build automatically. A missing workspace member can recover as soon as its `go.mod` appears. Live workers also retry unresolved direct and transitive helpers while the last valid worker continues. During recovery Studio checks only candidate package directories and module files every 400 ms where needed. Go still validates the import graph. Fix an incorrect module declaration, missing `require` directive or unknown import path in the project.

On save, each worker follows its rule’s references through same-file helpers and imported packages. Changes to a local helper, including one imported through another helper, update only workers that depend on that package. The worker watches workspace modules and local Go module replacements. Go chooses source files for the current target, and test files are ignored. Import discovery runs during builds, with no per-frame Go commands. For changes to downloaded modules, explicitly rebuild the affected worker or preview.

Each worker compares its selected functions and helper sources with its last accepted generation. Editing another rule, even when that moves the selected function to a different line, leaves the accepted worker running. Syntax errors can block parsing the entire file until fixed. A failed candidate leaves the accepted generation in place.

For each changed rule, Studio compiles the selected functions with a generated Go entry point. Go reuses cached imported packages and links a new native executable for that worker. The game switches to it between calls, then reaps the previous process. Ordinary package builds and the Go linker remain unchanged. This scope avoids relinking the game or its other workers. Each active rule costs a process and a synchronous pipe exchange per call, so group work by simulation step and avoid per-entity calls.

### Reload embedded assets

Studio watches files selected by `//go:embed` in the game and its local packages. You can also put embedded assets in a helper package imported directly or indirectly by a live rule. Keep embed declarations in the helper because rule files only accept imports and functions.

For example, a helper can declare the following variable alongside an `import "embed"` declaration.

```go
//go:embed levels/*.txt
var levels embed.FS
```

Editing a level, adding a matching file or removing one rebuilds the workers that use the helper. If the game itself imports the helper, the change rebuilds the preview even when the helper lives outside the main package tree. Removing the last match reports a build error while the previous game or worker keeps running. Restoring a match retries automatically, even when an asset was missing on the first preview build.

Go chooses which files to embed. Studio uses both the resolved file list and the declared patterns to detect changes. For example, `//go:embed .data/settings.dat` watches that hidden file. Use `//go:embed all:levels` to include hidden entries when embedding a directory. Other hidden paths and editor backups stay ignored unless the Go patterns select them. Version control directories stay excluded.
