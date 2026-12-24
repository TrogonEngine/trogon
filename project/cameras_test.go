package project

import (
	"errors"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestCameras(t *testing.T) {
	root := t.TempDir()
	if _, err := ReadCameras(root, "a.scene"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a scene never opened", err)
	}
	cam := Camera{Focus: [3]float32{1, 2, 3}, Distance: 4, Yaw: .5, Pitch: -.25, Ortho: true}
	want := Cameras{SchemaVersion: 1, Scene: &cam, Saved: []SavedCamera{{Name: "Door", Map: true, Camera: cam}}}
	if err := WriteCameras(root, "maps/../a.scene", want); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadCameras(root, "a.scene"); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	if _, err := ReadCameras(root, "b.scene"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("scenes share a file", err)
	}

	for name, bad := range map[string]Cameras{
		"version":  {},
		"distance": {SchemaVersion: 1, Scene: &Camera{}},
		"number":   {SchemaVersion: 1, Map: &Camera{Distance: 1, Yaw: float32(math.NaN())}},
		"far away": {SchemaVersion: 1, Map: &Camera{Distance: 1e9}},
		"no name":  {SchemaVersion: 1, Saved: []SavedCamera{{Camera: cam}}},
		"saved":    {SchemaVersion: 1, Saved: []SavedCamera{{Name: "x"}}},
	} {
		if err := WriteCameras(root, "a.scene", bad); err == nil {
			t.Error("wrote", name)
		}
	}
	if got, err := ReadCameras(root, "a.scene"); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("a refused write changed the file", got, err)
	}
	for _, text := range []string{"", "{", `{"schema_version":1,"scene":{}}`} {
		if err := os.WriteFile(CamerasPath(root, "a.scene"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadCameras(root, "a.scene"); err == nil || !reflect.DeepEqual(got, Cameras{}) {
			t.Error("read", strings.TrimSpace(text), got)
		}
	}
}
