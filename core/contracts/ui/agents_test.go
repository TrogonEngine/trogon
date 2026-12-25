package ui

import (
	"image"
	"testing"
)

func TestAgentBar(t *testing.T) {
	p := Editor{Width: 1440, Height: 900}
	if c := p.Controls(); !c.AgentBar.Empty() || !c.AgentPause.Empty() {
		t.Fatalf("bar without agents: %v %v", c.AgentBar, c.AgentPause)
	}
	p.Agents = &AgentBar{Name: "claude"}
	for _, size := range []image.Point{{1440, 900}, {1024, 720}, {960, 660}} {
		for _, empty := range []bool{false, true} {
			p.Width, p.Height, p.Empty = size.X, size.Y, empty
			c, view := p.Controls(), p.Dock.Viewport(size.X, size.Y)
			if c.AgentPause.Empty() || !c.AgentPause.In(c.AgentBar) || !c.AgentBar.In(view) {
				t.Errorf("%v empty=%v: bar %v, button %v, viewport %v", size, empty, c.AgentBar, c.AgentPause, view)
			}
		}
	}
	// Raised, it leaves the proposal's buttons free.
	p.Width, p.Height, p.Empty, p.Agents.Raised = 1440, 900, false, true
	if b, bar := p.MissionControls(), p.Controls().AgentBar; bar.Overlaps(b.Accept) || bar.Overlaps(b.Reject) || b.Accept.Empty() {
		t.Errorf("bar %v over the proposal's buttons %v %v", bar, b.Accept, b.Reject)
	}
	p.Playing = true
	if c := p.Controls(); !c.AgentBar.Empty() {
		t.Errorf("bar during Play: %v", c.AgentBar)
	}
	p.Playing, p.Width = false, 600
	if c := p.Controls(); !c.AgentBar.Empty() || !c.AgentPause.Empty() {
		t.Errorf("bar in a cramped viewport: %v", c.AgentBar)
	}
}
