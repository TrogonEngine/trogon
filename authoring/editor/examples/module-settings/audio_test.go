package main

import (
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
)

func TestAudioPriority(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  launch.AudioConfig
		want int
		all  bool
	}{
		{"one", launch.AudioConfig{Voices: 1, SampleRate: 22050, Channels: 1}, 1, false},
		{"constrained", launch.AudioConfig{Voices: 16, SampleRate: 24000, Channels: 2}, 16, false},
		{"exact", launch.AudioConfig{Voices: 64, SampleRate: 44100, Channels: 1}, 64, true},
		{"spare", launch.AudioConfig{Voices: 128, SampleRate: 96000, Channels: 2}, 64, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := measureAudio(tc.cfg)
			want := audioReport{Submitted: 64, Mixed: tc.want, PriorityAudible: true, LowAudible: tc.all}
			if err != nil || got != want {
				t.Fatalf("got %+v, want %+v, err=%v", got, want, err)
			}
		})
	}
	if _, err := measureAudio(launch.AudioConfig{}); err == nil {
		t.Fatal("accepted invalid mixer settings")
	}
}

func TestProjectAudioBudget(t *testing.T) {
	for profile, want := range map[string]int{"": 32, "Compact": 8} {
		f, err := project.ReadProfile(".", profile)
		if err != nil {
			t.Fatal(err)
		}
		r, err := launch.ReportFor(f.Values, "linux", nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := measureAudio(r.Audio)
		if err != nil || got.Mixed != want || !got.PriorityAudible || got.LowAudible {
			t.Fatalf("profile %q: %+v, err=%v", profile, got, err)
		}
	}
}
