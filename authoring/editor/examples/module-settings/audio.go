package main

import (
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

type audioReport struct {
	Submitted, Mixed            int
	PriorityAudible, LowAudible bool
}

// A quiet voice cue competes with 63 louder effects. The first effect has
// the lowest priority, so it should be virtual whenever the budget is tight.
func measureAudio(cfg launch.AudioConfig) (audioReport, error) {
	m, err := cfg.NewMixer()
	if err != nil {
		return audioReport{}, err
	}
	const requests = 64
	clip := &audio.Clip{
		Format:  audio.Format{Rate: cfg.SampleRate, Channels: 1},
		PCM:     []float32{0, 0.005, 0.008, 0.005, 0, -0.005, -0.008, -0.005},
		LoopEnd: 8,
	}
	for id := uint32(1); id <= requests; id++ {
		sound := audio.Sound{Clip: clip, Gain: 1, Bus: audio.SFX, Priority: 1}
		switch id {
		case 1:
			sound.Priority = 0
		case requests:
			sound.Priority, sound.Gain, sound.Bus = 2, 0.125, audio.Voice
		}
		if !m.Submit(audio.Command{Kind: audio.Play, ID: id, Sound: sound}) {
			return audioReport{}, fmt.Errorf("mixer rejected sound %d", id)
		}
	}
	pcm := make([]float32, 512*cfg.Channels)
	m.Render(pcm)
	if m.Dropped() != 0 || slices.Max(pcm) <= 0 || slices.Min(pcm) >= 0 {
		return audioReport{}, errors.New("mixer dropped a command or failed to produce the test waveform")
	}
	result := audioReport{
		Submitted: requests, Mixed: m.Mixed(),
		PriorityAudible: m.Audible(requests), LowAudible: m.Audible(1),
	}
	if result.Mixed != min(cfg.Voices, requests) || !result.PriorityAudible || result.LowAudible != (cfg.Voices >= requests) {
		return result, fmt.Errorf("unexpected voice selection at limit %d: %+v", cfg.Voices, result)
	}
	return result, nil
}
