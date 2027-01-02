package studio

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func flowButton(t *testing.T, e *studio, field string) button {
	t.Helper()
	i := slices.IndexFunc(e.buttons, func(b button) bool { return b.field == field })
	if i < 0 {
		t.Fatal("missing control", field)
	}
	return e.buttons[i]
}

func TestProjectDraftKeepsNameAndFolder(t *testing.T) {
	e, home := startStudio(t)
	folder := filepath.Join(home, "Player")
	if err := os.Mkdir(folder, 0755); err != nil {
		t.Fatal(err)
	}
	clickField(t, e, "sheet/template/empty")
	e.paint(testSize)
	if !flowButton(t, e, "sheet/foot/Create").disabled {
		t.Fatal("a name is required")
	}
	typeSheet(e, ".wrong")
	e.sheetKey(platform.KeyEnter, false)
	if e.sheet.problem == "" || e.next != "" {
		t.Fatal("invalid name accepted")
	}
	e.editSheet("")
	typeSheet(e, "  Ilha do Sol  ")
	for _, cancel := range []bool{true, false} {
		clickField(t, e, "sheet/foot/Other folder")
		clickField(t, e, "sheet/folders/Player")
		if cancel {
			e.sheetKey(platform.KeyEscape, false)
			if e.sheet.setup.dir != home {
				t.Fatal("Escape changed the project destination")
			}
		} else {
			clickField(t, e, "sheet/foot/Use this folder")
		}
		if e.sheet.text != "  Ilha do Sol  " {
			t.Fatal("lost draft", e.sheet.text)
		}
	}
	clickField(t, e, "sheet/newproject/template")
	e.paint(testSize)
	e.sheetKey(platform.KeyDown, false)
	clickField(t, e, "sheet/foot/Next")
	e.paint(testSize)
	want := filepath.Join(folder, "Ilha do Sol")
	if e.template().ID != "first-person" || flowButton(t, e, "sheet/foot/Other folder").value != want {
		t.Fatal(e.template().ID, e.sheet.text)
	}
	if _, err := os.Stat(want); !os.IsNotExist(err) {
		t.Fatal("preview created files")
	}
	clickField(t, e, "sheet/foot/Create")
	if e.next != want {
		t.Fatal(e.next, e.sheet.problem)
	}
}

func TestBuildPanelDestinationAndProgress(t *testing.T) {
	e := programStudio(t)
	b := &e.flow.build
	b.out = filepath.Dir(e.root)
	e.askBuild()
	for i, target := range project.Targets {
		clickField(t, e, "sheet/build/"+target.ID)
		e.paint(image.Pt(960, 600))
		if b.target != i || !flowButton(t, e, "sheet/build/"+target.ID).selected {
			t.Fatal("not selected", target)
		}
	}
	clickField(t, e, "sheet/build/folder")
	clickField(t, e, "sheet/pick/"+filepath.Base(e.root))
	clickField(t, e, "sheet/foot/Use this folder")
	if e.sheet.name != "pick" || !strings.Contains(e.sheet.problem, "outside") || b.out == e.root || b.running() {
		t.Fatal("invalid destination accepted")
	}
	e.sheetKey(platform.KeyEscape, false)
	if e.sheet.name != "build" || b.target != len(project.Targets)-1 {
		t.Fatal("lost target")
	}
	o := e.options()
	o.Language = langPortuguese
	e.prefs = &o
	b.cancel = func() {}
	b.step, b.done, b.total = "Copying the project files", 3, 8
	e.showBuild()
	if got := accessSnapshot(t, e).Status; got != "Copiando os arquivos do projeto 3 de 8" {
		t.Fatal(got)
	}
	clickField(t, e, "sheet/foot/Run in background")
	if e.sheet != nil || !b.running() {
		t.Fatal("closing stopped the build")
	}
	clickField(t, e, "build/status")
	if e.sheet == nil || e.sheet.name != "building" {
		t.Fatal("did not reopen")
	}
	const fault = "game/main.go:23:14: undefined: player"
	e.built("", errors.New(fault))
	if got := accessSnapshot(t, e).Status; got != fault || !e.sheet.all[0].raw {
		t.Fatal("compiler error changed", got)
	}
	clickField(t, e, "sheet/building/log")
	if e.out.tab != logTab || e.sheet != nil {
		t.Fatal("log is not open")
	}
}

func TestPlayControlsStayInPlace(t *testing.T) {
	e := openPlatform(t, platformMap(t)).s
	e.execute(keyPlay, false)
	e.advance(4)
	for _, size := range []image.Point{{960, 600}, {1180, 740}, {1440, 900}} {
		e.paint(size)
		pause := flowButton(t, e, "play/pause")
		if !flowButton(t, e, "play/step").disabled {
			t.Fatal("step available while playing")
		}
		e.hit(center(pause.bounds), size, false)
		e.paint(size)
		resume := flowButton(t, e, "play/pause")
		if resume.bounds != pause.bounds || !resume.selected || resume.name != "Go on" || flowButton(t, e, "play/step").disabled {
			t.Fatal("pause changed positions", size)
		}
		e.hit(center(resume.bounds), size, false)
	}
	clickField(t, e, "play/restart")
	if e.play == nil || e.held || e.play.Tick != 0 {
		t.Fatal("did not restart", e.status)
	}
}
