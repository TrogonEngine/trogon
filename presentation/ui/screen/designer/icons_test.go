package designer

import (
	"image"
	"image/color"
	"io/fs"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// drawing is a widget that draws with a function.
type drawing struct {
	widget.WidgetBase
	size geometry.Size
	draw func(ctx widget.Context, canvas widget.Canvas)
}

func newDrawing(w, h float32, draw func(ctx widget.Context, canvas widget.Canvas)) *drawing {
	d := &drawing{size: geometry.Sz(w, h), draw: draw}
	d.SetVisible(true)
	d.SetEnabled(true)
	return d
}

func (d *drawing) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return c.Constrain(d.size)
}
func (d *drawing) Draw(ctx widget.Context, canvas widget.Canvas) { d.draw(ctx, canvas) }
func (d *drawing) Event(widget.Context, event.Event) bool        { return false }
func (d *drawing) Children() []widget.Widget                     { return nil }

// imageOf draws something into an image.
func imageOf(t *testing.T, w, h int, scale float64, draw func(ctx widget.Context, canvas widget.Canvas)) *image.RGBA {
	t.Helper()
	win := offscreen.NewWindow(newDrawing(float32(w), float32(h), draw))
	defer win.Close()
	win.Resize(w, h, scale)
	img, _ := win.Draw()
	return img
}

func iconNames(t *testing.T) (names []string) {
	t.Helper()
	files, err := fs.Glob(iconFiles, "icons/*.svg")
	if err != nil || len(files) < 80 {
		t.Fatalf("%d icons, %v", len(files), err)
	}
	for _, f := range files {
		names = append(names, strings.TrimSuffix(strings.TrimPrefix(f, "icons/"), ".svg"))
	}
	return names
}

// Every type of the toolkit and every choice of a motion has a drawing of its
// own, which is like no other at the size it has in the editor.
func TestIcons(t *testing.T) {
	for _, typ := range screen.NewLibrary().Types() {
		if typ.IsLook() {
			if g := typ.TextLook().Group; g != "" && groupIcon(g) == named("kind-look") {
				t.Errorf("the group %q of %s has no icon", typ.TextLook().Group, typ.Name)
			}
			continue
		}
		if named(typ.Name) == nil || typeIcon(typ) != named(typ.Name) {
			t.Errorf("%s has no icon", typ.Name)
		}
		if typ.Group == "" && !typ.IsEffect() {
			t.Errorf("%s has no group", typ.Name)
		}
		for _, p := range typ.Props {
			if p.Name == "motion" || p.Name == "entrance" {
				for _, c := range p.Choices {
					if named(p.Name+"-"+c) == nil {
						t.Errorf("the %s %s has no icon", p.Name, c)
					}
				}
			}
		}
	}

	names := iconNames(t)
	// Shapes alone, so that nobody needs the color to tell two apart.
	sheet := imageOf(t, 16, 16*len(names), 1, func(_ widget.Context, canvas widget.Canvas) {
		for i, name := range names {
			named(name).paint(canvas, geometry.NewRect(0, float32(16*i), 16, 16), 16, widget.ColorWhite, widget.ColorWhite)
		}
	})
	ink := func(i, p int) int { return int(sheet.Pix[sheet.PixOffset(p%16, 16*i+p/16)]) }
	for i := range names {
		full := 0
		for p := range 256 {
			full += ink(i, p)
		}
		if full < 15*255 || full > 150*255 {
			t.Errorf("%s has %d pixels of ink", names[i], full/255)
		}
		for j := range i {
			apart := 0
			for p := range 256 {
				apart += max(ink(i, p)-ink(j, p), ink(j, p)-ink(i, p))
			}
			if apart < 12*255 {
				t.Errorf("%s and %s differ in %d pixels only", names[j], names[i], apart/255)
			}
		}
	}
}

// Types of a program bring an icon, or get one of their sort.
func TestTypeIcon(t *testing.T) {
	const own = `<svg viewBox="0 0 16 16"><g transform="translate(0 8)"><rect width="8" height="8" fill="red"></rect><rect class='accent' x="8" width="8" height="8" fill="red"/></g></svg>`
	lib := screen.NewLibrary()
	build := func(*screen.Args) widget.Widget { return primitives.Box() }
	for _, typ := range []screen.Type{
		{Name: "Own", Icon: own, New: build}, {Name: "Plain", New: build}, {Name: "Holder", Children: screen.OneChild, New: build},
	} {
		lib.Register(typ)
	}
	for name, want := range map[string]string{"Plain": "kind-widget", "Holder": "kind-container"} {
		if typeIcon(lib.Type(name)) != named(want) {
			t.Errorf("%s has not %s", name, want)
		}
	}
	if typeIcon(nil) != named("kind-form") || groupIcon(formGroup) != named("group-saved") || groupIcon("Mine") != named("kind-look") || groupIcon("") != named("kind-look") {
		t.Error("a form or a group has the wrong icon")
	}
	img := imageOf(t, 16, 16, 1, func(_ widget.Context, canvas widget.Canvas) {
		typeIcon(lib.Type("Own")).paint(canvas, geometry.NewRect(0, 0, 16, 16), 16, widget.ColorGreen, widget.ColorBlue)
	})
	for _, c := range []struct {
		x, y int
		want color.RGBA
	}{{4, 4, color.RGBA{}}, {4, 12, color.RGBA{G: 255, A: 255}}, {12, 12, color.RGBA{B: 255, A: 255}}} {
		if got := img.RGBAAt(c.x, c.y); got.R != c.want.R || got.G/128 != c.want.G/128 || got.B/128 != c.want.B/128 {
			t.Errorf("at %d, %d it is %v, want %v", c.x, c.y, got, c.want)
		}
	}
}

// sheet of all icons, to look at.
func TestShots_Icons(t *testing.T) {
	names := iconNames(t)
	const cols, cw, ch = 8, 150, 96
	rows := (len(names) + cols - 1) / cols
	for name, c := range map[string][3]uint32{"icons": {0x1B1E21, 0xEEF0F1, 0x45D6B5}, "icons-light": {0xFFFFFF, 0x1C1B1F, 0x00806A}} {
		back, on, accent := widget.Hex(c[0]), widget.Hex(c[1]), widget.Hex(c[2])
		shoot(t, imageOf(t, cols*cw, rows*ch, 1, func(_ widget.Context, canvas widget.Canvas) {
			canvas.Clear(back)
			for i, name := range names {
				x, y := float32(i%cols*cw), float32(i/cols*ch)
				g := named(name)
				g.paint(canvas, geometry.NewRect(x+8, y+8, 64, 64), 64, on, accent)
				g.paint(canvas, geometry.NewRect(x+84, y+8, 16, 16), 16, on, accent)
				g.paint(canvas, geometry.NewRect(x+84, y+36, 16, 16), 16, on.WithAlpha(.6), on.WithAlpha(.6))
				canvas.DrawText(name, geometry.NewRect(x+8, y+74, cw-8, 14), 11, on, false, widget.TextAlignLeft)
			}
		}), name)
	}
}
