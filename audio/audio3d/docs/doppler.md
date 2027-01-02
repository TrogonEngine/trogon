# Motion and pitch

Pass a mono source through a DopplerReader before positioning it. The source
and output use the same nominal sample rate. Prepare the reader and the voice
before starting the audio callback.

```go
listener := audio3d.Listener{}
point := audio3d.Point{Position: audio3d.Vec3{X: 10}, Gain: 1}
velocity := audio3d.Vec3{X: -20}
ratio, err := listener.Doppler(point, audio3d.Vec3{}, velocity, 0)
if err != nil {
    return err
}
moving, err := audio3d.NewDopplerReader(mono, ratio)
if err != nil {
    return err
}
cue, err := listener.Locate(point)
if err != nil {
    return err
}
voice, err := audio3d.NewVoice(moving, &audio3d.Stereo{}, cue)
if err != nil {
    return err
}
driver.SetSource(voice)
```

Update the positions and velocities on the control goroutine. Recompute
the ratio with Doppler and call moving.SetRatio. Update the spatial cue
separately with Locate and voice.SetCue. Use world-space velocities in
metres per second relative to the sound medium. For a unit vector from
listener to source, project each velocity onto that vector. The ratio is
(c + listener projection) / (c + source projection). Zero selects the default
sound speed of 343 m/s. The example raises a 440 Hz tone to about 467 Hz.

This model changes playback speed and duration. It treats coincident
points as stationary, limits each projection to ±0.99c and limits pitch
to one octave in either direction. It does not model propagation delay
or shock waves.

One audio goroutine reads each voice. A 128-sample ramp smooths ratio
changes across reads. A 32-tap windowed sinc uses 16 samples of lookahead
and lowers the cutoff as playback accelerates. Supply finite mono samples
in [-1, 1]. Filter overshoot is clipped to that range. The reader pulls
up to 256 samples per source read. Use a nonblocking, buffered source.
A zero count without an error ends playback with io.ErrNoProgress. EOF
or a source error accompanies the final valid output, with the remaining
buffer cleared. Construct a new reader to restart a source.

## Measured fly-by

[TestMovingSourceFlyby](../flyby_test.go) runs on the CPU with no device. A
listener walks forward at 10 m/s with c = 343 m/s. A 440 Hz source at
amplitude 0.5 approaches at 30 m/s, keeps pace with the listener, then passes
1.5 m to the side or straight through and departs. Pose, ratio and cue update
every 256 frames at 48 kHz. Pitch is counted over 0.5 s in each phase.

| Phase | 1.5 m offset, measured / expected | Through the listener, measured / expected |
| --- | --- | --- |
| Approach | 496.14 / 496.14 Hz | 496.23 / 496.23 Hz |
| Rest | 440.00 / 440.00 Hz | 440.00 / 440.00 Hz |
| Departure | 392.88 / 392.88 Hz | 392.82 / 392.82 Hz |

Every phase is within 0.01 cent of (c + vL·u) / (c + vS·u). The test
allows 1 cent. Across both runs the largest step per sample is 0.0295 and
the largest second difference is 0.0018, also at block seams. The test
allows 0.0025, below the peak of a 500 Hz tone. The stereo RMS over 50 ms
stays within 0.352 to 0.355 of a nominal 0.354, so the crossing has no gap.
Resampled mono output does not depend on the read size inside a control
block. Stereo cues ramp over each read, so stereo output does.
`BenchmarkMovingSourceFlyby` renders 3.5 s in about 5 ms on an i7-12700.
Device loss and reopening belong to the client.
