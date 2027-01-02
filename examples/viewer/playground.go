package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/scene3d"
	typeset "github.com/trogonengine/trogon/presentation/text/shape"
)

const maxStudyBytes = 12 << 20

type recipe struct {
	Textures                                                       []textureSpec
	Uniforms                                                       [][]float32
	ShaderTime                                                     float32
	ShaderPaused                                                   bool
	Name                                                           string
	Meshes                                                         []shape
	Bloom, Occlusion, Reflections                                  float32
	FogDensity, FocusDistance, DefocusPixels, MotionBlur, Vignette float32
}

type shape struct {
	Maps                 map[string]int
	Quaternion           *scene3d.Vec4
	Positions            []v
	Indices              []uint32
	Colors               []string
	PointSize, LineWidth float32
	PickLayers           uint32
	Graph                *scene3d.ShaderGraph
	VertexGraph          *scene3d.VertexGraph
	DoubleSided          bool
	Unlit                bool
	Name, Kind, Color    string
	Text                 string
	Depth                float32
	Bold                 bool
	Position, Rotation   v
	Scale                *v
	Metallic             float32
	Roughness            *float32
	Surface              scene3d.Surface
}

type settings struct {
	scene3d.Effects
	shaders scene3d.ShaderInputs
}

func parseRecipe(src string) (*object, settings, error) {
	var effects settings
	var r recipe
	if len(src) > maxStudyBytes || !json.Valid([]byte(src)) {
		return nil, effects, errors.New("Enter a valid JSON scene up to 12 MiB")
	}
	decoder := json.NewDecoder(strings.NewReader(src))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&r); err != nil {
		return nil, effects, err
	}
	if len(r.Meshes) == 0 || len(r.Meshes) > 10000 {
		return nil, effects, errors.New("Include 1 to 10,000 meshes")
	}
	if len(r.Uniforms) > len(effects.shaders.Uniforms) {
		return nil, effects, errors.New("Use at most 16 shader uniforms")
	}
	for i, slot := range r.Uniforms {
		if len(slot) != 4 {
			return nil, effects, fmt.Errorf("shader uniform %d needs four components", i)
		}
		effects.shaders.Uniforms[i] = scene3d.Vec4(slot)
	}
	effects.shaders.Time, effects.shaders.Paused = r.ShaderTime, r.ShaderPaused
	textures, err := decodeStudyTextures(r.Textures)
	if err != nil {
		return nil, effects, err
	}
	root := scene3d.Group(r.Name)
	models := map[string]*scene3d.Geometry{}
	type key struct {
		hex                                uint32
		metal, rough, pointSize, lineWidth float32
		surface                            scene3d.Surface
		unlit, doubleSided                 bool
	}
	materials := map[key]*material{}
	deltas, textVertices := 0, 0
	for i, p := range r.Meshes {
		modelKey := p.Kind
		if p.Kind == "text" {
			if p.Depth == 0 {
				p.Depth = .08
			}
			if p.Depth <= 0 || p.Depth > 1000 || len(p.Text) > 1024 || utf8.RuneCountInString(p.Text) > 256 || strings.TrimSpace(p.Text) == "" {
				return nil, effects, fmt.Errorf("mesh %d needs 1 to 256 text characters and positive depth up to 1000", i)
			}
			modelKey = fmt.Sprintf("text:%t:%g:%s", p.Bold, p.Depth, p.Text)
		} else if p.Text != "" || p.Depth != 0 || p.Bold {
			return nil, effects, fmt.Errorf("mesh %d needs kind text for text, depth or bold", i)
		}
		if p.VertexGraph != nil && p.Kind == "sphere" {
			modelKey = "sphere:vertex"
		}
		g := models[modelKey]
		if mode, ok := primitiveKinds[p.Kind]; ok {
			var colors []scene3d.Color
			for _, s := range p.Colors {
				hex, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 24)
				if err != nil || len(s) != 7 || s[0] != '#' {
					return nil, effects, fmt.Errorf("mesh %d has an invalid vertex color", i)
				}
				colors = append(colors, scene3d.RGB(uint32(hex)))
			}
			var err error
			g, err = scene3d.NewPrimitive(mode, p.Positions, colors, p.Indices)
			if err != nil {
				return nil, effects, fmt.Errorf("mesh %d: %w", i, err)
			}
			if p.Color == "" {
				p.Color = "#ffffff"
			}
		} else if g == nil {
			switch p.Kind {
			case "text":
				line := typeset.Layout(p.Text, 1024, p.Bold)
				g, err = scene3d.TextLineGeometry(line, 1./1024, p.Depth)
				if err != nil {
					return nil, effects, fmt.Errorf("mesh %d: %w", i, err)
				}
				textVertices += g.VertexCount()
				if textVertices > 1_000_000 {
					return nil, effects, errors.New("Too many text vertices")
				}
			case "plane":
				g, err = scene3d.Parametric(64, 40, func(u, y float32) v { return v{u - .5, y - .5, 0} })
				if err != nil {
					return nil, effects, err
				}
			case "box":
				g = scene3d.Box(1, 1, 1)
			case "sphere":
				steps := 40
				if p.VertexGraph != nil {
					steps = 96
				}
				g = scene3d.Sphere(.5, steps)
			case "torus":
				g = scene3d.Torus(.5, .16, 64, 20)
			case "cylinder":
				g = scene3d.Cylinder(.5, 1, 48)
			case "cone":
				g = scene3d.Cone(.5, 1, 48)
			default:
				return nil, effects, fmt.Errorf("mesh %d has unknown kind %q", i, p.Kind)
			}
			models[modelKey] = g
		}
		if p.VertexGraph != nil {
			if len(p.VertexGraph.Targets) > (2_000_000-deltas)/max(1, g.VertexCount()) {
				return nil, effects, errors.New("Too many vertex graph deltas")
			}
			deltas += g.VertexCount() * len(p.VertexGraph.Targets)
			g, err = g.WithVertexGraph(*p.VertexGraph)
			if err != nil {
				return nil, effects, fmt.Errorf("mesh %d: %w", i, err)
			}
		}
		if p.Color == "" {
			p.Color = "#ef582d"
		}
		hex, err := strconv.ParseUint(strings.TrimPrefix(p.Color, "#"), 16, 24)
		if err != nil || len(p.Color) != 7 || p.Color[0] != '#' {
			return nil, effects, fmt.Errorf("mesh %d needs a #rrggbb color", i)
		}
		rough := float32(.43)
		if p.Roughness != nil {
			rough = *p.Roughness
		}
		k := key{uint32(hex), p.Metallic, rough, p.PointSize, p.LineWidth, p.Surface, p.Unlit, p.DoubleSided}
		m := materials[k]
		if p.Graph != nil || len(p.Maps) > 0 {
			m = nil
		}
		if m == nil {
			m = finish(k.hex, k.metal, k.rough)
			m.Surface = p.Surface
			m.PointSize, m.LineWidth = p.PointSize, p.LineWidth
			m.Graph, m.Unlit, m.DoubleSided = p.Graph, p.Unlit, p.DoubleSided
			if m.Graph != nil {
				m.Textures = textures
			}
			for name, index := range p.Maps {
				slot := slices.Index(mapRoles[:], name)
				if slot < 0 || index < 0 || index >= len(r.Textures) {
					return nil, effects, fmt.Errorf("mesh %d: invalid map %q or texture %d", i, name, index)
				}
				if err := m.SetMap(slot, textures[index]); err != nil {
					return nil, effects, err
				}
			}
			if m.Graph != nil && m.Graph.Outputs["opacity"] != 0 {
				m.Blend = true
			}
			if err := m.Validate(); err != nil {
				return nil, effects, fmt.Errorf("mesh %d: %w", i, err)
			}
			if p.Graph == nil && len(p.Maps) == 0 {
				materials[k] = m
			} else if _, err := m.GLSL(); err != nil {
				return nil, effects, err
			}
		}
		if p.Name == "" {
			p.Name = fmt.Sprintf("%s %d", p.Kind, i+1)
		}
		o := part(root, p.Name, g, m, p.Position)
		o.PickLayers = p.PickLayers
		o.Rotation = mgl32.AnglesToQuat(p.Rotation[0], p.Rotation[1], p.Rotation[2], mgl32.XYZ)
		if q := p.Quaternion; q != nil {
			if p.Rotation != (v{}) || !(q.Len() > .000001 && q.Len() < 1e6) {
				return nil, effects, fmt.Errorf("mesh %d needs a valid quaternion or Euler rotation", i)
			}
			o.Rotation = mgl32.Quat{V: q.Vec3(), W: q[3]}.Normalize()
		}
		if p.Scale != nil {
			o.Scale = *p.Scale
		}
		for j, x := range o.Scale {
			if math.Abs(float64(x)) < 1e-5 || math.Abs(float64(x)) > 1e6 || math.Abs(float64(o.Position[j])) > 1e6 {
				return nil, effects, fmt.Errorf("mesh %d has invalid placement", i)
			}
		}
	}
	effects.Bloom, effects.Occlusion, effects.Reflections = r.Bloom, r.Occlusion, r.Reflections
	effects.Fog.Density, effects.Fog.Color, effects.Fog.SunShafts = r.FogDensity, v{.47, .58, .66}, v{.14, .12, .08}
	effects.Lens.MotionBlur, effects.Lens.Vignette = r.MotionBlur, r.Vignette
	effects.Lens.FocusDistance, effects.Lens.DefocusPixels = r.FocusDistance, r.DefocusPixels
	return root, effects, nil
}

func finishes() *object {
	root := scene3d.Group("Physical surfaces")
	samples := []struct {
		name         string
		color        uint32
		metal, rough float32
		surface      scene3d.Surface
	}{
		{"Lacquer", 0xee4323, .1, .45, scene3d.Surface{Clearcoat: 1, CoatRoughness: .15}},
		{"Thin film", 0x35507b, .62, .21, scene3d.Surface{Iridescence: 1, FilmThickness: 380, FilmIOR: 1.4}},
		{"Brushed brass", 0xffc05a, .93, .31, scene3d.Surface{Anisotropy: .85, AnisotropyRotation: 1.4}},
		{"Glass", 0xbef7ff, 0, .1, scene3d.Surface{Transmission: .95, IOR: 1.47, Thickness: .26}},
		{"Velvet", 0x543269, 0, .85, scene3d.Surface{SheenTint: v{.98, .55, .89}, SheenRoughness: .71}},
	}
	g := scene3d.Sphere(.48, 64)
	for i, p := range samples {
		m := finish(p.color, p.metal, p.rough)
		m.Surface = p.surface
		finishMaps(m, p.name)
		if p.name == "Thin film" {
			m.Graph = &scene3d.ShaderGraph{Nodes: []scene3d.ShaderNode{
				{Op: "facing"}, {Op: "invert", Inputs: []int{1}}, {Op: "square", Inputs: []int{2}}, {Op: "parameter", Value: .32}, {Op: "multiply", Inputs: []int{3, 4}},
			}, Outputs: map[string]int{"glow.blue": 5}}
		}
		x := float32(i-2) * 1.07
		part(root, p.name, g, m, v{x, .54, 0})
		part(root, "Sample stand", scene3d.Cylinder(.35, .16, 48), finish(0x343c49, .2, .41), v{x, .05, 0})
	}
	return root
}

func monitor() *object {
	root := scene3d.Group("Studio monitor")
	k := knot()
	k.Position = v{-.95, 0, 0}
	k.Scale = v{.48, .48, .48}
	root.Add(k)
	c := &scene3d.Camera{Position: v{-2, 1.5, 2}, Target: k.Position, FOV: 35, Near: .01}
	c.Fit(k, 1.4)
	screen := scene3d.Paint(0xffffff)
	screen.View, _ = scene3d.NewRenderTexture(c, 448, 320)
	part(root, "Case", scene3d.Box(2.02, 1.50, .18), finish(0x263043, .4, .32), v{1, 0, 0})
	part(root, "Screen", scene3d.Box(1.86, 1.33, .02), screen, v{1, 0, .10})
	return root
}

var primitiveKinds = map[string]scene3d.Primitive{
	"points": scene3d.PointList, "lines": scene3d.LineList, "lineLoop": scene3d.LineLoop, "lineStrip": scene3d.LineStrip, "triangles": scene3d.TriangleList,
}

func example(id string) (*object, bool) {
	makeExample := map[string]func() *object{"radio": radio, "vases": vessels, "knot": knot, "grid": grid, "columns": columns, "robot": robot, "monitor": monitor, "finishes": finishes, "aurora": aurora}[id]
	if makeExample == nil {
		return nil, false
	}
	return makeExample(), true
}
