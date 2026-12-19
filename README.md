# Trogon Worlds

Generate terrain, roads and interiors from a seed. Add optional NPC schedules, roaming and persistent items.

[Go packages](https://trogonengine.github.io/docs/guides/modules/#worlds) · [All modules](https://trogonengine.github.io/docs/modules/) · [Changelog](https://trogonengine.github.io/docs/changelogs/worlds/)

## Preview a seeded map

Run this [example](cmd/worlds/main.go) from the repository root with Go 1.27 or later.

```sh
go run ./cmd/worlds -seed 42
```

The preview prints a 64 × 21 map in the terminal. Look for trees (`T`), water (`~`) and the path (`=`). Add `-roads` to see roads and landmarks.

[Install](GUIDE.md#install) · [Terrain](GUIDE.md#terrain) · [Interiors](GUIDE.md#interiors)
