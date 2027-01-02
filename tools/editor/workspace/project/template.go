package project

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Template is a start for a new project.
type Template struct {
	ID, Name, About string
	Flat            bool // it is made in the 2D view
	program         bool // it has a Go program
	screen          string
}

// Templates are the starts that Studio offers, the simplest first.
var Templates = []Template{
	{ID: "empty", Name: "Empty", About: "A floor, a cube and the sun"},
	{ID: "first-person", Name: "3D first person", About: "A player who walks, looks and jumps", program: true},
	{ID: "lift", Name: "Scripted lift", About: "A moving platform with an editable .tmod script", program: true},
	{ID: "platformer", Name: "2D platformer", About: "Tiles, a player and a goal", Flat: true},
	{ID: "menu", Name: "Menu only", About: "A screen with a title and buttons", program: true, screen: "screens/menu.screen"},
}

//go:embed template
var templates embed.FS

// FindTemplate returns the template with the ID id.
func FindTemplate(id string) (Template, bool) {
	i := slices.IndexFunc(Templates, func(t Template) bool { return t.ID == id })
	if i < 0 {
		return Template{}, false
	}
	return Templates[i], true
}

// CreateFrom makes a project in dir, which must be new or empty, from the
// template id. It writes the template's Go program but neither builds nor runs
// it, and does not choose it for Play.
func CreateFrom(dir, name, id string) error {
	t, ok := FindTemplate(id)
	if !ok {
		return fmt.Errorf("there is no template %q", id)
	}
	if err := Create(dir, name); err != nil || t.ID == "empty" {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	files, err := fs.Sub(templates, "template/"+t.ID)
	if err != nil {
		return err
	}
	if err := copyTemplate(root, files); err != nil {
		return err
	}
	if t.program {
		if err := WriteModule(dir); err != nil {
			return err
		}
		data, err := (ComponentSet{}).pluginList(root)
		if err != nil {
			return err
		}
		if err := createFile(root, componentList, data); err != nil {
			return err
		}
	}
	if t.screen == "" {
		return nil
	}
	f, err := ReadSettings(dir)
	if err != nil {
		return err
	}
	s := f.Values
	s.Startup.Screen = &t.screen
	return f.Save(s)
}

var idMark = regexp.MustCompile(`@\d+@`)

// copyTemplate writes the files of a template. The marks @1@, @2@ in its
// scenes become new IDs, so that two projects never share one. Only the first
// scene of Create is replaced.
func copyTemplate(root *os.Root, files fs.FS) error {
	return fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		name = strings.TrimSuffix(name, ".txt") // Go files, which must not be built here
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return err
		}
		if path.Ext(name) == ".scene" {
			ids := map[string]string{}
			data = idMark.ReplaceAllFunc(data, func(mark []byte) []byte {
				if ids[string(mark)] == "" {
					ids[string(mark)] = uuid.NewV7().String()
				}
				return []byte(ids[string(mark)])
			})
			if name == FirstScene { // its .meta stays
				return root.WriteFile(name, data, 0o644)
			}
			meta := bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: assets.GUID(uuid.New()), Importer: "world.scene"}
			side, err := meta.Marshal()
			if err != nil {
				return err
			}
			if err := createFile(root, name+bake.MetaExt, side); err != nil {
				return err
			}
		}
		return createFile(root, name, data)
	})
}
