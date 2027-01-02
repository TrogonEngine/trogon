# Get started with Trogon Audio3D


Turn mono sounds into stereo, [headphone](https://trogonengine.github.io/docs/audio3d/binaural/) or [surround](https://trogonengine.github.io/docs/audio3d/surround/) audio that follows a position in the world. Your program handles decoding, sample rates and playback.

[All modules](https://trogonengine.github.io/docs/modules/) · [Changelog](https://trogonengine.github.io/docs/changelogs/audio3d/)

## Install

Use Go 1.27.0 or later. To follow this guide against the current main branch, run this command inside your Go module.

```sh
go get github.com/trogonengine/trogon/mixer/audio3d@main
```

## Place a sound

Create one headphone renderer per mono source. Use 48 kHz for both input and output in this example.

```go
import (
	"github.com/trogonengine/trogon/mixer/audio3d"
	"github.com/trogonengine/trogon/mixer/audio3d/binaural"
)

func place(footsteps audio3d.Reader) (*audio3d.Voice, error) {
	headphones, err := binaural.New(48000)
	if err != nil {
		return nil, err
	}
	listener := audio3d.Listener{}
	cue, err := listener.Locate(audio3d.Point{Position: audio3d.Vec3{X: 3, Z: -4}, Gain: 0.8})
	if err != nil {
		return nil, err
	}
	return audio3d.NewVoice(footsteps, headphones, cue)
}
```

Call `voice.ReadFloat32s(mix)` with a buffer of 1,024 floats for 512 stereo frames. It returns the number of interleaved samples written and an error.

- Positions use metres and angles use radians. Zero gain is silent. See [positioning](https://trogonengine.github.io/docs/audio3d/positioning/).
- Call `SetCue` as it moves.
- For a moving source, put a [DopplerReader](https://trogonengine.github.io/docs/audio3d/doppler/) before the renderer.
- To mix by hand, clear the interleaved buffer once, mix every voice, then limit the output.

## Try it

From the repository root, run the [playback test](playback_test.go) with a generated tone.

```sh
go test -v -run '^TestSpatialPlayback$' ./mixer/audio3d
```

[GPL v3](../../LICENSE).
