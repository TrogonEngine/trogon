# Get started with Trogon Audio

Play WAV files and PCM streams from Go without cgo. For game mixing, see [mixer](../mixer/). For sound in 3D space, see [audio3d](../audio3d/).

[Documentation](https://trogonengine.github.io/docs/audio/) · [All modules](https://trogonengine.github.io/docs/#modules) · Fork of [gogpu/audio](https://github.com/gogpu/audio)

## Install

```sh
go get github.com/trogonengine/trogon@main
```

Import `audio "github.com/trogonengine/trogon/audio/drivers"` to use the device API. Run the following example from the SDK root.

## Play a sound

```sh
go run ./examples/mixer/play_wav
```

It plays a [440 Hz tone](../../examples/mixer/play_wav/main.go). In your program, open `audio.NewContext()`, keep it open while playing and close it when done.

- `ctx.PlayWAV(data)` converts mono or stereo WAV to the output rate and layout.
- `ctx.NewPlayer(reader).Play()` expects PCM that already matches both.

## Output drivers

| Platform | Driver |
| --- | --- |
| [Windows](docs/wasapi.md) | WASAPI |
| macOS and [iOS](docs/ios.md) | Core Audio Queue Services |
| Linux amd64 and arm64 | `libpulse.so.0` with PulseAudio or PipeWire-Pulse |
| [Android](docs/android.md) | AAudio preview on arm64, API 29+ |
| [Browser](docs/webaudio.md) | Web Audio after user activation |
| [FreeBSD](docs/freebsd.md) and [Plan 9](docs/plan9.md) | Opt in to PulseAudio or `/dev/audio` respectively |

Other targets default to silence. Use [host callbacks](host/README.md) when your application owns the device, or `audio.WithDriver(&audio.NullDriver{})` for headless tests.

## Documentation

- [Examples](../../examples/mixer)
- [Contributing](../../CONTRIBUTING.md)

## License

[MIT](LICENSE) · GoGPU contributors.
