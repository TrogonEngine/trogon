package terrain

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain/internal/land"
	"github.com/trogonengine/trogon/foundation/core"
)

// ControlPoint uses whole metres on the ground. HeightCM is a delta for
// sculpt, an absolute grade for roads and a bed elevation for rivers.
type ControlPoint struct {
	X        int32 `json:"x"`
	Z        int32 `json:"z"`
	HeightCM int32 `json:"height_cm"`
}

// Layer is a reversible scene stroke applied after the game's base landscape.
type Layer struct {
	Mode     string         `json:"mode"`
	Radius   int32          `json:"radius"`
	Points   []ControlPoint `json:"points,omitempty"`
	Disabled bool           `json:"disabled,omitempty"`
	Biome    string         `json:"biome,omitempty"`
	Asset    string         `json:"asset,omitempty"`
	Spacing  int32          `json:"spacing,omitempty"`
	Mask     string         `json:"mask,omitempty"` // biome at this step of the stack
	Exclude  bool           `json:"exclude,omitempty"`
	Density  int32          `json:"density,omitempty"` // planting percentage, zero means all
}

// LandscapeFieldID identifies the layer array in the Terrain schema.
const LandscapeFieldID core.FieldID = 12

const (
	MaxLayers        = 128
	maxLandscapeRows = 2048
)

func (l Layer) header() (string, error) {
	l.Points = nil
	data, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	if len(data) > core.MaxTextLen {
		return "", errors.New("encoded terrain header too long, shorten the prop name")
	}
	return string(data), nil
}

func namedBiome(name string) (worlds.Biome, error) {
	for b := worlds.Water; b <= worlds.Path; b++ {
		if b.String() == name {
			return b, nil
		}
	}
	return 0, errors.New("choose water, grass, forest, rock or path")
}

func (l Layer) stroke() (worlds.Stroke, error) {
	s := worlds.Stroke{Radius: l.Radius, Disabled: l.Disabled}
	if l.Radius < 1 || l.Radius > 128 || len(l.Points) == 0 {
		return s, errors.New("choose a radius of 1 to 128 m and at least one point")
	}
	if l.Mask != "" {
		b, err := namedBiome(l.Mask)
		if err != nil {
			return s, fmt.Errorf("biome mask: %w", err)
		}
		s.Mask = b.Mask()
		if l.Exclude {
			s.Mask = worlds.AllBiomes &^ s.Mask
		}
	} else if l.Exclude {
		return s, errors.New("choose a biome mask before excluding a biome")
	}
	if l.Mode != "plant" && (l.Spacing != 0 || l.Asset != "" || l.Density != 0) {
		return s, errors.New("only planting uses asset, spacing and density")
	}
	if l.Mode != "paint" && l.Biome != "" {
		return s, errors.New("only painting uses biome")
	}
	switch l.Mode {
	case "sculpt":
		s.Mode = worlds.Sculpt
	case "road":
		s.Mode = worlds.RoadSpline
	case "river":
		s.Mode = worlds.RiverSpline
	case "paint":
		s.Mode = worlds.PaintBiome
		b, err := namedBiome(l.Biome)
		if err != nil {
			return s, err
		}
		s.Biome = b
	case "plant":
		if l.Density < 0 || l.Density > 100 {
			return s, errors.New("choose planting density from 1 to 100 percent or leave it unset")
		}
		s.Density = l.Density
		if l.Spacing < 1 || l.Spacing > 256 || len(l.Asset) > 64 || !utf8.ValidString(l.Asset) || strings.TrimSpace(l.Asset) != l.Asset || strings.ContainsAny(l.Asset, "\r\n\t\x00") {
			return s, errors.New("use 1 to 256 m spacing and a prop name up to 64 bytes")
		}
		// Only asset names have variable escaping costs in the scene header.
		if _, err := l.header(); err != nil {
			return s, err
		}
		s.Mode, s.Asset, s.Spacing = worlds.Plant, l.Asset, l.Spacing
	default:
		return s, errors.New("choose sculpt, road, river, paint or plant")
	}
	for _, p := range l.Points {
		limit := land.Limit - l.Radius
		if p.X <= -limit || p.X >= limit || p.Z <= -limit || p.Z >= limit || p.HeightCM < -1000000 || p.HeightCM > 1000000 {
			return s, errors.New("point outside terrain limits")
		}
		if l.Mode == "river" && p.HeightCM >= 0 {
			return s, errors.New("river beds need a negative height in centimetres")
		}
		if (l.Mode == "plant" || l.Mode == "paint") && p.HeightCM != 0 {
			return s, errors.New("use zero height when painting or planting")
		}
		s.Points = append(s.Points, procedural.Point{X: p.X, Z: p.Z, Y: p.HeightCM})
	}
	return s, nil
}

// CompileLandscape validates before interning text or allocating brush maps.
func CompileLandscape(layers []Layer) ([]worlds.Stroke, error) {
	if len(layers) > MaxLayers {
		return nil, fmt.Errorf("at most %d terrain layers", MaxLayers)
	}
	rows, budget := len(layers), land.BrushBudget
	var strokes []worlds.Stroke
	for i, l := range layers {
		rows += len(l.Points)
		if rows > maxLandscapeRows {
			return nil, errors.New("terrain layer and control point count exceeds 2048")
		}
		s, err := l.stroke()
		if err != nil {
			return nil, fmt.Errorf("layer %d: %w", i+1, err)
		}
		if !s.Disabled {
			budget -= land.StrokeCost(s)
			if budget < 0 {
				return nil, errors.New("terrain brush exceeds work budget")
			}
		}
		strokes = append(strokes, s)
	}
	return strokes, nil
}

// EncodeLandscape stores a short JSON header followed by one X Z height_cm
// row per point. Long splines do not have to fit in a single text field.
func EncodeLandscape(layers []Layer) (core.Array, error) {
	if _, err := CompileLandscape(layers); err != nil {
		return core.Array{}, err
	}
	var lines []string
	for _, l := range layers {
		header, err := l.header()
		if err != nil {
			return core.Array{}, err
		}
		lines = append(lines, header)
		for _, p := range l.Points {
			lines = append(lines, fmt.Sprintf("%d %d %d", p.X, p.Z, p.HeightCM))
		}
	}
	return core.NewTextArray(lines)
}

func DecodeLandscape(a core.Array) ([]Layer, error) {
	layers, err := parseLandscape(a)
	if err != nil {
		return nil, err
	}
	if _, err := CompileLandscape(layers); err != nil {
		return nil, err
	}
	return layers, nil
}

func parseLandscape(a core.Array) ([]Layer, error) {
	if a == (core.Array{}) {
		return nil, nil
	}
	if a.Element() != core.KindText || a.Len() > maxLandscapeRows {
		return nil, errors.New("invalid terrain layer array")
	}
	var layers []Layer
	for i := 0; i < a.Len(); i++ {
		line := strings.TrimSpace(a.At(i).Text().String())
		if strings.HasPrefix(line, "{") {
			var l Layer
			d := json.NewDecoder(strings.NewReader(line))
			d.DisallowUnknownFields()
			if !json.Valid([]byte(line)) || d.Decode(&l) != nil || l.Points != nil {
				return nil, fmt.Errorf("invalid layer header on row %d", i+1)
			}
			layers = append(layers, l)
			continue
		}
		fields := strings.Fields(line)
		if len(layers) == 0 || len(fields) != 3 {
			return nil, fmt.Errorf("expected layer header or X Z height on row %d", i+1)
		}
		var p ControlPoint
		for j, v := range []*int32{&p.X, &p.Z, &p.HeightCM} {
			n, err := strconv.ParseInt(fields[j], 10, 32)
			if err != nil {
				return nil, fmt.Errorf("invalid coordinate on row %d", i+1)
			}
			*v = int32(n)
		}
		l := &layers[len(layers)-1]
		l.Points = append(l.Points, p)
	}
	return layers, nil
}
