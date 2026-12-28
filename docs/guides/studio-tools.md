# Studio authoring and export guide

Open a project and press **Ctrl+Shift+P** to find a command by name. The list follows the current view. Stop Play before editing. For a first test, open a 3D scene and choose **Sculpt mesh terrain**.

## Build from source

Use Go 1.27.1 from the engine checkout. The optional helper has its own Go module so using the engine in a game does not pull in the editor's Lua and media libraries.

```sh
mkdir -p ../bin
(cd tools/author && GOWORK=off go build -o ../../../bin/trogon-author .)
GOWORK=off CGO_ENABLED=0 go build -o ../bin/trogon-studio ./editor/cmd/studio
PATH="$PWD/../bin:$PATH" ../bin/trogon-studio
```

## Navigation mesh

1. In a 3D scene with a static floor collider choose **Navigation mesh**, then an agent radius. Click the start and the destination on the ground.
2. Green edges show walkable polygons, blue shows the path, and red connects the endpoints of an incomplete query. The status line reports distance and the query result.
3. Select a wall or closed door in the hierarchy. Reopen **Navigation mesh** and choose **Toggle selected obstacle in preview**. This temporarily omits one collider. The scene stays unchanged.
4. **Save preview mesh beside the scene** writes `<scene>.navmesh` including the current override. Read those bytes with `navigation.Mesh.UnmarshalBinary`. Rebuild after editing the scene.

Baking covers the two points plus 10 m horizontally. The maximum span between the points is 96 m on X and Z, and 32 m on Y. The preview ignores triggers, dynamic and kinematic bodies. It accepts boxes, spheres, capsules and loaded triangle colliders. A mesh collider with more than 300,000 indices exceeds the preview limit.

The read-only agent method [world.navigation](../../agents/docs/agent-api.md) uses the same baker for primitive colliders. Pass an optional entity UUID in `ignore` to test an open door. Coordinates and dimensions use metres.

```json
{"world":"edit:room","start":[-4,0,0],"goal":[4,0,0],"radius":0.4,"height":1.8}
```

## Build game

Use **Build game** in the Studio menu with a trusted project containing a Go game program. Choose a destination outside the project. Exports get a new directory, preserving earlier builds.

| Target | Requirements and output |
| --- | --- |
| Web | A program that builds for `GOOS=js GOARCH=wasm` without cgo. The directory contains `index.html`, `game.wasm`, the matching Go runtime, a manifest and a read-only asset mount. Serve it over HTTPS or localhost. The 3D starter needs WebGPU. |
| Android | The platform module's debug APK script, POSIX shell, Java, Android SDK build tools, platform and NDK. Set `ANDROID_HOME` and `ANDROID_NDK_HOME`. The launcher targets arm64 and Android API 29 or later. |
| iOS Simulator | macOS, Xcode, the platform module's native launcher and an Apple silicon simulator. Produces an arm64 application bundle. |
| iOS device | Also set `APP_ID`, `IDENTITY` and `PROFILE` for the device. The default ad hoc identity is for the simulator. |

Mobile builds use the project's resolved `github.com/trogonengine/platform` module. Set `APP_ID` to a unique application ID before installing alongside other builds. Verify asset paths, touch, graphics and sound on the device. The browser mount supports reading files and directories. Use a separate persistence mechanism for browser saves. New starter games disable desktop mods by default on these targets.

For a local Web test run `python3 -m http.server 8000 --bind 127.0.0.1` inside the exported folder and visit [localhost](http://127.0.0.1:8000/).

If the game starts but the canvas stays blank, try [copy presentation](http://127.0.0.1:8000/?present=copy). The `?present=copy` option reads WebGPU frames back into a second display canvas. The game canvas retains input focus. This mode requires WebGPU and adds a GPU readback and CPU copy, so start with the default mode on hardware that displays the game directly.

**Project engine** changes `go.work` for subsequent game builds. Choose the engine version pinned in `go.mod`, a local checkout or a new copy in `engine-sdk`. Pin a version before selecting the managed option. Embedding requires a checkout outside the game and refuses an existing destination. Hidden paths and workspace files are skipped. Linked SDK files are rejected. Back up local SDK changes before switching projects.

## Desktop crash reports

**Desktop crash reports** writes `crash-report.txt` at the project root. A blank setting disables reporting. New starter games look for this file beside the executable on Linux, Windows and macOS. Existing games can adopt [the starter setup](../../cmd/newgame/template/report.go) and defer `reports.ReportPanic()` in the game entry point.

Choose a GitHub `owner/repository` or an HTTPS endpoint without credentials, a query or a fragment. After a crash, the next launch saves a local `summary.json` in the crash bundle and offers it for review. It includes the OS, architecture and up to ten source basenames and line numbers. Declining makes no request. Approving opens a GitHub issue draft or posts the summary to the endpoint. Opening a draft shares the text with GitHub. Players publish the issue themselves. Linux uses Zenity or KDialog. Without a dialog the summary stays local.

## Art and motion

Studio saves working files under the project's hidden `.author` directory. Game builds skip that directory. The terrain, mask and motion tools have their own undo history. Use **Ctrl+Z** to undo, **Ctrl+Y** or **Ctrl+Shift+Z** to redo and **Ctrl+S** to save and close. Closing an edited document offers to save it, keep editing or discard changes. Keep the source documents in version control if other artists need to edit them. Imported assets use the current asset browser folder.

- **Sculpt mesh terrain** stores an ordered list of additions and cuts in `terrain.json`. Click a surface or type a centre and three radii. On the initial block, choose the cut brush and enter `0 -2 0 1 1 6` to tunnel through it. Rotate, change cell resolution or remove the last brush. Undo and redo include changes to resolution. Saving imports the GLB. The volume is a 16 m cube. Its projected UVs can overlap on vertical faces.
- **Paint material mask** needs a selected, loaded model with UV0 in the unit square. Drag on its preview, change brush size and strength, switch to the eraser or drag horizontally with **Move light boundary**. A drag counts as one edit, including after reopening. Brush samples follow the visible mesh and skip empty space. UV interpolation stays within each triangle. Save to import a 512×512 grayscale mask and a 256×1 light ramp. Set those textures on the material manually. Each mesh has one stroke document. Instances and overlapping UVs share paint.
- **GPU effects** supports folder assignment, folder solo and mute in the preview, track locks and nested copies. Folder paths and locks are stored in the effect graph. Templates shared with other clips remain shared. Use `effects.Graph.Nest` for independent copies of another asset. The preview requires Vulkan.
- **Synthesize speech** imports a WAV generated locally by eSpeak NG. Try `[en] Welcome`. Go programs can call `bake.Speech` for PCM. Install the executable on any machine that synthesizes speech.

### Motion graphics

Open **Motion graphics** to edit `motion.json`. A new composition starts with a two-second title. Press **Space** to play or pause the loop. Click or drag along the track to scrub. Drag a white marker to move a key. Occupied frames reject the move. A single undo reverses the entire drag. Use **Left** and **Right** to step frame by frame or hold **Shift** to jump between keys.

1. Select **Next layer** or add a text, box, polygon path or project PNG layer. Scroll below the playback controls for layer commands.
2. Drag in the preview to place a key. **Set a transform key** accepts X, Y, scale, rotation in degrees and opacity. Use **Change easing** at a key to select linear, smooth, ease in, ease out or hold for the interval that follows. Move a key to an empty frame or delete it. Each layer keeps at least one key.
3. Duplicate, reorder, hide or lock layers. Hidden layers are skipped in the preview and export. Change the title, text size or colour in the layer controls. Colours accept six or eight hexadecimal digits in RGB or RGBA order.
4. **Canvas settings** takes width, height, frames per second and total frames. For example, enter `1280 720 24 96` for four seconds. Existing positions stay in pixels. Move or remove any keys beyond the new end first.
5. Use **Save and export** to render to a dated `.author/render-*` folder. PNG stills and sequences retain transparency. Video needs FFmpeg with VP9 for transparent WebM or H.264 for MP4 on black. Both are silent.

## UI and character checks

**Pin UI scenario** in UI Design saves the current screen size, sample data, inputs, final focus, action list and reference PNG in `<name>.screen.scenario.json`. Try `focus=use accept wait=250` or `click=40,120`. Navigation supports next, previous, back and all four directions. **Replay UI scenario** reports pixel, focus and action differences after saving an edit. Pinning again replaces that screen's baseline. Go tests can call `uiscreen.CheckScenario` directly.

In Character view, choose an imported channel in **Body keys** and press **V** for **Review motion**. The command **Review animation loop and motion recipes** can also open the first imported channel. The review compares endpoint values and velocities. Rotations use radians. **Save loop check** stores tolerances and speech cue timing. A cue that moves by more than one authored frame, changes viseme or changes the cue count is flagged. The lowest sampled joint origin is measured against model-space Y = 0, including parent transforms. This gives a joint height estimate. Mesh contact requires a separate collision test. Anticipation and overshoot insert editable keys on continuous channels.

## Project scripts and importers

Put trusted Lua tools in `tools/*.lua` in the game. Select objects in a 3D scene, choose **Lua tools** and preview the changes. Studio reads the file on each preview and applies positions as one undoable edit. See [stairs.lua](../../editor/examples/distribute/tools/stairs.lua). The callback takes the current local position and a one-based selection index.

The optional [script package](../../tools/author/script/entity.go) exposes `Attach`, `Update`, `Reload` and `Detach`. Call these in the game's own lifecycle with a pointer to the entity's local XYZ coordinates and a time-limited context. Define `update(x,y,z,dt)` returning three coordinates. The optional `init` and `destroy` callbacks use the same return form. Each entity owns a Lua state. A failed reload leaves the previous program available.

With `trogon-author` on PATH, the asset linker prefers its Go readers for SVG, MP3 and FLAC. Set `TROGON_STATIC_MESHES=1` to use the helper for simple OBJ and binary FBX geometry. It triangulates polygon fans in local coordinates. Keep Blender for material, UV, skin, animation or hierarchy conversion. Use the helper directly as `trogon-author INPUT OUTPUT` with a new output file.

## Runtime surfaces and devices

[Projection](../../render/virtualtexture/projection.go) stores sRGB and the highest covered world Y in an XZ square. Submit triangles with a shading callback. Use `p.Read` as a virtual texture source with `Tile * Pages` equal to the projection resolution. Pass `p.Sample` to [terrain.BlendProjected](../../worlds/terrain/layers.go) to blend a prop near that surface. The [integration test](../../projected_surface_test.go) shows a writer and a receiver. This implementation rasterizes on the CPU. Rebuild resident pages and resample affected props after changing writers.

`window.Plugin.Pen()` returns the latest stylus pressure, position, tilt, twist and button state where the backend supplies pen events. `window.Power()` reads Windows system power, macOS pmset or Linux/Android power supply files where accessible. Check `Known` and treat percentage −1 as unavailable. Poll outside the frame loop.

## Verification scope

Automated tests exercise the new authoring packages, Studio file creation and import, agent navigation, consent, SDK switching, UI replay, asset conversion and export staging. The Android staging test substitutes a local script. Native builds, store signing, physical pens, battery hardware and live crash submissions require separate validation. In headless Chromium on Mesa, the default WebGPU surface rendered the scene but appeared blank in page screenshots. With `?present=copy`, the packaged 3D starter displayed the scene and responded to keyboard movement after a resize. This test used software rendering. Validate presentation and performance on the target hardware.
