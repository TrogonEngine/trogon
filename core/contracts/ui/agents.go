package ui

import "image"

// Halo rings what an agent selected or just changed in the scene.
type Halo struct {
	// Outline is a convex polygon in overlay pixels. It may reach outside
	// the viewport, where it is clipped.
	Outline [][2]float32
	// Label is the agent's name and what it just did, on one of its halos;
	// empty for no tag.
	Label string
	// Agent picks the colour, the same one for all of an agent's halos.
	Agent int
	// Strong marks a change that just happened over a plain selection.
	Strong bool
}

// AgentBar tells the human that agents work in the open document and
// carries the button that pauses them.
type AgentBar struct {
	// Name is the agent's, or a count of them; Detail what it does.
	Name, Detail string
	// Agent picks the colour, as in [Halo].
	Agent int
	// Paused turns the button into Resume. Otherwise the viewport's border
	// glows.
	Paused bool
	// Raised moves the bar above the buttons that decide on a proposal.
	Raised bool
}

// agentBar lays out the bar at the bottom of the viewport and its button.
// Both are empty without a bar or in a cramped viewport.
func (p *Editor) agentBar() (bar, pause image.Rectangle) {
	view := p.Dock.Viewport(p.Width, p.Height)
	if p.Agents == nil || view.Dx() < 240 || view.Dy() < 120 {
		return
	}
	// The width does not follow the text, which changes while the pointer
	// is on its way to the button.
	w, bottom := min(360, view.Dx()-24), view.Max.Y-16
	if p.Agents.Raised {
		bottom -= 56
	}
	x := (view.Min.X + view.Max.X - w) / 2
	bar = image.Rect(x, bottom-42, x+w, bottom)
	pause = image.Rect(bar.Max.X-95, bar.Min.Y+6, bar.Max.X-6, bar.Max.Y-6)
	return bar, pause
}
