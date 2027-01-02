package null_test

import (
	"testing"

	"github.com/trogonengine/trogon/audio/mixer"
	"github.com/trogonengine/trogon/audio/mixer/null"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// Exercise the device as an external game would, with an advance that
// crosses two callback boundaries and ends on a single stereo frame.
func TestOfflineLoopAcrossPartialCallbacks(t *testing.T) {
	format := audio.Format{Rate: 48000, Channels: 2}
	m := mixer.New(format, 1)
	clip := &audio.Clip{
		Format:    audio.Format{Rate: format.Rate, Channels: 1},
		PCM:       []float32{0, .125, .25, .5},
		LoopStart: 1, LoopEnd: 4,
	}
	if !m.Submit(audio.Command{ID: 1, Kind: audio.Play, Sound: audio.Sound{Clip: clip, Bus: audio.SFX, Gain: 1}}) {
		t.Fatal("play queue full")
	}

	var device null.Device
	var pcm []float32
	if err := device.Start(format, func(buf []float32) {
		m.Render(buf)
		pcm = append(pcm, buf...)
	}); err != nil {
		t.Fatal(err)
	}
	device.Advance(513)
	device.Advance(2)
	if err := device.Close(); err != nil {
		t.Fatal(err)
	}
	device.Advance(8)
	if device.Frames != 515 || len(pcm) != 515*format.Channels {
		t.Fatalf("got %d frames and %d samples, want 515 and 1030", device.Frames, len(pcm))
	}
	// Skip the voice fade-in. Every sample, including the final partial
	// callback, must preserve the original clip phase in both channels.
	for frame := 300; frame < 515; frame++ {
		want := clip.PCM[1+(frame-1)%3]
		if l, r := pcm[2*frame], pcm[2*frame+1]; l != want || r != want {
			t.Fatalf("frame %d got (%v, %v), want %v in both channels", frame, l, r, want)
		}
	}
}
