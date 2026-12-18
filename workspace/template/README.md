# Trogon local integration

This directory is a self-contained Go workspace for development. It uses local engine, Studio and SDK sources from the [integration plan](../plano-trogon/PROGRESS.md). The original checkouts stay separate. The selected commits, cached module versions, content hashes and patch hashes are in [selection.json](selection.json). The standalone SDK pins its dependencies in [go.mod](trogon/go.mod). In this workspace, local modules take precedence.

The pinned [text module](text/README.md#fonts) is included locally. Joined family emoji use an installed outline font such as Noto Emoji. Set `TROGON_EMOJI_FONT` to its path to choose a face explicitly.

## Headless MCP for agents

From this directory, use Bash 5.1+ to launch the [agent server](trogon/docs/agent-lite.md). It waits for an MCP client on standard input and starts with an empty workspace.

```sh
bash trogon/tools/agent-lite.sh     # simulation and text, no graphics
bash trogon/tools/agent-lite.sh 1   # allow one requested software draw per second
```

Use one of the commands. A client can step the simulation and query the scene without drawing. Pass a rate from 1 to 5 for optional thumbnails up to 320×180. If the server returns `busy`, wait for `retry_after_ms` before requesting the next frame. Throttled captures and pixel picks skip scene extraction and preserve the session’s pixel quota. Cached images still count against the pixel quota.

Run `python3 -B ../plano-trogon/agent_check.py` from here to test both modes, including image dimensions and cleanup on exit.

## Run

From this directory, use the Go toolchain in [go.work](go.work).

```sh
export GOWORK="$PWD/go.work" CGO_ENABLED=0 GOFLAGS=-buildvcs=false
go run ./editor-src/examples/minimal -project ./editor-src/examples/minimal
go run ./check
go run ./check -matrix
```

The first example tests moving a marker, undo and redo, Play, saving and reopening. The matrix adds seven cross-builds. They establish compilation only. Separate [validation reports](../output/integration/B03) cover package tests and generated files.

Try [arranging the scene panels](editor-src/README.md#arrange-the-scene-panels) and the [3D selection tools](editor-src/README.md#transform-a-3d-selection) on a disposable copy. This keeps edits and journals outside the recorded inputs.

```sh
project=$(mktemp -d)
cp -R editor-src/examples/minimal/. "$project/"
go run ./editor-src/cmd/editor -project "$project"
```

Press **Ctrl+Shift+Enter** to [browse the object tree](editor-src/docs/accessibility.md#scene-and-canvas-objects). Tab steps through objects. Escape leaves the tree. On Linux, add `-atspi` to expose the hierarchy and focus changes to a screen reader.

Press **F** to frame the marker. Use **G** to move, **T** to rotate, **S** to scale and **L** to switch between world and local axes. Drag a handle and release to commit one undo step. **Esc** cancels. To try the polygon handles, close Studio and open the slope scene in the same copy.

```sh
go run ./editor-src/cmd/editor -project "$project" -scene scenes/slope.scene
```

Press **V**, select **Ramp** and drag a highlighted corner. **Esc** cancels. A red edge marks an invalid position. Release a valid shape, press **F5** to try it and stop Play before undoing. See the [2D workflow](editor-src/docs/2d.md) and [asset checks](trogon/docs/asset-checks.md).

To [tune movement](editor-src/docs/2d.md#tune-a-character), open **scenes/platform.scene**, press **V**, select **Player** and choose **Movement profile**. Raise **Take-off** to 10 m/s, then press **F5** to replay the same inputs with a higher jump.

To [compare routes](editor-src/docs/2d.md#compare-two-routes), open **scenes/push-crate.scene** in the same disposable project. Press **V**, select **Player**, click **Pin route**, shorten the wait by a tick and click **Compare**.

### Edit a skeleton

Launch a disposable copy of Beacon from this directory.

```sh
project=$(mktemp -d)
cp -R editor-src/character/testdata/. "$project/"
go run ./editor-src/cmd/editor -project "$project" -scene level.scene -character mesh.character
```

Press **C**, then **I** and **Enter** to apply a clip. Press **R** and choose [Edit skeleton](editor-src/docs/characters.md#edit-the-skeleton). Select **head**, change its parent to **Root** with **Keep world pose** on and try **F5**. Stop, undo the parent change and play again to compare.

### Inspect a character

In the Beacon example above, press **C** to enter the character view, then **O** to [inspect the mesh](editor-src/docs/character-preview.md#inspect-the-mesh). Choose **Profile** and **Back**. Select **Head**, click **Part** and use **+** to zoom in. **0** resets the view. Camera adjustments leave the character and undo history unchanged.

### Edit a motion clip

With Beacon open in Character, press **I**, **Down** and **Enter** to apply **Little hop**. Press **K**, then **R**, then **Page Down**. Change **Yaw** and press **B** to compare the [embedded rotation and additive body keys](editor-src/docs/clip-edit.md#edit-a-rotation-and-compare-layers). **Ctrl+S** saves the edited motion in the preset.

### Debug an animation graph

In Beacon, press **C**, **I**, **Down**, **Enter**, then **G**. Select **jump** and set **Body clip** to **greet / Little hop**. Press **Right** once to enter idle. Under **Live values**, increase speed twice and set jump with **+**. Step three more times. The [animation graph](editor-src/docs/animation-graph.md) shows which condition won and how far the fade has progressed. Choose **Capture**, **Apply**, then **Ctrl+S**. Reopen the graph to resume at the same pose.

### Repair a changed character

This example simulates an artist renaming a helmet and a speech target in a disposable export.

```sh
project=$(mktemp -d)
cp -R editor-src/character/testdata/. "$project/"
python3 - "$project/mesh/guide.gltf" <<'PYTHON'
from pathlib import Path
import sys
p = Path(sys.argv[1])
p.write_bytes(p.read_bytes().replace(b'"Helmet"', b'"Cap"').replace(b'"viseme.aa"', b'"mouth.a"'))
PYTHON
go run ./editor-src/cmd/editor -project "$project" -scene level.scene -character mesh.character
```

Press **C** then **J** to [review the export](editor-src/docs/characters.md#review-a-reimport). Select **Cap** for **Helmet** and **mouth.a** for **viseme.aa**. Choose **Simulate**, then advance the dialogue to 0.2 s. Cancel to keep the broken references or choose **Apply and save**. Reopen the same copy to check the repaired speech with **F5**.

### Review an asset move

Try [Asset links](editor-src/README.md#review-asset-links-and-move-files) on a disposable copy of a character project.

```sh
project=$(mktemp -d)
cp -R editor-src/character/testdata/. "$project/"
cp "$project/guide.character" "$project/friend.character"
go run ./editor-src/cmd/editor -project "$project" -scene level.scene
```

Click **Assets** in the 3D hierarchy and select `parts/hair_a.gltf`. Enter `parts/wavy.gltf` as the destination. **Review** lists the two characters that use the hair. **Cancel** leaves both alone. **Move** updates both references while preserving the selected node. The [offline command](editor-src/README.md#review-asset-links-and-move-files) prints the same review as JSON.

### Compare prefab properties

Try the [prefab example](editor-src/README.md#compare-prefab-properties) with three copies of a lamp.

```sh
project=$(mktemp -d)
cp -R editor-src/examples/prefabs/. "$project/"
go run ./editor-src/cmd/editor -project "$project" -scene lamps.scene
```

Select **Source**, open **Prefab properties**, and change a colour channel. Choose **Review** to see which copies inherit it. **Promote** and **Ctrl+S** write the new colour. **Custom** stays green. Reopen and press **Ctrl+Z** to restore the previous source while keeping your edit local.

### Live Go preview

From this directory, launch a temporary game and project with `python3 -B ../plano-trogon/live.py`. On Linux with util-linux add `--memory-mib 2048` for a hard 2 GiB virtual address space ceiling on each game process. Press **F5**, steer with **A/D** and hold **Space** to fly. Change the sky color in the temporary file printed by the launcher and save. Studio shows the build time and new PID in the same window. A failed build keeps the last working process running. **Esc** stops it. Closing the editor removes the example copies.

For a real game, use `go run ./editor-src/cmd/editor -project /path/to/project -preview /path/to/trusted/game` with a Go workspace containing that package. See [the preview entry point](editor-src/README.md#live-go-preview) and [independent plugin limits and restarts](trogon/plugin/README.md#isolate-a-go-plugin-and-set-a-memory-ceiling).

### Route a courier with live Go plugins

On Linux with procfs and util-linux, run this from the integrated directory.

```sh
python3 -B ../plano-trogon/expedition.py
```

Press **F5** and then **Space** to pause the courier. Edit the two temporary files printed by the launcher. Set `density = 0` in the forest worker, then set `marshCost = 1` in the scout. Watch the dotted route change from the bridge to a shortcut across the water. The inspector shows a new PID for the worker you saved. Click a passable tile to reroute, press **N** for another map or **R** to restart a stopped plugin. Closing Studio discards the temporary edits.

See [Pine Crossing](trogon/examples/expedition) for the worker budgets and [the SDK](trogon/plugin/README.md#validate-a-stateless-service) for validating a replacement before switching.

### Test isolation in Studio

From this directory on Linux with util-linux and procfs, launch the [companion demo](../plano-trogon/probes/live/plugins.go).

```sh
python3 -B ../plano-trogon/live.py --plugins --memory-mib 2048 \
  --teal-mib 64 --teal-vm-mib 1536 --amber-mib 32 --amber-vm-mib 1792
```

Press **F5**. The panel shows each companion’s last resident sample, peak, resident budget and hard virtual memory ceiling in MiB. Hold **Space** to fly, and use **A/D** to steer.

Studio’s **Live plugins** inspector lists the workers exposed by the current game. Select a row to see its PID, generation, build time and memory usage. Use the − and + controls to draft a resident budget in 32 MiB steps and a virtual ceiling in 128 MiB steps. **Apply** commits them together after a successful worker replacement. **Reset** discards the draft. **Rebuild plugin** requests a fresh build of the selected worker. Press **Ctrl+Enter** to focus the selected row, **Tab** to navigate, **Enter** to activate a control and **Esc** to return to the game.

To expose a worker in another game, [pass it to the preview](editor-src/README.md#manage-live-plugins-in-studio) as in `preview.Run(app, draw, crowd)`. The game supplies its state on each replacement. Existing calls without workers keep their normal inspector. The keyboard shortcuts below are specific to the companion demo and apply changes immediately.

The launcher prints a separate `main.go` path for [each companion](../plano-trogon/probes/live/worker/main.go). In Teal’s file change `b.ticks += 1` to `b.ticks += 3` and save. Teal should speed up from its current position. Its row shows the new generation and build time. The player and Amber continue in the same preview. A compile error or an invalid restored counter leaves the old worker playing. The panel shows a short error and the temporary `reload.jsonl` records details. See [the SDK integration guide](trogon/plugin/README.md#reload-one-go-worker-during-play) to add this to a game.

| Key | Result |
| --- | --- |
| **1** / **2** | Select Teal or Amber. A white outline marks the selected row. |
| **−** / **=** | Lower or raise the selected resident budget by 64 MiB. |
| **[** / **]** | Lower or raise its virtual ceiling by 128 MiB. |
| **C** | Teal panics in its own process. Amber and the player continue. |
| **M** | Amber touches 48 MiB, exceeding its 32 MiB resident budget. The host stops Amber. |
| **R** | Only stopped companions restart, each with its last accepted limits and fresh state. |
| **Esc** | Return to the scene. |

Each plugin gets two limits. The resident budget is sampled, so a burst can exceed it before the plugin stops. The hard virtual limit covers the Go runtime's address reservations as well as the game data. A very small virtual limit can prevent startup. Both companions are optional, so the player can keep flying.

| Setting | Teal | Amber | Defaults in MiB |
| --- | --- | --- | --- |
| Resident budget | `--teal-mib` | `--amber-mib` | 64 and 32 |
| Hard virtual ceiling | `--teal-vm-mib` | `--amber-vm-mib` | 2048 each |

Use positive whole MiB. Each resident budget must fit its virtual ceiling. If you set `--memory-mib` on the preview, both children inherit that maximum and can lower it independently. To try a live adjustment, press **M** to stop Amber, **R** to restart it and **2** then **=** to raise its resident budget to 96 MiB. Wait for the new value before pressing **M** again. Both birds should stay active. A limit change stages a new worker and transfers its flight counter. The limit takes effect only on success. The new limits last for this play session. Editing the printed `budgets.go` defaults or the game source rebuilds the whole preview with fresh state. Without `--plugins` the single-bird example is unchanged.

To check actual Linux limits and surviving process IDs inside Studio, run the [private display tests](../plano-trogon/probes/workspace/README.md#native-linux-checks). To test child IDs, sprite visibility, restart, rejection of an over-budget replacement, live state transfer and shutdown without a display, run `python3 -B ../plano-trogon/live_check.py "$(mktemp -d)/processes.json"`.

### Per-plugin memory budgets

On Linux, register one executable per isolated service. The Go plugin inside the child keeps its existing `core.Plugin` implementation and uses [ServeApp](trogon/plugin/README.md#isolate-a-go-plugin-and-set-a-memory-ceiling). Configure each host handle independently.

```go
crowd, err := plugin.New(plugin.Config{
    ID: "game.crowd", Path: absolutePath,
    Optional: true, // continue if this plugin fails during startup
    MaxResidentBytes: 128 << 20,
    MaxMemoryBytes:   2 << 30,
})
```

The first value enables sampling of resident memory and its peak. A burst can exceed 128 MiB before detection. The second is a hard limit on virtual address space, including the runtime's reservations. Both default to zero. After a resident budget failure, inspect `crowd.Memory()` and handle `plugin.ErrMemoryLimit` before restarting. The preview flag controls the game process separately.

Use `Optional: true` when your game can continue without this plugin. If it fails during startup, the app keeps running. A call returns `plugin.ErrClosed` together with the cause. Handle the error locally, fix the cause and call `crowd.Restart()` between frames. A restart uses the same limits and starts with fresh state. Required services still fail app startup. Plugins compiled directly into the same process share its limits.

The [three-service check](../plano-trogon/probes/plugin_budgets.go) sends the same 15 requests to Go, Rust and C++ workers in one host. They have independent resident budgets of 128, 96 and 64 MiB and address-space ceilings of 2048, 512 and 256 MiB respectively. Run from this directory with Go, Rust, C++17 and util-linux installed.

```sh
report=$(mktemp -d)
python3 -B ../plano-trogon/plugin_matrix.py "$report/plugins.json" --budgets
```

### Character replay and foot placement

From this directory, run the stance and simulation checks with a populated Go module cache. The second capture requires a Vulkan adapter. Both commands write to fresh directories and leave the workspace unchanged.

```sh
report=$(mktemp -d)
python3 -B ../plano-trogon/stride.py "$report/feet"
python3 -B ../plano-trogon/presets.py "$report/preset"
```

Append `--verify` to either command to recheck the saved run against this build without capturing again. Compare `preset/first.png` and `preset/restored.png` for the two actors. See `feet/result.json` for contact and pelvic motion by phase, and `feet/centres.txt` for the 100-person simulation comparison.

### Pedestrian queues

Run the [opposing pedestrian](navigation/README.md#opposing-pedestrians) and SDK road tests twice. Each run includes a hundred walkers on each map. The report compares crossing and arrival order, the tick of each first landmark visit and results from one and four generation workers.

```sh
report=$(mktemp -d)
python3 -B ../plano-trogon/traffic.py "$report/traffic"
python3 -B ../plano-trogon/traffic.py "$report/traffic" --verify
```

### Crowd frame time and memory

On a single NVIDIA adapter with Vulkan and `nvidia-smi`, collect three 250-frame runs for each view at default and full detail. The runner measures Go heap, Vulkan heap and total VRAM used on the adapter at the end of each run. It leaves the SDK benchmark source unchanged.

```sh
report=$(mktemp -d)
python3 -B ../plano-trogon/crowd_memory.py "$report/graphics"
python3 -B ../plano-trogon/crowd_memory.py "$report/graphics" --verify
```

For a visual comparison, run the camera pullback with FFmpeg and ffprobe on the same system.

```sh
python3 -B ../plano-trogon/distance.py "$report/distance"
python3 -B ../plano-trogon/distance.py "$report/distance" --verify
```

Compare `default.mp4` and `all-joints.mp4` at the same frame. Both videos use the same simulation and camera path. The second keeps the small joints independent. Both retain the renderer’s mesh selection and pose cadence. Frame numbers start at zero. The JSONL files record the camera distance from the speaker’s feet, view depth, joint count, triangle selection, pose updates, shadow bounds and memory use. Readback and recording add overhead, so measure frame cost with the separate benchmark above.

### Speech playback

Capture the virtual sound card, pose samples and per-marker timing in the crowd scene. No physical audio output is needed.

```sh
report=$(mktemp -d)
python3 -B ../plano-trogon/voice.py "$report/voice"
python3 -B ../plano-trogon/voice.py "$report/voice" --verify
```

Listen to `regular.wav`, `uneven.wav` and `paused.wav`. Positive lag in `result.json` means the face reached the authored cue after the voice. The measurements exclude physical playback latency and do not determine how well a listener understands the words.

### Streaming terrain and editing a seed

The [terrain guide](worlds/docs/streaming.md) describes independent player, camera and mission requests, load priorities, and memory accounting. Run `go run ./trogon/cmd/window -tour -ci -seed 42` to walk to every landmark and print the final state hash.

In a copy of the minimal Studio project, add Terrain at the bottom left. Click **+** beside Seed in the inspector and use **Ctrl+Z** to restore the original terrain. On Linux with Vulkan, Xvfb, XTest and ImageMagick, run `python3 -B ../plano-trogon/transform_window.py --terrain "$(mktemp -d)/terrain"` to compare the three saved scenes and viewport images.

**Ctrl+Z** also cancels an inspector edit while the terrain is still uploading. Change **View distance** by one patch with **+** or **−**. Press **Ctrl+S** to save, then **F5** to test a copy. The [Studio exercise](../output/integration/B08/play/comparison.json) includes a locked marker and a reopen. The [diagonal video](../output/integration/B07/diagonal.mp4) shows the terrain at alternating distances. To compare loaded patches and collision on every tick, run the [tour check](../plano-trogon/tours.py) with the recorded Go toolchain and dependencies.

```sh
python3 -B ../plano-trogon/tours.py --headless "$(mktemp -d)/tour"
# Linux with Vulkan and Xvfb
python3 -B ../plano-trogon/tours.py "$(mktemp -d)/tour"
python3 -B ../plano-trogon/transform_window.py --regeneration "$(mktemp -d)/studio"
```

Save landmark moves, prop moves, deletions and additions in an [edit layer](worlds/docs/edits.md). Pass it to `terrain.Config.Edits` so roads, scenery, collision and navigation see the same changes. Keep unresolved edits for retry. Enable `StreamProps` only for scenery that can be recreated from this layer when the player returns.

From this directory, try the edited world or run the [100-seed character test](../plano-trogon/roads.py) without a window. The test uses a temporary Go overlay and records character dimensions, visited landmarks, ticks and hashes. The slope control must reject a 47 cm rise at a 10 cm limit.

~~~sh
go run ./trogon/cmd/window -tour -ci -seed 42 -tour-edits ./trogon/cmd/internal/tour/testdata/grove.json
python3 -B ../plano-trogon/roads.py "$(mktemp -d)/routes"
~~~

### Walking above and below a bridge

The [crossing guide](worlds/docs/crossings.md) shows how terrain owns the floor, cave roof and bridge. The [level planner](navigation/README.md#overlapping-surfaces) compares two descents and the tour follows the chosen bank. Try it in a Vulkan window or replay it headlessly from a checkpoint under the roof.

~~~sh
go run ./trogon/cmd/window -tour -tour-crossing -ci -seed 42
go test -count=1 -v -run '^TestCrossingTour$' ./trogon/cmd/internal/tour
go test -count=1 -v -run '^TestLevel' ./navigation
~~~

### Crossing a streamed doorway

Configure [life.Config.Passage](worlds/life/README.md#streamed-doorways) for worlds that unload their interiors or exterior. The game keeps the player in place until the destination has a floor, collision and a path. The [journal test](worlds/life/passage_test.go) unloads the exterior completely and restores on each side.

~~~sh
go test -count=1 -v -run 'Passage|GroundLoaded' ./worlds/life ./worlds/terrain
~~~

### Thin-wall comparison

Run `python3 -B ../plano-trogon/walls.py "$(mktemp -d)/results"` from this directory with Go 1.27.1 and Studio's cached physics dependencies. This compares the pinned module against the workspace using identical impact lanes, then reverses spawn order. Check `comparison.json` for each shape's first failing sampled speed, missing contacts, wall crossings, event order and median frame time per body per tick. A null speed means no failure in the sampled set.

### Material replacement

From this directory use `go run ./editor-src/cmd/editor -project /path/to/project -reimport-material room/wall.material /path/to/revised.material`. The target must already be tracked under the project’s assets directory. See [replacement and cancellation](editor-src/README.md#replace-a-material).

## Reproduce

From the parent directory, with the recorded Go toolchains and module cache available, use a new output path for each build.

```sh
work=$(mktemp -d)
export GOCACHE="$work/cache" CGO_ENABLED=0 GOPROXY=off GOENV=off
python3 -B plano-trogon/integrate.py integrated --verify
python3 -B plano-trogon/integrate.py "$work/replay" --test
cmp integrated/selection.json "$work/replay/selection.json"
```

The verifier checks every module file and mode, the workspace files, patch digests and the inventory signature. It rejects edited trees. To export intentional changes, run `python3 -B plano-trogon/refresh.py "$work/review"`. It writes patches and a new selection to a separate directory, then checks their replay against the edited sources. Review the differences before updating either the plan patches or the recorded selection. Never use a working checkout as a staging destination.

### Vulkan checks on Linux

The workspace includes the GPU fork selected by Render and the Platform fork selected by the SDK. See the [resize and adapter checks](../plano-trogon/QUEUE.md) for synchronization validation, multisample resolves and the Intel, NVIDIA and lavapipe results. The [Vulkan guide](../plano-trogon/VULKAN.md) covers repeated window restarts, memory measurements, adapter parity and comparisons against four Waterworks images. It also explains the [device ownership rules](render/README.md#vulkan-device-lifetime-on-linux) and the offline GPU test fixtures.

## Waterworks

[Waterworks](consumers/waterworks) uses the same 17 local modules through [a separate workspace](consumers/go.work). From this directory, open a subshell so the main workspace setting does not override it.

```sh
(
  cd consumers/waterworks
  export GOWORK=auto CGO_ENABLED=0 GOFLAGS=-buildvcs=false
  go run ./cmd/playtest -scenario slice -compare testdata/lab/slice-without-fuse.json
  go test -tags dev -count=1 ./cmd/editor -run '^TestKeyboardRoomRoutes$'
)
```

The comparison runs the good route and the missing-fuse variant. Look for the first changed interaction at tick 529, the failed pump check at 729 and the control that restores the interaction. A reproduced gameplay failure is a successful comparison. See [the evidence and open review items](../plano-trogon/PROGRESS.md).

### Resume a campaign and try the objective example

From `consumers/waterworks` with `GOWORK=auto`, launch `go run ./cmd/game`. Turn on the power, quit and reopen. Select **Continue** to start at the entrance with power on. [Save files and recovery](consumers/waterworks/README.md#continue-a-campaign) explains how to find the two alternating records. Starting a new game leaves the previous record in place until you make progress.

Run `go run ./examples/keydoor` for a [second map](consumers/waterworks/examples/keydoor/main.go) that uses the fuse and pump rules. Stepping away cancels the hold. Restoring a partial turn of the key opens the door once.

```sh
(
  cd consumers/waterworks
  export GOWORK=auto CGO_ENABLED=0 GOFLAGS=-buildvcs=false
  go test -count=1 ./game/objective ./examples/keydoor
  go test -tags dev -count=1 -v ./game/session ./cmd/game -run '^Test(Continue.*|RejectInvalidProgress|Campaign.*|FuseObjectiveCheckpoint)$'
  # Optional on Linux with Xvfb, Vulkan and ImageMagick
  GOD3_TEST_CAMPAIGN=1 go test -tags dev -count=1 -v ./cmd/game -run '^TestCampaignWindow$'
)
```

### Reconstruct Waterworks

From the parent of this directory, after creating `$work/replay` above, verify the [consumer selection](consumers/selection.json) and reconstruct the consumer alongside that copy.

```sh
python3 -B plano-trogon/waterworks.py integrated --verify
python3 -B plano-trogon/waterworks.py "$work/replay"
cmp integrated/consumers/selection.json "$work/replay/consumers/selection.json"
python3 -B plano-trogon/verify_routes.py "$work/routes"
```

The last command builds two additional copies and compares the corpus and deliberate failures. To capture edits to a disposable consumer, use `python3 -B plano-trogon/waterworks.py "$work/replay" --export "$work/updated.patch"`. This includes new text files. The [cluster image](../plano-trogon/goldens/m3-clusters.png) travels beside the patch and its hash must match the consumer review record. Review the patch for scratch files before adopting it.

### Export a regression

Run these commands at the repository root. Each command builds its own disposable workspace from the recorded local inputs and cached dependencies.

```sh
dir=$(mktemp -d)
python3 -B plano-trogon/experiment.py --export "$dir"
python3 -B plano-trogon/experiment.py --replay "$dir/experiment.json"
```

To replay elsewhere, copy only `experiment.json` to the root of another matching source tree and run `python3 -B plano-trogon/experiment.py --replay experiment.json`. The report contains the first changed input, seed, source digests, limits, order, checkpoints and results for every step height. The replay command runs the fixed local tests and compares their output with the report. It never executes instructions supplied in the report. A changed selection, input or measured result returns a nonzero exit code.

### Rehearse a consumer update

From the repository root, run the offline check on the local SDK alpha.15 tag, the newer Waterworks revision ebb580a6265c and Lamps from Playtest alpha.2. The script uses a fresh output directory, the local Git objects and the populated Go module cache.

```sh
work=$(mktemp -d)
python3 -B plano-trogon/upgrade.py "$work/consumer-update"
```

Inspect `result.json` and each consumer's `dependencies.diff`, graphs and scenario outputs. [The Waterworks source patch](../plano-trogon/upgrade.patch) moves characters and headless checks to the shared joint pool. Apply it only with the new dependencies. The script reverses it in the disposable copy when restoring the original pins. It never switches branches or changes the source checkouts.

## Inspect a generated placement

Open the grove scene using the project copy from the Run section.

```sh
go run ./editor-src/cmd/editor -project "$project" -scene scenes/grove.scene
```

Select a generated forest marker and click **Trace cell**. The other markers from that cell turn blue. **Previous operation** walks the placement back through the expanded subgraph. Coordinates in the status line describe the generated position before hand edits. Press **R** to reload and rerun the selected branch. A failed rerun keeps the previous preview. **Ctrl+B** bakes the preview, and one undo reverses that bake.

## Build and check private SDK pins

From the repository root, use the pinned Go toolchain and a populated download cache. These commands use a local file proxy. No tags or packages are published. The generated prerelease versions are for local verification only.

```sh
work=$(mktemp -d)
python3 -B plano-trogon/modules.py "$work/local"
python3 -B plano-trogon/modules.py "$work/local" --verify
python3 -B plano-trogon/sdk_bundle.py "$work/local" "$work/host"
python3 -B plano-trogon/sdk_bundle.py "$work/local" "$work/debian" --container
```

The last command requires Docker with the pinned Debian image in [sdk_bundle.py](../plano-trogon/sdk_bundle.py) already cached. The test uses a disposable Git revision for tool provenance. Review the dependency diffs, `versions.json`, `graphs.json` and `source.json` in `$work/local`. The [packaging patch](../plano-trogon/packaging.patch) is applied only to staged SDK copies. The release workflow change still needs owner review.

Run the following separately. The validation and evidence commands return nonzero on failed checks. A failed validation still writes the report for inspection. The two new licence entries remain subject to human review.

```sh
python3 -B plano-trogon/validate.py packaged "$work/suites" --source "$work/local"
python3 -B plano-trogon/evidence.py "$work/suites" --packaged --source "$work/local" > "$work/summary.json"
python3 -B plano-trogon/sdk_check.py "$work/local" "$work/sdk"
python3 -B plano-trogon/sdk_check.py "$work/local" "$work/sdk" --verify
```

### Build assetbake outside the workspace

Use the absolute `$work` path from the private SDK commands above. The old SDK pin for Assets lacks the target field used by `assetbake pak`. This build uses the staged SDK's go.sum, a fresh module cache and local files only. Resolve the installed Go toolchain before switching caches.

```sh
(
  localdir=$(cd "$work/local" && pwd)
  cd "$localdir/modules/trogon" || exit 1
  export GOWORK=off CGO_ENABLED=0 GOFLAGS="-buildvcs=false -modcacherw"
  toolchain=$(go env GOROOT) || exit 1
  mirror=$(go env GOMODCACHE)/cache/download
  export PATH="$toolchain/bin:$PATH" GOTOOLCHAIN=local GONOPROXY=none
  export GOMODCACHE="$work/packer-cache" GOPROXY="file://$localdir/proxy,file://$mirror"
  go build -mod=readonly -o "$work/assetbake" ./cmd/assetbake &&
  go test -mod=readonly -count=1 -v -run '^Test(PakCachedWarning|BakePak)$' ./cmd/assetbake
)
```

Use `"$work/assetbake" pak -root /path/to/assets -out "$work/game.pak" -cache "$work/bake" -target desktop`. A profile name separates cached manifests. It does not set platform limits or compression automatically.
