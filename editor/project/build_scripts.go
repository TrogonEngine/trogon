package project

import (
	"context"
	"fmt"
	"path"

	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/gameplay"
	"github.com/trogonengine/trogon/editor/document"
)

// Use the same scene reader as the player. It resolves nested prefabs,
// per-instance overrides and removals. No user Go code or script handlers
// run during this check. A file shared by many scenes compiles once.
func checkGameScripts(ctx context.Context, root string, files []string) error {
	types := world.NewTypes()
	for _, ct := range append(world.EngineTypes(), world.Define[gameplay.Script](gameplay.Script{})) {
		if err := types.Add(ct); err != nil {
			return err
		}
	}
	inBuild := make(map[string]bool, len(files))
	for _, file := range files {
		inBuild[file] = true
	}
	checked := map[string]bool{}
	for _, name := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		// A standalone project scene has an identity sidecar. Other files
		// with this suffix may be game-specific resources.
		if path.Ext(name) != ".scene" || !inBuild[name+".meta"] {
			continue
		}
		scene, err := document.ReadSaved(types, root, name)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		for _, entity := range scene.Entities {
			var file, label string
			var scripted, transform bool
			for _, c := range entity.Components {
				switch c.Name {
				case "world.transform":
					transform = true
				case "world.name":
					label = sceneText(c)
				case "gameplay.script":
					scripted, file = true, sceneText(c)
				}
			}
			if !scripted {
				continue
			}
			if label == "" {
				label = entity.ID.String()
			}
			if !transform {
				return fmt.Errorf("%s: %s needs a transform for %s", name, label, file)
			}
			if !checked[file] {
				if err := ctx.Err(); err != nil {
					return err
				}
				if _, err := ReadEntityScript(root, file); err != nil {
					return fmt.Errorf("%s: %s: %w", name, label, err)
				}
				checked[file] = true
			}
		}
	}
	return nil
}

// Both world.name.text and gameplay.script.file use field 1.
func sceneText(c world.SceneComponent) string {
	for _, field := range c.Fields {
		if field.ID == 1 {
			return field.Value.Text().String()
		}
	}
	return ""
}
