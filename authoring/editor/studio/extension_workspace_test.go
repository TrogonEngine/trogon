package studio

import (
	"errors"
	"image"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/extension"
)

func TestExtensionWorkspace(t *testing.T) {
	e := partStudio(t)
	selectObjects(t, e, 3)
	closed, runs := 0, 0
	value := "one"
	var pointer image.Point
	w := extension.Workspace{ID: "test.tools", Label: "Custom tool", Open: func(c extension.Context) (*extension.Panel, error) {
		if c.Document != e.scene.Document || len(c.Selection) != 1 {
			t.Fatal("wrong context")
		}
		return &extension.Panel{
			Note:   "Visit",
			Canvas: func(size image.Point) *image.RGBA { return image.NewRGBA(image.Rectangle{Max: size}) },
			Stroke: func(pt image.Point, first bool) error {
				if first {
					pointer = pt
				}
				return nil
			},
			Controls: func() []extension.Control {
				return []extension.Control{
					{Label: "Field", Value: value, Set: func(v string) error {
						if v == "" {
							return errors.New("empty")
						}
						value = v
						return nil
					}},
					{Label: "Run", Run: func() error { runs++; return nil }},
				}
			},
			Close: func() { closed++ },
		}, nil
	}}
	registry := extension.Workspaces(e.scene.Document.World().App())
	if err := registry.Register(w); err != nil || registry.Register(w) == nil {
		t.Fatal("registration", err)
	}
	e.workspaces = registry.List()
	e.chooseWorkspace()
	e.runRow(e.sheet.rows("")[0])
	e.paint(testSize)
	s := e.sheet
	if !s.full || s.canvas.Empty() {
		t.Fatal("no canvas")
	}
	s.stroke(s.canvas.Min.Add(image.Pt(5, 6)), true)
	if pointer != image.Pt(5, 6) {
		t.Fatal(pointer)
	}
	e.runRow(s.rows("")[0])
	if e.sheet.enter("") == nil || e.sheet.enter("two") != nil || e.sheet != s || s.rows("")[0].note != "two" || closed != 0 {
		t.Fatal("field edit")
	}
	e.runRow(s.rows("")[1])
	e.leaveSheet()
	if e.sheet != nil || runs != 1 || closed != 1 {
		t.Fatal("workspace lifecycle", runs, closed)
	}
}
