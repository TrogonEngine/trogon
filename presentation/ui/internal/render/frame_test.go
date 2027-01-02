package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math/rand/v2"
	"testing"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/canvas/scene"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// part is one thing in a random frame.
type part struct {
	kind   int
	r      geometry.Rect
	color  widget.Color
	radius float32
	width  float32
	text   string
	clip   *part
	fade   float32 // the opacity of a layer around it, or 0
	image  *image.RGBA
}

func randomPart(rnd *rand.Rand, clips bool) part {
	f := func(n float32) float32 { return rnd.Float32() * n }
	p := part{
		kind:   rnd.IntN(9),
		r:      geometry.NewRect(f(260)-20, f(180)-20, 1+f(80), 1+f(60)),
		color:  widget.RGBA(f(1), f(1), f(1), .3+f(.7)),
		radius: f(20), width: .5 + f(5), text: fmt.Sprintf("Agf %d", rnd.IntN(1000)),
	}
	if rnd.IntN(4) == 0 { // on whole points, as most widgets are
		p.r = geometry.NewRect(float32(int(p.r.Min.X)), float32(int(p.r.Min.Y)), float32(int(p.r.Width())+1), float32(int(p.r.Height())+1))
	}
	if p.kind == 8 {
		p.image = image.NewRGBA(image.Rect(0, 0, 1+rnd.IntN(60), 1+rnd.IntN(40)))
		a := uint8(rnd.IntN(256))
		for y := range p.image.Rect.Max.Y {
			for x := range p.image.Rect.Max.X {
				p.image.SetRGBA(x, y, color.RGBA{uint8(x) % (a/2 + 1), uint8(y) % (a/2 + 1), a / 3, a})
			}
		}
	}
	if clips && rnd.IntN(3) == 0 {
		k := randomPart(rnd, rnd.IntN(3) == 0)
		if rnd.IntN(2) == 0 {
			k.radius = 0
		}
		p.clip = &k
	}
	if rnd.IntN(8) == 0 {
		p.fade = .5
	}
	return p
}

func (p *part) draw(c *SceneCanvas) {
	pops := 0
	for k := p.clip; k != nil; k = k.clip {
		if k.radius > 0 {
			c.PushClipRoundRect(k.r, k.radius)
		} else {
			c.PushClip(k.r)
		}
		pops++
	}
	if p.fade > 0 {
		c.Scene().PushLayer(scene.BlendNormal, p.fade, nil)
	}
	at := p.r.Center()
	switch p.kind {
	case 0:
		c.DrawRect(p.r, p.color)
	case 1:
		c.DrawRoundRect(p.r, p.color, p.radius)
	case 2:
		c.StrokeRoundRect(p.r, p.color, p.radius, p.width)
	case 3:
		c.DrawCircle(at, p.radius, p.color)
	case 4:
		c.StrokeArc(at, p.radius, 1, 3, p.color, p.width)
	case 5:
		c.DrawLine(p.r.Min, p.r.Max, p.color, p.width)
	case 6:
		c.DrawText(p.text, p.r, 8+p.radius, p.color, p.width > 3, widget.TextAlignCenter)
	case 7:
		c.StrokeRect(p.r, p.color, p.width)
	case 8:
		c.DrawScaledImage(p.image, p.r.Min, 1+p.width/4)
	}
	if p.fade > 0 {
		c.Scene().PopLayer()
	}
	for range pops {
		c.PopClip()
	}
}

// A frame that draws only what changed looks like one drawn whole.
func TestFrameDrawsOnlyChanges(t *testing.T) {
	partial := 0
	for seed := range uint64(16) {
		rnd := rand.New(rand.NewPCG(seed, 1))
		scale := []float64{1, 1.25, 1.5, 2}[seed%4]
		const width, height = 240, 160
		background := []widget.Color{widget.Hex(0x203040), {}, widget.RGBA(.8, .4, .2, .5)}[seed%3]
		size := image.Rect(0, 0, int(width*scale), int(height*scale))
		shown := image.NewRGBA(size)
		dc := gg.NewContext(width, height, gg.WithDeviceScale(scale))
		frames := NewFrames()
		groups := [2][]part{}
		for g := range groups {
			for range 25 {
				groups[g] = append(groups[g], randomPart(rnd, true))
			}
		}
		offset := geometry.Pt(3.3, 4.6)
		draw := func(c *Canvas) {
			for g, parts := range groups {
				sc := scene.NewScene()
				s := NewSceneCanvas(sc, width, height)
				s.SetDeviceScale(float32(scale))
				for i := range parts {
					parts[i].draw(s)
				}
				if g == 1 {
					c.PushClipRoundRect(geometry.NewRect(10, 8, 200, 140), 12)
					c.PushTransform(offset)
				}
				c.ReplayScene(sc)
				if g == 1 {
					c.PopTransform()
					c.PopClip()
				}
			}
		}
		for step := range 12 {
			g := &groups[rnd.IntN(2)]
			i := rnd.IntN(len(*g))
			switch step % 6 {
			case 0:
				(*g)[i] = randomPart(rnd, true)
			case 1:
				*g = append((*g)[:i], (*g)[i+1:]...)
			case 2:
				*g = append((*g)[:i], append([]part{randomPart(rnd, true)}, (*g)[i:]...)...)
			case 3:
				(*g)[i].color = widget.RGBA(1, 0, 0, .6)
			case 4: // the same image with other pixels
				for j := range *g {
					if img := (*g)[j].image; img != nil {
						clear(img.Pix[:len(img.Pix)/2])
						break
					}
				}
			case 5:
				j := rnd.IntN(len(*g))
				(*g)[i], (*g)[j] = (*g)[j], (*g)[i]
			}
			c := NewCanvas(dc, width, height)
			c.BeginFrame(frames, background)
			draw(c)
			parts, whole := c.EndFrame()
			got := dc.ResizeTarget().ImageView()
			if whole {
				parts = []image.Rectangle{size}
			} else {
				partial++
			}
			for _, at := range parts {
				for y := at.Min.Y; y < at.Max.Y; y++ {
					copy(shown.Pix[shown.PixOffset(at.Min.X, y):shown.PixOffset(at.Max.X, y)], got.Pix[got.PixOffset(at.Min.X, y):])
				}
			}
			ref := gg.NewContext(width, height, gg.WithDeviceScale(scale))
			c = NewCanvas(ref, width, height)
			c.Clear(background)
			draw(c)
			want := ref.ResizeTarget().ImageView()
			// A curve that the edge of a part cuts may round differently.
			off := 0
			for i, v := range want.Pix {
				if d := int(shown.Pix[i]) - int(v); d != 0 {
					off++
					if d < -1 || d > 1 || off > 16 {
						t.Fatalf("seed %d, step %d, scale %v: pixel %d,%d is off by %d; redrew %v (whole %v)",
							seed, step, scale, i%want.Stride/4, i/want.Stride, d, parts, whole)
					}
				}
			}
			_ = ref.Close()
		}
		_ = dc.Close()
	}
	t.Logf("%d frames were drawn in part", partial)
	if partial < 100 {
		t.Errorf("only %d of 192 frames were drawn in part", partial)
	}
}

// What is not a scene is drawn at once, over the scenes before it.
func TestFrameDrawsAtOnce(t *testing.T) {
	r, white := geometry.NewRect(2, 2, 12, 12), widget.ColorWhite
	at, img := geometry.Pt(8, 8), image.NewRGBA(image.Rect(0, 0, 4, 4))
	for name, draw := range map[string]func(*Canvas){
		"Clear":           func(c *Canvas) { c.Clear(white) },
		"DrawRect":        func(c *Canvas) { c.DrawRect(r, white) },
		"FillRectDirect":  func(c *Canvas) { c.FillRectDirect(r, white) },
		"StrokeRect":      func(c *Canvas) { c.StrokeRect(r, white, 1) },
		"DrawRoundRect":   func(c *Canvas) { c.DrawRoundRect(r, white, 2) },
		"StrokeRoundRect": func(c *Canvas) { c.StrokeRoundRect(r, white, 2, 1) },
		"DrawCircle":      func(c *Canvas) { c.DrawCircle(at, 3, white) },
		"StrokeCircle":    func(c *Canvas) { c.StrokeCircle(at, 3, white, 1) },
		"StrokeArc":       func(c *Canvas) { c.StrokeArc(at, 3, 0, 2, white, 1) },
		"StrokeArcStyled": func(c *Canvas) { c.StrokeArcStyled(at, 3, 0, 2, white, 1, widget.LineCapRound) },
		"DrawLine":        func(c *Canvas) { c.DrawLine(r.Min, r.Max, white, 1) },
		"DrawText":        func(c *Canvas) { c.DrawText("a", r, 10, white, false, widget.TextAlignLeft) },
		"DrawStyledText":  func(c *Canvas) { c.DrawStyledText("a", r, widget.TextStyle{FontSize: 10, Color: white}) },
		"DrawImage":       func(c *Canvas) { c.DrawImage(img, at) },
		"DrawScaledImage": func(c *Canvas) { c.DrawScaledImage(img, at, 1) },
		"FillSVGPath":     func(c *Canvas) { c.FillSVGPath("M0 0H9V9Z", 10, r, white) },
		"RenderSVG":       func(c *Canvas) { c.RenderSVG([]byte(`<svg viewBox="0 0 9 9"><path d="M0 0H9V9Z"/></svg>`), r, white) },
		"Context":         func(c *Canvas) { c.Context().Clear() },
	} {
		sc := scene.NewScene()
		NewSceneCanvas(sc, 16, 16).DrawRect(geometry.NewRect(0, 0, 16, 16), widget.RGBA(1, 0, 0, 1))
		paint := func(c *Canvas) *image.RGBA {
			c.PushClipRoundRect(geometry.NewRect(1, 1, 14, 14), 3)
			c.PushTransform(geometry.Pt(1, 0))
			c.ReplayScene(sc)
			draw(c)
			c.PopTransform()
			c.PopClip()
			return c.dc.ResizeTarget().ImageView()
		}
		want := NewCanvas(gg.NewContext(16, 16), 16, 16)
		want.Clear(widget.ColorBlack)
		pixels := paint(want)
		c, frames := NewCanvas(gg.NewContext(16, 16), 16, 16), NewFrames()
		for range 2 {
			c.BeginFrame(frames, widget.ColorBlack)
			got := paint(c)
			if parts, whole := c.EndFrame(); !whole || parts != nil {
				t.Errorf("%s: drew only %v", name, parts)
			}
			if !bytes.Equal(got.Pix, pixels.Pix) {
				t.Errorf("%s: another picture than without waiting", name)
			}
		}
	}
}
