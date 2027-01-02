package studio

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const screenTabsHeight = 42

// Keep the configured screen available even if it is a new, unsaved file.
// Scan only on entering the designer or when the user requests a refresh.
func (e *studio) refreshScreens() {
	d := &e.design
	active := filepath.ToSlash(d.s.Path())
	d.files = []string{active}
	d.names = map[string]int{filepath.Base(active): 1}
	dir, err := os.OpenRoot(e.root)
	if err != nil {
		e.fail(err)
		return
	}
	defer dir.Close()
	names, err := world.SceneFiles(dir, ".screen")
	if err != nil {
		e.fail(err)
		return
	}
	for _, name := range names {
		if name == active {
			continue
		}
		if info, err := dir.Lstat(name); err == nil && info.Mode().IsRegular() {
			d.files = append(d.files, name)
			d.names[filepath.Base(name)]++
		}
	}
	slices.Sort(d.files)
}

// Only the active screen owns a journal. Open the destination first, so a
// failed load leaves the user in the current editor with its undo history.
func (e *studio) switchScreen(name string) error {
	d := &e.design
	if !d.on || d.live != nil || d.button || !slices.Contains(d.files, name) {
		return errors.New("choose a project screen while editing")
	}
	if name == filepath.ToSlash(d.s.Path()) {
		return nil
	}
	if _, editing := d.s.LookDraft(); editing {
		return errors.New("finish editing the look before switching screens")
	}
	if d.s.Edited() {
		return errors.New("save the current screen with Ctrl+S before switching")
	}
	// An item removed since the last refresh must not open as an empty template.
	dir, err := os.OpenRoot(e.root)
	if err != nil {
		return err
	}
	info, err := dir.Lstat(name)
	dir.Close()
	if err != nil || !info.Mode().IsRegular() {
		e.refreshScreens()
		return errors.New("screen no longer available: " + name)
	}
	next, err := e.loadScreen(e.view.w.App(), name)
	if err != nil {
		return err
	}
	next.SetDevice(d.s.Device())
	if err := d.s.Close(); err != nil {
		return errors.Join(err, next.Close())
	}
	d.editor.Close()
	d.s, d.editor, d.held, d.dirty = next, nil, 0, false
	e.screenPath = name
	e.enterScreen()
	return nil
}

func (e *studio) chooseScreen(name string) {
	if err := e.switchScreen(name); err != nil {
		e.fail(err)
	}
	e.painted = image.Point{}
}

func (e *studio) nextScreen(dir int) {
	d := &e.design
	if n := len(d.files); n > 1 {
		at := slices.Index(d.files, filepath.ToSlash(d.s.Path()))
		e.chooseScreen(d.files[(at+dir+n)%n])
	}
}

func (e *studio) paintScreenTabs(p painter) {
	d := &e.design
	top, bottom := topH, topH+screenTabsHeight
	mid := (top + bottom) / 2
	p.fill(image.Rect(0, top, p.size.X, bottom), theme.Coal)
	p.hline(0, p.size.X, bottom-1, theme.Seam)
	p.icon("assets", pad+8, mid, 16, theme.Soft)
	p.text(image.Rect(pad+26, top, 108, bottom), "Screens", theme.Small, theme.Bright, true)
	r := image.Rect(110, top+5, 142, bottom-5)
	p.help(146, mid, "Screens")
	if p.over(r) {
		p.box(r, 4, theme.Raised, theme.Bevel)
	}
	p.icon("refresh", 126, mid, 14, theme.Soft)
	p.register(r, button{name: "Refresh screens", field: "screen/refresh", do: e.refreshScreens})
	wide := max(0, p.width("New", theme.Body, false)-p.own().width("New", theme.Body, false)) // in another language
	p.button(image.Rect(172, top+5, 246+wide, bottom-5), action{icon: "add", label: "New"}, button{name: "New screen", field: "screen/new", tip: "Make a screen in " + folderName(e.screenFolder()), do: func() { e.askNewScreen(e.screenFolder()) }})
	x := 254 + wide
	end := p.size.X - 154
	if e.canToggleAssets() {
		// The designer has no scene hierarchy to open the project files from.
		at := image.Rect(p.size.X-122, top+5, p.size.X-10, bottom-5)
		e.paintAssetToggle(p, at)
		end = at.Min.X - 154
	}
	n := len(d.files)
	active := slices.Index(d.files, filepath.ToSlash(d.s.Path()))
	start, count := 0, max(1, (end-x)/158)
	if n > count {
		start = max(0, active/count*count)
		p.button(image.Rect(end, top+5, end+32, bottom-5), action{label: "‹"}, button{name: "Previous screen", field: "screen/prev", do: func() { e.nextScreen(-1) }})
		p.button(image.Rect(end+38, top+5, end+70, bottom-5), action{label: "›"}, button{name: "Next screen", field: "screen/next", do: func() { e.nextScreen(1) }})
	}
	for i := start; i < min(n, start+count); i++ {
		file := d.files[i]
		name := filepath.Base(file)
		if d.names[name] > 1 {
			name = file
		}
		w := min(max(134, p.own().width(name, theme.Small, true)+58), (end-x)/max(1, min(n, start+count)-i))
		tab := image.Rect(x, top, x+w, bottom-1)
		fg, icon := uint32(theme.Soft), uint32(theme.Quiet)
		switch {
		case i == active:
			p.fill(tab, theme.Rail)
			p.fill(image.Rect(x, top, x+w, top+2), theme.Jade)
			fg, icon = theme.Bright, theme.Jade
		case p.over(tab):
			p.fill(tab, theme.Raised)
			fg = theme.Bright
		}
		p.icon("screen", x+22, mid, 14, icon)
		p.own().text(image.Rect(x+38, top, x+w-14, bottom), name, theme.Small, fg, i == active)
		p.register(tab, button{role: "tab", name: name, selected: i == active, field: "screen/" + file, do: func() { e.chooseScreen(file) }})
		x += w
	}
	if n > 1 {
		p.put(image.Rect(end+74, top, end+150, bottom), "Ctrl+Tab", theme.Small, theme.Quiet, false, alignMid)
	}
}
