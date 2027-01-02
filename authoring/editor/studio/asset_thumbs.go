package studio

import (
	"context"
	"errors"
	"image"
	"io/fs"
	"os"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// assetThumb is the preview of one file: the last picture drawn, and the
// sizes the panel showed it at.
type assetThumb struct {
	img                  *image.RGBA
	sized                map[image.Point]*image.RGBA
	pending, stale, none bool
}

type thumbResult struct {
	file string
	gen  int // of the index the preview was asked for
	img  *image.RGBA
	err  error
}

// pollThumbs takes the previews that arrived and starts drawing the ones
// the last paint wanted. Drawing runs on the library's workers; until a
// preview arrives the panel shows a placeholder.
func (e *studio) pollThumbs(ui *assetPanel) {
	changed := false
drain:
	for ui.thumbsDone != nil {
		select {
		case r, ok := <-ui.thumbsDone:
			changed = true
			if !ok {
				ui.thumbsDone, ui.thumbsStop = nil, nil
				for _, t := range ui.thumbs {
					if t.pending { // a stopped batch
						t.pending, t.none = false, t.img == nil
					}
				}
				break drain
			}
			t := ui.thumbs[r.file]
			t.pending, t.stale = false, r.gen != ui.gen
			switch {
			case r.err == nil:
				t.img, t.sized, t.none = r.img, nil, false
			case errors.Is(r.err, browser.ErrNoPreview), errors.Is(r.err, fs.ErrNotExist):
				t.none = true
			default: // a source that no longer draws shows no old picture
				t.img, t.sized, t.none = nil, nil, true
			}
		default:
			break drain
		}
	}
	if changed {
		e.painted = image.Point{}
	}
	if ui.thumbsDone != nil || len(ui.want) == 0 || ui.index == nil || e.library == nil || e.library.group == nil {
		return
	}
	var items []browser.Item
	for _, name := range ui.want {
		it, ok := ui.item(name)
		if !ok {
			continue
		}
		t := ui.thumbs[name]
		if t == nil {
			t = &assetThumb{}
			ui.thumbs[name] = t
		}
		t.pending = true
		items = append(items, it)
	}
	ui.want = ui.want[:0]
	if len(items) == 0 {
		return
	}
	ch := make(chan thumbResult, len(items))
	ctx, cancel := context.WithCancel(e.library.group.Context())
	dir, index, gen := e.root, ui.index, ui.gen
	if err := e.library.group.Go("thumbnails", func(context.Context) error {
		defer close(ch)
		defer cancel()
		root, err := os.OpenRoot(dir)
		if err != nil {
			return nil
		}
		defer root.Close()
		for _, it := range items {
			if ctx.Err() != nil {
				return nil
			}
			img, _, err := browser.Preview(ctx, root, it, index)
			ch <- thumbResult{it.Path, gen, img, err}
		}
		return nil
	}); err != nil {
		cancel()
		for _, it := range items {
			ui.thumbs[it.Path].pending = false
			ui.thumbs[it.Path].none = true
		}
		return
	}
	ui.thumbsDone, ui.thumbsStop = ch, cancel
}

// paintThumb shows the preview of file in r, a placeholder while it is
// drawn, or an icon of its kind where there is no picture.
func (e *studio) paintThumb(p painter, r image.Rectangle, file string) {
	e.paintThumbOf(p, r, e.assetPanel, file)
}

func (e *studio) paintThumbOf(p painter, r image.Rectangle, ui *assetPanel, file string) {
	t := ui.thumbs[file]
	can := browser.Previewable(file)
	if can && (t == nil || t.stale && !t.pending) {
		ui.want = append(ui.want, file)
	}
	if t != nil && t.img != nil {
		size := p.px(r).Size()
		img := t.sized[size]
		if img == nil {
			img = scaleImage(t.img, size)
			if t.sized == nil {
				t.sized = map[image.Point]*image.RGBA{}
			}
			t.sized[size] = img
		}
		p.box(r, 3, theme.Edge, theme.Edge)
		p.picture(r, img)
		return
	}
	p.box(r, 3, theme.Edge, theme.Seam)
	if can && (t == nil || !t.none) {
		return // drawing
	}
	p.icon(assetKinds[kindOf(file)].icon, (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, r.Dy()*3/5, theme.Quiet)
}

// scaleImage gives src at size: each pixel averages the ones it covers,
// or repeats the nearest when larger.
func scaleImage(src *image.RGBA, size image.Point) *image.RGBA {
	dst := image.NewRGBA(image.Rectangle{Max: size})
	b := src.Rect
	if b.Empty() || size.X <= 0 || size.Y <= 0 {
		return dst
	}
	for y := range size.Y {
		y0 := b.Min.Y + y*b.Dy()/size.Y
		y1 := max(y0+1, b.Min.Y+(y+1)*b.Dy()/size.Y)
		for x := range size.X {
			x0 := b.Min.X + x*b.Dx()/size.X
			x1 := max(x0+1, b.Min.X+(x+1)*b.Dx()/size.X)
			var sum [4]int
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					o := src.PixOffset(sx, sy)
					for k := range 4 {
						sum[k] += int(src.Pix[o+k])
					}
				}
			}
			n, o := (x1-x0)*(y1-y0), dst.PixOffset(x, y)
			for k := range 4 {
				dst.Pix[o+k] = byte(sum[k] / n)
			}
		}
	}
	return dst
}
