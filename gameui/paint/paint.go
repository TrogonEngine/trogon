// Package paint composites Game UI frames with Trogon styles on an RGBA surface.
// The game owns the input state, text renderer and target for each player.
package paint

import (
	"fmt"
	"image"
	"math"

	"github.com/trogonengine/trogon/gameui"
	"github.com/trogonengine/ui/style"
	"github.com/trogonengine/ui/style/studio"
)

// Input identifies controls by widget ID, even when several share an action.
// Empty IDs select nothing. Disabled items ignore interaction.
type Input struct {
	Hovered, Focused, Pressed gameui.ID
}

func (in Input) state(item gameui.Item) style.State {
	if item.Disabled {
		return style.Disabled
	}
	if item.Action == "" {
		return 0
	}
	var state style.State
	if item.ID == in.Hovered {
		state |= style.Hovered
	}
	if item.ID == in.Focused {
		state |= style.Focused
	}
	if item.ID == in.Pressed {
		state |= style.Pressed
	}
	return state
}

// Painter configures optional host services. The zero value draws Studio
// controls without labels.
type Painter struct {
	Materials style.Materials

	// Resolve overrides the Studio style in logical units before scaling.
	// Items with no text, action or style are transparent layout containers.
	Resolve func(item gameui.Item, state style.State, base style.Style) style.Style

	// Text paints a label in physical pixels. dst is a borrowed subimage
	// clipped to the visible item. Align to the original bounds, including
	// any part outside dst, and apply s.Padding when placing the text.
	Text func(dst *image.RGBA, bounds image.Rectangle, item gameui.Item, s style.Style)
}

// Draw composites in frame order over dst using viewport coordinates.
// It leaves earlier controls painted if a later control fails.
func (p Painter) Draw(dst *image.RGBA, frame *gameui.Frame, in Input) error {
	if dst == nil || frame == nil {
		return fmt.Errorf("paint: expected a destination and frame")
	}
	theme := studio.Default()
	scale := frame.Viewport().Scale
	for item := range frame.Items() {
		if item.Action == "" && item.Text == "" && item.Style == "" {
			continue
		}
		clip := pixels(item.Clip)
		outer := pixels(frame.ParentClip(item.ID)).Intersect(dst.Bounds())
		if clip.Empty() || outer.Empty() {
			continue
		}
		bounds := pixels(item.Bounds)
		state := in.state(item)
		s := theme.Caption()
		if item.Action != "" {
			s = theme.Button(item.Style == "primary", state)
		}
		if p.Resolve != nil {
			s = p.Resolve(item, state, s)
		}
		s = s.Scale(scale)
		if err := style.Draw(dst, bounds, outer, s, p.Materials); err != nil {
			return fmt.Errorf("paint widget %q: %w", item.ID, err)
		}
		clip = clip.Intersect(dst.Bounds())
		if p.Text != nil && item.Text != "" && !clip.Empty() {
			p.Text(dst.SubImage(clip).(*image.RGBA), bounds, item, s)
		}
	}
	return nil
}

// Include a pixel exactly when Frame.Hit includes its center. Saturate
// extreme off-screen coordinates before converting or subtracting edges.
func pixels(r gameui.Rect) image.Rectangle {
	const limit = math.MaxInt / 4
	edge := func(v float64) int { return int(math.Ceil(min(float64(limit), max(-float64(limit), v-.5)))) }
	return image.Rect(edge(r.Left), edge(r.Top), edge(r.Right), edge(r.Bottom))
}
