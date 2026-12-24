package studio

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/editor/browser"
	"github.com/trogonengine/editor/project"
)

// assetFile is where the project file name lies on this computer.
func (e *studio) assetFile(name string) string {
	return filepath.Join(e.root, filepath.FromSlash(name))
}

// folderName is how a sentence calls the folder dir.
func folderName(dir string) string {
	if dir == "." {
		return "the project folder"
	}
	return dir + "/"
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

// An importReport is what became of the files of one import. The failures
// stay in the panel until they are dismissed.
type importReport struct {
	total  int
	failed []importFail
	done   []browser.Item
}

type importFail struct{ name, why string }

// askImport asks for files by their paths.
func (e *studio) askImport() {
	ui := e.assetPanel
	if ui == nil || ui.done != nil {
		return
	}
	e.showSheet(&sheet{name: "import", title: "Import files", note: "Copies them into " + folderName(ui.dir) + ". You can also drop files on the window", ask: "Paste files, or type their paths", done: "Import",
		paste: func(text string) string { return strings.Join(importPaths(text), string(filepath.ListSeparator)) },
		foot:  []popupItem{{action{label: "Cancel", key: "Esc"}, e.closeSheet}},
		enter: func(text string) error {
			files := importPaths(text)
			if len(files) == 0 {
				return errors.New("type the path of a file")
			}
			e.closeSheet()
			e.importFiles(files, nil)
			return nil
		}})
}

// importFiles copies files from outside the project into the open folder and
// imports them, each on its own: one failure leaves the others. With a spot,
// what can stand in the scene goes there afterwards.
func (e *studio) importFiles(paths []string, at *spot) {
	ui := e.assetPanel
	if ui == nil || len(paths) == 0 {
		return
	}
	dir := ui.dir
	if at != nil && dir != "assets" && !strings.HasPrefix(dir, "assets/") {
		dir = "assets" // a scene can use nothing from elsewhere
	}
	e.assetOp(fmt.Sprintf("Importing %s…", files(len(paths))), func(ctx context.Context, root *os.Root, res *assetResult, step func(assetStep)) error {
		rep := &importReport{total: len(paths)}
		for i, src := range paths {
			step(assetStep{fmt.Sprintf("Importing %d of %d: %s", i+1, len(paths), filepath.Base(src)), i, len(paths)})
			it, err := browser.ImportFile(ctx, root, dir, src)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				rep.failed = append(rep.failed, importFail{filepath.Base(src), importProblem(err, src)})
				continue
			}
			rep.done = append(rep.done, it)
			res.selected = it.Path
		}
		switch n := len(rep.done); {
		case n == 1:
			res.note = "Imported " + res.selected
		case n > 1:
			res.note = fmt.Sprintf("Imported %s into %s", files(n), folderName(dir))
		}
		if len(rep.failed) > 0 {
			res.report = rep
		}
		if at != nil && len(rep.done) > 0 {
			res.then = func() { e.placeImported(rep.done, *at) }
		}
		return nil
	})
}

func files(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// importProblem says why src was not imported. The name is shown beside it.
func importProblem(err error, src string) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if missing, ok := errors.AsType[*fs.PathError](err); ok && filepath.Base(missing.Path) != filepath.Base(src) {
			return "It needs " + filepath.Base(missing.Path) + ", which is not beside it"
		}
		return "There is no such file"
	case errors.Is(err, fs.ErrPermission):
		return "Studio may not read this file"
	}
	text := err.Error()
	for {
		rest, ok := strings.CutPrefix(text, filepath.Base(src)+": ")
		if !ok {
			return sentence(errorText(text))
		}
		text = rest
	}
}

// showImportProblems lists every file that failed, with the whole reason.
func (e *studio) showImportProblems() {
	ui := e.assetPanel
	if ui == nil || ui.report == nil {
		return
	}
	var rows []sheetRow
	for i, f := range ui.report.failed {
		rows = append(rows, sheetRow{id: fmt.Sprint(i), icon: "warning", label: f.name, note: f.why})
	}
	e.showSheet(&sheet{name: "failed", title: "Not imported", note: "The other files are in the project", rows: func(string) []sheetRow { return rows },
		foot: []popupItem{{action{label: "Close", key: "Esc", primary: true}, e.closeSheet}}})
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
	e.assetOp("Duplicating "+item.Path+"…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
		cp, err := browser.Duplicate(ctx, root, item, types)
		if err != nil {
			return err
		}
		res.selected, res.note = cp.Path, "Duplicated as "+cp.Path
		return nil
	})
}

// askMove asks for a new path, and then shows what the move changes.
func (e *studio) askMove() {
	ui := e.assetPanel
	from := ui.file
	if _, ok := ui.item(from); !ok || ui.done != nil {
		return
	}
	e.showSheet(&sheet{name: "move", title: "Rename or move " + path.Base(from), note: "The folder must exist. Everything that uses the file keeps working", ask: "New path in the project", text: from, done: "Continue",
		foot: []popupItem{{action{label: "Cancel", key: "Esc"}, e.closeSheet}},
		enter: func(to string) error {
			if to = path.Clean(filepath.ToSlash(to)); to == from || to == "." {
				return errors.New("type a new path")
			}
			if path.Ext(to) == "" {
				to += path.Ext(from)
			}
			if _, err := os.Lstat(e.assetFile(to)); err == nil {
				return fmt.Errorf("%s exists already", to)
			}
			e.closeSheet()
			e.reviewMove(from, to)
			return nil
		}})
}

func (e *studio) reviewMove(from, to string) {
	e.assetOp("Checking what uses "+path.Base(from)+"…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
		plan, err := browser.ReviewMove(ctx, root, from, to)
		if err != nil {
			return err
		}
		res.then = func() { e.confirmMove(plan) }
		return nil
	})
}

func (e *studio) confirmMove(plan browser.MovePlan) {
	note := "No other file has to change"
	if n := len(plan.Rewrites); n > 0 {
		note = "Studio corrects the path in " + files(n)
	}
	e.showSheet(&sheet{name: "confirm", title: "Move " + path.Base(plan.From) + " to " + plan.To + "?", note: note, rows: func(string) []sheetRow {
		var rows []sheetRow
		for _, file := range plan.Rewrites {
			rows = append(rows, sheetRow{icon: assetKinds[kindOf(file)].icon, label: file, note: "path changes"})
		}
		return append([]sheetRow{{icon: "check", label: "Move it", do: func() { e.closeSheet(); e.moveAsset(plan) }}, {icon: "undo", label: "Leave it where it is", do: e.closeSheet}}, rows...)
	}})
}

func (e *studio) moveAsset(plan browser.MovePlan) {
	ui := e.assetPanel
	if ui == nil || ui.done != nil {
		return
	}
	if e.unsaved() {
		ui.say("Save your changes before moving files", true)
		return
	}
	for _, name := range append(slices.Clone(plan.Rewrites), plan.From) {
		if e.assetOpen(name) {
			ui.say("Close "+name+" before moving this file", true)
			return
		}
	}
	lib := e.library
	e.assetOp("Moving "+plan.From+"…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
		if err := browser.ConfirmMove(ctx, root, plan.From, plan.To, plan.Token); err != nil {
			return err
		}
		if lib.baker != nil {
			lib.tell(ctx, "Moved "+plan.To, nil, nil) // a move can take a folder
		}
		res.selected, res.note = plan.To, "Moved to "+plan.To
		return nil
	})
	ui.commit = ui.done != nil
}

// assetUsers lists the files that use the asset, by what they are.
func (ui *assetPanel) assetUsers(name string) []sheetRow {
	places := map[string]int{}
	for _, l := range ui.index.Consumers[name] {
		places[l.From]++
	}
	var users []string
	for file := range places {
		users = append(users, file)
	}
	group := func(file string) assetKind {
		if k := kindOf(file); k == sceneKind || k == prefabKind {
			return k
		}
		return everyKind // the last group
	}
	slices.SortFunc(users, func(a, b string) int {
		x, y := group(a), group(b)
		if (x == everyKind) != (y == everyKind) {
			return cmp.Compare(y, x)
		}
		return cmp.Or(cmp.Compare(x, y), strings.Compare(a, b))
	})
	var rows []sheetRow
	for i, file := range users {
		if i == 0 || group(file) != group(users[i-1]) {
			title := "Assets"
			if k := group(file); k != everyKind {
				title = assetKinds[k].name
			}
			rows = append(rows, sheetRow{heading: true, label: title})
		}
		note := "in one place"
		if n := places[file]; n > 1 {
			note = fmt.Sprintf("in %d places", n)
		}
		rows = append(rows, sheetRow{icon: assetKinds[kindOf(file)].icon, label: file, note: note, id: file})
	}
	return rows
}

// showLinks says what uses the selected asset and what it uses, from the
// files as they are now.
func (e *studio) showLinks() {
	ui := e.assetPanel
	item, ok := ui.item(ui.file)
	if !ok {
		return
	}
	e.assetOp("Checking what uses "+path.Base(item.Path)+"…", func(_ context.Context, _ *os.Root, res *assetResult, _ func(assetStep)) error {
		res.then = func() {
			goes := func(rows []sheetRow) []sheetRow {
				for i := range rows {
					if file := rows[i].id; file != "" {
						rows[i].do = func() { e.closeSheet(); ui.show(file); e.painted = image.Point{} }
					}
				}
				return rows
			}
			rows := goes(ui.assetUsers(item.Path))
			note := "Only what is saved counts. Choose a file to find it in the panel"
			if len(rows) == 0 {
				rows = []sheetRow{{icon: "check", label: "No scene, prefab or asset uses it"}}
			}
			seen := map[string]bool{}
			var uses []sheetRow
			for _, l := range ui.index.Direct[item.Path] {
				switch {
				case l.Target == "" && !seen[l.GUID.String()]:
					seen[l.GUID.String()] = true
					uses = append(uses, sheetRow{icon: "warning", label: "A missing file", note: l.GUID.String()})
				case l.Target != "" && !seen[l.Target]:
					seen[l.Target] = true
					uses = append(uses, sheetRow{icon: assetKinds[kindOf(l.Target)].icon, label: l.Target, id: l.Target})
				}
			}
			if len(uses) > 0 {
				rows = append(append(rows, sheetRow{heading: true, label: "It uses"}), goes(uses)...)
			}
			e.showSheet(&sheet{name: "links", title: "What uses " + path.Base(item.Path), note: note, rows: func(string) []sheetRow { return rows }})
		}
		return nil
	})
}

// askDelete lists what uses the selected asset. Only an unused one can go,
// and it goes to the trash of the project.
func (e *studio) askDelete() {
	ui := e.assetPanel
	item, ok := ui.item(ui.file)
	switch {
	case !ok || ui.done != nil:
		return
	case e.unsaved():
		// The edits could use the file without any file saying so yet.
		ui.say("Save your changes before deleting files", true)
	case e.assetOpen(item.Path):
		ui.say("Close "+item.Path+" before deleting it", true)
	default:
		e.assetOp("Checking what uses "+path.Base(item.Path)+"…", func(_ context.Context, _ *os.Root, res *assetResult, _ func(assetStep)) error {
			res.then = func() { e.confirmDelete(item) }
			return nil
		})
	}
	e.painted = image.Point{}
}

func (e *studio) confirmDelete(item browser.Item) {
	ui := e.assetPanel
	base := path.Base(item.Path)
	if err := ui.index.Complete(); err != nil {
		ui.say("Studio could not read every file, so it cannot tell what uses "+base+". "+sentence(err), true)
		return
	}
	if users := ui.assetUsers(item.Path); len(users) > 0 {
		n := 0
		for _, u := range users {
			if !u.heading {
				n++
			}
		}
		verb := "use"
		if n == 1 {
			verb = "uses"
		}
		e.showSheet(&sheet{name: "used", title: base + " is in use", note: fmt.Sprintf("%s %s it. Take it out there first, then delete it", files(n), verb), rows: func(string) []sheetRow { return users },
			foot: []popupItem{{action{label: "Close", key: "Esc", primary: true}, e.closeSheet}}})
		return
	}
	e.showSheet(&sheet{name: "delete", title: "Delete " + base + "?", note: "No scene, prefab or asset uses it. Code of the game still could", rows: func(string) []sheetRow {
		return []sheetRow{
			{icon: "trash", label: "Move it to the trash", do: func() { e.closeSheet(); e.deleteAsset(item) }},
			{icon: "undo", label: "Keep it", do: e.closeSheet},
		}
	}})
}

func (e *studio) deleteAsset(item browser.Item) {
	e.assetOp("Moving "+item.Path+" to the trash…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
		index, err := browser.Inspect(ctx, root)
		if err != nil {
			return err
		}
		t, err := browser.Trash(ctx, root, item, index)
		if err != nil {
			return err
		}
		res.trashed = &t
		res.note = "Moved " + item.Path + " to the trash. Ctrl+Z brings it back"
		return nil
	})
}

// deletedLast reports whether the last thing done was to delete an asset.
func (e *studio) deletedLast() bool {
	ui := e.assetPanel
	return ui != nil && len(ui.trash) > 0 && ui.trashScene == e.scene && ui.trashRevision == e.scene.Document.Revision()
}

// undoDelete restores the last asset the panel moved to the trash.
func (e *studio) undoDelete() {
	ui := e.assetPanel
	if len(ui.trash) == 0 {
		return
	}
	t := ui.trash[len(ui.trash)-1]
	e.assetOp("Restoring "+t.Item.Path+"…", func(_ context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
		if _, err := browser.Restore(root, t); err != nil {
			return err
		}
		res.restored, res.selected, res.note = true, t.Item.Path, "Restored "+t.Item.Path
		return nil
	})
}
