package studio

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/placement"
)

func waitPlacement(t *testing.T, e *studio) {
	t.Helper()
	until(t, e, e.view.w.App(), "placement preview", func() bool { return e.sheet == nil || e.sheet.name != "placement-running" })
	if e.sheet == nil || e.sheet.name != "placement-preview" {
		t.Fatalf("preview failed: %v, %s", e.sheet, e.status)
	}
}

func TestPlacementWorkflow(t *testing.T) {
	s := partStudio(t)
	s.placementTools()
	if s.sheet == nil || s.sheet.name != "placements" {
		t.Fatal(s.status)
	}
	s.runRow(s.sheet.rows("")[0])
	if s.placementRecording == nil || s.sheet != nil {
		t.Fatal("recording did not start")
	}
	doc := s.scene.Document
	initial := s.store().Len()
	for range 2 {
		id, err := s.add(func(p vec) vec { return p })
		if err != nil {
			t.Fatal(err)
		}
		s.refresh(id)
	}
	source, err := s.recordedPlacements()
	if err != nil {
		t.Fatal(err)
	}
	s.savePlacement(source, true)
	if err := s.sheet.enter("pair"); err != nil || s.placementRecording != nil {
		t.Fatal(err)
	}
	if err := s.previewPlacements("pair"); err != nil {
		t.Fatal(err)
	}
	waitPlacement(t, s)
	s.paint(testSize)
	if got := len(s.sheet.rows("")); got != 2 || s.store().Len() != initial+2 {
		t.Fatal("preview", got, source)
	}
	file := filepath.Join(s.root, placement.Dir, placement.SourceFile("pair"))
	if err := os.WriteFile(file, []byte(source+"\n// edit"), 0644); err != nil {
		t.Fatal(err)
	}
	s.sheet.foot[0].do()
	if s.sheet == nil || s.sheet.problem == "" || s.store().Len() != initial+2 {
		t.Fatal("stale preview applied")
	}
	if err := s.previewPlacements("pair"); err != nil {
		t.Fatal(err)
	}
	waitPlacement(t, s)
	s.sheet.foot[0].do()
	if s.sheet != nil || s.store().Len() != initial+4 || len(s.selection()) != 2 {
		t.Fatal("apply failed", s.sheet, s.status, s.store().Len())
	}
	if err := doc.Undo(); err != nil || s.store().Len() != initial+2 {
		t.Fatal("undo", err)
	}
	if err := doc.Redo(); err != nil || s.store().Len() != initial+4 {
		t.Fatal("redo", err)
	}
}

func TestPlacementStop(t *testing.T) {
	e := partStudio(t)
	_, err := placement.Create(e.root, "row", placement.Example)
	logicCheck(t, err)
	n := e.store().Len()
	e.placementTools()
	prev := e.sheet
	logicCheck(t, e.previewPlacements("row"))
	if e.sheet.name != "placement-running" {
		t.Fatal("expected a cancellable preview")
	}
	e.leaveSheet()
	until(t, e, e.view.w.App(), "cancelled preview", func() bool { return len(e.flow.build.jobs.Running()) == 0 })
	logicCheck(t, e.view.w.App().Frame(0))
	if e.sheet != prev || e.store().Len() != n {
		t.Fatal("a cancelled preview replaced the active dialog or changed the scene")
	}
}

func TestPlacementChangedDuringBuild(t *testing.T) {
	e := partStudio(t)
	_, err := placement.Create(e.root, "row", placement.Example)
	logicCheck(t, err)
	e.placementTools()
	prev := e.sheet
	logicCheck(t, e.previewPlacements("row"))
	_, err = e.add(func(p vec) vec { return p })
	logicCheck(t, err)
	until(t, e, e.view.w.App(), "scene change", func() bool { return e.sheet == prev })
	if e.sheet.problem == "" {
		t.Fatal("accepted a preview after the scene changed")
	}
}
