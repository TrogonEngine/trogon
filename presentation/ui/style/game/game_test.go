package game_test

import (
	"math"
	"testing"

	"image/color"

	"github.com/trogonengine/trogon/presentation/ui/style"
	"github.com/trogonengine/trogon/presentation/ui/style/game"
	"github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func luminance(c color.NRGBA) float64 {
	f := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= .04045 {
			return x / 12.92
		}
		return math.Pow((x+.055)/1.055, 2.4)
	}
	return .2126*f(c.R) + .7152*f(c.G) + .0722*f(c.B)
}

func contrast(a, b color.NRGBA) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

// over composites a translucent fill on an opaque backdrop.
func over(c, back color.NRGBA) color.NRGBA {
	f := func(a, b uint8) uint8 { return uint8((int(a)*int(c.A) + int(b)*(255-int(c.A))) / 255) }
	return color.NRGBA{f(c.R, back.R), f(c.G, back.G), f(c.B, back.B), 255}
}

var states = []style.State{0, style.Hovered, style.Focused, style.Pressed, style.Pressed | style.Hovered | style.Focused}

// A HUD is read over any frame, so the labels must stay legible when the
// scene behind a translucent fill is black and when it is white.
func TestLegibleOverAnyScene(t *testing.T) {
	theme := game.Default()
	panel := theme.Style(game.Panel, false, 0)
	for _, scene := range []color.NRGBA{{A: 255}, {255, 255, 255, 255}} {
		for _, edge := range []color.NRGBA{panel.Fill.Top, panel.Fill.Bottom} {
			back := over(edge, scene)
			for _, key := range []string{"", game.Title, game.Value, game.Panel} {
				if c := contrast(theme.Style(key, false, 0).Text.Color, back); c < 4.5 {
					t.Errorf("%q on a panel over %v: contrast %.1f", key, scene, c)
				}
			}
		}
		for _, key := range []string{"", game.Primary} {
			for _, state := range states {
				s := theme.Style(key, true, state)
				for _, edge := range []color.NRGBA{s.Fill.Top, s.Fill.Bottom} {
					if c := contrast(s.Text.Color, over(edge, scene)); c < 4.5 {
						t.Errorf("button %q state %b over %v: contrast %.1f", key, state, scene, c)
					}
				}
			}
		}
	}
}

func TestStates(t *testing.T) {
	theme := game.Default()
	for _, key := range []string{"", game.Primary, game.Slot} {
		normal, hover, down := theme.Style(key, true, 0), theme.Style(key, true, style.Hovered), theme.Style(key, true, style.Pressed|style.Hovered)
		if normal.Fill == hover.Fill || hover.Fill == down.Fill || normal.Fill == down.Fill {
			t.Fatal("no feedback", key)
		}
		if theme.Style(key, true, style.Focused).Border != theme.Ring {
			t.Fatal("no focus ring", key)
		}
		off := theme.Style(key, true, style.Disabled)
		if off == normal || off != theme.Style(key, true, style.Disabled|style.Hovered|style.Focused|style.Pressed) {
			t.Fatal("disabled", key)
		}
	}
	// A widget without an action never responds to input.
	for _, key := range []string{"", game.Primary, game.Title, game.Value, game.Panel, game.Meter, game.MeterFill, game.Slot} {
		if theme.Style(key, false, 0) != theme.Style(key, false, style.Hovered|style.Focused|style.Pressed) {
			t.Fatal("static widget changed", key)
		}
	}
	if theme.Style("", false, 0) != theme.Style("unknown", false, 0) || theme.Style("", true, 0) != theme.Style("unknown", true, 0) {
		t.Fatal("unknown key")
	}
	theme.Button.Base.Radius = 99
	if game.Default().Button.Base.Radius == 99 {
		t.Fatal("global theme mutation")
	}
}

// The Studio tokens promise their text colours on every surface.
func TestStudioContrast(t *testing.T) {
	for _, surface := range []uint32{studio.Edge, studio.Coal, studio.Rail, studio.Steel} {
		for _, text := range []uint32{studio.Bright, studio.Soft, studio.Quiet, studio.Jade, studio.Good, studio.Warn, studio.Danger, studio.Violet, studio.AxisX, studio.AxisY, studio.AxisZ} {
			if c := contrast(style.RGB(text), style.RGB(surface)); c < 4.5 {
				t.Errorf("%06x on %06x: contrast %.1f", text, surface, c)
			}
		}
	}
	for _, pair := range [][2]uint32{{studio.OnOrange, studio.Orange}, {studio.Jade, studio.Selected}, {studio.Bright, studio.Selected}, {studio.Bright, studio.Raised}} {
		if c := contrast(style.RGB(pair[0]), style.RGB(pair[1])); c < 4.5 {
			t.Errorf("%06x on %06x: contrast %.1f", pair[0], pair[1], c)
		}
	}
}
