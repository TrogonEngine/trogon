# Trogon Worlds

Generate terrain, roads and interiors from a seed. The same seed and coordinates give the same heights in any chunk order. It needs no renderer.

[Documentation](https://trogonengine.github.io/docs/worlds/) · [All modules](https://trogonengine.github.io/docs/#modules) · [Changelog](CHANGELOG.md)

## Install

```sh
go get github.com/trogonengine/worlds@latest
```

Needs Go 1.27 or later.

## Try it

```sh
go run ./cmd/worlds -seed 42
go run ./cmd/worlds -seed 42 -roads
go run ./cmd/worlds -seed 42 -json > terrain.jsonl
```

The preview marks water (`~`), grass (`.`), trees (`T`), rock (`^`) and the path (`=`). JSON Lines exports `x`, `z`, `height_cm` and `material` per cell.

## Terrain

For custom terrain, pass `worlds.DefaultConfig()` to [worlds.New](terrain.go) and call `Walk` with a seed and a half-open [procedural.Region](https://github.com/TrogonEngine/procedural).

For meshes, call [`Patches`](patches.go) with a seed, a power-of-two patch size and a region, then `Update`. Each patch is a procedural cell: heights, normals and biomes (water, grass, forest, rock, path) come from the graph's height, moisture and corridor outputs. `Mesh` builds a patch at any detail level; seams name the neighbours' levels so edges meet on the same vertices. `Stamp` sets the height of any cells, in any number of regions, and the next `Update` regenerates only the patches that hold one. Sizes and timings are in [docs/terrain-costs.md](docs/terrain-costs.md).

## Roads

For roads, call [`Roads`](roads.go) and `Generate` with a seed. It samples the terrain patches, places a hub and required landmarks on dry ground, routes a road from the network to each landmark around excluded biomes, deep water and steps above `RiseCM`, grades the roads to `GradeCM`, cuts or fills shoulders beside them no steeper than `ShoulderCM` per metre, stamps both into the patches and walks the result with the play `Character` limits. Stamp `Network.Stamps` into your own patches of the same seed so the meshes follow the roads. Props come last, outside the road corridors. When a landmark is out of reach, `Generate` returns only an `Unreachable` with the seed, the landmark, the blocked cell, the broken rule (`slope`, `water` or `biome`) and the layout node that placed the landmark. [`roadtest`](roadtest) runs [playtest](https://github.com/TrogonEngine/playtest) scenarios that walk the roads to named landmarks.

## Interiors

For interiors, call [`NewInteriors`](interiors.go) and `Generate` with a seed. A procedural layout joins a grid of rooms through a random tree of doors, adds loop doors, locks doors on the way from spawn to the objective and places a key for each lock before it. Each room gets a module (end, corridor, corner, tee or cross) turned to fit its doors, and `Instances` places the prefabs. Before returning, [`Solve`](solve.go) searches rooms and keys held for a route to the objective. When there is none, for example when an authored key sits behind its own lock, `Generate` returns only a `Diagnostic` with the seed, the unreachable objective or key, the room and lock where the way stops, the broken rule and the layout node that placed the item.

## Test

```sh
go test ./...
```

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. Each module has its own [version](VERSION) and tag. The [SDK](https://github.com/TrogonEngine/trogon) tests updates before it adopts them. See the [release policy](https://github.com/TrogonEngine/trogon/blob/main/docs/versions.md).

[MIT](LICENSE).
