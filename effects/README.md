# Trogon Effects

Create 2D and 3D particle effects that follow the simulation clock during playback and replay.

[Go packages](https://trogonengine.github.io/docs/guides/modules/#effects) · [All modules](https://trogonengine.github.io/docs/modules/) · [Changelog](https://trogonengine.github.io/docs/changelogs/effects/)

## Emit rising steam

Run this [example](emitter_test.go) from the `effects` folder with Go 1.27 or later.

```sh
go test -v -run '^ExampleEmitter_Append$' .
```

At tick 60 the emitter adds 32 billboards to the frame. The test checks the first particle’s height and opacity without a GPU.

[Install](GETTING_STARTED.md#install) · [Emit rising steam](GETTING_STARTED.md#emit-rising-steam) · [Light and shaders](GETTING_STARTED.md#light-and-shaders)
