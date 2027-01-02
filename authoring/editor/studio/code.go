package studio

import (
	"context"
	"errors"
	"image"
	"os"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/internal/codewatch"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type codePreview struct {
	*code.Program
	watch    *codewatch.Watch
	dir      string // the watched source
	pending  *code.Program
	building bool
	problem  error
}

// WatchCode opens an explicitly trusted, importable Go package with a
// Scene() *code.Scene factory. Changes are built off the UI thread.
func WatchCode(ctx context.Context, dir string) (err error) {
	w, err := codewatch.Start(ctx, dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case u := <-w.Updates():
			if u.Building {
				continue
			}
			if u.Err != nil {
				return u.Err
			}
			return runCode(ctx, &codePreview{Program: u.Program, watch: w, dir: dir})
		}
	}
}

// RunCode opens a Go scene on the centered graph canvas. Like Run, call
// it from the main goroutine after runtime.LockOSThread. This embedded
// mode has no compiler or source directory dependency.
func RunCode(ctx context.Context, scene *code.Scene) error {
	p, err := buildCode(scene)
	if err != nil {
		return err
	}
	return runCode(ctx, p)
}

func buildCode(scene *code.Scene) (*codePreview, error) {
	program, err := scene.Program()
	if err != nil {
		return nil, err
	}
	return &codePreview{Program: program}, nil
}

func runCode(ctx context.Context, p *codePreview) error {
	// Isolate project tools from the working directory and its assets.
	root, err := os.MkdirTemp("", "trogon-preview-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	e := &studio{root: root, path: p.Name, program: p}
	return e.run(ctx)
}

// Called after input callbacks, between frames. Never hold up a frame
// waiting for a compiler. A running Play copy keeps its original program.
func (e *studio) pollCode() {
	p := e.program
	if p == nil || p.watch == nil {
		return
	}
	select {
	case u := <-p.watch.Updates():
		p.building, p.problem, p.pending = u.Building, u.Err, u.Program
		e.painted = image.Point{}
		if u.Err != nil {
			e.fail(u.Err)
			if e.log != nil {
				e.log.Warn("Go reload failed", "err", u.Err)
			}
		}
	default:
	}
	if p.pending == nil || e.busy() || e.recording != nil || e.dockDrag() != nil {
		return
	}
	next := p.pending
	p.pending = nil
	if err := e.installCode(e.scene.Document.World().App(), next); err != nil {
		p.problem = err
		e.fail(err)
	}
	e.redraw()
}

func (e *studio) openCode(a *core.App) error {
	return e.installCode(a, e.program.Program)
}

func (e *studio) installCode(a *core.App, next *code.Program) error {
	// Fully instantiate before touching the displayed document or selection.
	doc, err := document.NewPreview(a, next.Store)
	if err != nil {
		return err
	}
	old := e.scene
	prev := e.logic
	if !e.logicOpen() {
		prev = logicPanel{}
	}
	checks := prev.checks
	if checks != nil {
		prev = checks.back
	}
	focus := e.current().id
	if prev.doc != nil {
		focus = prev.id
	}
	e.program.Program = next
	e.program.Store = nil
	e.path = next.Name
	e.open = []*project.Scene{{Root: e.root, Path: e.path, Document: doc}}
	e.picked = map[string]uuid.UUID{e.path: focus}
	e.scene, e.group, e.logic, e.graphs = nil, nil, logicPanel{}, nil
	e.activate(e.path)
	e.status = "Go preview    /    Edit the Go source and run it again to update"
	if e.program.watch != nil {
		e.status = "Watching Go    /    Save a source file to reload"
	}
	if old != nil {
		e.status = "Go reloaded    /    " + e.path
	}
	e.focusCode(focus, prev, old != nil)
	if old == nil {
		return nil
	}
	if checks != nil && e.logicOpen() && len(next.Tests) > 0 {
		e.runCodeChecks(checks)
	}
	return old.Document.Close()
}

func (e *studio) focusCode(focus uuid.UUID, prev logicPanel, reload bool) {
	// Preserve the view for a surviving entity. Otherwise prefer an
	// interactive entry point even if scenery comes first.
	if reload && prev.doc == nil && e.current().id == focus {
		return
	}
	st := e.store()
	best, match := -1, -1
	hasSignals := false
	for i, n := range e.nodes {
		obj, ok := st.Lookup(n.id)
		if !ok {
			continue
		}
		g, ok := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph)
		if !ok {
			continue
		}
		nodes, _ := gameplay.Decode(g.Nodes)
		hasSignals = hasSignals || slices.ContainsFunc(nodes, gameplay.Node.HasChannel)
		if n.id == focus {
			match = i
		}
		if best < 0 || slices.ContainsFunc(nodes, func(n gameplay.Node) bool { return n.Op == gameplay.Interact }) {
			best = i
		}
	}
	if match >= 0 {
		best = match
	}
	if best < 0 {
		return
	}
	e.pick(best, false)
	ui := logicPanel{id: e.current().id, doc: e.scene.Document, mapView: hasSignals}
	if match >= 0 && prev.doc != nil {
		ui.selected = prev.selected
		ui.mapView, ui.sceneView = hasSignals && prev.mapView, prev.sceneView
		ui.route.channel, ui.route.page = prev.route.channel, prev.route.page
	}
	e.logic = ui
}

func (e *studio) goLocation(index int) string {
	lines := e.program.Locations[e.current().id]
	if index >= 0 && index < len(lines) && lines[index] != "" {
		return lines[index]
	}
	return "Go preview"
}

func (e *studio) paintCodeStatus(p painter, x, z, mid int) {
	c := e.program
	if c.watch == nil {
		p.put(image.Rect(x, 0, z, topH), "Go preview", theme.Small, theme.Soft, true, alignRight)
		return
	}
	label, tint := "Live Go", uint32(theme.Jade)
	switch {
	case c.building:
		label, tint = "Building", theme.Orange
	case c.problem != nil:
		label, tint = "Build failed", theme.Danger
	case c.pending != nil:
		label, tint = "Ready", theme.Orange
	}
	w, text := 92, "Reload"
	if z-x < 168 {
		w, text = 36, ""
		if c.problem != nil {
			label = "Failed"
		}
	}
	r := image.Rect(z-w, mid-17, z, mid+17)
	p.button(r, action{icon: "refresh", label: text, off: c.building}, button{name: "Reload Go scene", field: "gameplay/reload", do: c.watch.Rebuild})
	right := r.Min.X - 12
	left := right - p.width(label, theme.Small, true)
	if left-15 >= x {
		p.box(image.Rect(left-13, mid-3, left-7, mid+3), 3, tint, tint)
	}
	p.put(image.Rect(x, 0, right, topH), label, theme.Small, tint, true, alignRight)
}
