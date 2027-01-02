package studio

import (
	"encoding/json"
	"errors"
	"image"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func dockEditor(t *testing.T) (*studio, string, *int) {
	t.Helper()
	e := openForUpdate(t, sampleProject(t), nil)
	path := filepath.Join(t.TempDir(), "settings.json")
	writes := 0
	opts := DefaultSettings()
	e.prefs = &opts
	e.apply = func(next Settings) (Feeds, error) { writes++; return Feeds{}, next.Write(path) }
	e.paint(image.Pt(1280, 800))
	return e, path, &writes
}

func TestDockPersistence(t *testing.T) {
	e, path, writes := dockEditor(t)
	before := digests(t, e.root)
	size := e.size
	h, _, i := e.docks(size)
	edge := center(divider(h))
	e.hit(edge, size, false)
	for n := range 100 {
		e.dragTo(edge.Add(image.Pt(n, 0)), size)
	}
	a, _, _ := e.docks(size)
	if a.Dx() != h.Dx()+99 || *writes != 0 || !e.busy() {
		t.Fatal("preview", a, h, *writes)
	}
	e.release()
	if *writes != 1 || e.options().HierarchyWidth != a.Dx() {
		t.Fatal("commit", *writes, e.options())
	}
	e.paint(size)
	e.hit(image.Pt(40, h.Min.Y+12), size, false)
	e.dragTo(center(i), size)
	e.release()
	e.paint(size)
	a, _, b := e.docks(size)
	if !e.options().InspectorLeft || b.Min.X != 0 || a.Max.X != size.X || a.Dx() != h.Dx()+99 {
		t.Fatal("swap", a, b)
	}
	edge = center(divider(b))
	e.hit(edge, size, false)
	e.dragTo(edge.Add(image.Pt(71, 0)), size)
	e.release()
	saved, err := ReadSettings(path)
	if err != nil || *writes != 3 || saved != e.options() || saved.InspectorWidth != i.Dx()+71 {
		t.Fatal("reopen", err, *writes, saved)
	}
	if !maps.Equal(before, digests(t, e.root)) || e.unsaved() {
		t.Fatal("dock edit changed project")
	}
	reopened, _, _ := dockEditor(t)
	reopened.prefs = &saved
	for _, flat := range []bool{false, true} {
		if reopened.flat != flat {
			reopened.execute(keyFlat, false)
		}
		if reopened.flat != flat {
			t.Fatal("view change failed")
		}
		reopened.paint(size)
		h, _, i := reopened.docks(size)
		if h.Dx() != saved.HierarchyWidth || i.Dx() != saved.InspectorWidth || h.Min.X < i.Max.X || i.Min.X != 0 {
			t.Fatal("lost layout", h, i)
		}
		rows := 0
		for _, b := range reopened.buttons {
			if strings.HasPrefix(reopened.controlID(b), "node/") {
				rows++
				if !b.bounds.In(h) {
					t.Fatal("misplaced hierarchy row", b.bounds, h)
				}
			}
		}
		if rows == 0 {
			t.Fatal("no hierarchy rows")
		}
	}
	reopened.execute(keyFlat, false)
	reopened.paint(size)
	_, _, inspector := reopened.docks(size)
	for _, b := range reopened.buttons {
		if b.field == slotID(positionX) {
			if !b.bounds.In(inspector) {
				t.Fatal("misplaced inspector field")
			}
			x := reopened.current().local[0]
			reopened.hit(center(b.bounds), size, false)
			reopened.dragTo(center(b.bounds).Add(image.Pt(50, 0)), size)
			reopened.release()
			if reopened.current().local[0] == x {
				t.Fatal("inspector missed input")
			}
			return
		}
	}
	t.Fatal("missing inspector control")
}

func TestDockCancel(t *testing.T) {
	e, _, writes := dockEditor(t)
	size := e.size
	h, _, _ := e.docks(size)
	edge := center(divider(h))
	for _, cancel := range []func(){func() { e.execute(platform.KeyEscape, false) }, e.lostFocus, e.cancelDrag, func() { e.paint(image.Pt(960, 600)) }} {
		e.paint(size)
		e.hit(edge, size, false)
		e.dragTo(edge.Add(image.Pt(70, 0)), size)
		if e.dockDrag() == nil {
			t.Fatal("no divider drag")
		}
		cancel()
		e.release()
		if *writes != 0 || e.drag != nil || e.options() != DefaultSettings() {
			t.Fatal("cancel wrote settings")
		}
	}
	e.paint(size)
	e.hit(edge, size, false)
	e.release()
	e.hit(image.Pt(40, h.Min.Y+12), size, false)
	e.dragTo(center(e.viewRect(size)), size)
	e.release()
	if *writes != 0 {
		t.Fatal("unchanged gesture wrote settings")
	}
	e.apply = func(Settings) (Feeds, error) { return Feeds{}, errors.New("read only") }
	e.hit(edge, size, false)
	e.dragTo(edge.Add(image.Pt(100, 0)), size)
	e.release()
	if !e.prefsFailed || e.options() != DefaultSettings() {
		t.Fatal("failed write changed layout")
	}
}

func TestDockScaleAndReset(t *testing.T) {
	e, path, writes := dockEditor(t)
	prefs := DefaultSettings()
	prefs.HierarchyWidth, prefs.InspectorWidth, prefs.InspectorLeft = 360, 400, true
	prefs.Theme, prefs.ShowPaths = 1, true
	e.prefs = &prefs
	out := image.Pt(1920, 1200)
	for _, scale := range []float64{1, 1.5, 2, 1} {
		e.ensureLayout(out, scale)
		if e.size != e.displaySize(out.X, out.Y, scale) {
			t.Fatal("stale overlay", e.size)
		}
		h, _, i := e.docks(e.size)
		v := e.viewRect(e.size)
		if h.Dx() < minHierarchy || i.Dx() < minInspector || v.Dx() < 350 || v.Overlaps(h) || v.Overlaps(i) {
			t.Fatal(h, v, i)
		}
		if scale == 1 && (h.Dx() != 360 || i.Dx() != 400) {
			t.Fatal("lost widths")
		}
		for _, b := range e.buttons {
			if b.bounds.Empty() {
				continue
			}
			p := toPixels(center(b.bounds), e.size, out)
			if !overlayPoint(float32(p.X), float32(p.Y), e.size, out).In(b.bounds) {
				t.Fatal(scale, b.field)
			}
		}
		t.Logf("scale %.1f, logical %v, hierarchy %v, inspector %v", scale, e.size, h, i)
	}
	if *writes != 0 {
		t.Fatal("monitor change wrote settings")
	}
	prefs.ScalePercent = 150
	e.execute(platform.KeyComma, true)
	for _, id := range []string{"settings/panel", "settings/layout-reset"} {
		e.ensureLayout(out, 2)
		var hit bool
		for _, b := range e.buttons {
			if b.field == id {
				e.hit(center(b.bounds), e.size, false)
				hit = true
				break
			}
		}
		if !hit {
			t.Fatal("missing", id)
		}
	}
	got, err := ReadSettings(path)
	if err != nil || got.ScalePercent != 100 || got.InspectorLeft || got.InspectorWidth != 0 || got.HierarchyWidth != 0 || !got.ShowPaths || got.Theme != 1 || *writes != 1 {
		t.Fatal("bad layout reset", got, err)
	}
	for _, bad := range []string{"{", `{"inspector_left":"yes"}`, `{"hierarchy_width":361}`, `{"inspector_width":235}`, `{"scale_percent":0}`} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		s, err := ReadSettings(path)
		if err == nil || s.ScalePercent != 100 || s.InspectorLeft || s.InspectorWidth != 0 || s.HierarchyWidth != 0 || s.Autosave {
			t.Fatal("unsafe recovery", s)
		}
	}
}

func TestDockProjectOverride(t *testing.T) {
	e, _, writes := dockEditor(t)
	shared := project.DefaultSettings()
	shared.Studio = map[string]json.RawMessage{"hierarchy": json.RawMessage("310")}
	e.shared = &project.FileSettings{Values: shared}
	if err := e.configureProject(shared); err != nil {
		t.Fatal(err)
	}
	e.paint(e.size)
	h, _, _ := e.docks(e.size)
	edge := center(divider(h))
	e.hit(edge, e.size, false)
	e.dragTo(edge.Add(image.Pt(40, 0)), e.size)
	e.release()
	if *writes != 0 || e.options().HierarchyWidth != 310 || e.personal().HierarchyWidth != 0 {
		t.Fatal("override changed")
	}
	shared.Studio["inspector-left"] = json.RawMessage("true")
	if _, err := resolveStudio(e.personal(), shared); err == nil {
		t.Fatal("project can force panel order")
	}
}
