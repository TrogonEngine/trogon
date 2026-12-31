package studio

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/editor/placement"
)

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
