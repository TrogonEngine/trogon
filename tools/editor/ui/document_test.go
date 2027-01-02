package ui

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

func TestDocumentLayout(t *testing.T) {
	p := ui.Panel{Title: "Diário de turno", Subtitle: "1 / 3", Focus: -1, Document: ui.Document{Total: 6, Visible: 3}}
	for _, s := range []string{"Comece na bomba C.", "Procure o losango dourado", "na bomba a leste."} {
		p.Add(ui.Item{Text: s, Disabled: true})
	}
	for i, s := range []string{"Página anterior", "Próxima página", "Fechar livro"} {
		p.Add(ui.Item{Kind: ui.Button, Text: s, Disabled: i == 0})
	}
	var packet ui.Packet
	var host Host
	show := func() {
		t.Helper()
		if !packet.Pack(p) || packet.Panel() != p {
			t.Fatal("document packet round trip")
		}
		host.ShowPacket(&packet)
	}
	show()
	first := host.Image()
	for _, tc := range [][3]int{{128, 287, -1}, {259, 287, -1}, {260, 263, -1}, {260, 264, 4}, {483, 309, 4}, {484, 309, -1}, {492, 264, 5}, {715, 309, 5}, {715, 310, -1}, {716, 300, -1}} {
		if got := host.Hit(float32(tc[0]), float32(tc[1])); got != tc[2] {
			t.Fatal(tc, got)
		}
	}
	show()
	if host.Image() != first {
		t.Fatal("unchanged document repainted")
	}
	p.Document.Offset = 3
	show()
	last := host.Image()
	if first.RGBAAt(713, 122) != last.RGBAAt(713, 238) || first.RGBAAt(713, 122) == last.RGBAAt(713, 122) {
		t.Fatal("scroll thumb did not travel to bottom")
	}
	p.Hover(4)
	show()
	if bytes.Equal(last.Pix, host.Image().Pix) || last.RGBAAt(263, 282) == host.Image().RGBAAt(263, 282) {
		t.Fatal("hover missed next button")
	}
}
