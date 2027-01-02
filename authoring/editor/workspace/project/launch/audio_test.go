package launch

import (
	"encoding/json"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

func TestAudioPage(t *testing.T) {
	page := AudioPage()
	if err := page.Check(); err != nil {
		t.Fatal(err)
	}
	fields, err := page.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if got := audioConfig(fields); got != (AudioConfig{Voices: 32, SampleRate: 48000, Channels: 2}) {
		t.Fatal(got)
	}
	for _, raw := range []string{`{"voices":0}`, `{"voices":3}`, `{"voices":129}`, `{"sample_rate":10}`, `{"channels":6}`} {
		if _, err := page.Resolve(module.Layer{Values: module.Values{page.ID: json.RawMessage(raw)}}); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	for _, cfg := range []AudioConfig{
		{Voices: 129, SampleRate: 48000, Channels: 2},
		{Voices: 32, SampleRate: -1, Channels: 2},
		{Voices: 32, SampleRate: 48000, Channels: 0},
	} {
		if m, err := cfg.NewMixer(); err == nil || m != nil {
			t.Fatalf("constructed invalid mixer for %+v", cfg)
		}
	}
}

type audioProbe struct{ rate, frames int }

func (p *audioProbe) Next(rate int) (float32, float32, bool) {
	p.rate = rate
	p.frames++
	return 0.1, 0.1, false
}

func TestAudioMixerOutputAndPriority(t *testing.T) {
	page := AudioPage()
	for _, channels := range []int{1, 2} {
		var overrides module.Values
		if err := page.Set(&overrides, "channels", channels); err != nil {
			t.Fatal(err)
		}
		fields, err := page.Resolve(
			module.Layer{Source: "Project", Values: module.Values{page.ID: json.RawMessage(`{"voices":1,"sample_rate":44100}`)}},
			module.Layer{Source: "Device", Platform: true, Values: overrides},
		)
		if err != nil {
			t.Fatal(err)
		}
		m, err := audioConfig(fields).NewMixer()
		if err != nil {
			t.Fatal(err)
		}
		var probe audioProbe
		for id, sound := range []audio.Sound{
			{Bus: audio.SFX, Gain: 1, Clip: &audio.Clip{Format: audio.Format{Rate: 44100, Channels: 1}, PCM: []float32{0.25}, LoopEnd: 1}},
			{Bus: audio.Voice, Gain: 0.1, Priority: 1, Clip: &audio.Clip{Stream: &probe}},
		} {
			if !m.Submit(audio.Command{Kind: audio.Play, ID: uint32(id + 1), Sound: sound}) {
				t.Fatal("mixer rejected command")
			}
		}
		buf := make([]float32, 512*channels)
		m.Render(buf)
		if m.Mixed() != 1 || m.Audible(1) || !m.Audible(2) || m.Dropped() != 0 {
			t.Fatal("higher-priority voice should be the only audible sound")
		}
		if probe.rate != 44100 || probe.frames != 512 || buf[len(buf)-1] == 0 {
			t.Fatalf("%d channels: %+v last sample %v", channels, probe, buf[len(buf)-1])
		}
	}
}
