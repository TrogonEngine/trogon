package entity

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Target holds one named object's channels and cues. All targets share
// the clip's time base. Only the scene knows which entities play them.
type Target struct {
	Name   string  `json:"name"`
	Tracks []Track `json:"tracks"`
	Cues   []Cue   `json:"cues,omitempty"`
}

// ForTarget returns a view of a single target, with "" for the main tracks.
func (c Clip) ForTarget(name string) (Clip, error) {
	if name == "" {
		c.Targets = nil
		return c, nil
	}
	for _, t := range c.Targets {
		if t.Name == name {
			return c.part(t), nil
		}
	}
	return Clip{}, fmt.Errorf("unknown animation target %q", name)
}

func (c Clip) part(t Target) Clip {
	return Clip{FPS: c.FPS, Frames: c.Frames, Tracks: t.Tracks, Cues: t.Cues}
}

func (c Clip) validateTargets() error {
	if len(c.Targets) == 0 {
		return nil
	}
	if len(c.Targets) > 63 {
		return errors.New("an animation supports up to 63 named targets")
	}
	seen := make(map[string]bool, len(c.Targets))
	tracks, cues, keys := len(c.Tracks), len(c.Cues), 0
	for _, t := range c.Tracks {
		keys += len(t.Keys)
	}
	for _, t := range c.Targets {
		if t.Name == "" || t.Name == "Main" || strings.TrimSpace(t.Name) != t.Name || strings.ContainsAny(t.Name, "\x00\r\n\t") || len(t.Name) > 64 || seen[t.Name] {
			return fmt.Errorf("invalid or duplicate animation target %q", t.Name)
		}
		seen[t.Name] = true
		tracks += len(t.Tracks)
		cues += len(t.Cues)
		for _, tr := range t.Tracks {
			keys += len(tr.Keys)
		}
		if tracks > 256 || cues > 256 || keys > 65536 {
			return errors.New("animation targets exceed clip limits")
		}
		if err := c.part(t).Validate(); err != nil {
			return fmt.Errorf("target %q: %w", t.Name, err)
		}
	}
	return nil
}

func (c Clip) cloneTargets() []Target {
	targets := slices.Clone(c.Targets)
	for i, t := range targets {
		p := c.part(t).Clone()
		targets[i].Tracks, targets[i].Cues = p.Tracks, p.Cues
	}
	return targets
}

func (a *Animation) bindTargets(c Clip, types *world.Types) error {
	if len(c.Targets) == 0 {
		return nil
	}
	a.targets = make(map[string]*Animation, len(c.Targets))
	for _, t := range c.Targets {
		anim, err := c.part(t).Bind(types)
		if err != nil {
			return fmt.Errorf("target %q: %w", t.Name, err)
		}
		a.targets[t.Name] = anim
	}
	return nil
}

// ForTarget selects an immutable player for one part of a bound clip.
func (a *Animation) ForTarget(name string) (*Animation, error) {
	if name == "" {
		return a, nil
	}
	if target := a.targets[name]; target != nil {
		return target, nil
	}
	return nil, fmt.Errorf("unknown animation target %q", name)
}
