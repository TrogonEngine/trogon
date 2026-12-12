package ui

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/contracts/ui"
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
