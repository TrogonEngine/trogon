"released by GC" warnings go to the global slog logger, ignoring wgpu.SetLogger

**Version:** wgpu v0.35.6, any backend (reproduced with the software backend).

**What happens.** The documentation of `SetLogger` says "By default, wgpu produces no log output" (`logger.go`). But a buffer or bind group that is garbage collected without `Release()` logs a warning through `slog.Default()` (`internal/resource/buffer.go:336`, `internal/resource/bind_native.go:344`). An application cannot silence or redirect it with `wgpu.SetLogger`, and by default it is printed to stderr.

**Reproduction:**

```go
var global, own bytes.Buffer
slog.SetDefault(slog.New(slog.NewTextHandler(&global, nil)))
wgpu.SetLogger(slog.New(slog.NewTextHandler(&own, nil)))

// ... create an instance, adapter and device (any backend) ...
for range 4 {
	dev.CreateBuffer(&wgpu.BufferDescriptor{Size: 64, Usage: wgpu.BufferUsageCopyDst}) // never released
}
for range 5 {
	runtime.GC()
	time.Sleep(50 * time.Millisecond)
}
fmt.Println(own.Len())     // 0
fmt.Print(global.String()) // four lines: level=WARN msg="wgpu: Buffer released by GC (missing explicit Release)"
```

**Expected.** The warning goes through the logger given to `SetLogger` (the same one `hal.Logger()` uses), so that the default is silent, as documented.

The warning itself is useful; this is only about where it goes.

*This report was prepared with help from an AI coding assistant; the output is from a real run.*
