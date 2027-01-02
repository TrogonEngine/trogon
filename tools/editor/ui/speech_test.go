package ui

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

func TestSpeechLayout(t *testing.T) {
	var h Host
	p := ui.Panel{Title: "Operador", Focus: 1}
	p.Add(ui.Item{Kind: ui.RichText})
	p.Add(ui.Item{Kind: ui.Button, Text: "Continuar"})
	// Equal rune counts with quite different measured widths.
	for _, tc := range []struct {
		text  string
		lines int
	}{
		{"WWWWWWWWWW WWWWWWWWWW", 2},
		{"iiiiiiiiii iiiiiiiiii", 1},
		{"Só mais\num passo", 2},
		{"Está bem.", 1},
	} {
		p.Items[0].Text = tc.text
		var packet ui.Packet
		if !packet.Pack(p) {
			t.Fatal("packet")
		}
		h.ShowPacket(&packet)
		img := h.Image()
		height := 208 + 26*(tc.lines-1)
		if img.Bounds().Dx() != 400 || img.Bounds().Dy() != height || h.Hit(50, 94) != -1 || h.Hit(50, float32(height-60)) != 1 {
			t.Fatalf("%q: %v", tc.text, img.Bounds())
		}
		if n := testing.AllocsPerRun(100, func() { h.ShowPacket(&packet); h.Hit(50, 94) }); n != 0 || h.Image() != img {
			t.Fatalf("idle speech repainted or allocated: %v", n)
		}
	}
	// A wider non-wrapping control can make the speech fit on one line.
	p.Items[0].Text = "WWWWWWWWWW WWWWWWWWWW"
	p.Items[1].Text = strings.Repeat("W", 28)
	h.Show(p)
	if h.Image().Bounds().Dy() != 208 || h.Hit(50, 130) != 1 {
		t.Fatal("unnecessary line")
	}
}

// breakingShaper is fakeShaper for every text, with its own line breaks.
type breakingShaper struct {
	fakeShaper
	breaks []int
}

func (breakingShaper) NeedsShaping(s string) bool { return s != "" }
func (b breakingShaper) LineBreaks(string) []int  { return b.breaks }

// Text without spaces breaks where the shaper says, and only there.
func TestSpeechShaperBreaks(t *testing.T) {
	long := strings.Repeat("x", 60) // 480 px in 8 px cells
	var p ui.Panel
	p.Title = "t"
	p.Add(ui.Item{Kind: ui.RichText, Text: long})
	for _, tc := range []struct {
		breaks []int
		want   int
	}{
		{nil, 0},
		{[]int{10, 28, 55}, 28}, // the most even pair
	} {
		h := Host{Shaper: breakingShaper{breaks: tc.breaks}}
		h.Show(p)
		if h.speech[0] != tc.want {
			t.Errorf("breaks %v: second line at %d, want %d", tc.breaks, h.speech[0], tc.want)
		}
	}
}

// Every label of a menu and the HUD takes the shaped path when its text
// needs it: the toolkit's font has no glyphs for it.
func TestLabelsAreShaped(t *testing.T) {
	sh := &countingShaper{}
	h := Host{Shaper: sh}
	p := ui.Panel{Title: "!title", Subtitle: "!subtitle"}
	p.Add(ui.Item{Kind: ui.Button, Text: "!button"})
	p.Add(ui.Item{Kind: ui.RichText, Text: "!speech"})
	p.Add(ui.Item{Kind: ui.Button, Text: "plain"})
	h.Show(p)
	var prompt Prompt
	prompt.SetShaper(sh)
	prompt.Load([]string{"a"}, func(string, int, map[string]string) string { return "!hud" }, nil)
	for _, s := range []string{"!title", "!subtitle", "!button", "!speech", "!hud"} {
		if sh.rendered[s] == 0 {
			t.Errorf("%q was not drawn by the shaper", s)
		}
	}
	if sh.rendered["plain"] != 0 {
		t.Error("plain text took the shaped path")
	}
}

// countingShaper counts layouts of each text. Measuring lays a text out
// once, drawing once more.
type countingShaper struct {
	fakeShaper
	laid, rendered map[string]int
}

func (c *countingShaper) Layout(s string, size float64, bold bool) ui.TextLine {
	if c.laid == nil {
		c.laid, c.rendered = map[string]int{}, map[string]int{}
	}
	if c.laid[s]++; c.laid[s] > 1 {
		c.rendered[s]++
	}
	return c.fakeShaper.Layout(s, size, bold)
}
