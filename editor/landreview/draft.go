// Package landreview shares a frozen terrain layer stack and a small sample
// of the visible world. Reviewers can propose additions to that stack.
package landreview

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/editor/internal/draftreview"
	"github.com/trogonengine/trogon/worlds/terrain"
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
	Name      string
	Additions []terrain.Layer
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
	Op       string `json:"op"`
	Revision string `json:"revision"`
	Name     string `json:"name"`
	Layers   []struct {
		Mode    string  `json:"mode"`
		Radius  int32   `json:"radius"`
		Biome   string  `json:"biome"`
		Asset   *string `json:"asset"`
		Spacing int32   `json:"spacing"`
		Points  []struct {
			X        *int32 `json:"x"`
			Z        *int32 `json:"z"`
			HeightCM *int32 `json:"height_cm"`
		} `json:"points"`
	} `json:"layers"`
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
	if len(r.Layers) == 0 || len(r.Layers) > 16 || strings.TrimSpace(r.Name) == "" || len(r.Name) > 64 || strings.ContainsAny(r.Name, "\r\n\t\x00") {
		return false, Proposal{}, errors.New("supply a proposal name up to 64 bytes and 1 to 16 new layers")
	}
	p := Proposal{Name: strings.TrimSpace(r.Name)}
	for _, l := range r.Layers {
		layer := terrain.Layer{Mode: l.Mode, Radius: l.Radius, Spacing: l.Spacing, Biome: l.Biome}
		if (l.Mode == "plant") != (l.Asset != nil) {
			return false, Proposal{}, errors.New("supply asset only for plant, using an empty string to clear sites")
		}
		if l.Asset != nil {
			layer.Asset = *l.Asset
		}
		for _, point := range l.Points {
			if point.X == nil || point.Z == nil || point.HeightCM == nil {
				return false, Proposal{}, errors.New("each point needs x, z and height_cm")
			}
			layer.Points = append(layer.Points, terrain.ControlPoint{X: *point.X, Z: *point.Z, HeightCM: *point.HeightCM})
		}
		p.Additions = append(p.Additions, layer)
	}
	if _, err := terrain.CompileLandscape(slices.Concat(d.Layers, p.Additions)); err != nil {
		return false, Proposal{}, err
	}
	return false, p, nil
}

func Call(dir string, args map[string]json.RawMessage) (json.RawMessage, error) {
	return draftreview.Call("terrain", dir, args)
}
