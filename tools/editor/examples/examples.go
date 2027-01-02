// Package examples holds the example projects that Studio offers on its start
// page. They are part of the program, so an installed Studio has them too.
package examples

import (
	"embed"
	"io/fs"
)

//go:embed distribute/tools/*.tmod
//go:embed minimal/scenes minimal/screens minimal/locale minimal/graphs minimal/trogon.project.json signals prefabs
var files embed.FS

// Example is a small project to look at and to change.
type Example struct {
	ID, Name, About string
	Scene           string // the one to open first
	Flat            bool   // it shows best in the 2D view
}

// All are the examples, the easiest first.
var All = []Example{
	{ID: "minimal", Name: "Playground", About: "2D maps, a grove and game screens", Scene: "scenes/platform.scene", Flat: true},
	{ID: "signals", Name: "Switch and lift", About: "Gameplay graphs that talk to each other", Scene: "lift.scene"},
	{ID: "prefabs", Name: "Lamps", About: "Objects made once and used many times", Scene: "lamps.scene"},
}

// Files returns the files of the example with the ID id.
func Files(id string) (fs.FS, error) { return fs.Sub(files, id) }
