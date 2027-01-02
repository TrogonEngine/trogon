package studio

import (
	"context"
	"errors"
	"image"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets/bake"
)

// The asset panel shows the files of the project under the view. It is no
// page: the 3D, 2D and UI Design views go on working around it. This file
// holds its data and its jobs; asset_dock.go draws it and takes its input.
type assetPanel struct {
	index    *browser.Dependencies
	folders  []string // of the project, sorted
	outdated bool     // files changed since the last scan

	// What shows: a folder, or everything of one kind or that a search finds.
	dir    string
	kind   assetKind
	search lineEdit
	typing bool // the search field has the keyboard

	file    string   // the selected one
	marked  []string // all selected files, when there are several; see picks
	anchor  string   // where a selection with Shift begins
	note    string   // what happened last
	problem bool
	report  *importReport

	// The running job. Only pollAssetPanel changes the panel from it.
	done   chan assetResult
	cancel context.CancelFunc
	step   atomic.Pointer[assetStep]
	silent bool     // a scan that nobody asked for
	commit bool     // it cannot be stopped half-way
	soon   []func() // start when the job is done, one after the other
	// The scene and its revision when the user asked for something last.
	askedIn *project.Scene
	askedAt uint64

	keep  *assetKeep // what this person likes
	facts map[string]assetFact
	tree  folderTree

	thumbs     map[string]*assetThumb
	gen        int              // counts the scans, to tell old previews
	thumbsDone chan thumbResult // nil while no previews are drawn
	thumbsStop context.CancelFunc
	want       []string // shown files without a current preview

	list assetList
	menu *popup // a menu of the panel, which may open over any view
}

// assetStep is how far a job is, from its worker.
type assetStep struct {
	text        string
	done, total int
}

type assetResult struct {
	index    *browser.Dependencies
	folders  []string
	facts    map[string]assetFact
	err      error
	note     string
	selected string   // the file to show
	picks    []string // or several
	restored bool     // it took the last step back
	trashed  []browser.Trashed
	left     []browser.Trashed // what could not come back
	moved    []browser.Moved
	settings *settingsStep
	report   *importReport
	then     func() // what goes on afterwards, on Studio's goroutine
}

type assetKind int

const (
	everyKind assetKind = iota
	sceneKind
	prefabKind
	modelKind
	materialKind
	imageKind
	soundKind
	screenKind
	characterKind
	otherKind
	unusedKind    // no file of the project uses it
	brokenKind    // it uses something that is not there
	favouriteKind // of this person
	recentKind    // that this person used last
)

var assetKinds = [...]struct{ name, icon string }{
	everyKind:     {"All kinds", "assets"},
	sceneKind:     {"Scenes", "scene-file"},
	prefabKind:    {"Prefabs", "group"},
	modelKind:     {"Models", "cube"},
	materialKind:  {"Materials", "shaded-lit"},
	imageKind:     {"Images", "tile"},
	soundKind:     {"Sounds", "speech"},
	screenKind:    {"Screens", "screen"},
	characterKind: {"Characters", "person"},
	otherKind:     {"Other files", "settings"},
	unusedKind:    {"Not used anywhere", "minus"},
	brokenKind:    {"Broken links", "warning"},
	favouriteKind: {"Favourites", "favorite"},
	recentKind:    {"Recent", "refresh"},
}

func kindOf(file string) assetKind {
	ext := strings.ToLower(path.Ext(file))
	switch ext {
	case ".scene":
		return sceneKind
	case ".prefab":
		return prefabKind
	case ".glb", ".gltf":
		return modelKind
	case ".material":
		return materialKind
	case ".wav", ".ogg":
		return soundKind
	case ".screen":
		return screenKind
	case ".character":
		return characterKind
	case ".hdr", ".ktx2":
		return imageKind
	}
	if slices.Contains((bake.TextureImporter{}).Extensions(), ext) {
		return imageKind
	}
	return otherKind
}

// An assetEntry is one tile of the panel.
type assetEntry struct {
	path   string
	folder bool
	broken string // what is wrong with it
}

// entries lists what the panel shows, folders first.
func (ui *assetPanel) entries() []assetEntry {
	if ui.index == nil {
		return nil
	}
	var out []assetEntry
	if !ui.searching() {
		for _, f := range ui.folders {
			if path.Dir(f) == ui.dir {
				out = append(out, assetEntry{path: f, folder: true})
			}
		}
		for _, it := range ui.index.Items {
			if path.Dir(it.Path) == ui.dir && !ui.hides(it.Path) {
				out = append(out, assetEntry{path: it.Path})
			}
		}
		ui.sortEntries(out)
		return out
	}
	add := func(file, broken string) {
		if matches(ui.search.text, file) && (broken != "" || !ui.hides(file)) {
			out = append(out, assetEntry{path: file, broken: broken})
		}
	}
	switch ui.kind {
	case unusedKind:
		for _, f := range ui.index.Orphans {
			add(f, "")
		}
	case brokenKind:
		for _, b := range ui.index.Broken {
			add(b.Path, b.Msg)
		}
	case favouriteKind, recentKind:
		names := ui.keep.Favourites
		if ui.kind == recentKind {
			names = ui.keep.Recent
		}
		for _, name := range names {
			if _, ok := ui.item(name); ok {
				add(name, "")
			}
		}
	default:
		for _, it := range ui.index.Items {
			if ui.kind == everyKind || kindOf(it.Path) == ui.kind {
				add(it.Path, "")
			}
		}
	}
	ui.sortEntries(out)
	return out
}

// searching reports whether the panel shows the whole project instead of one
// folder.
func (ui *assetPanel) searching() bool {
	return ui.kind != everyKind || strings.TrimSpace(ui.search.text) != ""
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

func (ui *assetPanel) say(note string, problem bool) { ui.note, ui.problem = note, problem }

func (ui *assetPanel) selectFile(name string) {
	ui.file, ui.marked, ui.anchor = name, nil, name
	ui.say("", false)
}

// show brings file into sight, in its folder.
func (ui *assetPanel) show(file string) {
	ui.selectFile(file)
	ui.dir, ui.kind, ui.search, ui.typing = path.Dir(file), everyKind, lineEdit{}, false
	ui.list.reveal = true
}

func (ui *assetPanel) open(dir string) {
	ui.selectFile("")
	ui.dir, ui.list.top = dir, 0
	ui.kind, ui.search, ui.typing = everyKind, lineEdit{}, false
	ui.say("", false)
}

// openAssetPanel opens the panel, in the folder that was open last.
func (e *studio) openAssetPanel() {
	if e.assetPanel != nil || e.drag != nil || e.play != nil || e.game.host != nil {
		return
	}
	if e.library == nil || e.library.group == nil {
		return
	}
	e.loadAssetKeep()
	e.assetPanel = &assetPanel{thumbs: map[string]*assetThumb{}, dir: e.assetDir, outdated: true, keep: &e.assetKeep}
	if ui := e.assetPanel; ui.dir == "" {
		ui.dir = "."
		if info, err := os.Stat(e.assetFile("assets")); err == nil && info.IsDir() {
			ui.dir = "assets"
		}
	}
	e.redraw()
	e.pollAssetPanel()
}

func (e *studio) toggleAssets() {
	if e.assetPanel != nil {
		e.closeAssets()
		return
	}
	if e.openAssetPanel(); e.assetPanel == nil {
		e.fail(errors.New("the assets panel needs an open project, outside Play"))
	}
}

func (e *studio) closeAssets() {
	ui := e.assetPanel
	if ui == nil {
		return
	}
	if ui.done != nil && ui.commit {
		ui.say("Wait until the files are moved", false)
		return
	}
	if ui.cancel != nil {
		ui.cancel()
	}
	if ui.thumbsStop != nil {
		ui.thumbsStop()
	}
	e.assetDir = ui.dir
	e.assetPanel = nil
	if err := e.stopSound(); err != nil {
		e.fail(err)
	}
	e.leaveControls()
	e.buttons = nil
	e.redraw()
}

// assetsBusy reports whether files are being changed right now, or will be.
func (e *studio) assetsBusy() bool {
	return e.assetPanel != nil && (e.assetPanel.done != nil || len(e.assetPanel.soon) > 0)
}

// busy reports whether a job that the user asked for runs. A silent scan does
// not count: see assetJob.
func (ui *assetPanel) busy() bool { return ui.done != nil && (!ui.silent || len(ui.soon) > 0) }

// assetsChanged has the open panel and the tile maps read the project again.
func (e *studio) assetsChanged() {
	e.tiles.forget()
	if e.assetPanel != nil {
		e.assetPanel.outdated = true
	}
}

// assetOp runs a file operation off the app thread, serialized with the
// converter and the file watcher, and then scans the project again, also
// after a partial failure. Without a note it is a silent scan. work may be
// nil, and may report its progress with step. While another operation runs it
// does nothing: assetJob waits for that one.
func (e *studio) assetOp(note string, work func(ctx context.Context, root *os.Root, res *assetResult, step func(assetStep)) error) {
	ui := e.assetPanel
	if ui == nil || ui.done != nil || e.library == nil || e.library.group == nil {
		return
	}
	if ui.silent = note == ""; !ui.silent {
		ui.say(note, false)
	}
	ui.outdated = false
	ui.step.Store(nil)
	done := make(chan assetResult, 1)
	ui.done = done
	e.painted = image.Point{}
	dir, lib := e.root, e.library
	ctx, cancel := context.WithCancel(lib.group.Context())
	ui.cancel = cancel
	step := func(s assetStep) { ui.step.Store(&s) }
	err := lib.group.Go("assets", func(_ context.Context) error {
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
		if work != nil {
			err = work(ctx, root, &res, step)
		}
		index, scan := browser.Inspect(ctx, root)
		if scan == nil {
			res.index = index
			res.folders, scan = projectFolders(ctx, root)
			res.facts = assetFacts(ctx, root, index.Items)
		}
		res.err = errors.Join(err, scan)
		return nil
	})
	if err != nil {
		cancel()
		ui.cancel, ui.done, ui.commit = nil, nil, false
		ui.say(err.Error(), true)
	}
}

// projectFolders lists the folders of the project, but no hidden ones.
func projectFolders(ctx context.Context, root *os.Root) ([]string, error) {
	var out []string
	err := fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case ctx.Err() != nil:
			return ctx.Err()
		case !d.IsDir() || name == ".":
			return nil
		case strings.HasPrefix(d.Name(), "."):
			return fs.SkipDir
		}
		out = append(out, name)
		return nil
	})
	return out, err
}

func (e *studio) pollAssetPanel() {
	e.pollPictures()
	e.pollSound()
	e.pollTurn()
	ui := e.assetPanel
	if ui == nil {
		return
	}
	e.pollThumbs(ui)
	if ui.done == nil {
		if e.nextAsset() {
			return
		}
		if ui.outdated && e.assetsShown() {
			e.assetOp("", nil)
		}
		return
	}
	select {
	case res := <-ui.done:
		ui.done, ui.cancel, ui.commit = nil, nil, false
		ui.step.Store(nil)
		e.assetsDone(res)
		e.painted = image.Point{}
	default:
		if ui.step.Load() != ui.list.step {
			e.painted = image.Point{}
		}
	}
}

func (e *studio) assetsDone(res assetResult) {
	ui := e.assetPanel
	if res.index != nil {
		e.tiles.forget()
		// Previews of changed files are drawn again when shown.
		ui.gen++
		for _, t := range ui.thumbs {
			t.stale = true
		}
		ui.index, ui.folders, ui.facts = res.index, res.folders, res.facts
		for ui.dir != "." && !slices.Contains(ui.folders, ui.dir) {
			ui.dir = path.Dir(ui.dir)
		}
		ui.dropGone()
	}
	e.keepFileStep(res)
	if res.report != nil {
		ui.report = res.report
	}
	if res.selected != "" {
		ui.show(res.selected)
	}
	if n := len(res.picks); n > 0 {
		ui.show(res.picks[n-1])
		ui.mark(res.picks)
	}
	switch {
	case res.err != nil && !errors.Is(res.err, context.Canceled):
		ui.say(sentence(res.err), true)
	case res.note != "":
		ui.say(res.note, false)
	case res.index != nil && !ui.problem && strings.HasSuffix(ui.note, "…"):
		ui.say("", false) // of the job that ended
	}
	if res.err != nil {
		e.keepAssetProblem()
	}
	if res.then != nil && res.err == nil {
		res.then()
	}
}
