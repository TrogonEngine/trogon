package map2d

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// RouteComponent is the scene's single route. Like a layout, it lives on
// an entity without a transform so it never becomes a tile or a pick target.
const RouteComponent = "map2d.route"

// Keep replay bounded even when opening a hand-written scene.
const (
	MaxHolds = 256
	MaxTicks = 60 * 60 * 10
)

var inputs = [...]string{
	0: "wait", Left: "left", Right: "right", Jump: "jump",
	Left | Jump: "left+jump", Right | Jump: "right+jump",
	Drop: "drop", Left | Drop: "left+drop", Right | Drop: "right+drop",
}

type authoredHold struct {
	Ticks int    `json:"ticks"`
	Input string `json:"input"`
}

type script struct {
	Holds []authoredHold `json:"holds"`
}

func (r Route) validate() error {
	if len(r) < 1 || len(r) > MaxHolds {
		return fmt.Errorf("%s: expected 1 to %d holds", RouteComponent, MaxHolds)
	}
	total := 0
	for i, h := range r {
		if int(h.Input) >= len(inputs) || inputs[h.Input] == "" {
			return fmt.Errorf("%s: invalid input at hold %d", RouteComponent, i+1)
		}
		if h.Ticks < 1 {
			return fmt.Errorf("%s: hold %d must last at least one tick", RouteComponent, i+1)
		}
		if h.Ticks > MaxTicks-total {
			return fmt.Errorf("%s: hold %d exceeds the route limit of %d ticks", RouteComponent, i+1, MaxTicks)
		}
		total += h.Ticks
	}
	return nil
}

func parseRoute(raw []byte) (Route, error) {
	var s script
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("%s: %w", RouteComponent, err)
	}
	if len(bytes.TrimSpace(raw[dec.InputOffset():])) != 0 {
		return nil, fmt.Errorf("%s: invalid route object", RouteComponent)
	}
	if len(s.Holds) > MaxHolds {
		return nil, fmt.Errorf("%s: more than %d holds", RouteComponent, MaxHolds)
	}
	r := make(Route, len(s.Holds))
	for i, h := range s.Holds {
		k := slices.Index(inputs[:], h.Input)
		if k < 0 || h.Input == "" {
			return nil, fmt.Errorf("%s: invalid input %q at hold %d", RouteComponent, h.Input, i+1)
		}
		r[i] = Hold{Ticks: h.Ticks, Input: Input(k)}
	}
	return r, r.validate()
}

// ReadRoute returns an independent copy of the scene's route. Only an
// absent route uses the default. A malformed route must stop Play.
func ReadRoute(d *document.Document) (Route, error) {
	ids := d.OpaqueEntities(RouteComponent)
	switch len(ids) {
	case 0:
		return slices.Clone(DefaultRoute), DefaultRoute.validate()
	case 1:
		raw, err := d.Opaque(ids[0], RouteComponent)
		if err != nil {
			return nil, err
		}
		return parseRoute(raw)
	default:
		return nil, errors.New("multiple map2d.route components in scene")
	}
}

// SetRoute saves one edit through the document journal, including creation.
func SetRoute(d *document.Document, r Route) error {
	if err := r.validate(); err != nil {
		return err
	}
	s := script{Holds: make([]authoredHold, len(r))}
	for i, h := range r {
		s.Holds[i] = authoredHold{h.Ticks, inputs[h.Input]}
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	const label = "Edit 2D route"
	ids := d.OpaqueEntities(RouteComponent)
	switch len(ids) {
	case 0:
		_, err = d.Spawn(label, []world.SceneComponent{{Name: RouteComponent, Raw: data}})
		return err
	case 1:
		return d.SetOpaque(label, ids[0], RouteComponent, data)
	default:
		return errors.New("multiple map2d.route components in scene")
	}
}
