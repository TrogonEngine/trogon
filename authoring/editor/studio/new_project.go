package studio

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/authoring/editor/examples"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

func (e *studio) template() project.Template {
	t, _ := project.FindTemplate(cmp.Or(e.flow.start, project.Templates[0].ID))
	return t
}

// A draft lives only while choosing a template, name or parent folder.
type projectSetup struct {
	dir, name string
	fromHome  bool
	pictures  projectHome
}

func (e *studio) askTemplate(dir string) {
	e.chooseTemplate(&projectSetup{dir: dir}, e.openProjects)
}

func (e *studio) chooseTemplate(d *projectSetup, back func()) {
	s := &sheet{name: "template", title: "New project", note: "Choose what to start with", setup: d, back: back}
	s.rows = func(string) []sheetRow {
		var rows []sheetRow
		for _, t := range project.Templates {
			rows = append(rows, sheetRow{id: t.ID, label: t.Name, note: t.About, mark: t.ID == e.template().ID, do: func() {
				e.flow.start, d.fromHome = t.ID, false
				e.nameProject(d)
			}})
		}
		return rows
	}
	s.foot = []popupItem{
		{action{label: "Next", key: "Enter", primary: true}, func() { e.runRow(s.all[s.index]) }},
		{action{label: "Back", key: "Esc"}, back},
	}
	e.showSheet(s)
}

// askExample lists the example projects. Studio copies the one that is chosen
// to a folder, so that it can be changed without harm.
func (e *studio) askExample() {
	e.showSheet(&sheet{name: "examples", title: "Example projects", note: "Studio makes a copy that is yours to change", back: e.openProjects, rows: func(string) []sheetRow {
		var rows []sheetRow
		for _, x := range examples.All {
			rows = append(rows, sheetRow{id: x.ID, icon: "scene-file", label: x.Name, note: x.About, do: func() { e.placeExample(x, e.projectFolder()) }})
		}
		return rows
	}, foot: []popupItem{{action{label: "Back", key: "Esc"}, e.openProjects}}})
}

func (e *studio) placeExample(x examples.Example, dir string) {
	e.pickFolder("Folder for "+x.Name, dir, e.askExample, func(dir string) {
		files, err := examples.Files(x.ID)
		path := filepath.Join(dir, x.Name)
		for i := 2; err == nil && i < 100; i++ {
			if _, there := os.Lstat(path); errors.Is(there, os.ErrNotExist) {
				break
			}
			path = filepath.Join(dir, fmt.Sprintf("%s %d", x.Name, i))
		}
		if err == nil {
			err = project.CreateExample(path, x.Name, x.Scene, files)
		}
		if err != nil {
			if e.sheet != nil {
				e.sheet.problem = sentence(err)
			}
			return
		}
		start := "example"
		if x.Flat {
			start = "example-2d"
		}
		e.openNew(path, start)
	})
}

// firstOpen tells the window that opens a new project how it began. It lies in
// the person's own Studio files and goes away when it is read.
type firstOpen struct {
	Path  string `json:"path"`
	Start string `json:"start"`
}

func (e *studio) firstOpenFile() string { return filepath.Join(e.userDir, "new-project.json") }

// openNew opens a project that was just made.
func (e *studio) openNew(path, start string) {
	if e.userDir != "" {
		// Without the note the project opens like any other.
		if data, err := json.Marshal(firstOpen{path, start}); err == nil && os.MkdirAll(e.userDir, 0o700) == nil {
			_ = core.WriteFileAtomic(e.firstOpenFile(), data)
		}
	}
	e.chooseProject(path)
}

// welcome shows a new project in the view it is made for, with the card that
// says what to do next.
func (e *studio) welcome() {
	if e.userDir == "" || e.start || e.program != nil || e.resume != nil {
		return
	}
	data, err := readPersonalFile(e.firstOpenFile())
	if err != nil {
		return
	}
	var note firstOpen
	root, rootErr := filepath.Abs(e.root)
	if json.Unmarshal(data, &note) != nil || rootErr != nil || note.Path != root {
		return
	}
	_ = os.Remove(e.firstOpenFile())
	t, made := project.FindTemplate(note.Start)
	switch {
	case t.Flat || note.Start == "example-2d":
		e.show(1)
	case t.ID == "menu":
		e.show(2)
	}
	e.flow.next = nextStep{on: made, screen: t.ID == "menu"}
	e.status = "Ready"
}

// nextStep is the card after New project. Like the tour it only watches: a
// step is over when the person did it.
type nextStep struct {
	on, screen    bool // a project of screens needs no player
	played, built bool
}

type stepNow struct {
	title, text string
	label       string
	do          func()
}

// nextNow is what the card asks for now, or nothing once all is done.
func (e *studio) nextNow() (stepNow, bool) {
	s := &e.flow.next
	switch {
	case !s.screen && !e.hasPlayer():
		return stepNow{"Add a player", "A player walks, looks and jumps. The scene needs one to be a game.", "Add a player", e.addSomePlayer}, true
	case !s.played:
		return stepNow{"Press Play", "Play runs a copy of the scene. Stop brings everything back as it was.", "Play", func() { e.execute(keyPlay, false) }}, true
	case !s.built:
		return stepNow{"Build your game", "A build is a folder with a program that others can start without Studio.", "Build game", func() { s.built = true; e.openBuild() }}, true
	}
	return stepNow{}, false
}

func (e *studio) hasPlayer() bool { return e.sceneHas(physics.CharacterBodyComponentID) }

// addSomePlayer uses the command for the view in front, or opens the list of
// what can be added.
func (e *studio) addSomePlayer() {
	id := "add.player3d"
	if e.flat {
		id = "add.player"
	}
	if c := findCommand(e.commandList(), id); c != nil && e.whyOff(c) == nil {
		e.runCommand(c)
		return
	}
	e.addByKey()
}

// paintNextStep draws the card in the corner of the view, unless the tour or
// Play needs the place.
func (e *studio) paintNextStep(p painter) {
	s := &e.flow.next
	if !s.on {
		return
	}
	if e.running() || e.design.live != nil {
		s.played = true
	}
	if e.running() || e.tourShown() || e.design.on || e.char.on || e.recording != nil || e.compare.run != nil || e.logicCanvas() || e.start || e.sheet != nil {
		return
	}
	now, ok := e.nextNow()
	if !ok {
		s.on = false
		return
	}
	e.paintCard(p, e.viewRect(p.size).Max.Y-12, card{title: "Next: " + lowerFirst(now.title), text: now.text, field: "next", label: now.label,
		do: func() { now.do(); e.painted = image.Point{} }, close: func() { s.on = false }})
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return string(s[0]|0x20) + s[1:]
}
