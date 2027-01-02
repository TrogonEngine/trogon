package extension

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
)

type tool struct {
	core.BasePlugin
	id string
}

func (p tool) ID() string { return p.id }
func (p tool) Build(a *core.App) error {
	return Commands(a).Register(Command{ID: p.id, Label: p.id, Run: func(Context) error { return nil }})
}

func TestPluginsShareOneRegistryInBuildOrder(t *testing.T) {
	a := core.NewApp(tool{id: "b.second"}, tool{id: "a.third"}, tool{id: "c.first"})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Shutdown(); err != nil {
			t.Fatal(err)
		}
	}()
	var got []string
	for _, c := range Commands(a).List() {
		got = append(got, c.ID)
	}
	if want := a.Order(); !slices.Equal(got, want) || len(got) != 3 {
		t.Fatalf("listed %v, plugins built as %v", got, want)
	}
	if Commands(a) != Commands(a) {
		t.Fatal("the app must keep one registry")
	}
}

func TestDuplicatePluginCommandFailsStart(t *testing.T) {
	// Plugin IDs must differ, so the second plugin borrows the first one's
	// command ID.
	a := core.NewApp(tool{id: "same"}, clash{})
	if err := a.Start(); err == nil {
		t.Fatal("a duplicate command ID must fail Build")
	}
}

type clash struct{ core.BasePlugin }

func (clash) ID() string { return "clash" }
func (clash) Build(a *core.App) error {
	return Commands(a).Register(Command{ID: "same", Label: "Same", Run: func(Context) error { return nil }})
}

func TestRegister(t *testing.T) {
	r := &Registry{}
	run := func(Context) error { return nil }
	for _, id := range []string{"z", "a", "m"} {
		if err := r.Register(Command{ID: id, Label: "Label " + id, Run: run}); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []Command{{ID: "a", Label: "Again", Run: run}, {Label: "No ID", Run: run}, {ID: "no.label", Run: run}, {ID: "no.run", Label: "No run"}} {
		if err := r.Register(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	list := r.List()
	if len(list) != 3 || list[0].ID != "z" || list[1].ID != "a" || list[2].ID != "m" || list[1].Label != "Label a" {
		t.Fatal(list)
	}
	list[0].ID = "changed"
	if r.List()[0].ID != "z" {
		t.Fatal("List must return a copy")
	}
}

func TestRun(t *testing.T) {
	r := &Registry{}
	doc := &document.Document{}
	ids := []uuid.UUID{uuid.NewV4(), uuid.NewV4()}
	failed := errors.New("failed")
	var got Context
	if err := r.Register(Command{ID: "ok", Label: "OK", Run: func(c Context) error { got = c; return nil }}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(Command{ID: "fails", Label: "Fails", Run: func(Context) error { return failed }}); err != nil {
		t.Fatal(err)
	}
	if err := r.Run("ok", Context{Document: doc, Selection: ids}); err != nil {
		t.Fatal(err)
	}
	if got.Document != doc || !slices.Equal(got.Selection, ids) {
		t.Fatal("command did not receive the document and selection", got)
	}
	if err := r.Run("fails", Context{}); !errors.Is(err, failed) {
		t.Fatal("command error lost:", err)
	}
	if err := r.Run("missing", Context{}); err == nil {
		t.Fatal("ran an unregistered command")
	}
}
