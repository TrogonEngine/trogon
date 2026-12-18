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

For meshes, call [`Patches`](patches.go) with a seed, a power-of-two patch size and a region, then `Update`. Each patch is a procedural cell: heights, normals and biomes (water, grass, forest, rock, path) come from the terrain's height, its moisture and the path. `Mesh` builds a patch at any detail level; seams name the neighbours' levels so edges meet on the same vertices. `Stamp` sets the height of any cells, in any number of regions, and the next `Update` regenerates only the patches that hold one. For a world without bounds, [`Window`](window.go) holds only the patches you name: `Move` generates those that came in, keeps those that stayed and gives the same samples and meshes as `Patches`. Sizes and timings are in [docs/terrain-costs.md](docs/terrain-costs.md).

See [bridges and cave roofs](docs/crossings.md) for graded banks, finite covers and querying the surface under a character.

See [loading terrain for several owners](docs/streaming.md) to prioritize player paths, prefetch a remote camera or mission, and measure the patch queue and sample memory.

## Roads

For roads, call [`Roads`](roads.go) and `Generate` with a seed. It samples the terrain patches, places a hub and required landmarks on dry ground, routes a road from the network to each landmark around excluded biomes, deep water and steps above `RiseCM`, grades the roads to `GradeCM`, cuts or fills shoulders beside them no steeper than `ShoulderCM` per metre, stamps both into the patches and walks the result with the play `Character` limits. Stamp `Network.Stamps` into your own patches of the same seed so the meshes follow the roads. Props come last, outside the road corridors. When a landmark is out of reach, `Generate` returns only an `Unreachable` with the seed, the landmark, the blocked cell, the broken rule (`slope`, `water` or `biome`) and the layout node that placed the landmark. [`roadtest`](roadtest) runs [playtest](https://github.com/TrogonEngine/playtest) scenarios that walk the roads to named landmarks.

See [saving edits](docs/edits.md) for moving landmarks, deleting or adding trees, resolving conflicts and streaming the resulting scenery.

## Interiors

For interiors, call [`NewInteriors`](interiors.go) and `Generate` with a seed. A procedural layout joins a grid of rooms through a random tree of doors, adds loop doors, locks doors on the way from spawn to the objective and places a key for each lock before it. Each room gets a module (end, corridor, corner, tee or cross) turned to fit its doors, and `Instances` places the prefabs. Before returning, [`Solve`](solve.go) searches rooms and keys held for a route to the objective. When there is none, for example when an authored key sits behind its own lock, `Generate` returns only a `Diagnostic` with the seed, the unreachable objective or key, the room and lock where the way stops, the broken rule and the layout node that placed the item.

See [streamed doorways](life/README.md#streamed-doorways) to wait for ground, collision and navigation while carrying an item through a door.

## In a game

The plugin [`terrain`](terrain) puts a generated world in a running Trogon App: ground to stand on, ground to see, and the props beside the roads.

```go
cfg := terrain.DefaultConfig()
cfg.Props = map[string]terrain.Prop{"tree": {Mesh: treeMesh, Material: bark, Collider: &trunk}}
app := core.NewApp(world.New(), physics.New(...), render.New(...), scenerender.New(...), terrain.New(cfg))
```

Give one entity a `worlds.terrain` component, with the seed, distances, collision layer and roads, and each player a `worlds.terrain_focus`. Then:

- Before each `physics.step`, the patches within the physics distance of a focus are grounds in the world's `physics.Space`. They follow from the world state alone, so replays and restored checkpoints match. Without physics this part is skipped.
- Each frame, the patches around the camera are drawn, coarser with distance. New meshes upload a few a frame while the old ones stay drawn. Water is an opaque flat surface at height 0. Without a renderer nothing is drawn.
- Road props are ordinary entities, placed once and saved with the world. One that the game destroys stays gone; changing the terrain's seed, patch size, path or roads replaces them all.

`terrain.Of(w)` answers `Height` and `Biome` at a point and returns the road `Network`, whose landmark `worlds.HubName` is a good place to start ([example](terrain/example_test.go)). A terrain that cannot be made is logged once and returned by `Err`, with the entity's ID.

## Test

```sh
go test ./...
```

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. Each module has its own [version](VERSION) and tag. The [SDK](https://github.com/TrogonEngine/trogon) tests updates before it adopts them. See the [release policy](https://github.com/TrogonEngine/trogon/blob/main/docs/versions.md).

[MIT](LICENSE).
