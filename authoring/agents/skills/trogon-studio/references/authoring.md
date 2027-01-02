# Authoring with Studio

Examples run at the SDK root. Use the workspace Go wrapper when present.

## File rules and Go scenes

For a file-backed switch circuit, inspect `gameplay.graph.rules` in `authoring/editor/examples/signals/lift.scene`. Replace the sample with the project's expanded scene and matching sidecar test. Check both the sending and receiving ticks.

```sh
scene=authoring/editor/examples/signals/lift.scene
go run ./authoring/editor/cmd/logic check "$scene"
go run ./authoring/editor/cmd/logic graph "$scene"
go run ./authoring/editor/cmd/logic run -interact Switch -ticks 2 -trace "$scene"
go run ./authoring/editor/cmd/logic test "$scene"
```

`check` finds unmatched channels. `graph` emits Mermaid. Test inputs run before the specified tick, checks after it. Interact with the sender to exercise delivery. A direct signal tests only the receiver. For a change under review follow `authoring/editor/docs/gameplay.md` for `propose -stage`, run checks with `-proposal` and compare with current source before applying. The CLI focuses on gameplay, transforms and lights. Use Studio for prefab expansion.

For a trusted package exporting `Scene() *code.Scene`, run `go run ./authoring/editor/cmd/logic test -code ./authoring/editor/examples/golift`. Launch the editor with `go run ./authoring/editor/cmd/studio -code ./authoring/editor/examples/golift` for live graph updates. This differs from `-preview`, which runs a game main package. For linked `.tmod` files use the **Problems** panel, repair the source and reload the affected instance. For project tools and optional media importers see `docs/guides/studio-tools.md` and the separate `tools/author` module.

## HUD and menu

Use `authoring/editor/examples/minimal/screens/hud.screen` as a syntax reference. A `.screen` uses declarative widgets such as `SafeArea`, `Stack`, `Column`, `Text`, `Meter` and `Button`. Retain stable IDs, localize `textKey` values, and bind actions and values to the same names in `screen.Data`. A placeholder can render even when its game binding is missing.

- For a project UI use `authoring/editor/gameui.New` with `Config.Files`, screen folder, data and game callbacks. For a standalone overlay see `authoring/editor/examples/screen-play/main.go`. Route UI input first and let the game act only on unconsumed events.
- Run `go -C editor run ./examples/screen-play` from the SDK so the default example path resolves. It triggers the HUD control without a window. Test the equivalent user action in the game and assert that data and visuals update together.
- Test focus, keyboard/controller navigation, return actions, long translated strings, safe areas, resolution and DPI. **Play over the scene** previews UI with built-in Play. Check the actual Go callbacks separately. See `authoring/editor/docs/screens.md` and `accessibility.md`.

## Visual editors

For terrain and placement follow `authoring/editor/GUIDE.md` and `layout.md`. For materials, inspect `authoring/editor/docs/material-graph.md`. Edit the selected variant or the master deliberately, check the active UVs and preview the real mesh. For skeletal animation and character presets, read `authoring/editor/docs/animation-graph.md`, `clip-edit.md` or `character-studio.md` as needed. Scrub contacts and transitions, then check them at runtime speed.
