# Trogon audio drivers

Use `audio "github.com/trogonengine/trogon/mixer/drivers"` for device playback, recording and PCM streams. The [mixer](../) adds game voices, buses and spatial sound. The [host driver](host) connects an application that already owns the output device.

Native builds use [Trogon Go](https://github.com/TrogonEngine/trogon-go/tree/trogon/trogon) with the [SDK toolchain version](../../TROGON_GO_VERSION). Run `go test ./mixer/drivers/...` from the SDK root.

[Get started](GETTING_STARTED.md) · [Platform drivers](GETTING_STARTED.md#output-drivers)

These sources were integrated from [TrogonEngine/audio at e333498](https://github.com/TrogonEngine/audio/tree/e3334985e4ae67464d58f8c1a75c4d09bfc0050d). See the [MIT license](LICENSE).
