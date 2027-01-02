package studio

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
)

// maxRecent is how many projects Studio remembers.
const maxRecent = 20

type recentProject struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

func (e *studio) recentFile() string { return filepath.Join(e.userDir, "recent-projects.json") }

// recentProjects reads the list that all windows of Studio share, the latest
// project first.
func (e *studio) recentProjects() ([]recentProject, error) {
	if e.userDir == "" {
		return nil, nil
	}
	data, err := readPersonalFile(e.recentFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []recentProject
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, errors.New("the list of recent projects cannot be read")
	}
	return list, nil
}

func (e *studio) storeRecent(list []recentProject) error {
	if e.userDir == "" {
		return nil
	}
	if err := os.MkdirAll(e.userDir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(e.recentFile(), append(data, '\n'))
}

// noteProject puts the open project at the top of the recent ones. A list
// that cannot be read is left alone.
func (e *studio) noteProject() error {
	root, err := filepath.Abs(e.root)
	if err != nil || e.start || e.program != nil {
		return err
	}
	list, err := e.recentProjects()
	if err != nil {
		return err
	}
	name := filepath.Base(root)
	if e.shared != nil && e.shared.Values.Name != "" {
		name = e.shared.Values.Name
	}
	list = slices.DeleteFunc(list, func(p recentProject) bool { return p.Path == root })
	list = append([]recentProject{{root, name}}, list...)
	return e.storeRecent(list[:min(len(list), maxRecent)])
}

func (e *studio) forgetProject(path string) error {
	list, err := e.recentProjects()
	if err != nil {
		return err
	}
	return e.storeRecent(slices.DeleteFunc(list, func(p recentProject) bool { return p.Path == path }))
}

func (e *studio) canOpenProject() error {
	if e.openOther == nil {
		return errors.New("this Studio opens one project")
	}
	return e.canSwitchScene()
}

// shortPath writes the home folder as ~.
func shortPath(path string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rest, ok := strings.CutPrefix(path, home); ok && (rest == "" || rest[0] == filepath.Separator) {
			return "~" + rest
		}
	}
	return path
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// projectFolder is where the browser and a new project start.
func (e *studio) projectFolder() string {
	if list, _ := e.recentProjects(); len(list) > 0 {
		if dir := filepath.Dir(list[0].Path); isDir(dir) {
			return dir
		}
	}
	if home, err := os.UserHomeDir(); err == nil && isDir(home) {
		return home
	}
	dir, _ := os.Getwd()
	return dir
}

// openProjects is the start page. In an open project it lists the others.
func (e *studio) openProjects() {
	list, err := e.recentProjects()
	missing := map[string]bool{}
	for _, p := range list {
		missing[p.Path] = !isDir(p.Path)
	}
	s := &sheet{name: "projects", title: "Open another project"}
	if e.start {
		s.title, s.note = "Projects", "Open a project you worked on, or start a new one"
		s.home = &projectHome{}
	}
	if err != nil {
		s.problem = sentence(err)
	}
	if len(list) > 0 {
		s.ask = "Find a project"
	}
	s.foot = []popupItem{
		{action{icon: "add", label: "New project", primary: e.start}, func() { e.askTemplate(e.projectFolder()) }},
		{action{icon: "cube", label: "Examples"}, e.askExample},
		{action{icon: "assets", label: "Open folder"}, func() { e.browseFolders(e.projectFolder(), false) }},
	}
	s.rows = func(query string) []sheetRow {
		var rows []sheetRow
		for _, p := range list {
			if !matches(query, p.Name+" "+p.Path) {
				continue
			}
			row := sheetRow{id: p.Path, icon: "scene-file", label: p.Name, raw: true, note: shortPath(p.Path), mark: p.Path == e.root, do: func() { e.chooseProject(p.Path) },
				side: &popupItem{action{icon: "close", label: "Remove from the list:"}, func() {
					if err := e.forgetProject(p.Path); err != nil {
						s.problem = sentence(err)
						return
					}
					list = slices.DeleteFunc(slices.Clone(list), func(o recentProject) bool { return o.Path == p.Path })
					s.problem, s.placed, s.stale = "", false, true
					if len(list) == 0 {
						s.ask, s.text = "", ""
					}
				}}}
			if missing[p.Path] {
				row.icon, row.off = "warning", "missing: "+shortPath(p.Path)
			}
			rows = append(rows, row)
		}
		if len(list) == 0 {
			rows = append(rows, sheetRow{heading: true, label: "No projects yet. Make a new one, try an example, or open a folder that has one."})
		}
		return rows
	}
	e.showSheet(s)
}

// chooseProject opens dir in place of this project. Unsaved changes are
// asked about first, as on any close.
func (e *studio) chooseProject(dir string) {
	if s := e.sheet; s != nil && !isDir(dir) {
		s.problem = "This folder is missing"
		return
	}
	if e.openOther == nil {
		return
	}
	if dir == e.root {
		e.closeSheet()
		return
	}
	if ready, _, err := project.SceneFiles(dir); err != nil || len(ready) == 0 {
		if e.sheet != nil {
			e.sheet.problem = "This folder has no scene that Studio can open"
		}
		return
	}
	e.next = dir
	if !e.start {
		e.closeSheet()
	}
	e.deferClose()
}

// browseFolders walks the disk to a project, or to the folder for a new one.
func (e *studio) browseFolders(dir string, create bool) {
	var draft *projectSetup
	if create {
		draft = &projectSetup{dir: dir}
	}
	e.projectFolders(dir, draft)
}

func (e *studio) projectFolders(dir string, draft *projectSetup) {
	create := draft != nil
	s := &sheet{name: "folders", title: "Open a project", note: shortPath(dir), ask: "Find a folder here", back: e.openProjects}
	if create {
		s.title = "Folder for the new project"
		s.back = func() { e.nameProject(draft) }
	}
	back := popupItem{action{label: "Back", key: "Esc"}, func() { s.back() }}
	switch {
	case create:
		s.foot = []popupItem{{action{label: "Use this folder", primary: true}, func() { draft.dir = dir; e.nameProject(draft) }}, back}
	case project.Is(dir):
		s.foot = []popupItem{{action{label: "Open this folder", primary: true}, func() { e.chooseProject(dir) }}, back}
	default:
		s.foot = []popupItem{back}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.problem = sentence(err)
	}
	var rows []sheetRow
	if up := filepath.Dir(dir); up != dir {
		rows = append(rows, sheetRow{id: "..", icon: "undo", label: "One folder up", note: shortPath(up), do: func() { e.projectFolders(up, draft) }})
	}
	for _, f := range entries {
		path := filepath.Join(dir, f.Name())
		if strings.HasPrefix(f.Name(), ".") || !f.IsDir() && (f.Type()&os.ModeSymlink == 0 || !isDir(path)) {
			continue
		}
		row := sheetRow{icon: "assets", raw: true, label: f.Name(), do: func() { e.projectFolders(path, draft) }}
		if project.Is(path) {
			row.icon, row.note = "scene-file", "Project"
			if !create {
				row.do = func() { e.chooseProject(path) }
			} else {
				row.off = "this is a project already"
			}
		}
		rows = append(rows, row)
	}
	s.rows = func(query string) []sheetRow {
		if query == "" {
			return rows
		}
		return slices.DeleteFunc(slices.Clone(rows), func(r sheetRow) bool { return !matches(query, r.label) })
	}
	e.showSheet(s)
}

func (e *studio) askNewProject(dir string) {
	e.nameProject(&projectSetup{dir: dir, fromHome: true})
}

func projectNameProblem(name string) string {
	if name == "" {
		return "Type a name"
	}
	if strings.ContainsAny(name, `/\:*?"<>|`) || strings.HasPrefix(name, ".") {
		return "Remove special characters and avoid a leading dot"
	}
	return ""
}

func (e *studio) nameProject(d *projectSetup) {
	s := &sheet{name: "newproject", title: "New project", setup: d, text: d.name, ask: "Name of the project", done: "Create"}
	s.back = func() {
		if d.fromHome {
			e.openProjects()
			return
		}
		d.name = s.text
		e.chooseTemplate(d, e.openProjects)
	}
	s.foot = []popupItem{{action{label: "Back", key: "Esc"}, s.back}}
	s.enter = func(name string) error {
		if problem := projectNameProblem(name); problem != "" {
			return errors.New(problem)
		}
		path := filepath.Join(d.dir, name)
		if err := project.CreateFrom(path, name, e.template().ID); err != nil {
			return err
		}
		e.openNew(path, e.template().ID)
		return nil
	}
	e.showSheet(s)
}
