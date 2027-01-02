package project_test

import (
	"errors"
	"os"
	"reflect"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

func TestSessionRoundTrip(t *testing.T) {
	app, root, _ := fixture(t)
	if _, err := project.ReadSession(root, "test.scene"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expected no session", err)
	}
	for _, bad := range []project.Session{
		{Open: []string{"test.scene"}, Active: "test.scene"},
		{SchemaVersion: 1, Open: []string{"test.scene"}, Active: "other.scene"},
		{SchemaVersion: 1, Open: []string{"../test.scene"}, Active: "../test.scene"},
		{SchemaVersion: 1, Open: []string{"test.scene", "test.scene"}, Active: "test.scene"},
		{SchemaVersion: 1, Open: []string{"test.scene"}, Active: "test.scene", Rooms: map[string]project.Room{"other.scene": {}}},
	} {
		if project.WriteSession(root, "test.scene", bad) == nil {
			t.Fatal("wrote an invalid session", bad)
		}
	}
	s := project.Session{SchemaVersion: 1, Open: []string{"test.scene"}, Active: "test.scene",
		Rooms: map[string]project.Room{"test.scene": {Selected: uuid.MustParse(entity)}}}
	must(t, project.WriteSession(root, "test.scene", s))
	got, err := project.ReadSession(root, "./test.scene")
	if err != nil || !reflect.DeepEqual(got, s) {
		t.Fatal(got, err)
	}
	// A scene that fails to open closes the ones opened before it.
	s.Open = append(s.Open, "missing.scene")
	if _, err := project.OpenSession(app, root, s, document.Recovery{}); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	s.Open = s.Open[:1]
	scenes, err := project.OpenSession(app, root, s, document.Recovery{})
	must(t, err)
	must(t, scenes[0].Document.Close())
}
