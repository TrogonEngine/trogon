package studio

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"os"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// previewDocument isolates a project tool's viewport and staged edits.
type previewDocument struct {
	name, title, message string
	original             []byte
	dirty, redraw        bool
	encode               func() ([]byte, error)
	paint                func(*previewPanel)
	draw                 func(*render.Renderer, *gfx.FramePacket, image.Rectangle) error
	step                 func(int)
}

func (e *studio) previewFile(name, title string) (*previewDocument, error) {
	root, err := os.OpenRoot(e.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := root.ReadFile(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return &previewDocument{name: name, title: title, original: data, redraw: true}, nil
}
func (d *previewDocument) save(path string) (err error) {
	defer func() {
		if err != nil {
			d.message = err.Error()
		} else {
			d.message = "Saved " + d.name
			d.dirty = false
		}
	}()
	data, err := d.encode()
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	tmp := ".preview-" + assets.NewGUID().String()
	perm := os.FileMode(0600) // until it takes the mode of the old file
	if d.original == nil {
		perm = 0666
	}
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if d.original == nil {
		if err = root.Link(tmp, d.name); err != nil {
			return err
		}
	} else {
		info, err := root.Lstat(d.name)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("expected regular file %s", d.name)
		}
		old, err := root.ReadFile(d.name)
		if err != nil {
			return err
		}
		if !bytes.Equal(old, d.original) {
			return fmt.Errorf("%s changed on disk", d.name)
		}
		if err = root.Chmod(tmp, info.Mode().Perm()); err != nil {
			return err
		}
		if err = root.Rename(tmp, d.name); err != nil {
			return err
		}
	}
	d.original = data
	return nil
}
func (e *studio) closePreview(discard bool) {
	if d := e.previewDoc; d != nil && d.dirty && !discard {
		d.message = "Save or discard changes before closing."
		return
	}
	e.previewDoc = nil
	e.buttons = nil
	e.painted = image.Point{}
}

type previewPanel struct {
	painter
	*previewDocument
	left, right image.Rectangle
}

func (p *previewPanel) row(right bool) image.Rectangle {
	r := &p.left
	if right {
		r = &p.right
	}
	y := r.Min.Y
	r.Min.Y += ctlH + 1
	return image.Rect(r.Min.X+pad, y, r.Max.X-pad, y+ctlH-2)
}
func (p *previewPanel) act(r image.Rectangle, key, label string, edit bool, fn func()) {
	p.button(r, action{label: label}, button{field: "preview/" + key, do: func() {
		fn()
		p.changed(edit)
	}})
}

// changed shows a change of the preview, which with edit is one of the file.
func (p *previewPanel) changed(edit bool) {
	p.dirty = p.dirty || edit
	p.redraw = true
	if edit {
		p.message = ""
	}
	p.e.painted = image.Point{}
}
func (p *previewPanel) stepper(right bool, key, label string, edit bool, step func(int)) {
	p.text(p.steps(right, key, edit, step), label, theme.Small, theme.Bright, true)
}

// number is a stepper whose value can be typed.
func (p *previewPanel) number(right bool, key, label string, edit bool, step func(int), n number) {
	r := p.steps(right, key, edit, step)
	set := n.set
	n.field, n.set = "preview/"+key, func(v float64) error {
		if err := set(v); err != nil {
			return err
		}
		p.changed(edit)
		return nil
	}
	p.numberField(r, label, n)
}

// steps draws the two buttons of a row and returns the room between them.
func (p *previewPanel) steps(right bool, key string, edit bool, step func(int)) image.Rectangle {
	r := p.row(right)
	a, b := r, r
	a.Max.X = a.Min.X + 32
	b.Min.X = b.Max.X - 32
	p.act(a, key+"-", "−", edit, func() { step(-1) })
	p.act(b, key+"+", "+", edit, func() { step(1) })
	r.Min.X = a.Max.X + 4
	r.Max.X = b.Min.X - 4
	return r
}
func (p *previewPanel) heading(right bool, label string) {
	p.text(p.row(right), label, theme.Body, theme.Orange, true)
}
func (e *studio) paintPreview(dst painter) {
	d := e.previewDoc
	v := e.viewRect(dst.size)
	p := previewPanel{dst, d, image.Rect(0, v.Min.Y, v.Min.X, v.Max.Y), image.Rect(v.Max.X, v.Min.Y, dst.size.X, v.Max.Y)}
	top := image.Rect(0, 0, dst.size.X, v.Min.Y)
	footer := image.Rect(0, v.Max.Y, dst.size.X, dst.size.Y)
	for _, r := range []image.Rectangle{top, footer, p.left, p.right} {
		p.fill(r, theme.Edge)
	}
	top.Max.X -= 280
	named := top.Inset(5)
	named.Max.X -= helpSize + 6
	p.help(p.text(named, d.title+"   /   "+d.name, theme.Body, theme.Bright, true)+6, (top.Min.Y+top.Max.Y)/2, d.title)
	for i, a := range []struct {
		key, title string
		fn         func()
	}{
		{"save", "Save", func() { _ = d.save(e.root) }}, {"discard", "Discard", func() { e.closePreview(true) }}, {"close", "Close", func() { e.closePreview(false) }},
	} {
		x := top.Max.X + i*92
		p.act(image.Rect(x, 6, x+88, 6+ctlH), a.key, a.title, false, a.fn)
	}
	note := d.message
	if note == "" {
		note = "Left and right arrows step through the preview"
		if d.dirty {
			note += "    ·    Unsaved edits"
		}
	}
	p.text(footer.Inset(4), note, theme.Small, theme.Bright, false)
	d.paint(&p)
}
