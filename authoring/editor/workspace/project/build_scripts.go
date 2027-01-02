package project

import (
	"context"
	"fmt"
	"path"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

// Use the same scene reader as the player. It resolves nested prefabs,
// per-instance overrides and removals. No user Go code or script handlers
// run during this check. A file shared by many scenes compiles once.
func checkGameScripts(ctx context.Context, root string, files []string) error {
	types := world.NewTypes()
	for _, ct := range append(world.EngineTypes(), world.Define[gameplay.Script](gameplay.Script{}),
		world.Define[gameplay.Animation](gameplay.Animation{}), gameplay.GraphType(),
		world.Define[terrain.Terrain](terrain.DefaultTerrain()), world.Define[terrain.Focus](terrain.DefaultFocus()),
		world.Define[gameplay.MaterialResponse](gameplay.DefaultMaterialResponse())) {
		if err := types.Add(ct); err != nil {
			return err
		}
	}
	inBuild := make(map[string]bool, len(files))
	for _, file := range files {
		inBuild[file] = true
	}
	checked := map[string]bool{}
	clips := map[string]entity.Clip{}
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
			var file, label, clip, target string
			var scripted, transform, animated bool
			for _, c := range entity.Components {
				switch c.Name {
				case "world.transform":
					transform = true
				case "world.name":
					label = sceneText(c)
				case "gameplay.script":
					scripted, file = true, sceneText(c)
				case "worlds.terrain":
					for _, f := range c.Fields {
						if f.ID == terrain.LandscapeFieldID {
							if _, err := terrain.DecodeLandscape(f.Value.Array()); err != nil {
								return fmt.Errorf("%s: %s: terrain layers: %w", name, entity.ID, err)
							}
						}
					}
				case "gameplay.animation":
					animated, clip = true, sceneText(c)
					for _, f := range c.Fields {
						if f.ID == 5 {
							target = f.Value.Text().String()
						}
					}
				}
			}
			if label == "" {
				label = entity.ID.String()
			}
			if animated {
				if err := checkAnimationLink(root, types, clips, clip, target, entity.Components); err != nil {
					return fmt.Errorf("%s: %s: animation %q: %w", name, label, clip, err)
				}
			}
			if !scripted {
				continue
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

// The scene name, script file and animation name all use field 1.
func sceneText(c world.SceneComponent) string {
	for _, field := range c.Fields {
		if field.ID == 1 {
			return field.Value.Text().String()
		}
	}
	return ""
}
