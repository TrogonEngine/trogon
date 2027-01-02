package uiscreen

import (
	"os"
	"testing"
)

func TestReplayHUD(t *testing.T) {
	fs := os.DirFS("../../examples/minimal/screens")
	data, e := os.ReadFile("../../examples/minimal/screens/hud.preview.json")
	if e != nil {
		t.Fatal(e)
	}
	s, e := Capture(fs, "hud.screen", Scenario{Width: 800, Height: 600, Sample: data, Inputs: []Input{{Kind: "focus", ID: "use"}, {Kind: "accept"}}})
	if e != nil || len(s.Actions) != 1 || s.Focus != "use" {
		t.Fatal(e, s.Actions, s.Focus)
	}
	if _, e = CheckScenario(fs, "hud", s); e != nil {
		t.Fatal(e)
	}
	s.Inputs = s.Inputs[:1]
	if _, e = CheckScenario(fs, "hud", s); e == nil {
		t.Fatal("missed removed action")
	}
}
