package studio

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/editor/browser"
	"github.com/trogonengine/editor/project"
	theme "github.com/trogonengine/ui/style/studio"
)

// assetOp runs a file operation of the asset panel off the app thread,
// serialized with the converter and file watcher, and then scans the
// project again, also after a partial failure. work may report its
// progress with step, which the panel shows on the next frame.
func (e *studio) assetOp(note string, work func(ctx context.Context, root *os.Root, res *assetResult, step func(string)) error) {
	ui := e.assetPanel
	if ui == nil || ui.done != nil || e.library == nil || e.library.group == nil {
		return
	}
	ui.note, ui.problem, ui.editing = note, false, false
	ui.step.Store(nil)
	done := make(chan assetResult, 1)
	ui.done = done
	e.buttons = nil
	e.painted = image.Point{}
	dir, lib := e.root, e.library
	ctx, cancel := context.WithCancel(lib.group.Context())
	ui.cancel = cancel
	step := func(s string) { ui.step.Store(&s) }
	err := lib.group.Go("assets", func(_ context.Context) error {
		defer cancel()
		res := assetResult{partial: true}
		defer func() { done <- res }()
		lib.importMu.Lock()
		defer lib.importMu.Unlock()
		root, err := os.OpenRoot(dir)
		if err != nil {
			res.err = err
			return nil
		}
		defer root.Close()
		err = work(ctx, root, &res, step)
		index, scan := browser.Inspect(ctx, root)
		if scan == nil {
			res.index = index
		}
		res.err = errors.Join(err, scan)
		return nil
	})
	if err != nil {
		cancel()
		ui.cancel, ui.done = nil, nil
		ui.problem, ui.note = true, err.Error()
	}
}

// assetOpen reports whether Studio has the file name open, so that a
// change on disk would race an edit.
func (e *studio) assetOpen(name string) bool {
	open := name == e.charPath || name == e.screenPath || name == project.SettingsFile && e.shared != nil
	for _, sc := range e.open {
		open = open || name == sc.Path
	}
	return open
}

func (ui *assetPanel) item(name string) (browser.Item, bool) {
	if ui.index != nil {
		for _, it := range ui.index.Items {
			if it.Path == name {
				return it, true
			}
		}
	}
	return browser.Item{}, false
}

// beginImport shows the import form. Files go to the folder of the
// selected asset under assets/, else to assets/ where the project has one.
func (e *studio) beginImport() {
	ui := e.assetPanel
	ui.importing, ui.editing, ui.replace, ui.problem = true, true, false, false
	ui.into = path.Dir(ui.file)
	if !strings.HasPrefix(ui.file, "assets/") {
		ui.into = "."
		if info, err := os.Stat(filepath.Join(e.root, "assets")); err == nil && info.IsDir() {
			ui.into = "assets"
		} else if ui.file != "" {
			ui.into = path.Dir(ui.file)
		}
	}
	ui.note = ""
	e.buttons = nil
	e.painted = image.Point{}
}

// importPaths reads pasted text: paths, or file:// URLs as file managers
// copy them, one per line or separated by the list separator.
func importPaths(text string) []string {
	var out []string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if u, err := url.Parse(line); err == nil && u.Scheme == "file" {
			out = append(out, filepath.FromSlash(u.Path))
			continue
		}
		for _, p := range filepath.SplitList(line) {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

// importDropped imports the files dropped on the window: it opens the
// asset panel and waits for it to be idle. Where the panel cannot open
// (play mode, a drag in the viewport) the drop is refused.
func (e *studio) importDropped() {
	if len(e.dropped) == 0 {
		return
	}
	if e.assetPanel == nil {
		e.openAssetPanel()
		if e.assetPanel == nil {
			if e.log != nil {
				e.log.Warn("studio: files dropped while the asset panel cannot open; not imported", "files", len(e.dropped))
			}
			e.dropped = nil
			return
		}
	}
	if e.assetPanel.done != nil {
		return // a scan or another operation is running
	}
	paths := e.dropped
	e.dropped = nil
	e.importFiles(paths)
}

// importFiles copies files from outside the project into the import
// folder and imports them, each on its own: one failure leaves the others.
func (e *studio) importFiles(paths []string) {
	ui := e.assetPanel
	if ui == nil || len(paths) == 0 {
		return
	}
	dir := ui.into
	if dir == "" {
		dir = "."
	}
	e.assetOp(fmt.Sprintf("Importing %d files…", len(paths)), func(ctx context.Context, root *os.Root, res *assetResult, step func(string)) error {
		var errs []error
		n := 0
		for i, src := range paths {
			step(fmt.Sprintf("Importing %d of %d: %s", i+1, len(paths), filepath.Base(src)))
			it, err := browser.ImportFile(ctx, root, dir, src)
			if err != nil {
				errs = append(errs, err)
				if ctx.Err() != nil {
					break
				}
				continue
			}
			res.selected = it.Path
			n++
		}
		switch n {
		case 0:
		case 1:
			res.note = "Imported " + res.selected
		default:
			res.note = fmt.Sprintf("Imported %d files into %s", n, dir)
		}
		res.imported = n > 0
		return errors.Join(errs...)
	})
}

// duplicateAsset copies the selected asset beside itself with a new GUID.
func (e *studio) duplicateAsset() {
	ui := e.assetPanel
	item, ok := ui.item(ui.file)
	if !ok {
		return
	}
	var types *world.Types
	if e.scene != nil {
		if st := e.store(); st != nil {
			types = st.Types()
		}
	}
	e.assetOp("Duplicating "+item.Path+"…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(string)) error {
		cp, err := browser.Duplicate(ctx, root, item, types)
		if err != nil {
			return err
		}
		res.selected, res.note = cp.Path, "Duplicated as "+cp.Path
		return nil
	})
}

// deleteAsset moves the selected asset to the project's trash. It refuses
// while another file uses it or Studio has unsaved edits, which could use
// it without the files saying so yet.
func (e *studio) deleteAsset() {
	ui := e.assetPanel
	item, ok := ui.item(ui.file)
	switch {
	case !ok:
		return
	case len(ui.index.Consumers[item.Path]) > 0:
		users := ui.index.Consumers[item.Path]
		ui.problem = true
		ui.note = fmt.Sprintf("Used by %s", users[0].From)
		if len(users) > 1 {
			ui.note += fmt.Sprintf(" and %d more", len(users)-1)
		}
		ui.note += ". Remove those links before deleting."
	case e.unsaved():
		ui.problem, ui.note = true, "Save edits before deleting assets."
	case e.assetOpen(item.Path):
		ui.problem, ui.note = true, "Close "+item.Path+" before deleting it."
	default:
		e.assetOp("Moving "+item.Path+" to the trash…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(string)) error {
			index, err := browser.Inspect(ctx, root)
			if err != nil {
				return err
			}
			t, err := browser.Trash(ctx, root, item, index)
			if err != nil {
				return err
			}
			res.trashed = &t
			res.note = "Moved " + item.Path + " to the trash. Undo puts it back."
			return nil
		})
	}
	e.painted = image.Point{}
}

// undoDelete restores the last asset the panel moved to the trash.
func (e *studio) undoDelete() {
	ui := e.assetPanel
	if len(ui.trash) == 0 {
		return
	}
	t := ui.trash[len(ui.trash)-1]
	e.assetOp("Restoring "+t.Item.Path+"…", func(_ context.Context, root *os.Root, res *assetResult, _ func(string)) error {
		if _, err := browser.Restore(root, t); err != nil {
			return err
		}
		res.restored, res.selected, res.note = true, t.Item.Path, "Restored "+t.Item.Path
		return nil
	})
}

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
func (e *studio) pollThumbs() {
	ui := e.assetPanel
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
	ui := e.assetPanel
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
	icon := "assets"
	switch strings.ToLower(path.Ext(file)) {
	case ".character":
		icon = "person"
	case ".scene", ".prefab", ".glb", ".gltf":
		icon = "cube"
	case ".screen":
		icon = "screen"
	case ".wav", ".ogg":
		icon = "speech"
	}
	p.icon(icon, (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, r.Dy()*3/5, theme.Quiet)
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
