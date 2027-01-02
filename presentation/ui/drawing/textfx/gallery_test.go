package textfx

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// colors returns a paint of hex colors.
func colors(kind Kind, angle float32, hex ...uint32) Paint {
	p := Paint{Kind: kind, Angle: angle}
	for _, h := range hex {
		p.Colors = append(p.Colors, widget.Hex(h))
	}
	return p
}

func solid(hex uint32) Paint { return Solid(widget.Hex(hex)) }

func (p Paint) with(change func(p *Paint)) Paint {
	change(&p)
	return p
}

type look struct {
	name, text string
	size       float32
	back       [2]uint32 // of the background, from top to bottom
	effects    []Effect
	at         time.Duration
}

// stacks are long lists of effects, as titles of games have them.
func stacks() []look {
	metal := colors(Linear, 0, 0xffffff, 0x5fb0f0, 0x1a0f1c, 0xffe0c0)
	return []look{
		{"metal", "TURBO", 110, [2]uint32{0x1a1030, 0x46186b}, []Effect{
			Shadow{Y: 6, Blur: 12, Paint: solid(0)},
			Outline{Width: 2, Offset: 3, Paint: solid(0xeaf4ff)},
			Outline{Width: 3, Paint: solid(0x10162e)},
			Bevel{Depth: 5, Round: 0.6, Soft: 1, Light: -100, Shine: 0.9, Mirror: metal},
			Shine{Width: 60, Angle: 20, At: 0.32},
		}, 0},
		{"burning", "EMBERS", 110, [2]uint32{0x140a08, 0x2a120a}, []Effect{
			Glow{Size: 40, Flicker: 0.5, Paint: colors(Contour, 0, 0xff7a1a, 0x8a0a00)},
			Fill{Paint: colors(Linear, 90, 0xf2e6d0, 0xb89b74)},
			Pattern{Figure: Noise, Size: 22, Amount: 0.36, Soft: 2.5, Angle: -90, Speed: 0.3, Paint: solid(0x230603)},
			Dissolve{Amount: 0.32, Size: 34, Edge: 5, Paint: colors(Contour, 0, 0xfff3b0, 0xd11f00)},
		}, 800 * time.Millisecond},
		{"moving", "PLAYER 1", 84, [2]uint32{0x10002b, 0x3c096c}, []Effect{
			Extrude{Depth: 8, Angle: 50, Spread: 3, Shade: 0.5, Paint: colors(Linear, 0, 0x2d7dff, 0x0b1f7a)},
			Outline{Width: 3, Paint: solid(0x0a0430)},
			Fill{Paint: colors(Contour, 0, 0xfff36b, 0xff8a1e, 0xff2e88)},
			Bevel{Depth: 4, Light: -90, Shine: 0.5},
			Move{Motion: Wave, Size: 8, Delay: 0.12},
			Reflection{Height: 0.5, Gap: 10, Opacity: 0.5},
		}, 300 * time.Millisecond},
		{"torn", "HOLO-7", 100, [2]uint32{0x02121a, 0x03222b}, []Effect{
			Fill{Paint: Paint{Colors: []widget.Color{widget.HexA(0x18d8ffb0), widget.HexA(0xa07bffb0)}, Angle: 20}},
			Glow{Size: 22, Strength: 0.35, Inner: true, Paint: solid(0x19c8ff)},
			Pattern{Figure: Stripes, Size: 4, Soft: 0.5, Angle: 90, Paint: Solid(widget.RGBA(0, 0.1, 0.15, 0.5))},
			Outline{Width: 1.2, Offset: -1.2, Soft: 0.4, Paint: solid(0xc9fff6)},
			Glitch{Size: 10, Seed: 4, Speed: 3},
		}, 0},
		{"storm", "Thor\nHalls", 80, [2]uint32{0x06080f, 0x101828}, []Effect{
			Flame{Height: 20, Seed: 3},
			Fill{Paint: solid(0x22304a)},
			Liquid{Level: 0.6, Foam: 1},
			Wipe{Amount: 0.4, Soft: 4, ByLine: true, Paint: solid(0xffffff)},
			Particles{Grain: Bubbles, Inner: true},
			Trace{Amount: 0.7},
			Echo{X: 3, Y: 2, Speed: 1},
			Particles{Grain: Snow},
			Lightning{Amount: 1},
			Veil{Amount: 0.3},
			Rough{Speed: 3},
		}, 400 * time.Millisecond},
		{"pixels", "LEVEL", 80, [2]uint32{0x101020, 0x101020}, []Effect{
			Particles{Grain: Sparks},
			Outline{Width: 4, Paint: solid(0x2a1a60)},
			Fill{Paint: solid(0xffd040)},
			Echo{Count: 3, Grow: 4, Paint: solid(0xff3060)},
			Pixelate{Size: 4, Hard: true},
			Move{Motion: Jelly, Size: 40, Every: 2 * time.Second},
			Reflection{},
		}, 300 * time.Millisecond},
	}
}

func singles() []look {
	back := [2]uint32{0x2a3040, 0x2a3040}
	one := func(name string, e ...Effect) look {
		return look{name: name, text: "Sage Rx", size: 56, back: back, effects: e, at: 350 * time.Millisecond}
	}
	white := solid(0xf5f5f5)
	fill := Fill{Paint: solid(0x3fa7ff)}
	return []look{
		one("plain", Fill{}),
		one("linear", Fill{Paint: colors(Linear, 90, 0xffe259, 0xff5e62)}),
		one("radial", Fill{Paint: colors(Radial, 0, 0xffffff, 0x3fa7ff, 0x7a1fff)}),
		one("sweep", Fill{Paint: colors(Sweep, 0, 0xff3b5c, 0xffc83d, 0x3dff8f, 0x3db8ff, 0xff3b5c)}),
		one("contour", Fill{Paint: colors(Contour, 0, 0xff2a00, 0xffd000, 0xffffff)}),
		one("per letter", Fill{Paint: colors(Linear, 45, 0x00e5ff, 0xff00c8).with(func(p *Paint) { p.PerLetter = true })}),
		one("outline", Outline{Width: 3, Paint: solid(0xff7a1a)}),
		one("outlines", Outline{Width: 2, Offset: 4, Paint: solid(0x22d3ee)}, Outline{Width: 2, Paint: solid(0xff7a1a)}),
		one("outline gap", Outline{Width: 1, Offset: 3, Paint: white}, fill),
		one("outline soft", Outline{Width: 3, Offset: 1, Soft: 2, Paint: solid(0xff7a1a)}),
		one("outline inside", fill, Outline{Width: 1.5, Offset: -3, Paint: white}),
		one("hollow", Fill{Paint: Solid(widget.ColorTransparent)}, Outline{Width: 1.5, Paint: white}),
		one("outline contour", Outline{Width: 9, Paint: colors(Contour, 0, 0xffd36b, 0xff2f6b, 0x3b0a6b)}),
		one("shadow", Shadow{X: 4, Y: 5, Blur: 6, Paint: solid(0x000000)}),
		one("shadow hard", Shadow{X: 3, Y: 3, Paint: solid(0x000000)}),
		one("shadow spread", Shadow{Spread: 5, Blur: 8, Paint: solid(0x000000)}),
		one("shadow inner", Shadow{X: 2, Y: 3, Blur: 5, Inner: true, Paint: solid(0x000000)}),
		one("glow", Glow{Size: 24, Paint: solid(0x19c8ff)}),
		one("glow strong", Glow{Size: 24, Strength: 3, Heat: 1, Paint: solid(0xff3010)}),
		one("glow inner", Fill{Paint: solid(0x202840)}, Glow{Size: 12, Inner: true, Paint: solid(0x19c8ff)}),
		one("bevel", fill, Bevel{Depth: 4, Light: -120}),
		one("bevel round", fill, Bevel{Depth: 8, Round: 1, Light: -120, Shine: 0.8}),
		one("bevel chisel", Fill{Paint: solid(0xb0b0b8)}, Bevel{Depth: 20, Light: -120}),
		one("bevel soft", Fill{Paint: solid(0xb0b0b8)}, Bevel{Depth: 20, Light: -120, Soft: 3}),
		one("bevel mirror", Bevel{Depth: 5, Round: 0.6, Light: -100, Shine: 0.8, Mirror: colors(Linear, 0, 0xffffff, 0x5fb0f0, 0xe0f4ff, 0x1a0f1c, 0x8a5a50, 0xffe0c0)}),
		one("bevel sunken", fill, Bevel{Depth: 3, Light: -120, Sunken: true}),
		one("extrude", Extrude{Depth: 10, Angle: 35, Shade: 0.7, Paint: solid(0xff7a1a)}),
		one("extrude fade", Extrude{Depth: 26, Angle: 120, Paint: Paint{Colors: []widget.Color{widget.Hex(0xff7a1a), widget.Hex(0xff7a1a).WithAlpha(0)}}}),
		one("stripes", fill, Pattern{Figure: Stripes, Angle: 45, Paint: white}),
		one("dots", fill, Pattern{Figure: Dots, Size: 6, Paint: white}),
		one("checks", fill, Pattern{Figure: Checks, Size: 5, Paint: white}),
		one("clouds", fill, Pattern{Figure: Noise, Size: 12, Paint: white}),
		one("shine", fill, Shine{Width: 60, Angle: 25, At: 0.5, Paint: white}),
		one("wave", fill, Move{Motion: Wave, Size: 8}),
		one("shake", fill, Move{Motion: Shake, Size: 4}),
		one("swing", fill, Outline{Width: 2, Paint: white}, Move{Motion: Swing, Size: 20}),
		one("bounce", fill, Move{Motion: Bounce, Size: 16}),
		one("breathe", fill, Move{Motion: Breathe, Size: 20}),
		one("nod", fill, Move{Motion: Nod, Size: 35}),
		one("jitter", fill, Move{Motion: Jitter, Size: 2}),
		one("ripple", fill, Move{Motion: Ripple, Size: 30}),
		one("grow", fill, Move{Motion: Grow, Size: 40}),
		one("shrink", fill, Move{Motion: Shrink, Size: 50}),
		one("explode", fill, Move{Motion: Explode, Size: 30, Delay: -0.001}),
		one("bloom", fill, Move{Motion: Bloom, Size: 90}),
		one("jelly", fill, Move{Motion: Jelly, Size: 40}),
		one("float", fill, Move{Motion: Float, Size: 5}),
		one("flip", fill, Move{Motion: Flip, Size: 360}),
		one("spring", fill, Reveal{Entrance: Spring, Amount: 0.6, Overlap: 4}),
		one("turn", fill, Reveal{Entrance: Turn, Amount: 0.6, Overlap: 4}),
		one("scatter", fill, Reveal{Entrance: Scatter, Amount: 0.6, Overlap: 4}),
		one("swirl", fill, Reveal{Entrance: Swirl, Amount: 0.6, Overlap: 4}),
		one("rough", fill, Outline{Width: 2, Paint: white}, Rough{}),
		one("fade", fill, Outline{Width: 2, Paint: white}, Reveal{Entrance: Fade, Amount: 0.6, Overlap: 4}),
		one("rise", fill, Reveal{Entrance: Rise, Amount: 0.6, Overlap: 4}),
		one("drop", fill, Reveal{Entrance: Drop, Amount: 0.6, Overlap: 4}),
		one("zoom", fill, Reveal{Entrance: Zoom, Amount: 0.6, Overlap: 4}),
		one("type", fill, Reveal{Entrance: Type, Amount: 0.6}),
		one("focus", fill, Outline{Width: 2, Paint: white}, Reveal{Entrance: Focus, Amount: 0.6, Overlap: 4}),
		one("dissolve", fill, Dissolve{Amount: 0.4, Edge: 2, Paint: colors(Contour, 0, 0xffffff, 0xff7a1a)}),
		one("glitch", Glitch{Size: 10, Seed: 3}),
		one("reflection", fill, Reflection{}),
		one("trace", fill, Trace{Amount: 0.5, Paint: white}),
		one("wipe", Wipe{Amount: 0.5, Soft: 6, Paint: solid(0x3fa7ff)}),
		one("liquid", Fill{Paint: solid(0x18305c)}, Liquid{Level: 0.6}),
		one("liquid foam", Fill{Paint: solid(0x3a2410)}, Liquid{Level: 0.7, Foam: 3, Wave: 2, Paint: colors(Linear, 90, 0xffd75e, 0xe08a10)}),
		one("sparkles", fill, Particles{Grain: Sparkles}),
		one("sparks", fill, Particles{Grain: Sparks}),
		one("snow", fill, Particles{Grain: Snow}),
		one("confetti", fill, Particles{Grain: Confetti, Size: 5}),
		one("bubbles", fill, Particles{Grain: Bubbles, Size: 6}),
		one("dust", fill, Particles{Grain: Dust}),
		one("petals", fill, Particles{Grain: Petals, Size: 6}),
		one("bubbles inside", fill, Particles{Grain: Bubbles, Inner: true}),
		one("veil", fill, Veil{Amount: 1}),
		one("veil half", fill, Veil{Amount: 0.5}),
		one("flame", fill, Flame{}),
		one("flame blue", fill, Flame{Heat: 1, Paint: colors(Linear, 0, 0xb0f0ff, 0x3a7bff, 0x2a1a9a)}),
		one("lightning", fill, Lightning{}),
		one("echo", fill, Echo{X: 5, Y: 3}),
		one("echo grow", fill, Echo{Count: 6, Grow: 4, Speed: 1, Paint: colors(Linear, 0, 0xff4d8d, 0x7a3dff)}),
		one("pixelate", fill, Outline{Width: 3, Paint: white}, Pixelate{Size: 3}),
		one("pixelate hard", fill, Outline{Width: 3, Paint: white}, Pixelate{Size: 3, Hard: true}),
		one("func", Func{Reach: 14, Color: func(p Pixel) widget.Color {
			ring := 0.5 + 0.5*float32(math.Sin(float64(p.Distance*1.5)))
			if p.Distance > 0 {
				ring = 0
			}
			return widget.RGBA(0.5+0.5*p.EdgeX, 0.5+0.5*p.EdgeY, 1, ring*(1+p.Distance/14))
		}}),
	}
}

// show paints a look on its background, with room around it.
func (l look) show(t testing.TB, scale float32) *image.RGBA {
	t.Helper()
	text := textOf(t, l.text, l.size, scale)
	var r Renderer
	img, at := r.Draw(text, l.effects, l.at)
	room := int(l.size / 2 * scale)
	w, h := int(text.Size.Width*scale)+2*room, int(text.Size.Height*scale)+2*room*2/3
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	top, bottom := widget.Hex(l.back[0]), widget.Hex(l.back[1])
	for y := range h {
		r, g, b, _ := top.Lerp(bottom, float32(y)/float32(h)).RGBA8()
		draw.Draw(out, image.Rect(0, y, w, y+1), image.NewUniform(color.RGBA{r, g, b, 255}), image.Point{}, draw.Src)
	}
	if img != nil {
		draw.Draw(out, img.Rect.Add(at).Add(image.Pt(room, room*2/3)), img, image.Point{}, draw.Over)
	}
	return out
}

// TestGallery writes a picture of every effect to the folder in TEXTFX_GALLERY.
func TestGallery(t *testing.T) {
	dir := os.Getenv("TEXTFX_GALLERY")
	if dir == "" {
		t.Skip("TEXTFX_GALLERY names no folder")
	}
	for _, scale := range []float32{1, 2} {
		all := singles()
		one := make([]*image.RGBA, 0, len(all))
		for _, l := range all {
			one = append(one, l.show(t, scale))
		}
		save(t, filepath.Join(dir, fmt.Sprintf("singles@%gx.png", scale)), sheet(one, 6))
	}
	var frames []*image.RGBA
	for _, l := range singles() {
		for i := range 8 {
			if f, ok := l.moment(i, 8); ok {
				frames = append(frames, f.show(t, 1.5))
			}
		}
	}
	save(t, filepath.Join(dir, "motion-effects.png"), sheet(frames, 8))
}

// moment returns one of many frames of a look that moves the letters or lets
// them appear.
func (l look) moment(i, many int) (look, bool) {
	l.effects = slices.Clone(l.effects)
	for j, e := range l.effects {
		switch e := e.(type) {
		case Move:
			l.at = time.Second * time.Duration(i) / time.Duration(many)
			return l, true
		case Reveal:
			e.Amount = float32(i+1) / float32(many)
			l.effects[j] = e
			return l, true
		}
	}
	return l, false
}

// sheet puts pictures next to each other.
func sheet(all []*image.RGBA, columns int) *image.RGBA {
	var w, h int
	for _, m := range all {
		w, h = max(w, m.Rect.Dx()), max(h, m.Rect.Dy())
	}
	out := image.NewRGBA(image.Rect(0, 0, w*columns, h*((len(all)+columns-1)/columns)))
	draw.Draw(out, out.Rect, image.NewUniform(color.Gray{0x50}), image.Point{}, draw.Src)
	for i, m := range all {
		draw.Draw(out, m.Rect.Add(image.Pt(i%columns*w, i/columns*h)), m, image.Point{}, draw.Src)
	}
	return out
}

func save(t testing.TB, path string, img image.Image) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
