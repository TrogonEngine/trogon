# Wait for work across frames

In a test with a running `*core.App`, request an asset and advance the simulation until loading completes.

```go
trogontest.FrameUntil(t, app, time.Second/60, "asset load", func() bool {
    return trogontest.AssetsLoaded(app)
})
```

Then assert the requested result. The helper yields to workers between frames and bounds the wait by elapsed time. Use `trogontest.Until` for a custom step, such as driving two applications.

The [asset test](frames_test.go) runs with a single logical processor. Run it from the SDK root.

```sh
go test ./testing/trogontest -run '^TestFrameUntilAssetsLoaded$'
```
