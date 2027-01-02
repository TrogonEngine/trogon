// Package landreview shares a frozen terrain layer stack and a small sample
// of the visible world. Reviewers can propose edits without changing the draft.
package landreview

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/internal/draftreview"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
)

type Sample struct {
	terrain.ControlPoint
	Biome string `json:"biome"`
}

type Draft struct {
	Revision string          `json:"revision"`
	Layers   []terrain.Layer `json:"layers"`
	Samples  []Sample        `json:"samples"`
}

type Proposal struct {
	Name    string
	Layers  []terrain.Layer
	Changes []Change
}

// Change records one step for review. Index and To are one-based positions
// in the stack as it stands at that step. Add has no Before, delete no After.
type Change struct {
	Action        string
	Index, To     int
	Before, After terrain.Layer
}

// Snapshot runs on Studio's main thread. No live world or editor handles
// pass to the socket worker.
func Snapshot(layers []terrain.Layer, m *terrain.Map, x, z float32) (Draft, error) {
	if err := m.Err(); err != nil {
		return Draft{}, err
	}
	d := Draft{Revision: uuid.NewV7().String(), Layers: append([]terrain.Layer{}, layers...)}
	for i := range d.Layers {
		d.Layers[i].Points = slices.Clone(d.Layers[i].Points)
	}
	cx, cz := int32(math.Round(float64(x))), int32(math.Round(float64(z)))
	for dz := int32(-32); dz <= 32; dz += 8 {
		for dx := int32(-32); dx <= 32; dx += 8 {
			p := terrain.ControlPoint{X: cx + dx, Z: cz + dz}
			y, ok := m.Height(float32(p.X), float32(p.Z))
			b, known := m.Biome(float32(p.X), float32(p.Z))
			if ok && known {
				p.HeightCM = int32(math.Round(float64(y) * 100))
				d.Samples = append(d.Samples, Sample{p, b.String()})
			}
		}
	}
	return d, nil
}

type request struct {
	Op       string       `json:"op"`
	Revision string       `json:"revision"`
	Name     string       `json:"name"`
	Edits    []edit       `json:"edits"`
	Layers   []layerInput `json:"layers"`
}

type edit struct {
	Action string      `json:"action"`
	Index  int         `json:"index"`
	To     *int        `json:"to"`
	Layer  *layerInput `json:"layer"`
}

type layerInput struct {
	Mode    string  `json:"mode"`
	Radius  int32   `json:"radius"`
	Biome   string  `json:"biome"`
	Asset   *string `json:"asset"`
	Spacing int32   `json:"spacing"`
	Mask    string  `json:"mask"`
	Exclude bool    `json:"exclude"`
	Density *int32  `json:"density"`
	Points  []struct {
		X        *int32 `json:"x"`
		Z        *int32 `json:"z"`
		HeightCM *int32 `json:"height_cm"`
	} `json:"points"`
}

func (l layerInput) decode() (terrain.Layer, error) {
	layer := terrain.Layer{Mode: l.Mode, Radius: l.Radius, Spacing: l.Spacing, Biome: l.Biome, Mask: l.Mask, Exclude: l.Exclude}
	if l.Density != nil {
		if *l.Density < 1 || *l.Density > 100 {
			return terrain.Layer{}, errors.New("supply density from 1 to 100 percent")
		}
		layer.Density = *l.Density
	}
	if (l.Mode == "plant") != (l.Asset != nil) {
		return terrain.Layer{}, errors.New("supply asset only for plant, using an empty string to clear sites")
	}
	if l.Asset != nil {
		layer.Asset = *l.Asset
	}
	for _, point := range l.Points {
		if point.X == nil || point.Z == nil || point.HeightCM == nil {
			return terrain.Layer{}, errors.New("each point needs x, z and height_cm")
		}
		layer.Points = append(layer.Points, terrain.ControlPoint{X: *point.X, Z: *point.Z, HeightCM: *point.HeightCM})
	}
	return layer, nil
}

func (p *Proposal) apply(e edit) error {
	if e.Index < 1 || e.Index > len(p.Layers) {
		return fmt.Errorf("no layer %d in the current stack of %d", e.Index, len(p.Layers))
	}
	if (e.Action == "move") != (e.To != nil) || (e.Action == "replace") != (e.Layer != nil) {
		return errors.New("supply to only for move and layer only for replace")
	}
	i := e.Index - 1
	c := Change{Action: e.Action, Index: e.Index, Before: p.Layers[i]}
	switch e.Action {
	case "replace":
		l, err := e.Layer.decode()
		if err != nil {
			return err
		}
		l.Disabled = c.Before.Disabled
		if _, err := terrain.CompileLandscape([]terrain.Layer{l}); err != nil {
			return err
		}
		p.Layers[i] = l
	case "move":
		c.To = *e.To
		if c.To < 1 || c.To > len(p.Layers) || c.To == e.Index {
			return errors.New("move to a different position in the current stack")
		}
		p.Layers = slices.Delete(p.Layers, i, i+1)
		p.Layers = slices.Insert(p.Layers, c.To-1, c.Before)
		i = c.To - 1
	case "delete":
		p.Layers = slices.Delete(p.Layers, i, i+1)
	case "enable", "disable":
		p.Layers[i].Disabled = e.Action == "disable"
	default:
		return errors.New("choose replace, move, delete, enable or disable")
	}
	if e.Action != "delete" {
		c.After = p.Layers[i]
	}
	p.Changes = append(p.Changes, c)
	return nil
}

func (d Draft) process(data []byte) (bool, Proposal, error) {
	var r request
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if len(data) > draftreview.MaxRequest || !json.Valid(data) || dec.Decode(&r) != nil {
		return false, Proposal{}, errors.New("expected a terrain inspect or propose request")
	}
	if r.Op == "inspect" {
		return true, Proposal{}, nil
	}
	if r.Op != "propose" || r.Revision == "" || r.Revision != d.Revision {
		return false, Proposal{}, errors.New("inspect the terrain and supply its current revision")
	}
	n := len(r.Edits) + len(r.Layers)
	if n == 0 || n > 16 || strings.TrimSpace(r.Name) == "" || len(r.Name) > 64 || strings.ContainsAny(r.Name, "\r\n\t\x00") {
		return false, Proposal{}, errors.New("supply a proposal name up to 64 bytes and 1 to 16 edits or new layers in total")
	}
	p := Proposal{Name: strings.TrimSpace(r.Name), Layers: slices.Clone(d.Layers)}
	for i, e := range r.Edits {
		if err := p.apply(e); err != nil {
			return false, Proposal{}, fmt.Errorf("edit %d: %w", i+1, err)
		}
	}
	for _, input := range r.Layers {
		l, err := input.decode()
		if err != nil {
			return false, Proposal{}, err
		}
		p.Layers = append(p.Layers, l)
		p.Changes = append(p.Changes, Change{Action: "add", Index: len(p.Layers), After: l})
	}
	if _, err := terrain.CompileLandscape(p.Layers); err != nil {
		return false, Proposal{}, err
	}
	if reflect.DeepEqual(p.Layers, d.Layers) {
		return false, Proposal{}, errors.New("proposal leaves the terrain unchanged")
	}
	return false, p, nil
}

func Call(dir string, args map[string]json.RawMessage) (json.RawMessage, error) {
	return draftreview.Call("terrain", dir, args)
}
