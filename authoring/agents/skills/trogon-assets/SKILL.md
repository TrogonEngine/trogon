---
name: trogon-assets
description: Import, validate, hot-reload and pack Trogon Engine content, including glTF and GLB, textures, material sources, character rigs, clips, dialogue and mixer audio. Use for asset GUIDs, .meta sidecars, .pak builds, animation and audio integration.
---

# Trogon assets

Resolve the game's active SDK. Run examples from that module, using the absolute `forks/trogon-go/trogon/go` wrapper as `go` in the shared workspace. Set `ASSETS` to the absolute source root that the game actually loads. Check `content/assets/GUIDE.md` for format support and limits. For rigging, motion, face or sound integration read [references/characters-audio.md](references/characters-audio.md).

## Import or inspect

1. For inspection use `go run ./tools/assetcheck "$ASSETS"` or `bake.Check`. For project-level consumers and broken links use Studio's `-project "$GAME" -asset-links`. Check how game code loads apparent orphans before removing anything.
2. For an intentional import, use Studio or `bake.Open(bake.Config{Root: ...})`. Opening a baker can write sidecars. Check `Baker.Problems()` even when open succeeds, then `BakeAll`, inspect `Diagnostics` and close the baker. Preserve `.meta` on moves and keep the GUID with its source. Use a fresh identity for independent copies. Resolve `GUIDOf` with exact case and forward slashes relative to the source root.
3. Check external glTF files, generated part names, texture channels, skeleton and scale. A successful viewer load alone does not establish baker support. Check `content/assets/GUIDE.md` for importer details and `authoring/editor/docs/material-graph.md` for variant selection.
4. For the SDK packer both `.scene` and `.prefab` sidecars use importer `world.scene`. Some editor samples label prefabs `world.prefab`. If preflight flags this, inspect the selected registry and preserve the GUID when correcting the project metadata. For game-specific components use the game's complete registry with `store.NewSceneImporter` and `bake.Adapt`. Unknown components may be dropped with warnings.

## Build a pack

Use a new output path and keep cache and pack outside the source tree.

```sh
OUT=$(mktemp -d)
go run ./tools/assetcheck "$ASSETS" &&
go run ./cmd/assetbake pak -root "$ASSETS" -cache "$OUT/cache" -out "$OUT/game.pak" -json
```

Check the exit status, `published` and diagnostics. Add repeated `-entry` flags for focused bundles, including files loaded dynamically by name. Reference traversal covers known dependencies and preflight still checks the full tree. `-target` separates profiles in cache. Set actual conversion options in sidecars. See `docs/guides/asset-checks.md` for delivery profiles and warnings.

## Load and verify

- In development register `assets.NewPlugin` with the baker as source and `Watch: true`. Create a registry scope, `Request` by GUID and kind, and inspect `Status` across frames. Loads apply in `PreUpdate`. Blocking that thread prevents completion. Retain handles through hot reload, check a failed reload preserves valid data, then `ReleaseScope` on exit.
- For delivery use `assets.OpenPakFile`, `OpenPakBytes` or `OpenDirSource` with the selected limits and watching disabled. Keep the source open through app shutdown. Verify actual lookups with the source tree unavailable. Check runtime rendering, animation or playback for representative assets.
- Exercise the reference paths with `go test -count=1 -run '^ExampleOpenDirSource$' ./content/assets` and `go test -short ./cmd/assetbake`.
