package project

import (
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// The staging tree omits Go source. Validate all timeline data and target
// components here. Game-only field schemas bind when loading the scene.
func checkAnimationLink(root string, types *world.Types, cache map[string]entity.Clip, name, target string, components []world.SceneComponent) error {
	clip, ok := cache[name]
	if !ok {
		_, c, err := OpenAnimation(root, name)
		if err != nil {
			return err
		}
		if err = c.Validate(); err != nil {
			return err
		}
		// Targets may animate the same field on different objects.
		// Validate the known schemas independently for each set of tracks.
		for i := -1; i < len(c.Targets); i++ {
			tracks := c.Tracks
			if i >= 0 {
				tracks = c.Targets[i].Tracks
			}
			known := entity.Clip{FPS: c.FPS, Frames: c.Frames}
			for _, track := range tracks {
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
		}
		clip, cache[name] = c, c
	}
	part, err := clip.ForTarget(target)
	if err != nil {
		return err
	}
	for _, track := range part.Tracks {
		if !slices.ContainsFunc(components, func(c world.SceneComponent) bool { return c.Name == track.Component }) {
			return fmt.Errorf("missing %s", track.Component)
		}
	}
	return nil
}
