package studio

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestLandscapeStreamingProfiles(t *testing.T) {
	e, _ := terrainStudio(t)
	e.userDir = t.TempDir()
	addObject(t, e, "Terrain")
	before := docBytes(t, e)
	original := *e.current().land
	e.editLandscape()
	choose := func(name string) { t.Helper(); e.runRow(toolRow(t, e, name)) }
	choose("Terrain streaming")
	for _, input := range []string{"3 96 24", "16 640 12", "16 96 144", "16 -1 0", "16 10", "16 NaN 8"} {
		if e.sheet.enter(input) == nil || *e.current().land != original || !bytes.Equal(docBytes(t, e), before) {
			t.Fatal("accepted or leaked", input, *e.current().land)
		}
	}
	logicCheck(t, e.sheet.enter("16 96 24.5"))
	check := func() {
		t.Helper()
		l := e.current().land
		if l.PatchSize != 16 || l.ViewDistance != 96 || l.PhysicsDistance != 24.5 || l.Seed != original.Seed || l.Layer != original.Layer || l.Roads != original.Roads || l.Landmarks != original.Landmarks {
			t.Fatal("wrong profile", *l)
		}
	}
	check()
	choose("Terrain profiles")
	choose("Save current profile")
	logicCheck(t, e.sheet.enter("Small map"))
	check()
	e.leaveSheet()
	if *e.current().land != original || !bytes.Equal(docBytes(t, e), before) {
		t.Fatal("cancel changed terrain")
	}
	dir := filepath.Join(e.presetFolder(), "terrain-profiles")
	logicCheck(t, e.writePreset(dir, "Missing physics", []byte(`{"patch_size":16,"view_distance":64}`)))
	e.editLandscape()
	choose("Draw road")
	choose("Control points")
	logicCheck(t, e.sheet.enter("0 0 300"))
	choose("Back to layers")
	painted := *e.current().land
	choose("Terrain profiles")
	if r := toolRow(t, e, "Missing physics"); r.do != nil {
		t.Fatal("incomplete profile could disable collision")
	}
	choose("Small map")
	check()
	if e.current().land.Landscape != painted.Landscape || !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("profile changed layers or scene")
	}
	choose("Undo terrain edit")
	if *e.current().land != painted {
		t.Fatal("undo lost brush")
	}
	choose("Redo terrain edit")
	check()
	e.sheet.foot[0].do()
	check()
	if e.sheet != nil || e.current().land.Landscape != painted.Landscape || bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("apply lost layers")
	}
	e.execute(platform.KeyZ, true)
	if !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("scene undo did not restore everything")
	}
}

func TestTerrainProfileRequiresExplicitDistances(t *testing.T) {
	for _, data := range []string{
		`{"patch_size":16,"view_distance":null,"physics_distance":24}`,
		`{"patch_size":16,"view_distance":96,"physics_distance":null}`,
		`{"patch_size":16,"view_distance":96,"physics_distance":24,"seed":1}`,
	} {
		if _, err := readTerrainProfile([]byte(data)); err == nil {
			t.Fatal("accepted", data)
		}
	}
	if p, err := readTerrainProfile([]byte(`{"patch_size":16,"view_distance":0,"physics_distance":0}`)); err != nil || p != (terrainProfile{Patch: 16}) {
		t.Fatal(p, err)
	}
}
