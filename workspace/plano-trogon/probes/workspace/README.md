# Studio density check

Run from the repository root. The test uses a Go overlay to keep the integrated selection unchanged.

```sh
(
  set -eu
  overlay=$(mktemp -d)/workspace.json
  python3 - "$overlay" <<'PY'
from pathlib import Path
import json, sys
target = Path("integrated/editor-src/studio/density_probe_test.go").resolve()
source = Path("plano-trogon/probes/workspace/density_test.go").resolve()
if target.exists():
    raise ValueError("overlay would hide an existing test")
Path(sys.argv[1]).write_text(json.dumps({"Replace": {str(target): str(source)}}))
PY
  cd integrated
  GOWORK=auto CGO_ENABLED=0 GOFLAGS=-buildvcs=false go test -overlay "$overlay" -count=1 -v ./editor-src/studio -run '^TestWorkspaceDensity$'
)
```

This simulates framebuffer sizes and densities. It checks settings persistence, malformed input, fallback widths, logical hit regions and their painted centers. Native pointer dispatch, operating system monitor events and rearranging panels by drag remain outside the test.

## Native Linux checks

Run these from the repository root with the selected Go module cache, Python 3, Xvfb, XTest, xrdb, ImageMagick and a Vulkan driver. The accessibility test also needs dbus-python, dbus-run-session and the AT-SPI registry. The plugin check requires util-linux and procfs. Each runner creates a private display and temporary project and expects a fresh output path.

```sh
report=$(mktemp -d)
python3 -B plano-trogon/dock_window.py "$report/docks"
python3 -B plano-trogon/object_window.py "$report/tree"
python3 -B plano-trogon/inspector_window.py "$report/inspector"
python3 -B plano-trogon/fields_window.py "$report/fields"
python3 -B plano-trogon/viewport_window.py "$report/viewport"
python3 -B plano-trogon/viewport_window.py --mesh-gap "$report/gap"
python3 -B plano-trogon/viewport_window.py --mesh-gap --plain "$report/plain"
python3 -B plano-trogon/preview_window.py --plugins "$report/flight"
```

- The dock test reopens the same project at three display scales. Physical hotplug requires a separate check.
- The inspector test opens Studio at 150% scale. It uses XTest for Ctrl+I, position drag and cancellation, swatch entry, incompatible and compatible card drops and undo. It records the painted controls, live preview values, scene hashes and screenshots.
- The fields test uses the Waterworks consumer workspace. It checks two-object colour, mask, list and material edits against native captures, Arabic caret and selection placement, and Japanese and accented Latin clipboard input. The clipboard belongs to the private display. ImageMagick must provide `import`.
- The object test compares stable AT-SPI paths across keyboard navigation, reordering and deletion. It checks the cache for a private field marker.
- The viewport test builds a Go test overlay with the production draw policy. It centers the rear marker, orbits until a nearer cube overlaps it, resizes and clicks the shared center. The idle arrays contain Unix nanoseconds, updates, draws and presents. The timings cover one sample per action, including scheduling and the next update observing the returned present.
- With `--mesh-gap`, the near object is one imported glTF mesh with two rails. The right rail must select Front and the opening must select Back. Repeat with `--plain` to disable the grid, selection tint and preview shadows. Compare `pick_id` and `gap_id` across the two reports. A click wakes the viewport for ID readback. The `_highlight_ms` measurements run from input dispatch to the first returned present after Studio painted the new selection, even with tint disabled.
- The flight test checks the player and companions in screenshots and records each worker PID and virtual ceiling in MiB. It fails if a healthy worker is replaced during a sibling restart. It breaks Teal’s build, injects a wrong restore reply, then changes Teal’s speed. Check `reload.jsonl` for the counter before and after each attempt. The test then changes Amber’s resident and virtual limits using real key events and checks that Teal and the preview keep their PIDs. The test selects Amber in Studio’s inspector using Ctrl+Enter, Tab and Enter. Draft and Reset preserve both PIDs. Applying both limits together and rebuilding Amber manually must each preserve Teal’s PID and advance Amber’s generation. The final edit to the game’s defaults must replace the preview.

## Text metrics in the Waterworks editor

From the repository root, use the consumer workspace to select the same shaper as the editor. The CJK coverage test needs a Japanese TrueType font. Inspect skipped checks before interpreting the results.

```sh
(
  cd integrated/consumers/waterworks
  export GOWORK=auto CGO_ENABLED=0 GOFLAGS=-buildvcs=false
  go test -count=1 -v github.com/trogonengine/text/shape
  go test -count=1 -v -bench BenchmarkInspectorLayout -benchtime=500ms -benchmem ../../../plano-trogon/probes/text/metrics_test.go
  go test -count=1 -v -run '^Test(Inspector.*|Command.*|DragMesh|ChromeCommands|AssetTab|KeepPlayDrop)$' ./cmd/editor
)
```
