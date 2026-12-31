package project

import (
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/animation/entity"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// The staging tree omits Go source. Validate all timeline data and target
// components here. Game-only field schemas bind when loading the scene.
func checkAnimationLink(root string, types *world.Types, cache map[string]entity.Clip, name string, components []world.SceneComponent) error {
	clip, ok := cache[name]
	if !ok {
		_, c, err := OpenAnimation(root, name)
		if err != nil {
			return err
		}
		if err = c.Validate(); err != nil {
			return err
		}
		known := entity.Clip{FPS: c.FPS, Frames: c.Frames}
		for _, track := range c.Tracks {
			switch track.Component {
			case "gameplay.animation", "gameplay.script", "world.parent":
				return fmt.Errorf("automatic playback cannot change %s", track.Component)
			}
			if _, ok := types.ByName(track.Component); ok {
				known.Tracks = append(known.Tracks, track)
			}
		}
		if len(known.Tracks) > 0 {
			if _, err := known.Bind(types); err != nil {
				return err
			}
		}
		clip, cache[name] = c, c
	}
	for _, track := range clip.Tracks {
		if !slices.ContainsFunc(components, func(c world.SceneComponent) bool { return c.Name == track.Component }) {
			return fmt.Errorf("missing %s", track.Component)
		}
	}
	return nil
}
