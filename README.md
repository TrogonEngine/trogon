# Trogon Worlds

Generate seeded terrain without a renderer. The same coordinates and seed produce the same heights in any chunk order.

```sh
go run ./cmd/worlds -seed 42
go run ./cmd/worlds -seed 42 -json > terrain.jsonl
go test ./...
```

Use Go 1.27.1. The preview marks water (`~`), grass (`.`), trees (`T`), rock (`^`) and the path (`=`). JSON Lines exports `x`, `z`, `height_cm` and `material` per cell.

For custom terrain, pass `worlds.DefaultConfig()` to [worlds.New](terrain.go) and call `Walk` with a seed and a half-open [procedural.Region](https://github.com/TrogonEngine/procedural).

## Releases

This module has its own [version](VERSION). A release tag must match that file. The [SDK](https://github.com/TrogonEngine/trogon) tests compatible updates before adopting them.

[Changelog](CHANGELOG.md) · [Release policy](https://github.com/TrogonEngine/trogon/blob/main/docs/versions.md)
