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

	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/browser"
	"github.com/trogonengine/trogon/editor/project"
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
	if ui == nil || ui.busy() {
		return
	}
	s := &sheet{name: "import", title: "Import files", ask: "Paste files, or type their paths", done: "Import", previewInput: true, readOnly: true,
		minRows: 4, rowHeight: 46, paintDetail: paintAssetDetail, chart: 38}
	s.paste = func(text string) string {
		joined := strings.Join(importPaths(text), string(filepath.ListSeparator))
		if joined != "" && s.text != "" && !strings.HasSuffix(s.text, string(filepath.ListSeparator)) {
			return string(filepath.ListSeparator) + joined
		}
		return joined
	}
	s.rows = func(text string) []sheetRow {
		var rows []sheetRow
		names := importPaths(text)
		for i, name := range names {
			row := sheetRow{label: name, raw: true, id: fmt.Sprint(i), icon: assetKinds[kindOf(name)].icon}
			row.side = &popupItem{action{icon: "close", label: "Remove from list"}, func() {
				remaining := slices.Delete(slices.Clone(names), i, i+1)
				e.editSheet(strings.Join(remaining, string(filepath.ListSeparator)))
			}}
			rows = append(rows, row)
		}
		return rows
	}
	s.paintChart = func(p painter, r image.Rectangle) {
		p.assetPathLine(r, "Destination", ui.dir)
		s.foot = []popupItem{{action{label: "Cancel", key: "Esc"}, e.closeSheet}}
		if len(s.all) > 0 {
			s.foot = append(s.foot, popupItem{action{label: "Clear list"}, func() { e.editSheet("") }})
		}
	}
	s.enter = func(text string) error {
		files := importPaths(text)
		if len(files) == 0 {
			return errors.New("type the path of a file")
		}
		e.closeSheet()
		e.importFiles(files, nil)
		return nil
	}
	e.showSheet(s)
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
	e.assetJob(fmt.Sprintf("Importing %s…", files(len(paths))), func(ctx context.Context, root *os.Root, res *assetResult, step func(assetStep)) error {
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
		rows = append(rows, sheetRow{id: fmt.Sprint(i), icon: "warning", label: f.name, raw: true, note: f.why})
	}
	e.showSheet(&sheet{name: "failed", title: "Not imported", readOnly: true, rowHeight: 54, paintDetail: paintImportFailure, note: "Review the file names and permissions, then import again.", rows: func(string) []sheetRow { return rows },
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
	e.assetJob("Duplicating "+item.Path+"…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
		cp, err := browser.Duplicate(ctx, root, item, types)
		if err != nil {
			return err
		}
		res.selected, res.note = cp.Path, "Duplicated as "+cp.Path
		return nil
	})
}

// moveTarget is shared by the destination preview and the move review.
func moveTarget(from, text string) (string, error) {
	to := path.Clean(filepath.ToSlash(strings.TrimSpace(text)))
	if to == "." || !filepath.IsLocal(to) || strings.Contains(to, "\\") {
		return "", errors.New("enter a path inside the project")
	}
	if path.Ext(to) == "" {
		to += path.Ext(from)
	}
	if !strings.EqualFold(path.Ext(from), path.Ext(to)) || strings.ContainsAny(to, "#\x00\r\n:") {
		return "", errors.New("keep the original file extension and use a valid path")
	}
	if to == from {
		return to, errors.New("type a new path")
	}
	return to, nil
}

// askMove asks for a new path, and then shows what the move changes.
func (e *studio) askMove() {
	ui := e.assetPanel
	from := ui.file
	if _, ok := ui.item(from); !ok || ui.busy() {
		return
	}
	e.showSheet(&sheet{name: "move", title: "Rename or move", fileForm: &fileNameForm{kind: "move", original: from}, ask: "New path in the project", text: from, done: "Continue",
		foot: []popupItem{{action{label: "Cancel", key: "Esc"}, e.closeSheet}},
		enter: func(text string) error {
			to, err := moveTarget(from, text)
			if err != nil {
				return err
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
	e.assetJob("Checking what uses "+path.Base(from)+"…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
		plan, err := browser.ReviewMove(ctx, root, from, to)
		if err != nil {
			return err
		}
		res.then = func() { e.moveReview(plan) }
		return nil
	})
}

func (e *studio) moveAsset(plan browser.MovePlan) {
	if ui := e.assetPanel; ui != nil {
		e.assetSoon(func() { e.startMove(ui, plan) })
	}
}

func (e *studio) startMove(ui *assetPanel, plan browser.MovePlan) {
	if e.unsaved() {
		ui.say("Save your changes before moving files", true)
		return
	}
	for _, name := range append(slices.Clone(plan.Rewrites), plan.From) {
		if e.inUse(name) {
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
		res.moved = []browser.Moved{{From: plan.From, To: plan.To}}
		res.selected, res.note = plan.To, "Moved to "+plan.To+". Ctrl+Z brings it back"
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
	e.assetJob("Checking what uses "+path.Base(item.Path)+"…", func(_ context.Context, _ *os.Root, res *assetResult, _ func(assetStep)) error {
		res.then = func() {
			goes := func(rows []sheetRow) []sheetRow {
				for i := range rows {
					if file := rows[i].id; file != "" {
						rows[i].raw = true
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
			e.showSheet(&sheet{name: "links", title: "What uses " + path.Base(item.Path), note: note, ask: "Find a file",
				minRows: 4, rowHeight: 46, paintDetail: paintAssetDetail, rows: func(query string) []sheetRow { return matchingLinks(rows, query) }})
		}
		return nil
	})
}

// askDelete lists what uses the selected asset. Only an unused one can go,
// and it goes to the trash of the project.
func (e *studio) askDelete() {
	ui := e.assetPanel
	if ui.many() {
		e.askDeleteMany()
		e.painted = image.Point{}
		return
	}
	item, ok := ui.item(ui.file)
	switch {
	case !ok || ui.busy():
		return
	case e.unsaved():
		// The edits could use the file without any file saying so yet.
		ui.say("Save your changes before deleting files", true)
	case e.assetOpen(item.Path):
		ui.say("Close "+item.Path+" before deleting it", true)
	default:
		e.assetJob("Checking what uses "+path.Base(item.Path)+"…", func(_ context.Context, _ *os.Root, res *assetResult, _ func(assetStep)) error {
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
		e.fileImpactSheet(base+" is in use", fmt.Sprintf("%s %s it. Take it out there first, then delete it", files(n), verb), users)
		return
	}
	e.trashSheet([]browser.Item{item})
}
