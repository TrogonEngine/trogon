---
name: trogon-studio
description: Author Trogon Studio projects, .scene and .prefab levels, 2D tilemaps, 3D environments, UI screens and gameplay graphs. Use for Studio Play, Go previews, project settings, validation, undo, recovery and scene merge conflicts.
---

# Trogon Studio

Locate the SDK and project separately. Use `SDK` and `GAME` as absolute roots and `GO` as the selected Go executable. For the shared checkout use the absolute path to `forks/trogon-go/trogon/go`. Inspect `trogon.project.json`, project-specific commands and the matching `authoring/editor/docs/` guide before editing.

## Open the intended content

```sh
TROGON_GO="$GO" "$GO" -C "$SDK" run ./authoring/editor/cmd/studio -project "$GAME" -scene scenes/level.scene
```

Use project-relative file flags. Replace the scene with the requested level. Omit `-scene` for configured startup, use comma-separated scene paths for several tabs, `-screen` for UI, `-character` for a preset and `-profile` for a named configuration. Inspect effective settings without a window via `-project "$GAME" -config-report`. `-asset-links` shows consumers, orphans and broken links.

Built-in Play runs a copy. The configured Go program under **Maps & startup** or an explicit `-preview` runs custom code. Use only trusted projects for code execution. A saved-scene playtest exercises built-in logic. Verify custom Go behavior through the game. Check `authoring/editor/docs/project-settings.md` for shared settings, `authoring/editor/docs/live-go.md` for reload and `authoring/editor/GUIDE.md` for the current editor commands.

## Edit the right source

- **Scenes and prefabs.** Inspect an existing project file and its registry. Preserve stable UUIDs, sidecars and unrelated components. Give new entities and instances fresh IDs. Prefabs use asset GUIDs and sparse overrides keyed by prefab entity, component and field. Inspect `authoring/editor/examples/prefabs/lamps.scene` and `foundation/core/contracts/world/prefab.go`. Change the base only for changes meant to reach all instances. The pre-1.0 engine keeps scene, prefab, lock and journal `schema_version` at 1.
- **2D maps.** Study `authoring/editor/examples/minimal/scenes/platform.scene` and `authoring/editor/docs/2d.md`. In XY, Y points up and the player's origin is at the feet. Goals are triggers. A `map2d.tilemap` starts at the lower left. Runs are count/tile pairs from the bottom row with -1 for empty. Check solid layers, sheet dimensions and collision independently of art.
- **3D levels.** Use local transforms relative to the parent, check world positions, and verify ground colliders, camera, spawn and light direction. For navigation use the preview's radius and static colliders. Rebuild the saved `.navmesh` after geometry edits. The preview's ignored obstacle can be included in the saved override. See `docs/guides/studio-tools.md`.
- **Screens, graph logic, scripts and authoring panels.** Use [references/authoring.md](references/authoring.md) for CLI checks and runtime wiring.

## Validate and persist

From the SDK run the project-aware formatter. For built-in component types the following checks work without a desktop.

```sh
"$GO" -C "$SDK" run ./cmd/scenefmt -check "$GAME/scenes/level.scene"
"$GO" -C "$SDK" run ./authoring/editor/cmd/studio -project "$GAME" -scene scenes/level.scene -playtest 3d
```

Use `2d` for platform maps. For custom components choose the game's wrapper around `tools/scenefmt`. Review the diff before using `-w` on scoped files. Check the saved result by reopening or running the appropriate route. Zero failures can include items for review.

Stop Play before editing the source. **Keep** can transfer selected preview edits to the scene, with limits on new components, lists and Go previews. **Ctrl+S** can save other open views too. Check for unrelated drafts. For journal recovery use `-recover`. For conflicts follow `docs/guides/scene-merge.md` and inspect the sidecar conflict report. Preserve outstanding work while resolving by entity and field.
