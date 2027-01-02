# Host-driven audio

Use `github.com/trogonengine/trogon/mixer/drivers/host` when your application supplies the device, clock and output buffer.

```go
output := host.New(48000, 2)
ctx, err := audio.NewContext(audio.WithDriver(output),
    audio.WithSampleRate(48000), audio.WithChannels(2))
if err != nil {
    return err
}
ctx.NewPlayer(pcm).Play()
```

Match the host and context formats. Here `pcm` supplies little-endian interleaved float32 stereo at 48 kHz. The driver performs no conversion.

- Call `output.Callback(buffer)` once per block with a separate writable slice. For 256 stereo frames, pass 512 samples.
- It returns the valid sample count and any error. Submit the full block, including silence after short reads. Invalid or concurrent pulls return silence and an error.
- Keep source reads fast. Never call `Stop` or `Close` inside a read because both wait for it to finish.
- Unregister the callback before reusing the driver. Call `ctx.Close()` when done.
