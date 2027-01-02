package audioscan

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

func TestLoudnessDecoderBlocks(t *testing.T) {
	// Non-integral 100 ms segments and blocks that split every analysis window.
	for _, channels := range []int{1, 2} {
		f := audio.Format{Rate: 22051, Channels: channels}
		pcm := make([]float32, channels*(f.Rate*3+127))
		for i := range pcm {
			pcm[i] = float32(.12 * math.Sin(2*math.Pi*997*float64(i/channels)/float64(f.Rate)))
		}
		want, err := IntegratedLUFS(&audio.Clip{Format: f, PCM: pcm})
		if err != nil {
			t.Fatal(err)
		}
		for _, frames := range []int{1, 127, 2048, 4095, 11025} {
			m, err := NewLoudnessMeter(f)
			if err != nil {
				t.Fatal(err)
			}
			step := frames * channels
			for i := 0; i < len(pcm); i += step {
				if err := m.Add(pcm[i:min(i+step, len(pcm))]); err != nil {
					t.Fatal(err)
				}
			}
			got, err := m.Integrated()
			if err != nil || got != want || len(m.blocks) != 27 {
				t.Fatal(f, frames, got, want, len(m.blocks), err)
			}
		}
	}
}

func TestLoudnessRejectsPartialAndInvalidSamples(t *testing.T) {
	if _, err := NewLoudnessMeter(audio.Format{}); err == nil {
		t.Fatal("zero format")
	}
	for _, bad := range [][]float32{{1}, {1, float32(math.NaN())}, {float32(math.Inf(1)), 0}} {
		m, err := NewLoudnessMeter(audio.Format{Channels: 2, Rate: 48000})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Add(bad); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestIntegratedLUFS(t *testing.T) {
	for _, rate := range []int{16000, 44100, 48000, 96000} {
		for channels := 1; channels <= 2; channels++ {
			c := &audio.Clip{Format: audio.Format{Rate: rate, Channels: channels}, PCM: make([]float32, rate*channels*4)}
			if _, err := IntegratedLUFS(c); err == nil {
				t.Fatal("silent programme")
			}
			for i := range rate * 4 {
				gain := .125
				if i >= 2*rate {
					gain = .00125
				}
				for k := range channels {
					c.PCM[i*channels+k] = float32(gain * math.Sin(2*math.Pi*997*float64(i)/float64(rate)))
				}
			}
			got, err := IntegratedLUFS(c)
			// 17 full blocks and three transitions, then quiet blocks excluded
			// by the relative gate. Equal channels add 3.01 LU.
			want := -21.07 + 10*math.Log10(18.5/20*float64(channels))
			if err != nil || math.Abs(got-want) > .06 {
				t.Fatal(rate, channels, got, want, err)
			}
		}
	}
}
