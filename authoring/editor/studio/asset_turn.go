package studio

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A turnBox is the popup that shows a model from all sides. A drag turns it
// and the wheel brings it closer. A worker draws the pictures one at a time,
// and only when the side that is wanted has no picture yet.
type turnBox struct {
	file string
	item browser.Item

	want, shown side
	size        image.Point // of the picture, in pixels
	img         *image.RGBA
	table       *browser.Turntable
	broken      error

	busy   bool
	result chan turnResult
	stop   context.CancelFunc
}

type side struct{ yaw, pitch, zoom float32 }

type turnResult struct {
	table *browser.Turntable
	img   *image.RGBA
	of    side
	size  image.Point
	err   error
}

const turnPic = 320 // points along each edge

// openTurn shows the selected model.
func (e *studio) openTurn() {
	ui := e.assetPanel
	item, ok := ui.item(ui.file)
	if !ok || e.library == nil || e.library.group == nil {
		return
	}
	front := side{browser.TableYaw, browser.TablePitch, 1}
	r := e.assetsRect(e.size)
	b := &turnBox{file: ui.file, item: item, want: front, result: make(chan turnResult, 1)}
	e.showBody(path.Base(ui.file), image.Pt((r.Min.X+r.Max.X-turnPic)/2, r.Max.Y-assetFootH-turnPic-110), b)
	ui.menu, e.turning = e.menu, b
}

// pollTurn runs between frames: it takes the picture that arrived and asks
// for the next one.
func (e *studio) pollTurn() {
	b := e.turning
	if b == nil {
		return
	}
	if e.menu == nil || e.menu.body != popupBody(b) {
		if b.stop != nil {
			b.stop()
		}
		e.turning = nil
		return
	}
	if b.busy {
		select {
		case r := <-b.result:
			b.stop()
			b.busy, b.stop = false, nil
			if r.table != nil {
				b.table = r.table
			}
			if b.broken = r.err; r.err == nil {
				b.img, b.shown, b.size = r.img, r.of, r.size
			}
			e.painted = image.Point{}
		default:
			return
		}
	}
	size := image.Pt(turnPic, turnPic)
	if e.size.X > 0 && e.lastOutput.X > 0 {
		size = (painter{e: e, size: e.size, out: e.lastOutput}).px(image.Rectangle{Max: size}).Size()
	}
	if b.broken != nil || b.img != nil && b.shown == b.want && b.size == size {
		return
	}
	ctx, stop := context.WithCancel(e.library.group.Context())
	dir, table, want, out := e.root, b.table, b.want, b.result
	if err := e.library.group.Go("turn", func(context.Context) error {
		r := turnResult{of: want, size: size}
		if table == nil {
			if table, r.err = openTable(ctx, dir, b.item); r.err != nil {
				out <- r
				return nil
			}
			r.table = table
		}
		r.img, r.err = table.Picture(ctx, size, want.yaw, want.pitch, want.zoom)
		out <- r
		return nil
	}); err != nil {
		stop()
		b.broken = err
		return
	}
	b.busy, b.stop = true, stop
}

func openTable(ctx context.Context, dir string, item browser.Item) (*browser.Turntable, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return browser.OpenTurntable(ctx, root, item)
}

func (b *turnBox) turn(yaw, pitch float32) {
	b.want.yaw = float32(math.Remainder(float64(b.want.yaw+yaw), 2*math.Pi))
	b.want.pitch = max(-math.Pi/2, min(math.Pi/2, b.want.pitch+pitch))
}

func (b *turnBox) closer(k float32) { b.want.zoom = max(.5, min(12, b.want.zoom*k)) }

func (b *turnBox) paint(e *studio, p painter, m *popup) {
	const low = 62 // the size of the model and the buttons
	room := p.sheet(m, image.Pt(turnPic, turnPic+low))
	pic := image.Rectangle{Min: room.Min, Max: room.Min.Add(image.Pt(turnPic, turnPic))}
	p.box(pic, 4, theme.Edge, theme.Seam)
	switch {
	case b.broken != nil:
		why := sentence(b.broken)
		if errors.Is(b.broken, browser.ErrNoPreview) {
			why = "There is nothing to see in this model"
		}
		p.paragraph(pic.Min.X+16, pic.Max.X-16, pic.Min.Y+20, why, theme.Soft, 8)
	case b.img == nil:
		p.put(pic, "Reading the model…", theme.Small, theme.Quiet, false, alignMid)
	case p.px(pic).Size() == b.size:
		p.picture(pic, b.img)
	}
	p.register(pic, button{name: "Turn the model", role: "img", field: "menu/turn", tip: "Drag to turn, and use the wheel to come closer", do: func() { b.turn(math.Pi/4, 0) }, begin: func(pt image.Point) {
		last := pt
		e.drag = &drag{slide: func(pt image.Point) {
			b.turn(float32(pt.X-last.X)*.011, float32(pt.Y-last.Y)*.011)
			last = pt
		}}
	}})
	y := pic.Max.Y + 4
	text := "Drag to turn, wheel to come closer"
	if t := b.table; t != nil {
		text = fmt.Sprintf("%.2f × %.2f × %.2f m    /    %d triangles", t.Size[0], t.Size[1], t.Size[2], t.Triangles)
		if t.Triangles == 1 {
			text = strings.TrimSuffix(text, "s")
		}
	}
	p.text(image.Rect(pic.Min.X+2, y, pic.Max.X, y+20), text, theme.Small, theme.Soft, false)
	y += 26
	at := pic.Max.X
	put := func(a action, w int, b button) {
		p.button(image.Rect(at-w, y, at, y+28), a, b)
		at -= w + 6
	}
	put(action{label: "Place", primary: true, off: b.broken != nil}, p.width("Place", theme.Body, true)+30, button{field: "menu/place", tip: "Put the model into the middle of the 3D view", do: func() {
		e.closeMenu()
		e.usedAsset(b.file)
		e.placeSelected()
	}})
	put(action{label: "Front"}, p.width("Front", theme.Body, true)+26, button{name: "Show the front", field: "menu/front", do: func() { b.want = side{0, 0, 1} }})
	put(action{icon: "add"}, 28, button{name: "Closer", field: "menu/closer", do: func() { b.closer(1.25) }})
	put(action{icon: "minus"}, 28, button{name: "Farther away", field: "menu/farther", do: func() { b.closer(.8) }})
}

func (b *turnBox) key(e *studio, key platform.Key, _ bool) {
	const step = math.Pi / 12
	switch key {
	case platform.KeyLeft:
		b.turn(-step, 0)
	case platform.KeyRight:
		b.turn(step, 0)
	case platform.KeyUp:
		b.turn(0, -step)
	case platform.KeyDown:
		b.turn(0, step)
	case platform.KeyEqual, platform.KeyNumpadAdd:
		b.closer(1.25)
	case platform.KeyMinus, platform.KeyNumpadSubtract:
		b.closer(.8)
	case platform.KeyHome:
		b.want = side{0, 0, 1}
	case platform.KeyEnter, platform.KeyNumpadEnter:
		if b.broken == nil {
			e.closeMenu()
			e.usedAsset(b.file)
			e.placeSelected()
		}
	}
}

func (b *turnBox) text(*studio, rune) {}
func (b *turnBox) leave(*studio)      {}

// turnWheel gives a turn of the wheel to the preview, wherever the pointer is:
// nothing else can be reached while it is open.
func (e *studio) turnWheel(dy float32) bool {
	b := e.turning
	if b == nil || e.menu == nil || e.menu.body != popupBody(b) {
		return false
	}
	if dy != 0 {
		b.closer(float32(math.Pow(1.15, -float64(dy))))
		e.painted = image.Point{}
	}
	return true
}

// turnInput brings the drag and the wheel to the preview in UI Design, whose
// own widgets take them otherwise.
func (e *studio) turnInput(ev core.InputEvent, pt image.Point) bool {
	if e.turning == nil || e.menu == nil || e.menu.body != popupBody(e.turning) {
		return false
	}
	switch {
	case ev.Kind == core.InputScroll:
		return e.turnWheel(ev.Y)
	case ev.Kind == core.InputPointer && e.drag != nil:
		e.dragTo(pt, e.size)
		return true
	case ev.Kind == core.InputRelease && ev.Device == core.DeviceMouse && ev.Code == platform.MouseLeft && e.drag != nil:
		e.release()
		return true
	case ev.Kind == core.InputPress && ev.Device == core.DeviceKeyboard && modifiers[ev.Code] == 0:
		return e.bodyKey(ev.Code, false)
	}
	return false
}
