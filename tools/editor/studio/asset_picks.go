package studio

import (
	"errors"
	"fmt"
	"image"
	"path"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// Several files of the panel can be selected. ui.file is the last one that
// was chosen; ui.marked holds all of them, or nothing while it is alone.

// picks are the selected files, in the order they were chosen.
func (ui *assetPanel) picks() []string {
	switch {
	case ui.many():
		return slices.Clone(ui.marked)
	case ui.file != "":
		return []string{ui.file}
	}
	return nil
}

func (ui *assetPanel) many() bool { return len(ui.marked) > 1 }

func (ui *assetPanel) picked(name string) bool {
	return name == ui.file || slices.Contains(ui.marked, name)
}

// mark selects exactly names. The last one is the one that was chosen last.
func (ui *assetPanel) mark(names []string) {
	ui.file, ui.marked = "", nil
	if n := len(names); n > 0 {
		ui.file = names[n-1]
		if n > 1 {
			ui.marked = names
		}
	}
	ui.say("", false)
}

// toggle adds a file to the selection or takes it out.
func (ui *assetPanel) toggle(name string) {
	now := ui.picks()
	if i := slices.Index(now, name); i >= 0 {
		now = slices.Delete(now, i, i+1)
	} else {
		now = append(now, name)
	}
	ui.mark(now)
	ui.anchor = name
}

// markTo selects everything from where the selection began to name.
func (ui *assetPanel) markTo(name string) {
	var files []string
	for _, a := range ui.entries() {
		if !a.folder && !slices.Contains(files, a.path) {
			files = append(files, a.path)
		}
	}
	from, to := slices.Index(files, ui.anchor), slices.Index(files, name)
	if from < 0 || to < 0 {
		ui.selectFile(name)
		return
	}
	files = slices.Clone(files[min(from, to) : max(from, to)+1])
	if to < from {
		slices.Reverse(files)
	}
	ui.mark(files)
}

// markAll selects every file that the panel shows.
func (ui *assetPanel) markAll() {
	var files []string
	for _, a := range ui.entries() {
		if !a.folder && !slices.Contains(files, a.path) {
			files = append(files, a.path)
		}
	}
	ui.mark(files)
}

// dropGone forgets selected files that the project no longer has.
func (ui *assetPanel) dropGone() {
	have := map[string]bool{}
	for _, it := range ui.index.Items {
		have[it.Path] = true
	}
	ui.marked = slices.DeleteFunc(ui.marked, func(n string) bool { return !have[n] })
	if len(ui.marked) < 2 {
		if len(ui.marked) == 1 {
			ui.file = ui.marked[0]
		}
		ui.marked = nil
	}
	if !have[ui.file] {
		ui.file = ""
		if n := len(ui.marked); n > 0 {
			ui.file = ui.marked[n-1]
		}
	}
}

// pressAsset takes a click on a file. With Ctrl it joins or leaves the
// selection, and with Shift everything up to it is selected. It reports
// whether a drag may start.
func (e *studio) pressAsset(name string) (drag bool) {
	ui := e.assetPanel
	switch {
	case e.assetShift():
		ui.markTo(name)
	case e.assetCtrl:
		ui.toggle(name)
	case ui.many() && ui.picked(name):
		return true // a drag takes all of them; a click alone selects this one
	default:
		ui.selectFile(name)
		return true
	}
	e.painted = image.Point{}
	return false
}

func (e *studio) assetShift() bool { return e.access.shift || e.design.mods.IsShift() }

// markKey lets the space bar add the file under the keyboard focus to the
// selection, as a click with Ctrl does.
func (e *studio) markKey(key platform.Key) bool {
	if key != platform.KeySpace || !e.assetsShown() {
		return false
	}
	at := e.focusedControl()
	if at < 0 {
		return false
	}
	b := e.buttons[e.access.order[at]]
	name := b.tipPath()
	if _, ok := e.assetPanel.item(name); !ok || !isTile(b) {
		return false
	}
	e.assetPanel.toggle(name)
	e.painted = image.Point{}
	return true
}

// manyAction is mainAction for several files: what can be done with all.
func (e *studio) manyAction() (label, tip string, do func()) {
	files := e.assetPanel.picks()
	kind := kindOf(files[0])
	if slices.ContainsFunc(files, func(n string) bool { return kindOf(n) != kind }) {
		return "", "", nil
	}
	switch kind {
	case modelKind:
		return "Place", "Put the models side by side into the 3D view. You can also drag them there.", e.placeMany
	case sceneKind:
		return "Open", "Open each scene in a tab", func() {
			for _, name := range files {
				if err := e.openScene(name); err != nil {
					e.fail(fmt.Errorf("%s: %w", path.Base(name), err))
					break
				}
			}
			e.redraw()
		}
	}
	return "", "", nil
}

// placeMany puts the selected models into the middle of the view, side by
// side, as one undo step.
func (e *studio) placeMany() {
	switch {
	case !e.canMenu():
		e.fail(errors.New("stop Play before editing the scene"))
		return
	case e.flat || e.char.on || e.design.on:
		e.fail(errors.New("open the 3D view to put them into the scene"))
		return
	}
	s := spot{scene: e.scene, at: e.view.focus, normal: vec{0, 1, 0}, right: vec{1, 0, 0}}
	if h, ok := e.floorHeight(s.at[0], s.at[2]); ok {
		s.at[1] = h
	}
	if side := e.view.rotation().Rotate(vec{1, 0, 0}); side.Len() > 0 {
		s.right = side
	}
	e.placeModels(e.assetPanel.picks(), s)
}
