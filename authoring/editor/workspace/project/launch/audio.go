package launch

import (
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/audio/mixer"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// AudioConfig describes the mixer's output format and active voice budget.
type AudioConfig struct {
	Voices     int `json:"voices"`
	SampleRate int `json:"sample_rate"`
	Channels   int `json:"channels"`
}

func voiceLimits() []int { return []int{1, 2, 4, 8, 16, 32, 64, 128} }
func sampleRates() []int { return []int{22050, 24000, 32000, 44100, 48000, 96000} }

// AudioPage is shared by Studio and game hosts that construct a mixer.
func AudioPage() module.Page {
	options := func(values []int) []module.Option {
		opts := make([]module.Option, len(values))
		for i, v := range values {
			opts[i].Value = v
		}
		return opts
	}
	return module.Page{
		ID: "audio.mixer", Label: "Audio mixer", ApplyAt: "Player launch",
		Fields: []module.Field{
			{ID: "voices", Label: "Voice limit", Help: "Mix this many sounds at once. Higher priorities take precedence.",
				PerPlatform: true, Default: 32, Options: options(voiceLimits())},
			{ID: "sample_rate", Label: "Sample rate", Help: "Set the output sample rate for the mixer.",
				PerPlatform: true, Default: 48000, Unit: "Hz", Options: options(sampleRates())},
			{ID: "channels", Label: "Output layout", Help: "Mix to one or two output channels.",
				PerPlatform: true, Default: 2, Options: []module.Option{{Value: 1, Label: "Mono"}, {Value: 2, Label: "Stereo"}}},
		},
	}
}

func audioConfig(fields map[string]module.Resolved) AudioConfig {
	return AudioConfig{
		Voices:     fields["voices"].Value.(int),
		SampleRate: fields["sample_rate"].Value.(int),
		Channels:   fields["channels"].Value.(int),
	}
}

// NewMixer constructs the mixer without opening an audio device. A live
// output device must use the same sample rate and channel count.
func (c AudioConfig) NewMixer() (*mixer.Mixer, error) {
	// A host can construct this config directly. Reject bad values before
	// passing them to mixer.New, which panics for invalid formats or limits.
	if !slices.Contains(voiceLimits(), c.Voices) || !slices.Contains(sampleRates(), c.SampleRate) || (c.Channels != 1 && c.Channels != 2) {
		return nil, fmt.Errorf("unsupported mixer settings: %d voices, %d Hz, %d channels", c.Voices, c.SampleRate, c.Channels)
	}
	return mixer.New(audio.Format{Rate: c.SampleRate, Channels: c.Channels}, c.Voices), nil
}
