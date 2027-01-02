package studio

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
)

// flowState belongs to the way from a new project to a finished game.
type flowState struct {
	dir     string            // the project's own program, as setProgram left it in game.dir
	trusted map[string]string // answers that could not be stored, for this window only
	build   gameBuild
	start   string // the template of the next new project
	next    nextStep
}

// The project can name a Go program that Play runs. It is code that came with
// the project, so nothing builds or runs it before the person says yes. The
// answers lie in the person's own Studio files: a project that brought its own
// yes along would defeat the question.

// setProgram makes Play use the program of the project settings. It only
// notes the folder. A program that was chosen when Studio started wins.
func (e *studio) setProgram() {
	g := &e.game
	if g.dir != e.flow.dir || g.host != nil {
		return
	}
	g.dir, g.watch, e.flow.dir = "", "", ""
	if e.shared == nil || e.program != nil || e.shared.Values.GameProgram == "" {
		return
	}
	dir, err := filepath.Abs(filepath.Join(e.root, filepath.FromSlash(e.shared.Values.GameProgram)))
	if err != nil {
		return
	}
	root, err := filepath.Abs(e.root)
	if err != nil {
		return
	}
	g.dir, g.watch, e.flow.dir = dir, root, dir
}

// ownProgram reports whether Play uses the program that the project names,
// and not one from the command line.
func (e *studio) ownProgram() bool { return e.flow.dir != "" && e.game.dir == e.flow.dir }

func (d *projectDraft) programSetting() setting {
	names := make([]string, len(d.programs))
	copy(names, d.programs)
	row := projectPath("game-program", "Go program", "The Go main package that Play builds and runs.", "None", names, &d.values.GameProgram)
	for i, name := range row.control.choices {
		if i > 0 && name == "." {
			row.control.choices[i] = "Project folder"
		}
	}
	return row
}

func (e *studio) trustFile() string { return filepath.Join(e.userDir, "trusted-programs.json") }

// trustKey is the folder of the project without links, so that a link to
// another folder does not bring the yes of the first one along.
func (e *studio) trustKey() (string, error) {
	root, err := filepath.Abs(e.root)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(root)
}

func (e *studio) trustedPrograms() (map[string]string, error) {
	if e.userDir == "" {
		return e.flow.trusted, nil
	}
	data, err := readPersonalFile(e.trustFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list map[string]string
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, errors.New("the list of trusted programs cannot be read")
	}
	return list, nil
}

// trusts reports whether the person said yes to this program of this folder.
// Another program of the same project is another question.
func (e *studio) trusts(program string) bool {
	key, err := e.trustKey()
	if err != nil {
		return false
	}
	list, err := e.trustedPrograms()
	return err == nil && program != "" && list[key] == program
}

func (e *studio) trust(program string) error {
	key, err := e.trustKey()
	if err != nil {
		return err
	}
	list, err := e.trustedPrograms()
	if err != nil {
		return err
	}
	if list == nil {
		list = map[string]string{}
	}
	list[key] = program
	if e.userDir == "" {
		e.flow.trusted = list
		return nil
	}
	if err := os.MkdirAll(e.userDir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(e.trustFile(), append(data, '\n'))
}

// mayRun reports whether the game program may be built and run now. If the
// person was never asked, it asks and calls then after a yes.
func (e *studio) mayRun(then func()) bool {
	if !e.ownProgram() {
		return e.game.dir != "" // the command line says which one to run
	}
	program := e.shared.Values.GameProgram
	if _, err := project.ProgramDir(e.root, program); err != nil {
		e.fail(err)
		return false
	}
	if e.trusts(program) {
		return true
	}
	if !e.canSheet() {
		e.fail(errors.New("close what is open first, then press Play again"))
		return false
	}
	name := program
	if name == "." {
		name = "the project folder"
	}
	s := &sheet{name: "trust", title: "Do you trust this project's program?", note: "Go program: " + name + "    /    " + shortPath(e.root)}
	s.rows = func(string) []sheetRow {
		return append(textRows("It is code that came with the project. It can do all that you can do on this computer. Run it only if you wrote it, or know who did."), []sheetRow{
			{id: "no", icon: "close", label: "Do not run it", do: e.closeSheet},
			{id: "yes", icon: "play", label: "I trust it, run it", note: "Studio remembers this for the folder", do: func() {
				if err := e.trust(program); err != nil {
					s.problem = sentence(err)
					return
				}
				e.closeSheet()
				then()
			}},
		}...)
	}
	e.showSheet(s)
	return false
}
