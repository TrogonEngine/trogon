package studio

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/editor/browser"
	theme "github.com/trogonengine/ui/style/studio"
)

type assetPanel struct {
	cancel                    context.CancelFunc
	index                     *browser.Dependencies
	plan                      *browser.MovePlan
	done                      chan assetResult
	step                      atomic.Pointer[string] // progress of the running job, from its worker
	commit                    bool
	filter, page, detail      int
	file, target, note        string
	editing, replace, problem bool
	reveal                    bool // turn the list's page to the selected file

	importing     bool              // the right side is the import form
	sources, into string            // what to import, and where to
	trash         []browser.Trashed // deletions to undo, the last one last

	thumbs     map[string]*assetThumb
	gen        int              // counts the indexes, to tell old previews
	thumbsDone chan thumbResult // nil while no previews are drawn
	thumbsStop context.CancelFunc
	want       []string // shown files without a current preview
}

type assetResult struct {
	index *browser.Dependencies
	plan  *browser.MovePlan
	moved string
	err   error

	partial            bool // index holds even with err
	note, selected     string
	trashed            *browser.Trashed
	restored, imported bool
}

func (e *studio) openAssetPanel() {
	if e.assetPanel != nil || e.drag != nil || e.play != nil || e.game.host != nil {
		return
	}
	if e.library == nil || e.library.group == nil {
		return
	}
	e.assetPanel = &assetPanel{thumbs: map[string]*assetThumb{}}
	e.assetJob(false, false)
}

// Scans and publication run off the app thread, serialized with the
// converter and file watcher. Only pollAssetPanel mutates UI state.
func (e *studio) assetJob(review, commit bool) {
	ui := e.assetPanel
	if ui == nil || ui.done != nil {
		return
	}
	from, to, token := ui.file, ui.target, ""
	if commit {
		if ui.plan == nil {
			return
		}
		if e.unsaved() {
			ui.problem = true
			ui.note = "Save edits before moving assets."
			return
		}
		for _, name := range append(slices.Clone(ui.plan.Rewrites), from) {
			if e.assetOpen(name) {
				ui.problem = true
				ui.note = "Close the affected file first or use the offline move command.  " + name
				return
			}
		}
		token = ui.plan.Token
	}
	ui.note, ui.problem, ui.editing = "Checking project links…", false, false
	if commit {
		ui.note = "Moving asset…"
	}
	done := make(chan assetResult, 1)
	ui.done, ui.commit = done, commit
	e.buttons = nil
	e.painted = image.Point{}
	dir, lib := e.root, e.library
	ctx, cancel := context.WithCancel(lib.group.Context())
	ui.cancel = cancel
	err := lib.group.Go("inspect", func(_ context.Context) error {
		defer cancel()
		var res assetResult
		defer func() { done <- res }()
		lib.importMu.Lock()
		defer lib.importMu.Unlock()
		root, err := os.OpenRoot(dir)
		if err != nil {
			res.err = err
			return nil
		}
		defer root.Close()
		if review {
			p, err := browser.ReviewMove(ctx, root, from, to)
			if err != nil {
				res.err = err
			} else {
				res.plan = &p
			}
			return nil
		}
		if commit {
			if err := browser.ConfirmMove(ctx, root, from, to, token); err != nil {
				res.err = err
				return nil
			}
			res.moved = to
			if lib.baker != nil {
				lib.tell(ctx, "Moved "+to, nil, nil) // a move can take a folder
			}
		}
		res.index, res.err = browser.Inspect(ctx, root)
		return nil
	})
	if err != nil {
		cancel()
		ui.cancel = nil
		ui.done = nil
		ui.problem = true
		ui.note = err.Error()
	}
}

func (e *studio) pollAssetPanel() {
	ui := e.assetPanel
	if ui == nil {
		return
	}
	e.pollThumbs()
	if ui.done == nil {
		return
	}
	select {
	case result := <-ui.done:
		ui.cancel = nil
		ui.step.Store(nil)
		if result.err == nil && result.index == nil && result.plan == nil {
			result.err = fmt.Errorf("asset scan stopped before completion")
		}
		ui.done, ui.commit, ui.plan, ui.note = nil, false, nil, ""
		if result.moved != "" {
			ui.selectFile(result.moved)
			ui.filter, ui.page = 0, 0
			ui.note = "Moved to " + result.moved
			ui.index = nil
		}
		if result.trashed != nil {
			ui.trash = append(ui.trash, *result.trashed)
		}
		if result.restored {
			ui.trash = ui.trash[:len(ui.trash)-1]
		}
		if result.imported {
			ui.importing, ui.sources = false, ""
		}
		if result.selected != "" {
			ui.selectFile(result.selected)
			ui.filter, ui.reveal = 0, true
		}
		if result.note != "" {
			ui.note = result.note
		}
		if result.err != nil {
			ui.problem = true
			ui.note = strings.TrimSpace(ui.note + "  " + result.err.Error())
		}
		switch {
		case result.err != nil && !(result.partial && result.index != nil):
		case result.plan != nil:
			ui.plan = result.plan
			ui.detail = 0
		default:
			// Previews of changed files are drawn again when shown.
			ui.gen++
			for _, t := range ui.thumbs {
				t.stale = true
			}
			ui.index = result.index
			if !slices.ContainsFunc(ui.index.Items, func(it browser.Item) bool { return it.Path == ui.file }) {
				note, problem := ui.note, ui.problem
				ui.selectFile("")
				if len(ui.index.Items) > 0 {
					ui.selectFile(ui.index.Items[0].Path)
				}
				ui.note, ui.problem = note, problem
			}
		}
		e.buttons = nil
		e.painted = image.Point{}
	default:
		if s := ui.step.Swap(nil); s != nil {
			ui.note = *s
			e.painted = image.Point{}
		}
	}
}

func (ui *assetPanel) selectFile(name string) {
	ui.file, ui.target, ui.detail = name, name, 0
	ui.problem, ui.editing, ui.replace = false, false, false
	ui.note = ""
	ui.plan = nil
}

func (e *studio) assetText(r rune) {
	ui := e.assetPanel
	if !ui.editing || ui.done != nil || e.access.focus != "" || !unicode.IsPrint(r) {
		return
	}
	ui.insert(string(r))
	ui.note = ""
	e.painted = image.Point{}
}

// field is the text the keyboard edits: the new path, or in the import
// form the files to import.
func (ui *assetPanel) field() (text *string, limit int) {
	if ui.importing {
		return &ui.sources, 16 << 10
	}
	return &ui.target, 1024
}

func (ui *assetPanel) insert(s string) {
	text, limit := ui.field()
	if ui.replace {
		*text = ""
		ui.replace = false
	}
	if len(*text)+len(s) <= limit {
		ui.problem = false
		*text += s
	}
}

func (e *studio) assetKey(key platform.Key, ctrl bool) {
	ui := e.assetPanel
	if key == platform.KeyEscape {
		e.closeAssets()
		return
	}
	if ui.done == nil && !ui.editing && ctrl && key == platform.KeyZ && ui.plan == nil {
		e.undoDelete()
		return
	}
	if ui.done != nil || !ui.editing {
		return
	}
	text, _ := ui.field()
	switch {
	case ctrl && key == platform.KeyA:
		ui.replace = true
	case ctrl && key == platform.KeyV:
		if e.win != nil {
			if clip, err := e.win.ClipboardRead(); err == nil {
				ui.insert(strings.Join(importPaths(clip), string(filepath.ListSeparator)))
			}
		}
	case key == platform.KeyBackspace:
		if ui.replace {
			*text = ""
		} else if *text != "" {
			r := []rune(*text)
			*text = string(r[:len(r)-1])
		}
		ui.replace = false
	case key == platform.KeyEnter || key == platform.KeyNumpadEnter:
		switch {
		case ui.importing:
			e.importFiles(importPaths(ui.sources))
		case ui.file != ui.target && ui.target != "":
			e.assetJob(true, false)
		}
	}
	e.painted = image.Point{}
}

func (e *studio) closeAssets() {
	ui := e.assetPanel
	if ui.done != nil && ui.commit {
		return
	}
	switch {
	case ui.plan != nil:
		ui.plan = nil
		ui.detail = 0
		ui.note = ""
		ui.problem = false
	case ui.importing && ui.done == nil:
		ui.importing, ui.editing, ui.note, ui.problem = false, false, "", false
	default:
		if ui.cancel != nil {
			ui.cancel()
		}
		if ui.thumbsStop != nil {
			ui.thumbsStop()
		}
		e.assetPanel = nil
	}
	e.leaveControls()
	e.buttons = nil
	e.painted = image.Point{}
}

type linkRow struct{ label, note string }

func bindingLabel(l browser.Binding) string {
	if l.Node != "" {
		return "Part " + l.Node
	}
	return strings.TrimPrefix(l.Field, "/")
}

func (ui *assetPanel) rows() []linkRow {
	var rows []linkRow
	if ui.plan != nil {
		for _, l := range ui.plan.Links {
			label := l.From
			if label == ui.file {
				label = l.Target
			}
			note := "Keep GUID"
			if l.GUID.IsZero() {
				note = "Keep path"
				if l.Target == ui.file || slices.Contains(ui.plan.Rewrites, ui.target) {
					note = "Update path"
				}
			}
			rows = append(rows, linkRow{label, note + "   /   " + bindingLabel(l)})
		}
	} else {
		for _, l := range ui.index.Consumers[ui.file] {
			rows = append(rows, linkRow{l.From, "Used by   /   " + bindingLabel(l)})
		}
		for _, l := range ui.index.Direct[ui.file] {
			label := l.Target
			if label == "" {
				label = "Missing " + l.GUID.String()
			}
			rows = append(rows, linkRow{label, "Uses   /   " + bindingLabel(l)})
		}
	}
	return rows
}

func (e *studio) paintAssetPanel(p painter) {
	ui := e.assetPanel
	ui.want = ui.want[:0]
	w, h := p.size.X, p.size.Y
	p.fill(image.Rect(0, 0, w, h), theme.Edge)
	btn := func(r image.Rectangle, id, label string, off, primary bool, do func()) {
		p.button(r, action{label: label, off: off, primary: primary}, button{field: "assets/" + id, do: do})
	}
	busy := ui.done != nil || ui.plan != nil
	p.text(image.Rect(24, 10, w-490, 58), "Assets", 18, theme.Bright, true)
	btn(image.Rect(w-338, 16, w-240, 48), "import", "Import", busy || ui.importing || ui.index == nil, false, e.beginImport)
	if len(ui.trash) > 0 {
		btn(image.Rect(w-478, 16, w-350, 48), "undo", "Undo delete", busy, false, e.undoDelete)
	}
	btn(image.Rect(w-118, 16, w-24, 48), "close", "Close", ui.commit, false, func() {
		if ui.plan != nil {
			ui.plan = nil
		}
		e.closeAssets()
	})
	btn(image.Rect(w-228, 16, w-130, 48), "refresh", "Refresh", ui.done != nil || ui.plan != nil, false, func() { e.assetJob(false, false) })
	msg, col := ui.note, uint32(theme.Soft)
	if msg == "" {
		msg = "Select an asset to inspect its links. Paths are relative to the project."
		if ui.plan != nil {
			msg = "Move writes the listed changes. Cancel keeps all files in place."
		} else if ui.importing {
			msg = "Import copies the files into the project. The originals stay where they are."
		}
	}
	if ui.problem {
		col = theme.Danger
	}
	p.hline(0, w, h-58, theme.Seam)
	p.paragraph(24, w-24, h-49, msg, col, 2)
	if ui.done != nil || ui.index == nil {
		return
	}
	index := ui.index
	split := min(460, w*42/100)
	p.fill(image.Rect(0, 64, split, h-58), theme.Rail)
	p.fill(image.Rect(split+1, 64, w, h-58), theme.Rail)
	pager := func(x0, x1, y int, page *int, total, per int, tag string, off bool) int {
		pages := max(1, (total+per-1)/per)
		*page = min(*page, pages-1)
		btn(image.Rect(x0, y, x0+38, y+30), tag+"-prev", "‹", off || *page == 0, false, func() { *page-- })
		btn(image.Rect(x1-38, y, x1, y+30), tag+"-next", "›", off || *page+1 >= pages, false, func() { *page++ })
		p.put(image.Rect(x0+40, y, x1-40, y+30), fmt.Sprintf("Page %d of %d", *page+1, pages), theme.Small, theme.Soft, false, alignMid)
		return per * (*page)
	}
	for i, label := range []string{fmt.Sprintf("All  %d", len(index.Items)), fmt.Sprintf("Orphans  %d", len(index.Orphans)), fmt.Sprintf("Broken  %d", len(index.Broken))} {
		width := (split - 32) / 3
		btn(image.Rect(16+i*width, 80, 12+(i+1)*width, 112), fmt.Sprint("filter-", i), label, ui.plan != nil, ui.filter == i, func() {
			ui.page, ui.filter, ui.editing, ui.note, ui.problem = 0, i, false, "", false
			if i == 1 {
				ui.note = "No known consumers. Code can still load these files."
			}
		})
	}
	total := []int{len(index.Items), len(index.Orphans), len(index.Broken)}[ui.filter]
	count := max(1, (h-245)/32)
	if ui.reveal && ui.filter == 0 {
		if i := slices.IndexFunc(index.Items, func(it browser.Item) bool { return it.Path == ui.file }); i >= 0 {
			ui.page = i / count
		}
	}
	ui.reveal = false
	start := pager(18, split-18, h-106, &ui.page, total, count, "list", ui.plan != nil)
	for i := start; i < min(start+count, total); i++ {
		var file string
		switch ui.filter {
		case 0:
			file = index.Items[i].Path
		case 1:
			file = index.Orphans[i]
		case 2:
			file = index.Broken[i].Path
		}
		y := 126 + (i-start)*32
		r := image.Rect(14, y, split-14, y+31)
		if ui.plan != nil {
			fg := uint32(theme.Quiet)
			if file == ui.file {
				fg = theme.Jade
			}
			p.text(r, file, theme.Small, fg, file == ui.file)
			continue
		}
		it := entryRow{label: file, selected: ui.file == file, indent: 2}
		if ui.filter == 2 {
			it.icon = "warning"
			it.tint = theme.Danger
		}
		p.row(r, it, button{field: fmt.Sprint("assets/file/", i), do: func() {
			ui.selectFile(file)
			if ui.filter == 2 {
				ui.problem = true
				ui.note = index.Broken[i].String()
			}
		}})
		e.paintThumb(p, image.Rect(r.Min.X+8, y+4, r.Min.X+32, y+28), file)
	}
	if total == 0 {
		p.text(image.Rect(24, 126, split-16, 160), "No matching files", theme.Body, theme.Quiet, false)
	}
	left, right := split+24, w-24
	if ui.importing {
		e.paintImport(p, left, right, h)
		return
	}
	if ui.file == "" {
		return
	}
	title := "Dependencies and consumers"
	if ui.plan != nil {
		title = "Review move"
	}
	e.paintThumb(p, image.Rect(left, 80, left+48, 128), ui.file)
	_, listed := ui.item(ui.file)
	btn(image.Rect(right-226, 76, right-112, 106), "duplicate", "Duplicate", busy || !listed, false, e.duplicateAsset)
	btn(image.Rect(right-104, 76, right, 106), "delete", "Delete", busy || !listed, false, e.deleteAsset)
	p.text(image.Rect(left+60, 77, right-236, 106), title, theme.Title, theme.Bright, true)
	p.text(image.Rect(left+60, 110, right, 136), ui.file, theme.Body, theme.Jade, true)
	y := 146
	if ui.plan != nil {
		y = p.paragraph(left, right, y, "To   "+ui.target, theme.Bright, 2)
		text := fmt.Sprintf("%d documents to update", len(ui.plan.Rewrites))
		if len(ui.plan.Rewrites) == 0 {
			text = "No document rewrites"
		} else if len(ui.plan.Rewrites) == 1 {
			text = "1 document to update"
		}
		if ui.plan.Sidecar {
			text += "    /    Move .meta with source"
		}
		p.text(image.Rect(left, y, right, y+26), text, theme.Small, theme.Soft, false)
		y += 36
		btn(image.Rect(right-228, h-109, right-122, h-77), "cancel", "Cancel", false, false, e.closeAssets)
		btn(image.Rect(right-112, h-109, right, h-77), "confirm", "Move", false, true, func() { e.assetJob(false, true) })
	} else {
		p.text(image.Rect(left, h-168, right, h-142), "New project path", theme.Small, theme.Soft, true)
		e.paintAssetField(p, image.Rect(left, h-136, right-122, h-100), "New project path", "path", func() {
			ui.editing = true
			ui.replace = true
			ui.problem = false
			ui.note = "Type a new path, then choose Review. The destination folder must exist."
		})
		btn(image.Rect(right-110, h-136, right, h-100), "review", "Review", ui.file == ui.target || ui.target == "", true, func() { e.assetJob(true, false) })
	}
	rows := ui.rows()
	bottom := h - 216
	if ui.plan != nil {
		bottom = h - 156
	}
	n := max(1, (bottom-y-8)/46)
	top := pager(left, right, bottom, &ui.detail, len(rows), n, "detail", false)
	if len(rows) == 0 {
		p.text(image.Rect(left, y, right, y+32), "No known links", theme.Body, theme.Quiet, false)
	}
	for _, row := range rows[top:min(top+n, len(rows))] {
		p.hline(left, right, y, theme.Seam)
		p.text(image.Rect(left, y+2, right, y+24), row.label, theme.Body, theme.Bright, false)
		p.text(image.Rect(left, y+23, right, y+42), row.note, theme.Small, theme.Soft, false)
		y += 46
	}
}

// paintAssetField draws the panel's text field, which edits ui.field.
func (e *studio) paintAssetField(p painter, r image.Rectangle, name, id string, do func()) {
	ui := e.assetPanel
	text, _ := ui.field()
	edge := uint32(theme.Seam)
	if ui.editing {
		edge = theme.Jade
	}
	p.box(r, 5, theme.Edge, edge)
	label := *text
	if ui.editing {
		if ui.replace {
			p.fill(r.Inset(5), theme.Selected)
		} else {
			label += "|"
		}
	}
	for len(label) > 1 && p.width(label, theme.Small, false) > r.Dx()-18 {
		label = string([]rune(label)[1:])
	}
	p.text(r.Inset(8), label, theme.Small, theme.Bright, false)
	p.register(r, button{name: name, role: "textbox", field: "assets/" + id, value: *text, editing: ui.editing, do: do})
}

// paintImport draws the import form in place of the selected asset.
func (e *studio) paintImport(p painter, left, right, h int) {
	ui := e.assetPanel
	into := ui.into + "/"
	if ui.into == "." {
		into = "the project folder"
	}
	p.text(image.Rect(left, 77, right, 106), "Import files", theme.Title, theme.Bright, true)
	y := p.paragraph(left, right, 116, "Copies each file into "+into+" and gives it a sidecar with a new GUID once its importer accepts it. A glTF brings its buffers and images. Character presets and screens are copied as they are.", theme.Soft, 4)
	p.paragraph(left, right, y+8, fmt.Sprintf("Paths are on this computer. Paste files copied in a file manager, or separate several paths with %q.", filepath.ListSeparator), theme.Quiet, 3)
	p.text(image.Rect(left, h-168, right, h-142), "Files to import", theme.Small, theme.Soft, true)
	e.paintAssetField(p, image.Rect(left, h-136, right-232, h-100), "Files to import", "sources", func() {
		ui.editing, ui.problem = true, false
	})
	p.button(image.Rect(right-222, h-136, right-112, h-100), action{label: "Cancel"}, button{field: "assets/import-cancel", do: e.closeAssets})
	p.button(image.Rect(right-110, h-136, right, h-100), action{label: "Import", primary: true, off: len(importPaths(ui.sources)) == 0}, button{field: "assets/import-start", do: func() {
		e.importFiles(importPaths(ui.sources))
	}})
}
