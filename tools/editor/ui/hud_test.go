package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

var hudIconColor = color.RGBA{R: 238, G: 128, B: 60, A: 255}

func fixtureHUD() *Prompt {
	p := new(Prompt)
	icon := image.NewRGBA(image.Rect(4, 7, 36, 39))
	draw.Draw(icon, icon.Bounds(), image.NewUniform(hudIconColor), image.Point{}, draw.Src)
	p.Load([]string{"Objetivo: religue a bomba", "[E] Puxar alavanca", "É a última válvula.", "[Válvulas reiniciadas]", ""}, func(s string, _ int, _ map[string]string) string { return s }, []*image.RGBA{nil, icon})
	return p
}

func TestHUDCompositeRows(t *testing.T) {
	p := fixtureHUD()
	if p.ID("") != 0 || p.Composite(nil) != nil || p.Composite(&ui.Packet{Fade: 1}) != nil {
		t.Fatal("blank HUD")
	}
	w := p.Image(1).Rect.Dx()
	want := image.NewRGBA(image.Rect(0, 0, w, 220))
	// Independent row inputs must include real glyphs, not just panel fills.
	for id := ui.StringID(1); id <= 4; id++ {
		src := p.Image(id)
		ink := 0
		for y := range 52 {
			for x := range w {
				c := src.RGBAAt(x, y)
				if c.A != 255 {
					t.Fatal("non-opaque strip", id, c)
				}
				if c != src.RGBAAt(0, 0) {
					ink++
				}
			}
		}
		if ink == 0 {
			t.Fatal("missing glyphs", id)
		}
	}
	// Exhaust sparse layouts, including the transition back to a single row.
	for mask := 15; mask > 0; mask-- {
		packet := ui.Packet{Carried: 1}
		fields := [...]*ui.StringID{&packet.Objective, &packet.Prompt, &packet.Subtitle, &packet.Caption}
		clear(want.Pix)
		y := 220 - 52
		for i := 3; i >= 0; i-- {
			if mask&(1<<i) == 0 {
				continue
			}
			id := ui.StringID(i + 1)
			*fields[i] = id
			src := p.Image(id)
			if mask&((1<<i)-1) == 0 {
				src = p.Surface(&ui.Packet{Objective: id, Carried: 1})
				if src.RGBAAt(w-32, 26) != hudIconColor {
					t.Fatal("missing icon", id)
				}
			}
			draw.Draw(want, image.Rect(0, y, w, y+52), src, image.Point{}, draw.Src)
			y -= 56
		}
		got := p.Composite(&packet)
		if got == nil || got.Bounds() != want.Bounds() || !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("wrong glyphs, icon, ordering or blank rows for mask %04b", mask)
		}
	}
	icon := p.Composite(&ui.Packet{Carried: 1})
	if icon == nil || icon.Bounds() != want.Bounds() {
		t.Fatal("no standalone icon")
	}
	x := (w - 52) / 2
	for y := range 220 {
		for i := range w {
			c := icon.RGBAAt(i, y)
			switch {
			case y < 168 || i < x || i >= x+52:
				if c != (color.RGBA{}) {
					t.Fatal("standalone icon left stale pixels", i, y)
				}
			case y >= 178 && y < 210 && i >= x+10 && i < x+42:
				if c != hudIconColor {
					t.Fatal("icon pixels", i, y, c)
				}
			default:
				if c.A != 255 {
					t.Fatal("non-opaque icon tile")
				}
			}
		}
	}
}

func TestHUDCompositeBuffers(t *testing.T) {
	p := fixtureHUD()
	a := ui.Packet{Objective: 1, Prompt: 2, Subtitle: 3, Caption: 4, Carried: 1}
	first := p.Composite(&a)
	pixels := bytes.Clone(first.Pix)
	for fade := range 256 {
		a.Fade = uint8(fade)
		if p.Composite(&a) != first {
			t.Fatal("fade caused an upload", fade)
		}
	}
	b := ui.Packet{Prompt: 2}
	second := p.Composite(&b)
	if first == second || !bytes.Equal(first.Pix, pixels) {
		t.Fatal("previous frame was overwritten")
	}
	if p.Composite(&a) != first || !bytes.Equal(first.Pix, pixels) {
		t.Fatal("expected alternating upload buffers")
	}
	if p.Composite(&ui.Packet{Objective: 65535, Carried: 255}) != nil {
		t.Fatal("invalid resource ids")
	}
	b.Carried = 255
	if got := p.Composite(&b); got == nil || !bytes.Equal(got.Pix[168*got.Stride:], p.Image(2).Pix) {
		t.Fatal("invalid icon hid valid text")
	}
	packets := [...]ui.Packet{a, {Prompt: 2}, {Carried: 1}, {Subtitle: 3, Caption: 4}}
	i := 0
	allocs := testing.AllocsPerRun(200, func() {
		packet := &packets[i%len(packets)]
		img := p.Composite(packet)
		if img == nil || p.Composite(packet) != img {
			panic("missing cached frame")
		}
		i++
	})
	if allocs != 0 {
		t.Fatal("allocations per change", allocs)
	}
	p.Load([]string{"novo"}, func(s string, _ int, _ map[string]string) string { return s }, nil)
	if got := p.Composite(&ui.Packet{Objective: 1}); got == nil || got == first || got == second || !bytes.Equal(got.Pix[168*got.Stride:], p.Image(1).Pix) {
		t.Fatal("reloading reused old surface")
	}
	if p.Composite(&ui.Packet{Carried: 1}) != nil {
		t.Fatal("stale icon after reload")
	}
}
