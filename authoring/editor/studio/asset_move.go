package studio

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

// A fileStep is one change to the files of the project that can be undone. It
// counts as the last thing done as long as nothing was edited in the scene
// since, and then Ctrl+Z takes it back.
type fileStep struct {
	scene    *project.Scene
	revision uint64

	trashed  []browser.Trashed
	moved    []browser.Moved
	settings *settingsStep
}

type settingsStep struct {
	item     browser.Item
	old, now browser.ImportSettings
}

func (s *fileStep) what() string {
	switch {
	case s.moved != nil:
		return "move"
	case s.settings != nil:
		return "import settings"
	}
	return "delete"
}

func (e *studio) addFileStep(s fileStep) {
	if s.scene = e.scene; s.scene != nil {
		s.revision = s.scene.Document.Revision()
	}
	e.fileSteps = append(e.fileSteps, s)
}

// filesLast reports whether the last thing done was a change of files.
func (e *studio) filesLast() bool {
	if e.assetPanel == nil || e.scene == nil || len(e.fileSteps) == 0 {
		return false
	}
	s := e.fileSteps[len(e.fileSteps)-1]
	return s.scene == e.scene && s.revision == e.scene.Document.Revision()
}

// filesNext reports whether a change of files that is not done yet is the
// last thing the user asked for.
func (e *studio) filesNext() bool {
	ui := e.assetPanel
	return ui != nil && e.scene != nil && (ui.commit || len(ui.soon) > 0) &&
		ui.askedIn == e.scene && ui.askedAt == e.scene.Document.Revision()
}

// undoFiles takes the last change of files back. A change that still runs is
// the last one once it is done.
func (e *studio) undoFiles() { e.assetSoon(e.filesBack) }

func (e *studio) filesBack() {
	n := len(e.fileSteps)
	if n == 0 {
		return
	}
	switch s := e.fileSteps[n-1]; {
	case s.moved != nil:
		e.moveFiles(browser.Back(s.moved), true)
	case s.settings != nil:
		e.reimport(s.settings.item, s.settings.now, s.settings.old.Values, true)
	default:
		e.restoreFiles(s.trashed)
	}
}

// undoAfterFiles is Ctrl+Z while filesNext. What it takes back shows when the
// files are done: they may have failed.
func (e *studio) undoAfterFiles() {
	e.assetSoon(func() {
		switch {
		case e.filesLast():
			e.filesBack()
		case e.scene != nil && e.play == nil && e.conflict == nil:
			id, err := e.navigate(false)
			e.edited(id, err, "Undo    /    "+e.scene.Path)
		}
	})
}

// assetSoon does something with the files once the panel is idle: a scan that
// happens to run must not swallow what the user asked for. Requests run in
// the order they came.
func (e *studio) assetSoon(do func()) {
	ui := e.assetPanel
	if ui.askedIn = e.scene; e.scene != nil {
		ui.askedAt = e.scene.Document.Revision()
	}
	if ui.done != nil || len(ui.soon) > 0 {
		ui.soon = append(ui.soon, do)
		return
	}
	do()
}

// nextAsset starts what waits for the panel, and reports whether anything
// did.
func (e *studio) nextAsset() bool {
	ui := e.assetPanel
	if len(ui.soon) == 0 {
		return false
	}
	do := ui.soon[0]
	ui.soon = ui.soon[1:]
	do()
	if ui.done == nil {
		e.keepAssetProblem()
	}
	return true
}

// keepAssetProblem puts a problem where the next request in the queue does
// not write over it.
func (e *studio) keepAssetProblem() {
	if ui := e.assetPanel; ui != nil && ui.problem && len(ui.soon) > 0 {
		e.fail(errors.New(ui.note))
	}
}

// assetJob is assetOp for what the user asked for: it waits for a scan.
func (e *studio) assetJob(note string, work func(ctx context.Context, root *os.Root, res *assetResult, step func(assetStep)) error) {
	if e.assetPanel.done != nil {
		e.assetPanel.say(note, false)
	}
	e.assetSoon(func() { e.assetOp(note, work) })
}

// inUse reports whether a move may not touch a file now. The settings file is
// always open, but only a form with changes in it stands in the way: Studio
// reads the file again after a move.
func (e *studio) inUse(name string) bool {
	if name == project.SettingsFile {
		return e.draft != nil
	}
	return e.assetOpen(name)
}

// moveInto moves files into a folder of the project, all or none.
func (e *studio) moveInto(files []string, dir string) {
	var moves []browser.Moved
	for _, f := range files {
		if path.Dir(f) != dir {
			moves = append(moves, browser.Moved{From: f, To: path.Join(dir, path.Base(f))})
		}
	}
	if len(moves) == 0 {
		e.assetPanel.say("Already in "+folderName(dir), false)
		return
	}
	e.assetSoon(func() { e.moveFiles(moves, false) })
}

func (e *studio) moveFiles(moves []browser.Moved, undo bool) {
	ui := e.assetPanel
	e.painted = image.Point{}
	for _, m := range moves {
		if e.inUse(m.From) {
			ui.say("Close "+m.From+" before moving it. Nothing was moved", true)
			return
		}
	}
	if e.unsaved() {
		ui.say("Save your changes before moving files", true)
		return
	}
	// The worker cannot ask Studio what is open.
	open := map[string]bool{}
	for _, it := range ui.index.Items {
		open[it.Path] = e.inUse(it.Path)
	}
	lib, n := e.library, len(moves)
	e.assetOp("Moving "+files(n)+"…", func(ctx context.Context, root *os.Root, res *assetResult, step func(assetStep)) error {
		err := browser.MoveAll(ctx, root, moves, func(name string) bool { return open[name] }, func(i int) {
			if n > 1 {
				step(assetStep{fmt.Sprintf("Moving %d of %d: %s", i+1, n, path.Base(moves[i].From)), i, n})
			}
		})
		if err != nil {
			if errors.Is(err, browser.ErrPartly) {
				return err
			}
			return fmt.Errorf("%w. Nothing was moved", err)
		}
		if lib.baker != nil {
			lib.tell(ctx, "", nil, nil) // a move can take a folder
		}
		for _, m := range moves {
			res.picks = append(res.picks, m.To)
		}
		res.moved, res.restored = moves, undo
		what := files(n)
		if n == 1 {
			what = path.Base(moves[0].To)
		}
		if res.note = fmt.Sprintf("Moved %s to %s. Ctrl+Z brings it back", what, folderName(path.Dir(moves[0].To))); n > 1 {
			res.note = fmt.Sprintf("Moved %s to %s. Ctrl+Z brings them back", what, folderName(path.Dir(moves[0].To)))
		}
		if undo {
			res.note = "Moved " + what + " back"
		}
		return nil
	})
	ui.commit = ui.done != nil
}

// filesMoved follows files to their new paths.
func (e *studio) filesMoved(moves []browser.Moved) {
	to := map[string]string{}
	for _, m := range moves {
		to[m.From] = m.To
	}
	e.followMoves(to)
	// The settings name the scene that the game starts in.
	if e.shared != nil && e.draft == nil {
		f, err := project.ReadProfile(e.root, e.profileName)
		if err != nil {
			e.fail(err)
			return
		}
		e.shared = f
	}
}

// moveSheet asks for the folder to move the selected files to.
func (e *studio) moveSheet() {
	ui := e.assetPanel
	files := ui.picks()
	if len(files) == 0 || ui.index == nil {
		return
	}
	title := "Move " + path.Base(files[0]) + " to"
	if len(files) > 1 {
		title = fmt.Sprintf("Move %d files to", len(files))
	}
	inside := func(name string) bool { return strings.HasPrefix(name+"/", "assets/") }
	s := &sheet{name: "folder", title: title, note: "Select a destination, then confirm the move.", ask: "Find a folder",
		selectOnly: true, minRows: 5, rowHeight: 40, paintDetail: paintMoveFolder, chart: 38}
	s.rows = func(query string) []sheetRow {
		var rows []sheetRow
		for _, dir := range append([]string{"."}, ui.folders...) {
			label := dir
			if dir == "." {
				label = "Project folder"
			}
			if !matches(query, label) && !(dir == "." && matches(query, e.say(label))) {
				continue
			}
			row := sheetRow{id: dir, icon: "assets", label: label, raw: dir != ".", do: func() { e.closeSheet(); e.moveInto(files, dir) }}
			switch {
			case !slices.ContainsFunc(files, func(f string) bool { return path.Dir(f) != dir }):
				row.off, row.note = "the files are here already", "here now"
			case slices.ContainsFunc(files, func(f string) bool { return inside(f) != inside(dir) }):
				continue
			}
			rows = append(rows, row)
		}
		return rows
	}
	selected := func() *sheetRow {
		if s.index >= 0 && s.index < len(s.all) && s.all[s.index].open() {
			return &s.all[s.index]
		}
		return nil
	}
	s.foot = []popupItem{
		{action{label: "Move here", key: "Enter", primary: true}, func() {
			if row := selected(); row != nil {
				e.runRow(*row)
			}
		}},
		{action{label: "Cancel", key: "Esc"}, e.closeSheet},
	}
	s.paintChart = func(p painter, r image.Rectangle) {
		here := "—"
		row := selected()
		if row != nil {
			here = row.id
		}
		s.foot[0].off = row == nil
		p.assetPathLine(r, "Destination", here)
	}
	e.showSheet(s)
}

// askDeleteMany is askDelete for several files. They may use each other.
func (e *studio) askDeleteMany() {
	ui := e.assetPanel
	names := ui.picks()
	for _, name := range names {
		if e.assetOpen(name) {
			ui.say("Close "+name+" before deleting it", true)
			return
		}
	}
	if e.unsaved() {
		ui.say("Save your changes before deleting files", true)
		return
	}
	e.assetSoon(func() {
		e.assetOp("Checking what uses the files…", func(_ context.Context, _ *os.Root, res *assetResult, _ func(assetStep)) error {
			res.then = func() { e.confirmDeleteMany(names) }
			return nil
		})
	})
}

func (e *studio) confirmDeleteMany(names []string) {
	ui := e.assetPanel
	if err := ui.index.Complete(); err != nil {
		ui.say("Studio could not read every file, so it cannot tell what uses these. "+sentence(err), true)
		return
	}
	var used []sheetRow
	var items []browser.Item
	for _, name := range names {
		it, ok := ui.item(name)
		if !ok {
			continue
		}
		items = append(items, it)
		first := true
		for _, u := range ui.assetUsers(name) {
			if u.heading || slices.Contains(names, u.label) {
				continue
			}
			if first {
				used = append(used, sheetRow{heading: true, label: path.Base(name) + " is used by"})
				first = false
			}
			u.id = name + " " + u.label
			used = append(used, u)
		}
	}
	if len(used) > 0 {
		e.fileImpactSheet("Some of the files are in use", "Take them out there first. Nothing was deleted", used)
		return
	}
	if len(items) > 0 {
		e.trashSheet(items)
	}
}

// deleteAssets moves files to the trash of the project, all or none.
func (e *studio) deleteAssets(items []browser.Item) {
	n := len(items)
	e.assetSoon(func() {
		ui := e.assetPanel
		e.assetOp("Moving "+files(n)+" to the trash…", func(ctx context.Context, root *os.Root, res *assetResult, step func(assetStep)) (err error) {
			res.trashed, err = browser.TrashAll(ctx, root, items, func(i int) {
				if n > 1 {
					step(assetStep{fmt.Sprintf("Moving %d of %d to the trash", i+1, n), i, n})
				}
			})
			if used, ok := errors.AsType[*browser.UsedError](err); ok {
				return fmt.Errorf("%s uses %s by now. Nothing was deleted", used.By, path.Base(used.Path))
			}
			if res.note = "Moved " + files(n) + " to the trash. Ctrl+Z brings them back"; n == 1 {
				res.note = "Moved " + items[0].Path + " to the trash. Ctrl+Z brings it back"
			}
			return err
		})
		ui.commit = ui.done != nil
	})
}

func (e *studio) restoreFiles(trashed []browser.Trashed) {
	e.assetOp("Restoring "+files(len(trashed))+"…", func(_ context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
		left, err := browser.RestoreAll(root, trashed)
		if err != nil {
			res.left = left
			return err
		}
		for _, t := range trashed {
			res.picks = append(res.picks, t.Item.Path)
		}
		if res.restored, res.note = true, "Restored "+files(len(trashed)); len(trashed) == 1 {
			res.note = "Restored " + trashed[0].Item.Path
		}
		return nil
	})
	if ui := e.assetPanel; ui != nil {
		ui.commit = ui.done != nil
	}
}

// keepFileStep books what a finished job did to the files.
func (e *studio) keepFileStep(res assetResult) {
	n := len(e.fileSteps)
	switch {
	case res.restored && n > 0:
		e.fileSteps = e.fileSteps[:n-1]
	case res.left != nil && n > 0:
		e.fileSteps[n-1].trashed = res.left
	case res.err != nil:
	case len(res.trashed) > 0:
		e.addFileStep(fileStep{trashed: res.trashed})
	case len(res.moved) > 0:
		e.addFileStep(fileStep{moved: res.moved})
	case res.settings != nil:
		e.addFileStep(fileStep{settings: res.settings})
	}
	if len(res.moved) > 0 && res.err == nil {
		e.filesMoved(res.moved)
	}
}

// dropFolder is the folder of the panel under pt: a tile, a part of the path
// or a row of the tree.
func (e *studio) dropFolder(pt image.Point) (string, bool) {
	for _, b := range e.buttons {
		if !pt.In(b.bounds) {
			continue
		}
		for _, at := range []string{"assets/folder/", "assets/crumb/", "assets/tree/"} {
			if dir, ok := strings.CutPrefix(b.field, at); ok {
				return dir, true
			}
		}
		return "", false
	}
	return "", false
}

// dragInPanel follows a drag of files over the panel, where folders take
// them. It reports whether the pointer is there.
func (e *studio) dragInPanel(d *assetDrag, pt image.Point) bool {
	d.folder = ""
	if !e.overAssets(pt) {
		if d.moved { // what the view does not take keeps this
			d.why = fmt.Errorf("%s cannot go into the scene. Drop it on a folder", path.Base(d.file))
			e.status = sentence(d.why)
			e.painted = image.Point{}
		}
		return false
	}
	if !d.moved {
		d.moved = true
		e.loadDragged(d)
	}
	d.why = errors.New("drop it on a folder, or into the view")
	what := path.Base(d.file)
	if n := len(d.files); n > 1 {
		what = files(n)
	}
	e.status = what + "    /    Drop on a folder to move    /    Esc cancels"
	if dir, ok := e.dropFolder(pt); ok {
		if slices.ContainsFunc(d.files, func(f string) bool { return path.Dir(f) != dir }) {
			d.folder = dir
			e.status = "Move " + what + " to " + folderName(dir) + "    /    Esc cancels"
		} else {
			e.status = "Already in " + folderName(dir) + "    /    Esc cancels"
		}
	}
	e.painted = image.Point{}
	return true
}

// dropsOn reports whether a drag would move files into dir.
func (e *studio) dropsOn(dir string) bool {
	d := e.assetDrag()
	return d != nil && d.moved && d.folder == dir
}

// models are the files of the drag that can stand in the scene.
func (d *assetDrag) models() []string {
	return slices.DeleteFunc(slices.Clone(d.files), func(f string) bool { return kindOf(f) != modelKind })
}
