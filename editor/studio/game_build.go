package studio

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/project"
)

// gameBuild is the one build of the game that runs or ran last.
type gameBuild struct {
	target int    // what the person chose, an index of project.Targets
	out    string // the folder that gets it
	jobs   *core.TaskGroup
	cancel context.CancelFunc // set while it runs

	began       time.Time
	step        string
	done, total int
	folder      string // the finished game
	failed      error
}

// close ends a build that runs, and waits until its half-made folder is gone.
func (f *flowState) close() error {
	if f.build.jobs == nil {
		return nil
	}
	return f.build.jobs.Shutdown(3 * time.Second)
}

func (b *gameBuild) running() bool { return b.cancel != nil }

func (e *studio) canBuildGame() error {
	switch {
	case e.start || e.program != nil:
		return errors.New("open a project first")
	case e.play != nil || e.game.host != nil:
		return errors.New("stop Play first")
	case !e.canSheet():
		return errors.New("close what is open first")
	}
	return nil
}

// openBuild shows what to build, or how far the build is.
func (e *studio) openBuild() {
	b := &e.flow.build
	if b.running() || b.folder != "" || b.failed != nil {
		e.showBuild()
		return
	}
	e.askBuild()
}

// menuFoot puts the build at the foot of the Studio menu, whose rows are full.
func (e *studio) menuFoot() []popupItem {
	return []popupItem{{action{icon: "screen", label: "Build game", off: e.canBuildGame() != nil}, func() {
		e.closeSheet()
		e.openBuild()
	}}}
}

func (e *studio) askBuild() {
	b := &e.flow.build
	if b.out == "" {
		b.target = project.HostTarget()
		root, err := filepath.Abs(e.root)
		if err != nil {
			e.fail(err)
			return
		}
		b.out = filepath.Dir(root)
	}
	b.folder, b.failed = "", nil
	s := &sheet{name: "build", title: "Build game", note: "Makes a folder with a game that runs without Studio"}
	s.rows = func(string) []sheetRow {
		rows := []sheetRow{{heading: true, label: "For which system?"}}
		for i, t := range project.Targets {
			row := sheetRow{id: t.ID, icon: "screen", label: t.Label, mark: i == b.target, do: func() { b.target, s.placed = i, false }}
			switch t.OS {
			case "js":
				row.note = "Serve index.html over HTTPS or localhost"
			case "android":
				row.note = "Android SDK, NDK and Java required"
			case "ios":
				row.note = "Requires macOS and Xcode"
			case "darwin":
				row.note = "macOS asks before opening an unsigned game"
			}
			if i == b.target {
				row.icon = "check"
			}
			rows = append(rows, row)
		}
		rows = append(rows,
			sheetRow{heading: true, label: "Where to?"},
			sheetRow{id: "folder", icon: "assets", label: "Folder", note: shortPath(b.out), do: func() {
				e.pickFolder("Folder for the game", b.out, e.askBuild, func(dir string) { b.out = dir; e.askBuild() })
			}})
		if e.game.dir == "" {
			rows = append(rows, sheetRow{heading: true, label: "This project has no Go program yet, and a game needs one."},
				sheetRow{id: "program", icon: "settings", label: "Choose the program in Project settings", do: func() { e.closeSheet(); e.showStartup() }})
		}
		return rows
	}
	build := popupItem{action{icon: "assets", label: "Build", primary: true}, e.startBuild}
	if e.game.dir == "" {
		build.off = true
	}
	s.foot = []popupItem{build}
	e.showSheet(s)
}

// showStartup opens Project settings where the program is chosen.
func (e *studio) showStartup() {
	e.openProjectPanel()
	if e.draft == nil {
		return
	}
	for i, page := range e.draft.sections(e) {
		if page.title == "Maps & startup" {
			e.page = i
		}
	}
}

func (e *studio) startBuild() {
	b := &e.flow.build
	if b.running() || e.game.dir == "" {
		return
	}
	if !e.mayRun(func() { e.startBuild() }) {
		return
	}
	e.closeSheet() // saving waits for an open sheet
	if !e.savePending("Build stopped") {
		return
	}
	app := e.view.w.App()
	if b.jobs == nil {
		b.jobs = core.NewTaskGroup(app.Context(), "studio.build", nil)
	}
	name := filepath.Base(e.root)
	if e.shared != nil && e.shared.Values.Name != "" {
		name = e.shared.Values.Name
	}
	job := project.Build{Root: e.root, Program: e.game.dir, Name: name, Out: b.out, Target: project.Targets[b.target], Log: e.out.log.writer("Build")}
	ctx, cancel := context.WithCancel(b.jobs.Context())
	b.cancel, b.began, b.step, b.done, b.total, b.folder, b.failed = cancel, time.Now(), "Starting", 0, 0, "", nil
	// Copying reports each file. Post what the eye can follow, and no more.
	var last time.Time
	var said string
	job.Step = func(text string, done, total int) {
		if text == said && time.Since(last) < 200*time.Millisecond {
			return
		}
		last, said = time.Now(), text
		_ = app.Post(func() {
			b.step, b.done, b.total = text, done, total
			e.painted = image.Point{}
		})
	}
	err := b.jobs.Go("game", func(context.Context) error {
		folder, err := job.Run(ctx)
		cancel()
		postUntil(b.jobs.Context(), app, func() { e.built(folder, err) })
		return nil
	})
	if err != nil {
		cancel()
		b.cancel = nil
		e.fail(err)
		return
	}
	e.showBuild()
}

// postUntil hands fn to the window, however full its queue is. Without it
// the build would seem to run forever.
func postUntil(ctx context.Context, app *core.App, fn func()) {
	for ctx.Err() == nil {
		if err := app.Post(fn); !errors.Is(err, core.ErrDoQueueFull) {
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(16 * time.Millisecond):
		}
	}
}

func (e *studio) built(folder string, err error) {
	b := &e.flow.build
	b.cancel = nil
	shown := e.sheet != nil && e.sheet.name == "building"
	switch {
	case errors.Is(err, context.Canceled):
		b.failed, b.folder = nil, ""
		e.status = "Build stopped"
		if shown {
			e.askBuild()
		}
	case err != nil:
		b.failed = err
		e.fail(err)
	default:
		b.folder = folder
		e.status = "Game built    /    " + shortPath(folder)
	}
	e.painted = image.Point{}
}

// showBuild follows the build. It can be closed: the build goes on, and the
// status bar says how it ended.
func (e *studio) showBuild() {
	b := &e.flow.build
	s := &sheet{name: "building", title: "Build game"}
	s.rows = func(string) []sheetRow {
		s.foot = nil
		target := project.Targets[b.target]
		s.note = target.Label + "    /    " + shortPath(b.out)
		switch {
		case b.running():
			text := b.step + "…"
			if b.total > 0 {
				text = fmt.Sprintf("%s: %d of %d", b.step, b.done, b.total)
			}
			s.foot = []popupItem{{action{label: "Stop"}, func() { b.cancel() }}}
			return []sheetRow{{heading: true, label: text}, {heading: true, label: "The first build for a system takes a few minutes. You can close this and go on."}}
		case b.failed != nil:
			s.foot = []popupItem{{action{label: "Try again", primary: true}, e.askBuild}}
			rows := append([]sheetRow{{heading: true, label: "The game was not built."}}, textRows(sentence(b.failed))...)
			return append(rows, sheetRow{id: "log", icon: "console", label: "Show the log", do: func() {
				e.closeSheet()
				if e.out.tab != logTab {
					e.openOutput(logTab)
				}
			}})
		}
		s.foot = []popupItem{{action{label: "Build again"}, e.askBuild}}
		return []sheetRow{
			{heading: true, label: "Your game is ready: " + filepath.Base(b.folder)},
			{id: "open", icon: "assets", label: "Open the folder", note: shortPath(b.folder), do: func() {
				if err := e.openFolder(b.folder); err != nil {
					s.problem = sentence(err)
				}
			}},
			{id: "close", icon: "close", label: "Close", do: e.closeSheet},
		}
	}
	e.showSheet(s)
}

func (e *studio) openFolder(dir string) error {
	open := e.browse
	if open == nil {
		open = openAddress
	}
	return open(dir)
}

// textRows breaks a longer text into lines that fit a sheet.
func textRows(text string) []sheetRow {
	const most = 84
	var rows []sheetRow
	line := ""
	for _, w := range strings.Fields(text) {
		if line != "" && len([]rune(line))+1+len([]rune(w)) > most {
			rows = append(rows, sheetRow{heading: true, label: line})
			line = ""
		}
		line = strings.TrimSpace(line + " " + w)
	}
	return append(rows, sheetRow{heading: true, label: line})
}
