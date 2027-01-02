# Checking a release asset tree

Run these commands from the SDK module. Keep the pack and cache outside the asset root.

```sh
go run ./tools/assetcheck /path/to/assets
go run ./cmd/assetbake pak -root /path/to/assets -cache /path/to/cache -out game.pak
```

The pack command runs the same read-only check before opening the baker. Import new sources with the editor first. Keep each source and its `.meta` together when renaming, moving or committing. For a copy that needs a new identity, assign a fresh GUID and update the intended references.

Both commands report path collisions, missing or orphaned metadata and duplicate GUIDs. They also follow material textures, mesh and collider references, decals, cloud maps, colour tables, OpenVDB volumes, prefab instances and overrides, and explicit links between scenes within the root. If a texture breaks, diagnostics name the material and the scenes that use it. When a sidecar alone cannot account for a reference, the checker reads the names of the parts that glTF and MaterialX documents generate. It bakes nothing for that, except when something refers to a texture of a MaterialX material. A damaged mesh or image inside a model shows up in the bake that follows.

The checker treats game-specific components as opaque. It checks identity and references. The subsequent bake still validates source bytes and importer settings. An invalid preflight leaves the sources, destination and cache untouched.

Use `-target desktop` or another project profile name with `assetbake pak` to separate manifests in a shared cache. The name is passed to importers. Set texture compression and other options in the source sidecars. By default a warning still blocks release when the asset came from cache. Correct the source or its settings before retrying. A failed bake leaves the previous pack in place.

## Build a map bundle

Pass `-entry` for each map or asset that the game loads directly. Paths are case-sensitive and relative to the asset root. Omit the flag to package the whole tree.

```sh
go run ./cmd/assetbake pak -root ./content/assets -out level.pak -cache ./cache -entry maps/start.scene -entry ui/menu.png -json
```

Preflight still checks the entire tree. The baker then follows known references from the selected entries through linked scenes, prefabs, materials and textures. It includes all generated outputs from each selected source, so a mesh reference can bring in the rest of its glTF model. Duplicate entries and cycles in the reference graph do not add extra copies. The JSON report lists selected source paths in `sources`. An unknown entry or a missing referenced output stops publication.

Add an entry for each asset loaded by name in game code or through a game-specific component the checker cannot inspect. Run the command with different entry lists and destinations to produce separate bundles. Shared assets appear in each bundle that needs them. Stage the finished packs for the [desktop content selector](../../packaging/README.md#select-content-for-a-build).

## Delivery checks in CI

Save a profile such as `desktop.json` outside the asset tree.

```json
{
  "target": "desktop",
  "warnings": "report",
  "fail_on": ["gltf.optional_extension", "texture.settings"],
  "audio": {"music": {"target_lufs": -21, "tolerance_lu": 1}}
}
```

```sh
go run ./cmd/assetbake pak -root ./content/assets -out game.pak -cache ./cache -profile desktop.json -json
go run ./cmd/assetbake -bus music -profile desktop.json ./music/*.wav
```

The first command emits a JSON report with publication status and diagnostics. Each diagnostic includes the file, importer, element, code, reason and corrective action. The default warning policy is `error`. Select `report` to allow warnings except those in `fail_on`. Supported codes are `gltf.optional_extension`, `gltf.material_extension`, `gltf.loss`, `texture.settings` and `importer.warning`. Policy applies to cached results too. Unsupported required extensions always fail. Unknown keys and codes are errors.

The second command emits one JSON object per file. It reports integrated LUFS, target, difference in LU and status. Out-of-tolerance or unmeasurable inputs fail the command. Supported buses are music, voice, sfx and ui. To check a single target without a profile, use `-target-lufs -21 -tolerance-lu 1`. Run the pack and loudness commands as separate CI checks.

To choose or check a clip without hearing it, run `go run ./cmd/assetbake scan door.wav`. It prints the length, level, silence, clipping, onsets, a coarse spectrum and, when the hits are regular, a tempo. [Check sound without hearing it](../../audio/mixer/GUIDE.md#check-sound-without-hearing-it) explains the fields.

## Shipping scenes

The SDK packer bakes `.scene` and `.prefab` sources using the engine, scene renderer and physics component definitions. Each needs a committed sidecar with its own stable GUID. Use `world.scene` as the importer. The packaging preflight rejects missing sidecars before the baker can create a new identity. The standalone reference checker still accepts loose scenes for authoring checks.

A game with additional component definitions should supply its complete type registry to `store.NewSceneImporter` through `bake.Adapt` in its own baker. Unknown components produce warnings and are omitted from baked data. Keep warnings fatal for release unless you have reviewed that loss.

[The isolated installation test](../../cmd/assetbake/scene_test.go) writes a desktop pack twice in different source orders and compares every byte. With the original trees and caches gone, it opens the pack using `assets.OpenPakFile`, decodes its entries and loads the scene and prefab with `world.LoadScene`. The test also tries to publish a truncated file and verifies that the original installation remains intact.
