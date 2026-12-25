# Fields, layouts and local edits

Generate data from graphs of small functions. The same seed gives the same result for a whole map or one chunk, whatever the order. [Trogon Worlds](https://trogonengine.github.io/docs/worlds/) builds terrain with it.

## Install

```sh
go get github.com/trogonengine/trogon@latest
```

Needs Go 1.27 or later.

| Task | Set up | Evaluate |
| --- | --- | --- |
| Compute one or more integers at each X/Z coordinate | [`Compile`](graph.go) | `Graph.Walk` emits one coordinate at a time in row order |
| Place objects with typed operations and subgraphs | [`CompileLayout`](layout.go) | `Plan.Run` returns values in `Layout.Outputs` order |
| Rebuild a layout after local edits | [`Plan.Cells`](cells.go) on a compiled layout | `Cells.Update` returns the cells it evaluated |

## Sample a height field

Run this [example](example_test.go) from the repository root with Go 1.27 or later.

```sh
go test -v -run '^ExampleGraph_Walk$' .
```

The graph evaluates `2*x + z` on a 2 × 2 grid. It visits cells in row order and returns heights of −2, 0, −1 and 1.

## Fields on a grid

This [example](example_test.go) computes `2*x + z`. A region includes its minimum and excludes its maximum. X increases within each row, then Z advances to the next row. The four heights are `-2, 0, -1, 1`.

Use the following snippet inside a function taking `ctx context.Context` and returning `error`. Import `context`, `fmt` and `github.com/trogonengine/trogon/procedural`.

```go
g, err := procedural.Compile([]procedural.Node{
    {ID: "height", Eval: func(s procedural.Sample, _ []int64) (int64, error) {
        return 2*int64(s.X) + int64(s.Z), nil
    }},
}, "height")
if err != nil {
    return err
}
r := procedural.Region{MinX: -1, MaxX: 1, MaxZ: 2}
return g.Walk(ctx, 42, r, func(x, z int32, values []int64) error {
    fmt.Println(x, z, values[0])
    return nil
})
```

The callback receives values in the order requested at compile time. Copy any values you keep because the next callback reuses the slice. Discard partial results on error.

Keep evaluators pure and node IDs stable. For random choices, call `RandomAt` with absolute coordinates and a distinct channel per choice. This keeps overlapping chunks in agreement. One walk can evaluate up to 16,777,216 nodes in total, counting all active nodes at each coordinate.

## Points and instances

The [forest and bookshelf](layout_example_test.go) share one subgraph. [`Scatter`](ops.go) puts at most one point in each spacing-sized square. `Thin` gives each point a chance to survive (`700` means 70%). `Exclude` clears a box on X/Z. `Place` attaches an asset to each remaining point.

Pins carry scalars, bounds, points or instances. The compiler validates even unused calls, names both ends of a type mismatch and reports cycles through nested subgraphs.

## Regenerate only what changed

1. Call `plan.Cells(seed, size, region)` with a positive cell size. It includes every full cell overlapping the X/Z region, up to 65,536 cells.
2. Call `cells.Update(ctx, workers)` to generate them. The order of the cells and the number of workers do not change the result. A worker count below one uses `GOMAXPROCS`. Read a single cell with `At` or merge all cells in row order with `Result`.
3. Replace a constant with `Set` using its full node path and the original type. Keep its slices unchanged. Call `Update` again. A failed or cancelled update leaves the previous results intact and the pending edits ready to retry.

Set an operation's `Reach` to the distance on X and Z that it needs to read beyond a cell. For example, with a reach of one, a point just outside the grid can affect a cell at its edge. Each output point still belongs to just one cell. [The cell tests](cells_test.go) compare different schedules with a whole-layout run. Use `Plan.Run` for operations that reduce points or instances to a scalar or bounds.

## Trace a placement

[Trace a placement](trace_test.go) with `Plan.Trace(ctx, seed, TraceQuery{Output: "forest", Index: 0, Limit: 256})`. Use `Cells.Trace(ctx, cell, query)` for a cell-local index with pending constants. Replay evaluates only dependencies of the named output. The limit counts node and pin records together (1 to 65536). It does not limit temporary evaluation buffers. Each node records a typed `Value.Hash()`, and the selected path records the point before and after each operation. Custom operations that consume spatial inputs can provide `Op.Origin`. Without a known mapping the trace stops at `UnknownAt`.

Use `before.FirstMove(after)` for the same placement at the same index, seed and cell. Confirm identity separately when membership or ordering changes. Use `Cells.Fork()` to stage multiple changes before publishing a successful batch.

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test ./...
```

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. Each module has its own [version](VERSION) and tag. The [SDK](https://trogonengine.github.io/docs/trogon/) tests updates before it adopts them. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

[MIT](LICENSE).
