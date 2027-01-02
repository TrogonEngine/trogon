// Package studio defines Trogon Studio's design tokens: neutral charcoal
// surfaces, so that the chrome does not tint how a scene's colours read,
// with the two accents of the Trogon bird. Jade marks what is selected or
// focused. Ember marks the one primary action. Nothing else uses them.
// Each host may copy and customize its theme without changing other screens.
package studio

import (
	"image"
	"image/color"

	"github.com/trogonengine/trogon/presentation/ui/style"
)

// Packed sRGB values are also usable by icon and text rasterizers.
const (
	// Surfaces, from the deepest to the nearest.
	Edge   = 0x0c0d0f // the gap behind panels
	Coal   = 0x131517 // wells: fields, tracks and the status bar
	Rail   = 0x1b1e21 // panels
	Steel  = 0x272b2f // controls
	Raised = 0x32373c // hovered controls
	Bevel  = 0x363b40 // control borders
	Seam   = 0x2a2e32 // hairlines between groups on one panel

	// Text. All three pass 4.5:1 on every surface up to Steel.
	Bright = 0xeef0f1
	Soft   = 0xc5cacf
	Quiet  = 0x9aa1a8

	Jade     = 0x45d6b5 // selection and focus
	Selected = 0x1f3f39 // the fill behind a selected row
	Orange   = 0xff8b2b // the primary action
	OnOrange = 0x241203 // text on Orange

	// Meaning, never decoration.
	Good   = 0x86cf8f
	Warn   = 0xf5b84a
	Danger = 0xff766a
	Violet = 0xb9a9f5 // locked or held by hand

	AxisX = 0xff7f76
	AxisY = 0x8fd081
	AxisZ = 0x7fb2ff
)

// Type sizes in logical pixels.
const (
	Caption = 11 // units, shortcuts and IDs
	Small   = 12 // dense rows and values
	Body    = 13 // controls and lists
	Title   = 16 // the name of the selected thing
)

// Theme stores reusable styles. Button resolves state on a copy.
type Theme struct {
	Action, Secondary, Label             style.Style
	Hover, ActionHover, Down, ActionDown style.Brush
	Ring, MutedBorder                    style.Stroke
	Muted                                style.Text
	Disabled                             style.Brush
}

// Default returns independent Studio tokens in logical pixels.
func Default() Theme {
	solid := func(c uint32) style.Brush { return style.Solid(style.RGB(c)) }
	border := func(c uint32, w float64) style.Stroke { return style.Stroke{Color: style.RGB(c), Width: w} }
	base := style.Style{
		Fill:    style.Brush{Top: style.RGB(0x2b2f34), Bottom: style.RGB(0x24282c)},
		Border:  style.Stroke{Color: style.RGB(0x41474d), Low: style.RGB(0x32373c), Width: 1},
		Radius:  6,
		Shadow:  style.Shadow{Color: color.NRGBA{A: 70}, Offset: image.Pt(0, 1), Blur: 3},
		Text:    style.Text{Color: style.RGB(Bright), Size: Body, Bold: true, Align: style.Center},
		Padding: image.Pt(10, 6),
	}
	primary := base
	primary.Fill = style.Brush{Top: style.RGB(0xff9940), Bottom: style.RGB(0xfb8122)}
	primary.Border = style.Stroke{Color: style.RGB(0xffbd80), Low: style.RGB(0xf08a3a), Width: 1}
	primary.Text.Color = style.RGB(OnOrange)
	muted := base.Text
	muted.Color = style.RGB(Quiet)
	return Theme{
		Action: primary, Secondary: base,
		Label: style.Style{Text: style.Text{Color: style.RGB(Bright), Size: Body}},
		Hover: solid(Raised), ActionHover: solid(0xffa14f),
		Down: solid(Coal), ActionDown: solid(0xe0741a),
		Ring: border(Jade, 2), MutedBorder: border(Seam, 1),
		Muted: muted, Disabled: solid(Rail),
	}
}

// Button combines a focus ring with either hover or pressed feedback.
// Press removes elevation. Disabled always suppresses interaction.
func (t Theme) Button(primary bool, state style.State) style.Style {
	base, hover, down := t.Secondary, t.Hover, t.Down
	if primary {
		base, hover, down = t.Action, t.ActionHover, t.ActionDown
	}
	flat := style.Shadow{}
	return base.Resolve(state,
		style.Rule{When: style.Hovered, Fill: &hover},
		style.Rule{When: style.Focused, Border: &t.Ring},
		style.Rule{When: style.Pressed, Fill: &down, Shadow: &flat},
		style.Rule{When: style.Disabled, Fill: &t.Disabled, Border: &t.MutedBorder, Text: &t.Muted, Shadow: &flat},
	)
}

// Field is the well of a text or number input.
func (t Theme) Field(state style.State) style.Style {
	s := style.Style{
		Fill:   style.Solid(style.RGB(Coal)),
		Border: style.Stroke{Color: style.RGB(0x2b3034), Low: style.RGB(Bevel), Width: 1}, Radius: 5,
		Inset:   style.Shadow{Color: color.NRGBA{A: 90}, Offset: image.Pt(0, 1), Blur: 3},
		Text:    style.Text{Color: style.RGB(Bright), Size: Small},
		Padding: image.Pt(8, 4),
	}
	hover := style.Stroke{Color: style.RGB(0x41474d), Low: style.RGB(0x4a5158), Width: 1}
	focus := style.Stroke{Color: style.RGB(Jade), Width: 1.5}
	off := style.Solid(style.RGB(Rail))
	return s.Resolve(state,
		style.Rule{When: style.Hovered, Border: &hover},
		style.Rule{When: style.Focused, Border: &focus},
		style.Rule{When: style.Disabled, Fill: &off, Border: &t.MutedBorder, Text: &t.Muted},
	)
}

// Caption returns the default label style.
func (t Theme) Caption() style.Style { return t.Label }
