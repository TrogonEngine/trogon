// Package game is the default look of a Trogon HUD or menu. It is drawn over
// a moving scene, so panels are translucent smoke that keeps text readable on
// bright and dark frames, and controls are larger than an editor's. A game
// that wants its own look copies the theme and changes it.
package game

import (
	"image"
	"image/color"

	"github.com/trogonengine/trogon/presentation/ui/style"
	"github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Style keys that Theme.Style knows. An unknown key gets the default of its
// kind: a button with an action, a caption without.
const (
	Primary   = "primary"    // the one main action of a screen
	Title     = "title"      // a screen or panel heading
	Value     = "value"      // a number that changes in play
	Panel     = "panel"      // a framed background
	Meter     = "meter"      // the track of a meter
	MeterFill = "meter.fill" // the filled part of a meter
	Slot      = "slot"       // an inventory cell
)

// Theme holds the base styles in logical pixels. Style resolves the state.
type Theme struct {
	Caption, Title, Value, Panel, Meter, MeterFill style.Style
	Slot, Button, Primary                          Control
	Ring                                           style.Stroke // keyboard and controller focus
}

// Control is a style with its fills for interaction.
type Control struct {
	Base        style.Style
	Hover, Down style.Brush
}

// Default returns an independent copy of the default theme.
func Default() Theme {
	smoke := func(c uint32, a uint8) color.NRGBA {
		n := style.RGB(c)
		n.A = a
		return n
	}
	blend := func(top, bottom color.NRGBA) style.Brush { return style.Brush{Top: top, Bottom: bottom} }
	// Light comes from above: a rim is bright along its top edge and almost
	// gone at the bottom.
	rim := func(top, low uint8) style.Stroke {
		return style.Stroke{Color: smoke(0xffffff, top), Low: smoke(0xffffff, low), Width: 1}
	}
	drop := func(a uint8, y int, blur float64) style.Shadow {
		return style.Shadow{Color: color.NRGBA{A: a}, Offset: image.Pt(0, y), Blur: blur}
	}
	text := func(c uint32, size float64, bold bool, to style.Align) style.Text {
		return style.Text{Color: style.RGB(c), Size: size, Bold: bold, Align: to}
	}
	button := style.Style{
		Fill: blend(smoke(0x4b5258, 238), smoke(0x383e44, 238)), Border: rim(58, 18), Radius: 8,
		Shadow: drop(100, 3, 8), Ambient: drop(90, 1, 2),
		Text: text(studio.Bright, 15, true, style.Center), Padding: image.Pt(16, 8),
	}
	primary := button
	primary.Fill = blend(style.RGB(0xffa548), style.RGB(0xfb7d20))
	primary.Border = style.Stroke{Color: style.RGB(0xffd2a1), Low: style.RGB(0xf99a4c), Width: 1}
	primary.Text.Color = style.RGB(studio.OnOrange)
	return Theme{
		Caption: style.Style{Text: text(studio.Soft, 14, false, style.Start)},
		Title:   style.Style{Text: text(0xffffff, 20, true, style.Start)},
		Value:   style.Style{Text: text(0xffffff, 14, true, style.Start), Padding: image.Pt(10, 2)},
		Panel: style.Style{
			Fill: blend(smoke(0x23272b, 222), smoke(0x16181b, 228)), Border: rim(44, 12), Radius: 14,
			Shadow: drop(120, 10, 32), Ambient: drop(80, 1, 3),
			Text: text(studio.Soft, 14, false, style.Start), Padding: image.Pt(16, 12),
		},
		Meter: style.Style{
			Fill: blend(smoke(0x050607, 200), smoke(0x0e1012, 200)), Border: rim(10, 34), Radius: 7,
			Inset: drop(150, 2, 5), Text: text(studio.Soft, 14, false, style.Start),
		},
		MeterFill: style.Style{
			Fill: blend(style.RGB(0xff7558), style.RGB(0xd23621)), Border: style.Stroke{Color: smoke(0xffffff, 90), Low: smoke(0xffffff, 0x10), Width: 1},
			Radius: 7, Text: text(0xffffff, 14, true, style.Start),
		},
		Slot: Control{
			Base: style.Style{
				Fill: blend(smoke(0x08090a, 165), smoke(0x16191c, 165)), Border: rim(16, 36), Radius: 8,
				Inset: drop(120, 2, 6), Text: text(studio.Bright, 13, false, style.Center), Padding: image.Pt(4, 2),
			},
			Hover: style.Solid(smoke(0x464c52, 200)), Down: style.Solid(smoke(0x0a0b0c, 220)),
		},
		Button: Control{Base: button,
			Hover: blend(smoke(0x5d656c, 242), smoke(0x484f55, 242)), Down: style.Solid(smoke(0x24282c, 242))},
		Primary: Control{Base: primary,
			Hover: blend(style.RGB(0xffbb70), style.RGB(0xff9440)), Down: style.Solid(style.RGB(0xe36d14))},
		Ring: style.Stroke{Color: style.RGB(0x6cf0d0), Width: 2.5},
	}
}

// Style resolves the style key of a widget. action tells whether the widget
// can be activated; only those respond to state.
func (t Theme) Style(key string, action bool, state style.State) style.Style {
	control := t.Button
	switch key {
	case Title:
		return t.Title
	case Value:
		return t.Value
	case Panel:
		return t.Panel
	case Meter:
		return t.Meter
	case MeterFill:
		return t.MeterFill
	case Slot:
		control = t.Slot
	case Primary:
		control = t.Primary
		if !action {
			return t.Caption
		}
	default:
		if !action {
			return t.Caption
		}
	}
	if !action {
		return control.Base
	}
	flat := style.Shadow{}
	off := control.Base.Text
	off.Color = style.RGB(studio.Quiet)
	offFill := t.Meter.Fill
	offRim := t.Meter.Border
	return control.Base.Resolve(state,
		style.Rule{When: style.Hovered, Fill: &control.Hover},
		style.Rule{When: style.Focused, Border: &t.Ring},
		style.Rule{When: style.Pressed, Fill: &control.Down, Shadow: &flat, Ambient: &flat},
		style.Rule{When: style.Disabled, Fill: &offFill, Border: &offRim, Text: &off, Shadow: &flat, Ambient: &flat},
	)
}
