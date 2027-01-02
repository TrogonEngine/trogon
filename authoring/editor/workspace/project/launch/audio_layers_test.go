package launch_test

import (
	"encoding/json"
	"flag"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
)

func TestAudioLaunchLayers(t *testing.T) {
	root := t.TempDir()
	file, err := project.ReadSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	s := file.Values
	s.Modules = module.Values{"audio.mixer": json.RawMessage(`{"voices":64,"sample_rate":44100,"channels":1,"future":{"path":"/private/device"}}`)}
	compact := s.Snapshot()
	compact.Modules = module.Values{"audio.mixer": json.RawMessage(`{"voices":8}`)}
	s.Profiles = map[string]project.Profile{"Compact": compact}
	s.Platforms = map[string]module.Values{"linux": {"audio.mixer": json.RawMessage(`{"voices":4,"sample_rate":32000}`)}}
	if err := file.Save(s); err != nil {
		t.Fatal(err)
	}
	f, err := project.ReadProfile(root, "Compact")
	if err != nil {
		t.Fatal(err)
	}
	device := []string{"-device-profiles", "../../../examples/module-settings/devices.json", "-device-kind", "integrated-gpu"}
	for _, tc := range []struct {
		name, target                           string
		args                                   []string
		voices, rate, channels                 int
		voiceSource, rateSource, channelSource string
	}{
		{"profile", "windows", nil, 8, 44100, 1, "Profile Compact", "Project", "Project"},
		{"platform", "linux", nil, 4, 32000, 1, "linux", "linux", "Project"},
		{"inherited device", "linux", device, 16, 24000, 2, "Device constrained", "Device safe", "Device constrained"},
		{"launch", "linux", append(device, "-set", "audio.mixer/voices=2"), 2, 24000, 2, "Launch", "Device safe", "Device constrained"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var flags launch.PlayerFlags
			fs := flag.NewFlagSet("player", flag.ContinueOnError)
			flags.Register(fs)
			if err := fs.Parse(tc.args); err != nil {
				t.Fatal(err)
			}
			_, report, err := flags.Resolve(f.Values, tc.target)
			if err != nil {
				t.Fatal(err)
			}
			want := launch.AudioConfig{Voices: tc.voices, SampleRate: tc.rate, Channels: tc.channels}
			if report.Audio != want {
				t.Fatalf("audio=%+v want %+v", report.Audio, want)
			}
			for field, setting := range map[string]launch.Setting{
				"voices":      {Value: want.Voices, Source: tc.voiceSource, Enabled: true},
				"sample_rate": {Value: want.SampleRate, Source: tc.rateSource, Enabled: true},
				"channels":    {Value: want.Channels, Source: tc.channelSource, Enabled: true},
			} {
				if got := report.Fields["audio.mixer/"+field]; got != setting {
					t.Errorf("%s=%+v want %+v", field, got, setting)
				}
			}
			data, err := json.Marshal(report)
			if err != nil || strings.Contains(string(data), "private") || !slices.Equal(report.Unsupported, []string{"audio.mixer/future"}) {
				t.Fatal("expected only the unsupported field ID", report.Unsupported, err)
			}
		})
	}
}

func TestAudioRejectsInvalidUnselectedDevice(t *testing.T) {
	catalog := []byte(`{"fallback":"safe","profiles":[
		{"name":"safe"},
		{"name":"desktop","match":[{"kind":"desktop"}],"modules":{"audio.mixer":{"voices":3}}}
	]}`)
	_, _, _, err := launch.DeviceConfigFor(project.DefaultSettings(), "linux", nil, catalog, launch.Device{})
	if err == nil || !strings.Contains(err.Error(), "Device desktop") || !strings.Contains(err.Error(), "voices") {
		t.Fatalf("expected an invalid desktop voice limit, got %v", err)
	}
}
