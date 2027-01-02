package studio

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/design/uiscreen"
	"github.com/trogonengine/trogon/authoring/editor/gameui"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
)

// The UI Design and Character views edit one file each. The files here open
// from the view itself or from the assets panel, at any time.

// projectFiles lists the files of the project with one extension.
func (e *studio) projectFiles(ext string) ([]string, error) {
	dir, err := os.OpenRoot(e.root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	names, err := world.SceneFiles(dir, ext)
	return slices.DeleteFunc(names, func(name string) bool {
		info, err := dir.Lstat(name)
		return err != nil || !info.Mode().IsRegular()
	}), err
}

// askViewFile is what the tab of a view does while the view has no file.
func (e *studio) askViewFile(ext string) {
	s := &sheet{name: "viewfile", title: "Open a character", ask: "Find a character"}
	icon, open, none := "person", e.openCharacterFile, "This project has no characters yet."
	if ext == screen.Ext {
		s.title, s.ask = "Open a screen", "Find a screen"
		icon, open, none = "screen", e.openScreenFile, "This project has no screens yet."
		s.foot = []popupItem{{action{icon: "add", label: "New screen", primary: true}, func() { e.askNewScreen("screens") }}}
	} else {
		s.foot = []popupItem{{action{icon: "text", label: "How to make one"}, func() { e.openManual(manualPages["Character"]) }}}
	}
	names, err := e.projectFiles(ext)
	if err != nil {
		s.problem = sentence(err)
	}
	if len(names) == 0 {
		s.ask = ""
	}
	s.rows = func(query string) []sheetRow {
		var rows []sheetRow
		for _, name := range names {
			if !matches(query, name) {
				continue
			}
			row := sheetRow{id: name, icon: icon, label: path.Base(name), note: path.Dir(name), do: func() {
				e.closeSheet()
				if err := open(name); err != nil {
					e.fail(err)
				}
				e.redraw()
			}}
			if row.note == "." {
				row.note = ""
			}
			rows = append(rows, row)
		}
		if len(names) == 0 {
			rows = append(rows, sheetRow{heading: true, label: none})
		}
		return rows
	}
	e.showSheet(s)
}

// checkViewFile keeps the paths that come from a list or a panel inside the
// project. A file that is gone must not open as an empty one.
func (e *studio) checkViewFile(name, ext string) error {
	if path.Ext(name) != ext || !filepath.IsLocal(filepath.FromSlash(name)) {
		return fmt.Errorf("%s is no %s file of the project", name, ext)
	}
	dir, err := os.OpenRoot(e.root)
	if err != nil {
		return err
	}
	defer dir.Close()
	info, err := dir.Stat(filepath.FromSlash(name))
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is no file", name)
	}
	return nil
}

// openScreenFile shows a screen of the project in the UI Design view.
func (e *studio) openScreenFile(name string) error {
	if err := e.canSwitchScene(); err != nil {
		return err
	}
	if err := e.checkViewFile(name, screen.Ext); err != nil {
		return err
	}
	if e.char.on {
		if e.show(0); e.char.on {
			return errors.New(e.status)
		}
	}
	// Edits that were never saved come back from the journal of the file.
	replay := e.recover
	e.recover = true
	defer func() { e.recover = replay }()
	d := &e.design
	if d.s == nil {
		before := e.screenPath
		e.screenPath = name
		if err := e.openScreen(e.view.w.App()); err != nil {
			e.screenPath = before
			return err
		}
	}
	was := d.on
	if !was {
		e.openDesigner()
	} else {
		e.refreshScreens()
	}
	if !slices.Contains(d.files, name) { // the panel knows it before the view
		d.files = append(d.files, name)
		slices.Sort(d.files)
		d.names[path.Base(name)]++
	}
	if err := e.switchScreen(name); err != nil {
		if !was {
			e.show(0)
		}
		return err
	}
	e.status = "Screen    /    " + name
	e.remember()
	return nil
}

// openCharacterFile shows a character of the project in the Character view.
func (e *studio) openCharacterFile(name string) error {
	if err := e.canSwitchScene(); err != nil {
		return err
	}
	if err := e.checkViewFile(name, ".character"); err != nil {
		return err
	}
	c := &e.char
	if c.reimport != nil || c.machine != nil || c.draft != nil {
		return errors.New("finish in the Character view first")
	}
	if c.ed == nil || filepath.ToSlash(c.ed.Path()) != name {
		if c.ed != nil && c.ed.Dirty() {
			return fmt.Errorf("save %s first", c.ed.Path())
		}
		// Open the new one first, so that a broken file changes nothing.
		ed, err := character.Open(e.view.w.App(), e.root, name, document.Recovery{Replay: true})
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if c.ed != nil {
			if err := errors.Join(c.closeSpeech(), c.ed.Close()); err != nil {
				return errors.Join(err, ed.Close())
			}
		}
		st := c.stage
		if st == nil && e.staged {
			st = newStage()
		}
		if c.ed != nil && st != nil {
			delete(st.thumbs, filepath.ToSlash(c.ed.Path())) // Build may have changed it
		}
		*c = characterView{ed: ed, pick: map[string]int{}, on: c.on, stage: st}
		e.charPath = name
		if st != nil {
			st.reset(e)
			if c.on {
				e.enterStage() // the file may be new to the roster
			}
		}
	}
	if !c.on {
		if e.show(3); !c.on {
			return errors.New(e.status)
		}
	}
	e.status = "Character    /    " + name
	e.remember()
	return nil
}

// openViewFile opens the file that is selected in the assets panel.
func (e *studio) openViewFile() {
	name := e.assetPanel.file
	open := e.openCharacterFile
	if kindOf(name) == screenKind {
		open = e.openScreenFile
	}
	if err := open(name); err != nil {
		e.fail(err)
	}
	e.redraw()
}

func (e *studio) canNewScreen() error {
	if err := e.canSwitchScene(); err != nil {
		return err
	}
	if s := e.design.s; s != nil {
		if _, editing := s.LookDraft(); editing {
			return errors.New("finish editing the look first")
		}
		if s.Edited() {
			return errors.New("save the current screen with Ctrl+S first")
		}
	}
	return nil
}

// screenFolder is where a new screen goes when nobody says so.
func (e *studio) screenFolder() string {
	if s := e.design.s; s != nil {
		return path.Dir(filepath.ToSlash(s.Path()))
	}
	return "screens"
}

// askNewScreen makes a screen and opens it in the UI Design view.
func (e *studio) askNewScreen(folder string) {
	if err := e.canNewScreen(); err != nil {
		e.closeSheet()
		e.fail(err)
		e.redraw()
		return
	}
	e.showSheet(&sheet{name: "newscreen", title: "New screen", fileForm: &fileNameForm{kind: "screen", ext: screen.Ext, folder: folder}, ask: "Name of the screen", done: "Create",
		foot: []popupItem{{action{label: "Cancel", key: "Esc"}, e.closeSheet}},
		enter: func(text string) error {
			name, err := assetName(text, folder, screen.Ext)
			if err != nil {
				return err
			}
			if err := e.createScreen(name); err != nil {
				return err
			}
			e.closeSheet()
			if err := e.openScreenFile(name); err != nil {
				e.fail(err)
			} else {
				e.status = "Created    /    " + name
			}
			e.rereadAssets()
			e.redraw()
			return nil
		}})
}

func (e *studio) createScreen(name string) error {
	if taken, err := e.nameTaken(name); err != nil {
		return err
	} else if taken != "" {
		return fmt.Errorf("%s exists already", taken)
	}
	look, err := gameui.Look(os.DirFS(e.root))
	if err != nil {
		return err
	}
	return uiscreen.Create(e.root, name, screen.Options{Look: look, Files: game.Files(os.DirFS(filepath.Join(e.root, filepath.FromSlash(path.Dir(name)))))})
}

// The key of a view without a file asks for one.
func (e *studio) viewNeedsFile(key platform.Key, ctrl bool) bool {
	switch {
	case ctrl || e.play != nil || e.drag != nil || e.conflict != nil:
		return false
	case key == keyCanvas && e.design.s == nil:
		e.askViewFile(screen.Ext)
	case key == keyCharacter && e.char.ed == nil:
		e.askViewFile(".character")
	default:
		return false
	}
	return true
}
