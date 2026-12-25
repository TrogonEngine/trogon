# Position a point source

The zero listener faces negative Z. It treats positive X as right and positive
Y as up. Positions use metres. Positive azimuth turns right. The two listener
orientation vectors can be scaled and slightly skewed. A degenerate basis
returns an error.

```go
listener := audio3d.Listener{}
point := audio3d.Point{
    Position: audio3d.Vec3{X: 2, Z: -2},
    Gain: 0.8, Reference: 1, Limit: 20,
}
cue, err := listener.Locate(point)
if err != nil {
    return err
}
voice, err := audio3d.NewVoice(mono, &audio3d.Stereo{}, cue)
if err != nil {
    return err
}
driver.SetSource(voice)
```

Here mono is a single-channel float32 reader at the output rate. The driver
is an open stereo device, for example a gogpu/audio Driver. Call Locate and
SetCue as poses change. The reader returns interleaved sample counts and
flushes a renderer implementing TailFrames at EOF. Keep level headroom and
limit the final sum when mixing several sources.

For a custom mixer use Stereo.Mix directly on each mono block. It interpolates
changes over that block. Left and right gains follow equal power for a steady
cue. The first block after Reset takes the requested position immediately.
This panner gives front and rear sources at the same lateral angle the same
image. Distance gain halves each time distance doubles beyond Reference,
with a smooth fade over the final tenth of the range up to Limit.
