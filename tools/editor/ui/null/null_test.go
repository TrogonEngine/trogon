package null

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

func TestPacketCopy(t *testing.T) {
	var h Host
	var host ui.Host = &h
	panel := ui.Panel{Title: "Zelador", Subtitle: "Válvulas", Focus: 1}
	panel.Add(ui.Item{Kind: ui.RichText, Text: "Primeira linha.\nSegunda linha."})
	panel.Add(ui.Item{Kind: ui.Button, Key: "dialogue.continue", Text: "Continuar"})
	var p ui.Packet
	if !p.Pack(panel) {
		t.Fatal("dialogue overflow")
	}
	p.Objective, p.Prompt, p.Carried, p.Subtitle, p.Caption, p.Fade = 1, 2, 3, 4, 5, 255
	want := p
	host.ShowPacket(&p)
	if !p.Pack(ui.Panel{Title: "New frame"}) {
		t.Fatal("next frame overflow")
	}
	if h.Packet != want || h.Panel != panel || h.Packet.Panel() != panel || !h.Packet.HasHUD() {
		t.Fatal("host lost the panel or HUD when the source packet changed")
	}
	host.Show(ui.Panel{})
	if h.Packet != (ui.Packet{}) || h.Panel != (ui.Panel{}) {
		t.Fatal("stale packet after hiding the panel")
	}
}

// Exercise the screen vocabulary independently of the game's current menu
// content. In particular, the pause panel can describe both save actions.
func TestScreenActions(t *testing.T) {
	var h Host
	var p ui.Packet
	for _, tc := range []struct {
		title string
		rows  []ui.Item
		want  []string
	}{
		{"Main", []ui.Item{
			{Kind: ui.Button, Key: "menu.new"},
			{Kind: ui.Button, Key: "menu.settings"},
			{Kind: ui.Button, Key: "menu.quit"},
		}, []string{"menu.new", "menu.settings", "menu.quit"}},
		{"Pause", []ui.Item{
			{Kind: ui.Button, Key: "pause.resume"},
			{Kind: ui.Button, Key: "menu.settings"},
			{Kind: ui.Button, Key: "pause.save"},
			{Kind: ui.Button, Key: "pause.saveQuit"},
			{Kind: ui.Button, Key: "menu.quit"},
		}, []string{"pause.resume", "menu.settings", "pause.save", "pause.saveQuit", "menu.quit"}},
		{"Loading", []ui.Item{
			{Kind: ui.Progress, Key: "loading.progress", Value: .5},
		}, []string{""}},
		{"Dialogue", []ui.Item{
			{Kind: ui.RichText, Key: "dialogue.greeting"},
			{Kind: ui.Button, Key: "dialogue.continue"},
		}, []string{"", "dialogue.continue"}},
		{"Video", []ui.Item{
			{Kind: ui.Toggle, Key: "video.Low"},
			{Kind: ui.Toggle, Key: "video.Default", Value: 1},
			{Kind: ui.Toggle, Key: "video.High"},
		}, []string{"video.Low", "video.Default", "video.High"}},
		{"Audio", []ui.Item{
			{Kind: ui.Slider, Key: "audio.master", Value: .8},
			{Kind: ui.Slider, Key: "audio.music", Value: .4},
			{Kind: ui.Slider, Key: "audio.sfx", Value: 1},
			{Kind: ui.Slider, Key: "audio.ui", Value: .5},
			{Kind: ui.Slider, Key: "audio.voice", Value: .9},
			{Kind: ui.Toggle, Key: "audio.mute"},
		}, []string{"audio.master", "audio.music", "audio.sfx", "audio.ui", "audio.voice", "audio.mute"}},
	} {
		panel := ui.Panel{Title: tc.title, Focus: -1}
		for _, row := range tc.rows {
			panel.Add(row)
		}
		if !p.Pack(panel) {
			t.Fatal(tc.title, "overflow")
		}
		h.ShowPacket(&p)
		if h.Panel != panel || h.Packet.HasHUD() {
			t.Fatal(tc.title, "unexpected panel or stale HUD")
		}
		for i, want := range tc.want {
			if got := h.Panel.Action(i); got != want {
				t.Fatalf("%s row %d: got %q, want %q", tc.title, i, got, want)
			}
		}
	}
}
