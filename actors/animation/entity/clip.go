// Package entity binds reusable animation clips to named component fields.
// Clips contain no target entity. The same compiled data drives as many
// actors as needed through the game's normal command bus.
package entity

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type Clip struct {
	FPS     int      `json:"fps"`
	Frames  int      `json:"frames"`
	Tracks  []Track  `json:"tracks"`
	Cues    []Cue    `json:"cues,omitempty"`
	Targets []Target `json:"targets,omitempty"`
}

type Track struct {
	Component string `json:"component"`
	Field     string `json:"field"`
	Keys      []Key  `json:"keys"`
}

type Key struct {
	Frame int             `json:"frame"`
	Value json.RawMessage `json:"value"`
	Ease  string          `json:"ease,omitempty"` // linear (default), smooth, hold or curve
	Curve *Curve          `json:"curve,omitempty"`
}

func (k Key) Clone() Key {
	k.Value = slices.Clone(k.Value)
	if k.Curve != nil {
		v := *k.Curve
		k.Curve = &v
	}
	return k
}

func (c Clip) Clone() Clip {
	c.Targets = c.cloneTargets()
	c.Cues = slices.Clone(c.Cues)
	for i := range c.Cues {
		c.Cues[i].Args = slices.Clone(c.Cues[i].Args)
	}
	c.Tracks = slices.Clone(c.Tracks)
	for i, t := range c.Tracks {
		c.Tracks[i].Keys = slices.Clone(t.Keys)
		for j, k := range t.Keys {
			c.Tracks[i].Keys[j] = k.Clone()
		}
	}
	return c
}

func (t *Track) Set(k Key) {
	i, ok := slices.BinarySearchFunc(t.Keys, k.Frame, func(a Key, b int) int { return cmp.Compare(a.Frame, b) })
	k = k.Clone()
	if ok {
		t.Keys[i] = k
	} else {
		t.Keys = slices.Insert(t.Keys, i, k)
	}
}

const MaxBytes = 8 << 20

func Read(files fs.FS, name string) (Clip, error) {
	f, err := files.Open(name)
	if err != nil {
		return Clip{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return Clip{}, err
	}
	if len(data) > MaxBytes {
		return Clip{}, errors.New("clip exceeds 8 MiB")
	}
	var c Clip
	if err := json.Unmarshal(data, &c); err != nil {
		return Clip{}, err
	}
	return c, nil
}

type sample struct {
	frame int
	value core.Value
	ease  string
	curve *Curve
}
type channel struct {
	component core.ComponentID
	field     core.FieldID
	keys      []sample
}

// Animation is immutable. Bind it again if the component registry changes.
type Animation struct {
	targets            map[string]*Animation
	fps, frames        int
	channels           []channel
	transform          []channel
	forward, roundTrip []timedCue
}

// Validate checks the timeline without requiring project Go types.
// Bind also checks field names, types and value ranges against a registry.
func (c Clip) Validate() error {
	if c.FPS < 1 || c.FPS > 240 || c.Frames < 1 || c.Frames > 864000 || len(c.Tracks) == 0 || len(c.Tracks) > 256 {
		return errors.New("invalid animation timing or track count")
	}
	if err := c.validateTargets(); err != nil {
		return err
	}
	if err := c.validateCues(); err != nil {
		return err
	}
	count := 0
	seen := make(map[[2]string]bool, len(c.Tracks))
	for _, t := range c.Tracks {
		pair := [2]string{t.Component, t.Field}
		if t.Field == "" || t.Component == "" || seen[pair] {
			return fmt.Errorf("missing or duplicate track name %s.%s", t.Component, t.Field)
		}
		seen[pair] = true
		count += len(t.Keys)
		if len(t.Keys) == 0 || count > 65536 {
			return errors.New("empty track or more than 65536 keys")
		}
		last := -1
		for _, k := range t.Keys {
			if (k.Ease == "curve") != (k.Curve != nil) || k.Curve != nil && !k.Curve.valid() {
				return fmt.Errorf("%s.%s has an invalid easing curve at frame %d", t.Component, t.Field, k.Frame)
			}
			if k.Frame <= last || k.Frame >= c.Frames || k.Ease != "" && k.Ease != "linear" && k.Ease != "smooth" && k.Ease != "hold" && k.Ease != "curve" {
				return fmt.Errorf("%s.%s has invalid timing or easing at frame %d", t.Component, t.Field, k.Frame)
			}
			if len(k.Value) == 0 {
				return fmt.Errorf("%s.%s has no value at frame %d", t.Component, t.Field, k.Frame)
			}
			last = k.Frame
		}
	}
	return nil
}

func (c Clip) Bind(types *world.Types) (*Animation, error) {
	if types == nil {
		return nil, errors.New("missing component registry")
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	a := &Animation{fps: c.FPS, frames: c.Frames}
	a.bindCues(c.Cues)
	if err := a.bindTargets(c, types); err != nil {
		return nil, err
	}
	for _, t := range c.Tracks {
		ct, ok := types.ByName(t.Component)
		if !ok {
			return nil, fmt.Errorf("unknown component %q", t.Component)
		}
		fields := ct.Schema().Fields
		i := slices.IndexFunc(fields, func(f core.FieldSchema) bool { return f.Name == t.Field })
		if i < 0 || fields[i].Class != core.Authored {
			return nil, fmt.Errorf("%s.%s is not an authored field", t.Component, t.Field)
		}
		f := &fields[i]
		ch := channel{component: ct.ID(), field: f.ID}
		for _, k := range t.Keys {
			v, err := world.ParseJSONValue(f, []byte(k.Value))
			if err == nil {
				err = f.ValidateValue(v)
			}
			if err == nil && v.Kind() == core.KindQuat {
				err = rotationCheck(v.Quat())
			}
			if err != nil {
				return nil, fmt.Errorf("%s.%s at frame %d: %w", t.Component, t.Field, k.Frame, err)
			}
			s := sample{frame: k.Frame, value: v, ease: k.Ease}
			if k.Curve != nil {
				curve := *k.Curve
				s.curve = &curve
			}
			ch.keys = append(ch.keys, s)
		}
		a.channels = append(a.channels, ch)
		if ch.component == world.TransformComponentID {
			a.transform = append(a.transform, ch)
		}
	}
	return a, nil
}

// TransformAt samples just the spatial channels without allocating field
// commands. Unkeyed axes of the pose retain their authored values.
func (a *Animation) TransformAt(rest world.Transform, frame float64) world.Transform {
	for _, ch := range a.transform {
		_ = rest.SetField(ch.field, ch.at(frame))
	}
	return rest
}

// FrameAt samples from frame zero, stopping at the last frame unless looping.
func (a *Animation) FrameAt(elapsed time.Duration, loop bool) int {
	return a.FrameFrom(0, elapsed, Playback{Loop: loop})
}

// Commands appends one field write per track. Sampling a fractional frame
// lets a viewport draw a smooth path between low-rate keys.
func (a *Animation) Commands(dst []core.Command, id uuid.UUID, frame float64) []core.Command {
	for _, ch := range a.channels {
		dst = append(dst, core.SetField(id, ch.component, ch.field, ch.at(frame)))
	}
	return dst
}

// Submit schedules all the fields for the next simulation tick. For edit
// worlds use Document.Edit with Commands so a pose is undoable.
func (a *Animation) Submit(w *core.World, id uuid.UUID, elapsed time.Duration, loop bool) (core.BatchID, error) {
	if w.Mode() != core.WorldPlay {
		return 0, errors.New("animation submission requires a play world")
	}
	frame := a.FrameAt(elapsed, loop)
	return w.Commands().Submit(&core.Batch{Label: "Animate entity", Author: core.Author{Kind: core.AuthorEngine}, Commands: a.Commands(nil, id, float64(frame))})
}
