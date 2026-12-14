# Trogon Worlds

Generate seeded terrain without a renderer. The same coordinates and seed produce the same heights in any chunk order.

```sh
go run ./cmd/worlds -seed 42
go run ./cmd/worlds -seed 42 -json > terrain.jsonl
go test ./...
```

Use Go 1.27.1. The preview marks water (`~`), grass (`.`), trees (`T`), rock (`^`) and the path (`=`). JSON Lines exports `x`, `z`, `height_cm` and `material` per cell.

For custom terrain, pass `worlds.DefaultConfig()` to [worlds.New](terrain.go) and call `Walk` with a seed and a half-open [procedural.Region](https://github.com/TrogonEngine/procedural).

For meshes, call [`Patches`](patches.go) with a seed, a power-of-two patch size and a region, then `Update`. Each patch is a procedural cell: heights, normals and biomes (water, grass, forest, rock, path) come from the graph's height, moisture and corridor outputs. `Mesh` builds a patch at any detail level; seams name the neighbours' levels so edges meet on the same vertices. `Flatten` levels a region and the next `Update` regenerates only the patches it touches. Sizes and timings are in [docs/terrain-costs.md](docs/terrain-costs.md).

## Releases

This module has its own [version](VERSION). A release tag must match that file. The [SDK](https://github.com/TrogonEngine/trogon) tests compatible updates before adopting them.

[Changelog](CHANGELOG.md) · [Release policy](https://github.com/TrogonEngine/trogon/blob/main/docs/versions.md)
