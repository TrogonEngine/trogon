package studio

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
)

func TestSessionWriter(t *testing.T) {
	root := t.TempDir()
	session := func(id uuid.UUID) project.Session {
		return project.Session{SchemaVersion: 1, Open: []string{"a.scene"}, Active: "a.scene", Rooms: map[string]project.Room{"a.scene": {Selected: id}}}
	}
	first, second := uuid.NewV4(), uuid.NewV4()
	var w sessionWriter
	if err := w.request(root, "a.scene", session(first)); err != nil {
		t.Fatal(err)
	}
	// An equal session is not written again.
	path := project.SessionPath(root, "a.scene")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := w.request(root, "a.scene", session(first)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("rewrote an unchanged session", err)
	}

	// A failed write is retried with the same session.
	blocked := filepath.Join(root, "blocked")
	if err := os.WriteFile(blocked, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := w.request(blocked, "a.scene", session(first)); err == nil {
		t.Fatal("wrote under a file")
	}
	if err := w.request(root, "a.scene", session(first)); err != nil {
		t.Fatal(err)
	}
	if got, err := project.ReadSession(root, "a.scene"); err != nil || got.Rooms["a.scene"].Selected != first {
		t.Fatal("no retry", got, err)
	}

	// In the background the latest session wins and the group's end
	// writes what is still waiting.
	g := core.NewTaskGroup(context.Background(), "writers", nil)
	if err := w.start(g); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{second, first, second} {
		if err := w.request(root, "a.scene", session(id)); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.Shutdown(time.Second); err != nil {
		t.Fatal(err)
	}
	if got, err := project.ReadSession(root, "a.scene"); err != nil || got.Rooms["a.scene"].Selected != second {
		t.Fatal("lost the latest session", got, err)
	}
}
