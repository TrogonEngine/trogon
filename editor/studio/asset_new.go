package studio

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/trogonengine/trogon/assets/bake"
	"github.com/trogonengine/trogon/editor/browser"
	"github.com/trogonengine/trogon/editor/project"
)

// newMenu offers what the panel can make in the open folder.
func (e *studio) newMenu(at image.Point) {
	e.assetMenu("New in "+folderName(e.assetPanel.dir), at, []popupItem{
		{action{icon: "assets", label: "Folder"}, func() { e.askNewAsset("folder", "") }},
		{action{icon: assetKinds[materialKind].icon, label: "Material"}, func() { e.askNewAsset("material", ".material") }},
		{action{icon: assetKinds[sceneKind].icon, label: "Scene"}, func() { e.askNewAsset("scene", ".scene") }},
		{action{icon: assetKinds[screenKind].icon, label: "Screen"}, func() { e.askNewScreen(e.assetPanel.dir) }},
	})
}

// assetName turns what a person types into a path. A bare name goes into dir.
func assetName(text, dir, ext string) (string, error) {
	text = strings.TrimSpace(text)
	if n := len(text) - len(ext); n >= 0 && strings.EqualFold(text[n:], ext) {
		text = text[:n]
	}
	name, err := project.SceneName(text, dir)
	return strings.TrimSuffix(name, ".scene") + ext, err
}

func (e *studio) askNewAsset(what, ext string) {
	ui := e.assetPanel
	if ui == nil || ui.done != nil {
		return
	}
	dir := ui.dir
	note := map[string]string{
		"folder":   "Goes into " + folderName(dir),
		"material": "Goes into " + folderName(dir) + ". It starts as a plain light grey",
		"scene":    "Goes into " + folderName(dir) + ". It starts with a floor and the sun",
	}[what]
	e.showSheet(&sheet{name: "asset", title: "New " + what, note: note, ask: "Name of the " + what, done: "Create",
		foot: []popupItem{{action{label: "Cancel", key: "Esc"}, e.closeSheet}},
		enter: func(text string) error {
			name, err := assetName(text, dir, ext)
			if err != nil {
				return err
			}
			// Nothing here replaces a file: this only says so sooner.
			if taken, err := e.nameTaken(name); err != nil {
				return err
			} else if taken != "" {
				return fmt.Errorf("%s exists already", taken)
			}
			switch what {
			case "folder":
				err = os.MkdirAll(e.assetFile(name), 0o755)
			case "scene":
				err = project.CreateScene(e.root, name)
			}
			if err != nil {
				return err
			}
			e.closeSheet()
			switch what {
			case "folder":
				ui.folders = append(ui.folders, name) // until the scan finds it
				ui.open(name)
				e.assetOp("Creating "+name+"…", func(_ context.Context, _ *os.Root, res *assetResult, _ func(assetStep)) error {
					res.note = "Created " + folderName(name) + " and opened it"
					return nil
				})
			case "scene":
				e.assetOp("Creating "+name+"…", func(_ context.Context, _ *os.Root, res *assetResult, _ func(assetStep)) error {
					res.selected, res.note = name, "Created "+name+". Open shows it in the 3D view"
					return nil
				})
			case "material":
				e.createMaterial(name)
			}
			return nil
		}})
}

// nameTaken returns the file or folder that has the name already, compared
// without case, since some systems do not tell the two apart.
func (e *studio) nameTaken(name string) (string, error) {
	at := "."
	for part := range strings.SplitSeq(name, "/") {
		entries, err := os.ReadDir(e.assetFile(at))
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		found := ""
		for _, d := range entries {
			if strings.EqualFold(d.Name(), part) {
				found = d.Name()
			}
		}
		if found == "" {
			return "", nil
		}
		at = path.Join(at, found)
	}
	return at, nil
}

func (e *studio) createMaterial(name string) {
	grey, metal, rough := [4]float32{.6, .6, .6, 1}, float32(0), float32(.6)
	data, err := json.Marshal(bake.MaterialFile{SchemaVersion: bake.MaterialSchemaVersion, BaseColor: &grey, Metallic: &metal, Roughness: &rough}, jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		e.assetPanel.say(sentence(err), true)
		return
	}
	e.assetOp("Creating "+name+"…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return err
		}
		it, err := browser.Import(ctx, root, name, append(data, '\n'))
		if err != nil {
			return err
		}
		res.selected, res.note = it.Path, "Created "+it.Path+". Edit changes how it looks"
		return nil
	})
}
