# Trogon Worlds

Generate terrain, roads and solvable interiors without a renderer. For a given terrain configuration, the same coordinates and seed produce the same heights in any chunk order.

The [optional life plugin](life/README.md) adds NPC schedules, roaming, dynamic errands and persistent items to play worlds. Enable each feature separately.

## Preview a world

Run from this repository with Go 1.27.1.

```sh
go run ./cmd/worlds -seed 42
go run ./cmd/worlds -seed 42 -json > terrain.jsonl
go run ./cmd/worlds -seed 42 -roads
```

The terrain preview covers 64 × 21 metres. It marks water (`~`), grass (`.`), trees (`T`), rock (`^`) and the path (`=`). The JSON Lines export contains the same 1,344 cells in row order. With seed 42, the first line describes grass at a height of 241 cm.

```json
{"x":-32,"z":-10,"height_cm":241,"material":"grass"}
```

The road preview covers 128 × 128 metres. Look for the hub (`@`), landmarks (`0` to `4`), roads (`=`) and forest (`,`). The `-roads` flag always selects the text map, even with `-json`.

## Sample terrain and build meshes

Start with [`worlds.New(worlds.DefaultConfig())`](terrain.go). X and Z are in metres, heights in centimetres. A [`procedural.Region`](https://github.com/TrogonEngine/procedural) includes the minimum coordinates and excludes the maximum. For example, `MinX: -32, MaxX: 32` covers columns −32 through 31.

For **tiles**, `Terrain.Walk` emits one `Cell` per square metre. The default path follows Z = 0 at 80 cm. A `tree` material marks a placement. `TreePercent` controls how often trees appear on grass.

For **meshes**, call [`Terrain.Patches(seed, size, region)`](patches.go) with a power of two from 2 to 128 metres, then `Update(ctx, workers)`. Patches classify forest from moisture. `Mesh` returns vertices in metres and shared, read-only indices. Level 0 spaces vertices one metre apart. Each higher level doubles that spacing. Pass neighbouring levels in the order −X, +X, −Z, +Z to keep edges aligned.

To **level ground**, call `Flatten` with a region and a height in centimetres. This replaces the previous edit. Pass an empty region to restore the generated terrain. After `Update`, rebuild the returned patches, including neighbours whose edge normals depend on changed samples.

See [terrain costs](docs/terrain-costs.md) for mesh sizes and timings.

## Connect landmarks

Call [`Terrain.Roads(worlds.DefaultRoadConfig())`](roads.go), then `Generate(ctx, seed, workers)`. A road region can contain up to 1,048,576 square metres. The generator copies authored landmarks when it builds the configuration. Edit a copy from `Roads.Config()` and build a new generator to change them.

The search avoids excluded biomes, deep water and steps above `RiseCM`. It grades roads to `GradeCM`, checks the result against the player's `Character` limits and places props outside the road corridors. Use [`roadtest`](roadtest) to walk to [named landmarks](roadtest/testdata/scenarios) in a [playtest](https://github.com/TrogonEngine/playtest) scenario.

If a destination is unreachable, inspect the `*worlds.Unreachable` error. `Check` identifies the road search or the walk check. `Rule` identifies slope, water or biome. The error also records the seed, landmark, layout node and blocked step. Other failures, such as too few candidate sites, return ordinary errors.

## Generate interiors

The [interior example](interiors_test.go) calls [`NewInteriors(DefaultInteriorConfig())`](interiors.go), then `Generate(ctx, 42)`. The result has 36 rooms, three keys and a shortest route of 19 rooms. `Instances()` places the room modules, doors, keys, spawn and objective in world metres.

The generator connects rooms through a tree of doors, then adds loops that preserve the locks. It copies authored key positions and checks the finished layout with [`Solve`](solve.go). A `*worlds.Diagnostic` names the seed, target and layout node. Check `Rule` for a missing connection (`connected`), a key behind a lock (`key-order`) or too many locks for the route (`lock-count`).

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test ./...
```

## Releases

This module has its own [version](VERSION). A release tag must match that file. The [SDK](https://github.com/TrogonEngine/trogon) tests compatible updates before adopting them.

[Changelog](CHANGELOG.md) · [Release policy](https://github.com/TrogonEngine/trogon/blob/main/docs/versions.md)
