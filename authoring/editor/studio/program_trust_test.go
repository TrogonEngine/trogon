package studio

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

// programStudio has a project that names a Go program. The program does not
// compile, so a build of it leaves an error behind.
func programStudio(t *testing.T) *studio {
	t.Helper()
	e := hierarchyStudio(t)
	if err := os.MkdirAll(filepath.Join(e.root, "game"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.root, "game", "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := project.ReadSettings(e.root)
	if err != nil {
		t.Fatal(err)
	}
	s := f.Values
	s.GameProgram = "game"
	if err := f.Save(s); err != nil {
		t.Fatal(err)
	}
	e.shared, e.userDir = f, t.TempDir()
	e.setProgram()
	return e
}

func TestProgramNeedsTrust(t *testing.T) {
	e := programStudio(t)
	if e.game.dir != filepath.Join(e.root, "game") || e.sheet != nil || e.game.host != nil {
		t.Fatal("opening a project only notes the program", e.game.dir)
	}
	e.execute(keyPlay, false)
	if e.game.host != nil || e.sheet == nil || e.sheet.name != "trust" {
		t.Fatal("Play must ask first", e.status)
	}
	clickField(t, e, "sheet/trust/no")
	if e.sheet != nil || e.trusts("game") {
		t.Fatal("a no is no yes")
	}

	ran := false
	if e.mayRun(func() { ran = true }) {
		t.Fatal("not trusted yet")
	}
	clickField(t, e, "sheet/trust/yes")
	if !ran || !e.trusts("game") || !e.mayRun(nil) {
		t.Fatal("a yes must run it and stay")
	}
	entries, err := os.ReadDir(e.root)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range entries {
		if f.Name() == filepath.Base(e.trustFile()) {
			t.Fatal("the answer lies in the project")
		}
	}

	// Another window of the same person knows the answer. Another program of
	// the project, or a copy of the project elsewhere, is a new question.
	same := &studio{root: e.root, userDir: e.userDir}
	if !same.trusts("game") || same.trusts(".") {
		t.Fatal("the answer belongs to one program")
	}
	if (&studio{root: t.TempDir(), userDir: e.userDir}).trusts("game") {
		t.Fatal("the answer belongs to one folder")
	}
}

func TestProgramFlagWins(t *testing.T) {
	e := programStudio(t)
	e.game.dir, e.flow = "/chosen", flowState{}
	e.setProgram()
	if e.game.dir != "/chosen" || e.ownProgram() || !e.mayRun(nil) {
		t.Fatal("the command line counts as trust", e.game.dir)
	}
}

func TestProgramSettingApplies(t *testing.T) {
	e := programStudio(t)
	e.openProjectPanel()
	if e.draft == nil {
		t.Fatal(e.status)
	}
	e.draft.values.GameProgram = ""
	e.applyProject()
	if e.game.dir != "" {
		t.Fatal("None must turn it off", e.game.dir, e.draft)
	}
	e.openProjectPanel()
	e.draft.programSetting().control.set(1)
	e.applyProject()
	if e.game.dir != filepath.Join(e.root, "game") || e.game.host != nil {
		t.Fatal("a new choice counts at once, and runs nothing", e.game.dir)
	}
	if err := os.RemoveAll(filepath.Join(e.root, "game")); err != nil {
		t.Fatal(err)
	}
	if e.mayRun(nil) || e.sheet != nil || e.failed == "" {
		t.Fatal("a missing program must say so", e.status)
	}
}
