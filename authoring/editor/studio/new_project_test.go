package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/examples"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// startStudio is the start page with an empty home folder.
func startStudio(t *testing.T) (e *studio, home string) {
	t.Helper()
	e = hierarchyStudio(t)
	home = t.TempDir()
	e.start, e.userDir = true, t.TempDir()
	e.openOther = func(string) {}
	t.Setenv("HOME", home)
	e.openProjects()
	return e, home
}

func testApp(t *testing.T) *core.App {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), previewTypes{}, logicTypes{}, partTypes{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	return a
}

// openMade opens the project that the start page made, like the next window.
func openMade(t *testing.T, from *studio, root, scene, screen string) *studio {
	t.Helper()
	if from.next != root {
		t.Fatal("opened", from.next, "want", root, from.sheet.problem)
	}
	ready, _, err := project.SceneFiles(root)
	if err != nil || len(ready) == 0 {
		t.Fatal("no scene", err)
	}
	a := testApp(t)
	e := &studio{root: root, path: scene, screenPath: screen, userDir: from.userDir}
	if err := e.Init(a); err != nil {
		t.Fatal(err)
	}
	e.paint(testSize)
	return e
}

func TestTemplatesOpenAndPlay(t *testing.T) {
	for _, tpl := range project.Templates {
		t.Run(tpl.ID, func(t *testing.T) {
			start, home := startStudio(t)
			clickField(t, start, "sheet/foot/New project")
			clickField(t, start, "sheet/template/"+tpl.ID)
			typeSheet(start, "My Game")
			start.execute(platform.KeyEnter, false)
			root := filepath.Join(home, "My Game")
			screen := ""
			if tpl.ID == "menu" {
				screen = "screens/menu.screen"
			}
			e := openMade(t, start, root, project.FirstScene, screen)
			if n := len(e.scanProblems()); n != 0 {
				t.Fatal("problems", e.scanProblems())
			}
			if tpl.Flat != e.flat || e.design.on != (tpl.ID == "menu") {
				t.Fatal("opens in the wrong view", e.flat, e.design.on)
			}
			if _, err := os.Stat(e.firstOpenFile()); !os.IsNotExist(err) {
				t.Fatal("the note must go away", err)
			}
			before := docBytes(t, e)
			e.execute(keyPlay, false)
			e.advance(5)
			switch {
			case tpl.ID == "menu":
				if e.design.live == nil {
					t.Fatal("the menu does not play", e.status)
				}
			case e.play == nil:
				t.Fatal("does not play", e.status)
			case tpl.Flat:
				e.advance(int(map2d.DefaultRoute.Len()) + 10)
				if e.route == nil || !e.route.Result().Reached {
					t.Fatal("the goal is out of reach", e.status)
				}
			}
			e.execute(keyPlay, false)
			if e.play != nil || string(before) != string(docBytes(t, e)) {
				t.Fatal("Stop")
			}
			if s := e.shared; s != nil && s.Values.GameProgram != "" {
				t.Fatal("Play must not ask for a program of a new project")
			}
		})
	}
}

func TestExamplesOpenAndPlay(t *testing.T) {
	for _, x := range examples.All {
		t.Run(x.ID, func(t *testing.T) {
			start, home := startStudio(t)
			clickField(t, start, "sheet/foot/Examples")
			clickField(t, start, "sheet/examples/"+x.ID)
			clickField(t, start, "sheet/foot/Use this folder")
			root := filepath.Join(home, x.Name)
			e := openMade(t, start, root, x.Scene, "")
			if e.flat != x.Flat {
				t.Fatal("view")
			}
			e.execute(keyPlay, false)
			e.advance(30)
			if e.play == nil {
				t.Fatal(e.status)
			}
			// A second copy gets a name of its own.
			start.next = ""
			start.openProjects()
			clickField(t, start, "sheet/foot/Examples")
			clickField(t, start, "sheet/examples/"+x.ID)
			clickField(t, start, "sheet/foot/Use this folder")
			if start.next != root+" 2" {
				t.Fatal("second copy", start.next)
			}
		})
	}
}

func TestNextStepCard(t *testing.T) {
	start, home := startStudio(t)
	start.askTemplate(home)
	clickField(t, start, "sheet/template/empty")
	typeSheet(start, "Cube")
	start.execute(platform.KeyEnter, false)
	root := filepath.Join(home, "Cube")
	e := openMade(t, start, root, project.FirstScene, "")
	title := func() string {
		e.paint(testSize)
		for _, b := range e.buttons {
			if b.field == "next/card" {
				return b.name
			}
		}
		return ""
	}
	if s := title(); !strings.HasPrefix(s, "Next: add a player") {
		t.Fatal(s)
	}
	e.show(1)
	clickField(t, e, "next/do")
	if s := title(); !e.hasPlayer() || !strings.HasPrefix(s, "Next: press Play") {
		t.Fatal(s, e.status)
	}
	clickField(t, e, "next/do")
	if s := title(); e.play == nil || s != "" {
		t.Fatal("the card covers the game", s)
	}
	e.execute(keyPlay, false)
	if s := title(); !strings.HasPrefix(s, "Next: build") {
		t.Fatal(s)
	}
	clickField(t, e, "next/close")
	if title() != "" {
		t.Fatal("closed")
	}
	// Opened again, it is a project like any other.
	e.welcome()
	if e.flow.next.on {
		t.Fatal("only once")
	}
}
