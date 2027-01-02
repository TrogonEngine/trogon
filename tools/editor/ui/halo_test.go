package ui

import (
	"bytes"
	"image"
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

func haloSquare(x0, y0, x1, y1 float32) [][2]float32 {
	return [][2]float32{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
}

// changed lists the bounds of the pixels that differ.
func changed(a, b *image.RGBA) (r image.Rectangle) {
	for y := range a.Rect.Dy() {
		for x := range a.Rect.Dx() {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return r
}

func TestHalo(t *testing.T) {
	p := chromePacket(1440, 900)
	plain := EditorOverlay(p)
	view := p.Dock.Viewport(p.Width, p.Height)

	p.Halos = []ui.Halo{{Outline: haloSquare(500, 300, 700, 500)}}
	soft := EditorOverlay(p)
	if got, want := changed(plain, soft), image.Rect(500, 300, 700, 500).Inset(-haloReach); !got.In(want) || !image.Rect(500, 300, 700, 500).In(got) {
		t.Errorf("halo touched %v, want the outline within %v", got, want)
	}
	if c := soft.RGBAAt(600, 300); c.A < 250 {
		t.Errorf("outline is not solid: %v", c)
	}
	if near, far := soft.RGBAAt(600, 295).A, soft.RGBAAt(600, 290).A; near <= far || far == 0 {
		t.Errorf("glow does not fall off: %d then %d", near, far)
	}
	if c := soft.RGBAAt(600, 400); c.A != 0 {
		t.Errorf("the object itself is covered: %v", c)
	}

	p.Halos[0].Strong = true
	if a, b := soft.RGBAAt(600, 290).A, EditorOverlay(p).RGBAAt(600, 290).A; b <= a {
		t.Errorf("a change glows no more than a selection: %d, %d", a, b)
	}
	p.Halos[0].Agent = 1
	if a, b := soft.RGBAAt(600, 300), EditorOverlay(p).RGBAAt(600, 300); a == b {
		t.Errorf("two agents share the colour %v", a)
	}

	// Far outside, behind the docks, degenerate and broken outlines.
	for name, outline := range map[string][][2]float32{
		"huge":    haloSquare(-1e7, -1e7, 1e7, 600),
		"outside": haloSquare(-900, -900, -800, -800),
		"dock":    haloSquare(0, 300, 400, 500),
		"point":   {{700, 400}},
		"empty":   nil,
		"nan":     {{float32(math.NaN()), 300}, {700, 300}, {700, 500}},
		"inf":     {{float32(math.Inf(1)), 300}, {700, 300}, {700, 500}},
	} {
		p.Halos = []ui.Halo{{Outline: outline, Label: "claude", Strong: true}}
		got := changed(plain, EditorOverlay(p))
		if !got.In(view) {
			t.Errorf("%s: painted %v outside the viewport %v", name, got, view)
		}
		if blank := name == "outside" || name == "empty" || name == "nan" || name == "inf"; got.Empty() != blank {
			t.Errorf("%s: painted %v", name, got)
		}
	}

	// The tag leaves a handle's tip to be seen and grabbed.
	p.Handles[1] = ui.Handle{From: [2]float32{600, 360}, To: [2]float32{600, 284}, Visible: true}
	bare := EditorOverlay(p)
	p.Halos = []ui.Halo{{Outline: haloSquare(500, 300, 700, 500), Label: "claude"}}
	tagged := EditorOverlay(p)
	if got := changed(bare, tagged); got.Min.Y > 280 {
		t.Errorf("no tag above the outline: %v", got)
	}
	for y := 270; y < 284; y++ {
		for x := 587; x < 614; x++ {
			if bare.RGBAAt(x, y).A == 255 && tagged.RGBAAt(x, y) != bare.RGBAAt(x, y) {
				t.Fatalf("the tag covers the handle at %d,%d", x, y)
			}
		}
	}

	p.Playing = true
	q := p
	q.Halos = nil
	if !bytes.Equal(EditorOverlay(p).Pix, EditorOverlay(q).Pix) {
		t.Error("halo painted over the running game")
	}
}

func TestAgentBarPaint(t *testing.T) {
	p := chromePacket(1440, 900)
	plain := EditorOverlay(p)
	view := p.Dock.Viewport(p.Width, p.Height)
	p.Agents = &ui.AgentBar{Name: "claude", Detail: "Scale crate"}
	working := EditorOverlay(p)
	// The dock dividers cover the outermost pixels.
	if got := changed(plain, working); !got.In(view) || !view.Inset(1).In(got) {
		t.Errorf("border glow covers %v, want the viewport %v", got, view)
	}
	p.Agents.Paused = true
	paused := EditorOverlay(p)
	if got, want := changed(plain, paused), p.Controls().AgentBar; !want.In(got) || !got.In(want.Inset(-24)) {
		t.Errorf("paused: painted %v, want only the bar %v and its shadow", got, want)
	}
	if b := p.Controls().AgentPause; bytes.Equal(working.SubImage(b).(*image.RGBA).Pix[:4*b.Dx()*8], paused.SubImage(b).(*image.RGBA).Pix[:4*b.Dx()*8]) {
		t.Error("the button looks the same paused and working")
	}
}

func BenchmarkHalos(b *testing.B) {
	p := chromePacket(1440, 900)
	b.Run("no halos, whole overlay", func(b *testing.B) {
		for b.Loop() {
			new(EditorPainter).Overlay(p)
		}
	})
	for i := range 64 {
		x, y := float32(260+i%8*110), float32(140+i/8*80)
		p.Halos = append(p.Halos, ui.Halo{Outline: haloSquare(x, y, x+90, y+60), Strong: true})
	}
	p.Agents = &ui.AgentBar{Name: "claude", Detail: "Scale crate"}
	d := chrome{image.NewRGBA(image.Rect(0, 0, p.Width, p.Height)), new(EditorPainter)}
	b.Run("64 and the border", func(b *testing.B) {
		for b.Loop() {
			d.halos(p)
		}
	})
}
