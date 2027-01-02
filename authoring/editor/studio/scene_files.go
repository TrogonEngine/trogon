package studio

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// sceneTabsH is the height of the strip with the open scenes.
const sceneTabsH = 34

func (e *studio) canSwitchScene() error {
	switch {
	case e.program != nil:
		return errors.New("this scene comes from code")
	case e.play != nil || e.design.live != nil || e.char.aud != nil:
		return errors.New("stop Play first")
	case e.char.rig != nil || e.char.pose != nil || e.char.clips != nil:
		return errors.New("press Esc to finish in the Character view first")
	}
	return nil
}

func (e *studio) canCloseScene() error {
	if len(e.open) < 2 {
		return errors.New("the last scene stays open")
	}
	return e.canSwitchScene()
}

func (e *studio) hasOtherScene() error {
	if len(e.open) < 2 {
		return errors.New("only one scene is open")
	}
	return e.canSwitchScene()
}

// openFiles lists the scenes of the project, the open ones first.
func (e *studio) openFiles() { e.openSceneList(scenesAll) }

func (e *studio) openSceneList(filter sceneFilter) {
	ready, bare, err := project.SceneFiles(e.root)
	if err != nil {
		e.fail(err)
		return
	}
	e.showScenePicker(ready, bare, filter)
}

// openScene brings the scene called name to the front and opens it first if
// it is not open. Edits that were never saved come back from its journal.
func (e *studio) openScene(name string) error {
	if err := e.canSwitchScene(); err != nil {
		return err
	}
	if e.viewIndex() >= 2 {
		if e.show(0); e.viewIndex() >= 2 {
			return errors.New(e.status) // the view says why it stays
		}
	}
	if !slices.ContainsFunc(e.open, func(s *project.Scene) bool { return s.Path == name }) {
		e.waitSave()
		s, err := project.Open(e.view.w.App(), e.root, name, document.Recovery{Replay: true})
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if e.background {
			if err := s.Document.StartJournalWriter(e.saveGroup); err != nil {
				return errors.Join(err, s.Document.Close())
			}
		}
		e.open = append(e.open, s)
	}
	e.leaveScene()
	e.activate(name)
	e.tree.reveal = true
	e.status = "Scene    /    " + name
	if d := e.scene.Document; d.Dirty() {
		e.status = "Scene    /    " + name + "    /    Has edits that are not saved"
	}
	if c, err := e.scene.Document.RecoveryConflict(); err != nil {
		return err
	} else if c != nil {
		e.ask(c)
	}
	e.remember()
	e.redraw()
	return nil
}

// leaveScene drops what belongs to the scene in front alone.
func (e *studio) leaveScene() {
	e.cancelDrag()
	e.closeMenu()
	e.componentFields = false
	e.group = nil
}

func (e *studio) previousScene() {
	i := slices.Index(e.open, e.scene)
	e.showScene(e.open[(i+len(e.open)-1)%len(e.open)].Path)
}

func (e *studio) showScene(name string) {
	if err := e.openScene(name); err != nil {
		e.fail(err)
		e.redraw()
	}
}

func (e *studio) askNewScene() {
	folder := "scenes"
	if e.scene != nil {
		folder = path.Dir(e.scene.Path)
	}
	e.closeSheet()
	e.showSheet(&sheet{name: "new", title: "New scene", ask: "Name of the scene", done: "Create",
		fileForm: &fileNameForm{folder: folder},
		foot:     []popupItem{{action{label: "Cancel", key: "Esc"}, e.closeSheet}},
		enter: func(text string) error {
			name, err := project.SceneName(text, folder)
			if err != nil {
				return err
			}
			if err := project.CreateScene(e.root, name); err != nil {
				return err
			}
			e.closeSheet()
			if err := e.openScene(name); err != nil {
				e.fail(err)
			} else {
				e.status = "Created    /    " + name
			}
			e.redraw()
			return nil
		}})
}

// playedIn counts what the user changed in s during Play and has not kept.
func (e *studio) playedIn(s *project.Scene) int {
	if r := e.kept; r != nil && r.scene == s {
		return r.yours
	}
	return 0
}

// reviewPlayed is the choice to look at what Play changed in the scene name.
func (e *studio) reviewPlayed(name string) sheetRow {
	return sheetRow{icon: "check", label: "Review what Play changed", do: func() {
		e.closeSheet()
		if err := e.openScene(name); err != nil {
			e.fail(err)
		} else {
			e.changesSheet()
		}
		e.redraw()
	}}
}

// closeScene closes one tab. A scene with edits, or with changes of the user
// from Play that wait for an answer, asks first.
func (e *studio) closeScene(name string) {
	i := slices.IndexFunc(e.open, func(s *project.Scene) bool { return s.Path == name })
	if i < 0 {
		return
	}
	if err := e.canCloseScene(); err != nil {
		e.fail(err)
		e.redraw()
		return
	}
	e.waitSave()
	s := e.open[i]
	played := e.playedIn(s)
	dirty := s.Document.Dirty()
	if !dirty && played == 0 {
		e.dropScene(s)
		return
	}
	finish := func(work func() error) func() {
		return func() {
			e.closeSheet()
			err := work()
			if c, ok := errors.AsType[*document.Conflict](err); ok {
				e.ask(c) // the scene stays open until this is answered
			} else if err != nil {
				e.fail(err)
			} else {
				e.dropScene(s)
			}
			e.redraw()
		}
	}
	q := &sheet{name: "close", title: "Close " + path.Base(name) + "?"}
	if dirty {
		q.title = "Save changes before closing this scene?"
		q.chart = 42
		q.paintChart = func(p painter, r image.Rectangle) {
			p.box(r, 6, theme.Coal, theme.Seam)
			p.pendingRow(r, pendingFile{name: name, changes: s.Document.Changes()})
		}
		q.rowHeight = 40
		q.paintDetail = func(p painter, r image.Rectangle, it sheetRow, fg uint32) {
			ink := uint32(theme.Soft)
			switch it.icon {
			case "close":
				ink = theme.Danger
			case "save":
				ink = theme.Jade
			}
			p.icon(it.icon, r.Min.X+8, (r.Min.Y+r.Max.Y)/2, 16, ink)
			p.text(image.Rect(r.Min.X+28, r.Min.Y, r.Max.X, r.Max.Y), it.label, theme.Body, fg, it.icon == "save")
		}
	}
	if played > 0 {
		q.note = "Closing it drops " + plural(played, "change") + " that you made in Play"
	}
	q.rows = func(string) []sheetRow {
		var rows []sheetRow
		if played > 0 {
			rows = append(rows, e.reviewPlayed(name))
		}
		if dirty {
			rows = append(rows,
				sheetRow{icon: "save", label: "Save and close", do: finish(func() error { return document.SaveResolved([]*document.Document{s.Document}, nil) })},
				sheetRow{icon: "close", label: "Discard " + cmp.Or(strings.Trim(changeCount(s.Document), " ()"), "the changes") + " and close", do: finish(func() error { return document.DiscardChanges(s.Document) })})
		} else {
			rows = append(rows, sheetRow{icon: "close", label: "Close without them", do: finish(func() error { return nil })})
		}
		return append(rows, sheetRow{icon: "undo", label: "Keep it open", do: e.closeSheet})
	}
	e.showSheet(q)
}

// dropScene closes s, which has nothing left to save.
func (e *studio) dropScene(s *project.Scene) {
	i := slices.Index(e.open, s)
	e.keepCamera()
	e.leaveCameras(false)
	if s == e.scene {
		e.leaveScene()
		next := e.open[max(0, i-1)]
		if i == 0 {
			next = e.open[1]
		}
		e.activate(next.Path)
	}
	e.open = slices.Delete(e.open, i, i+1)
	delete(e.picked, s.Path)
	delete(e.graphs, s.Path)
	delete(e.memory.scenes, s.Path)
	if r := e.kept; r != nil && r.scene == s {
		e.dropKept()
	}
	// Bring the 3D view to the other scene before this one's world goes.
	e.redraw()
	if err := s.Document.Close(); err != nil {
		e.fail(err)
	} else {
		e.status = "Closed    /    " + s.Path
	}
	e.remember()
	e.redraw()
}

// openNames are the open scenes, for the status bar.
func (e *studio) openNames() string {
	var names []string
	for _, s := range e.open {
		names = append(names, s.Path)
	}
	return strings.Join(names, ",")
}

// lastTabs drops the scenes of a stored session that are gone, so that a
// deleted file cannot keep Studio from opening.
func lastTabs(root string, s project.Session, fallback project.Session) project.Session {
	s.Open = slices.DeleteFunc(slices.Clone(s.Open), func(name string) bool {
		_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name)))
		return errors.Is(err, os.ErrNotExist)
	})
	if len(s.Open) == 0 {
		return fallback
	}
	if !slices.Contains(s.Open, s.Active) {
		s.Active = s.Open[0]
	}
	rooms := map[string]project.Room{}
	for name, r := range s.Rooms {
		if slices.Contains(s.Open, name) && r.Selected != (uuid.UUID{}) {
			rooms[name] = r
		}
	}
	s.Rooms = rooms
	return s
}

// tabsHeight is the room the scene tabs take. One scene needs none.
func (e *studio) tabsHeight() int {
	if e.fullPlay() || len(e.open) < 2 || e.design.on || e.char.on || e.previewDoc != nil || e.surfaceEditor != nil || e.frameReport.open {
		return 0
	}
	return sceneTabsH
}

func (e *studio) paintSceneTabs(p painter) {
	e.tabPlaces = e.tabPlaces[:0]
	if e.tabsHeight() == 0 {
		return
	}
	const closeW = 26
	top, bottom := topH, topH+sceneTabsH
	mid := (top + bottom) / 2
	p.fill(image.Rect(0, top, p.size.X, bottom), theme.Coal)
	p.hline(0, p.size.X, bottom-1, theme.Seam)
	base := map[string]int{}
	for _, s := range e.open {
		base[path.Base(s.Path)]++
	}
	off := e.game.host != nil || e.canSwitchScene() != nil || e.conflict != nil || e.recording != nil
	x, end := 0, p.size.X-130
	n, active := len(e.open), slices.Index(e.open, e.scene)
	count := max(1, (end-x)/150)
	start := 0
	if n > count {
		end -= 76
		count = max(1, (end-x)/150)
		start = max(0, active/count*count)
		p.button(image.Rect(end+6, top+4, end+38, bottom-4), action{label: "‹", off: off}, button{name: "Previous scene", field: "tabs/prev", do: e.previousScene})
		p.button(image.Rect(end+42, top+4, end+74, bottom-4), action{label: "›", off: off}, button{name: "Next scene", field: "tabs/next", key: platform.KeyTab, ctrl: true})
	}
	for i := start; i < min(n, start+count); i++ {
		s := e.open[i]
		name := path.Base(s.Path)
		if base[name] > 1 {
			name = s.Path
		}
		left := min(n, start+count) - i
		w := min(max(120, p.width(name, theme.Small, true)+74), max(120, (end-x)/left))
		tab := image.Rect(x, top, x+w, bottom-1)
		fg, tint := uint32(theme.Soft), uint32(theme.Quiet)
		switch {
		case i == active:
			p.fill(tab, theme.Rail)
			p.fill(image.Rect(x, top, x+w, top+2), theme.Jade)
			fg, tint = theme.Bright, theme.Jade
		case p.over(tab) && !off:
			p.fill(tab, theme.Raised)
			fg = theme.Bright
		}
		p.icon("scene-file", x+18, mid, 14, tint)
		dirty := s.Document.Dirty()
		value := ""
		textEnd := x + w - closeW - 4
		if dirty {
			value = "not saved"
			textEnd -= 12
		}
		at := p.own().text(image.Rect(x+32, top, textEnd, bottom), name, theme.Small, fg, i == active)
		if dirty {
			p.box(image.Rect(at+6, mid-3, at+12, mid+3), 3, theme.Warn, theme.Warn)
		}
		c := image.Rect(x+w-closeW, mid-11, x+w-4, mid+11)
		if p.over(c) && !off {
			p.box(c, 4, theme.Bevel, theme.Bevel)
		}
		if i == active || p.over(tab) {
			p.icon("close", (c.Min.X+c.Max.X)/2, mid, 12, theme.Soft)
		}
		p.vline(x+w-1, top+8, bottom-8, theme.Seam)
		p.register(c, button{name: "Close " + name, field: "tab/close/" + s.Path, disabled: off, do: func() { e.closeScene(s.Path) }})
		p.register(tab, button{role: "tab", name: name, value: value, selected: i == active, disabled: off, field: "tab/" + s.Path, tip: s.Path + "\nDrag it to change the order. Right-click for more.",
			begin: func(pt image.Point) { e.drag = &drag{tab: &tabDrag{scene: s, from: pt}} }, do: func() { e.showScene(s.Path) }})
		e.tabPlaces = append(e.tabPlaces, tabPlace{s, tab})
		x += w
	}
	left := p.size.X - 124
	p.vline(left-6, top+6, bottom-6, theme.Seam)
	p.button(image.Rect(left, top+4, left+32, bottom-4), action{icon: "add", off: off}, button{name: "New scene", field: "tabs/new", tip: "New scene", do: e.askNewScene})
	p.button(image.Rect(left+38, top+4, p.size.X-8, bottom-4), action{icon: "assets", label: fmt.Sprint(n), off: off}, button{name: "List open scenes", field: "tabs/list", tip: "List open scenes", do: func() { e.openSceneList(scenesOpen) }})
}
