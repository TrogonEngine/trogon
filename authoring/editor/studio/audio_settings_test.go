package studio

import (
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
)

func TestAudioMixerPanel(t *testing.T) {
	e, click := projectPanel(t)
	e.modules = launch.PlayerPages()
	open := func() {
		t.Helper()
		click("project")
		click("settings/settings")
		click("project/modules")
		// Module pages can span several screens as graphics controls grow.
		for _, letter := range "Audio" {
			e.searchText(letter)
		}
		click("project/choose/Audio mixer")
	}
	const field = "project/module/audio.mixer/"
	open()
	click(field + "voices/choose")
	click("project/choose/8")
	click(field + "sample_rate/choose")
	click("project/choose/24000 Hz")
	click("project/target")
	click("project/choose/Linux")
	click(field + "channels/choose")
	click("project/choose/Mono")
	click("project/apply")

	// Read the project from disk, as an independent game host would.
	check := func(target string, channels int, source string) {
		t.Helper()
		f, err := project.ReadSettings(e.root)
		if err != nil {
			t.Fatal(err)
		}
		r, err := launch.ReportFor(f.Values, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		want := launch.AudioConfig{Voices: 8, SampleRate: 24000, Channels: channels}
		if r.Audio != want || r.Fields["audio.mixer/channels"].Source != source ||
			r.Fields["audio.mixer/voices"].Source != "Project" || r.Fields["audio.mixer/sample_rate"].Source != "Project" {
			t.Fatalf("%s: audio=%+v fields=%+v", target, r.Audio, r.Fields)
		}
	}
	check("linux", 1, "linux")
	check("windows", 2, "Default")

	open()
	click("project/target")
	click("project/choose/Linux")
	click(field + "channels/inherit")
	click("project/cancel")
	check("linux", 1, "linux")

	open()
	click("project/target")
	click("project/choose/Linux")
	click("settings/section-reset")
	click("project/apply")
	check("linux", 2, "Default")
}
