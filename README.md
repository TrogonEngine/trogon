# Trogon Worlds

Generate seeded terrain for tile maps, height fields and placement tools. Worlds is built on [Trogon Procedural](https://github.com/TrogonEngine/procedural) and runs independently of a renderer.

## Try a terrain seed

From the module root with Go 1.27.1 run

```sh
go run ./cmd/worlds -seed 42
go run ./cmd/worlds -seed 42 -json > terrain.jsonl
go test -count=1 ./...
```

The preview covers 64 × 21 one-metre cells. Water is `~`, grass is `.`, trees are `T`, rock is `^` and the reserved path is `=`. JSON Lines contains one record per cell with global `x`, `z`, `height_cm` and `material`.

## Use the library

```go
config := worlds.DefaultConfig()
config.TreePercent = 25
terrain, err := worlds.New(config)
if err != nil {
    return err
}
bounds := procedural.Region{MinX: -32, MinZ: -10, MaxX: 32, MaxZ: 11}
return terrain.Walk(ctx, 42, bounds, func(c worlds.Cell) error {
    fmt.Println(c.X, c.Z, c.HeightCM, c.Material)
    return nil
})
```

Import `github.com/trogonengine/worlds` and `github.com/trogonengine/procedural`. The same world coordinates and seed give identical heights regardless of chunk order. Use half-open bounds and return an error to stop a walk. Tree density affects eligible cells. The reserved path spans the X axis at the configured Z and height.

The first generator provides cell samples, a straight path and placement markers. Mesh generation, erosion, collision and pathfinding are left to the consumer. The tests compare whole and partitioned regions over 100 seeds, including negative coordinates.
