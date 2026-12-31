package gfx

import (
	"errors"
	"math"
)

// SurfaceGraph is an optional, statically compiled extension of the PBR pass.
// UVScale is repeats per metre for triplanar projection, otherwise per UV.
// Parallax uses height in the red channel of the metallic/roughness map.
// The weather_exposure output masks rain, wetness, puddles and snow.
// Zero shelters a texel without suppressing authored material wetness.
// The film and film_thickness outputs vary the thin film of
// [MaterialOptics]; the thickness is in nanometres. The glints output, from
// 0 to 1, says where [Glints] show.
type SurfaceGraph struct {
	// OceanCaustics applies Climate.Caustics to the sunlit parts below WaterLevel.
	OceanCaustics       bool           `json:"ocean_caustics,omitempty"`
	DirectionalLightmap bool           `json:"directional_lightmap,omitempty"`
	Field               *SurfaceField  `json:"field,omitempty"`
	UVScale             float32        `json:"uv_scale,omitempty"`
	Triplanar           bool           `json:"triplanar,omitempty"`
	Stochastic          bool           `json:"stochastic,omitempty"`
	Parallax            float32        `json:"parallax,omitempty"`
	Detail              float32        `json:"detail,omitempty"`
	ToonSteps           int            `json:"toon_steps,omitempty"`
	Outline             float32        `json:"outline,omitempty"`
	Nodes               []PixelNode    `json:"nodes,omitempty"`
	Outputs             map[string]int `json:"outputs,omitempty"`
	Glints              *Glints        `json:"glints,omitempty"`
	Weave               *Weave         `json:"weave,omitempty"`
	Interior            *Interior      `json:"interior,omitempty"`
	// Displacement moves the surface along its normal, with its outline and
	// its shadows. It is the distance, in the mesh's units, between height 0
	// and height 1 of the red channel of the metallic/roughness map. The
	// height Midlevel stays in place. Renderers without it draw the mesh as
	// it is.
	Displacement float32 `json:"displacement,omitempty"`
	Midlevel     float32 `json:"midlevel,omitempty"`
	// Trail shows footprints and wheel tracks. The leaves track, from 0 to
	// 1, and track_height, in metres, say where they are.
	Trail *TrailSurface `json:"trail,omitempty"`
}

// SurfaceField describes a signed distance grid packed in the occlusion
// texture. Min is the world position of the first sample. A positive
// ShadowReach traces toward the sun, with slope tan(angular radius).
// AOReach sets the distance for ambient occlusion. Both are world units.
type SurfaceField struct {
	Min         [3]float32 `json:"min"`
	Size        [3]int     `json:"size"`
	Cell        float32    `json:"cell"`
	ShadowReach float32    `json:"shadow_reach,omitempty"`
	ShadowSlope float32    `json:"shadow_slope,omitempty"`
	AOReach     float32    `json:"ao_reach,omitempty"`
}

func (f *SurfaceField) validate() error {
	count := 1
	for i, n := range f.Size {
		if n < 2 || n > 1024 || !(math.Abs(float64(f.Min[i])) <= math.MaxFloat32) {
			return errors.New("invalid surface field bounds")
		}
		count *= n
	}
	if count > 1<<22 || !(f.Cell > 0 && f.Cell <= math.MaxFloat32 && f.ShadowReach >= 0 && f.ShadowReach <= math.MaxFloat32 && f.AOReach >= 0 && f.AOReach <= math.MaxFloat32 && f.ShadowSlope >= 0 && f.ShadowSlope <= math.MaxFloat32) {
		return errors.New("invalid surface field dimensions or lighting")
	}
	return nil
}

// PixelNode inputs are one-based and always precede the consumer.
//
// The leaves surface_x, surface_y and surface_z are the direction the
// surface faces in the world, without the normal map. A division by zero
// gives zero. The base of a power is at least a millionth. A step is 1 where
// its second input reaches the first.
type PixelNode struct {
	Op     string
	Value  float32
	Inputs []int
}

func PixelArity(op string) int {
	switch op {
	case "field_distance", "field_shadow", "field_ao":
		return 0
	case "parameter", "u", "v", "world_x", "world_y", "world_z", "slope", "facing", "base_r", "base_g", "base_b", "height", "roughness_map", "metallic_map", "ao", "normal_x", "normal_y", "vertex_r", "vertex_g", "vertex_b", "mask_g", "mask_b", "mask_a", "surface_x", "surface_y", "surface_z", "track", "track_height":
		return 0
	case "invert", "square", "smoothstep", "fract", "sin", "abs":
		return 1
	case "multiply", "add", "min", "max", "subtract", "noise", "divide", "power", "step":
		return 2
	case "mix", "height_mix":
		return 3
	}
	return -1
}

func (s *SurfaceGraph) Validate() error {
	if s == nil {
		return nil
	}
	if s.Field != nil {
		if s.DirectionalLightmap {
			return errors.New("distance fields and directional lightmaps both require the occlusion texture")
		}
		if err := s.Field.validate(); err != nil {
			return err
		}
	}
	if s.DirectionalLightmap && (s.Triplanar || s.Stochastic || s.Parallax > 0 || s.UVScale > 0 && s.UVScale != 1) {
		return errors.New("lightmaps require unmodified UVs")
	}
	if !(s.UVScale >= 0 && s.UVScale <= 10000 && s.Detail >= 0 && s.Detail <= 2 && s.Parallax >= 0 && s.Parallax <= .2 && s.Outline >= 0 && s.Outline <= 1) || s.ToonSteps < 0 || s.ToonSteps > 64 || len(s.Nodes) > 128 || s.Triplanar && s.Parallax > 0 {
		return errors.New("invalid surface projection or shading settings")
	}
	if err := errors.Join(s.Glints.validate(), s.Interior.validate(), s.Trail.validate(), s.Weave.validate()); err != nil {
		return err
	}
	if !(s.Displacement >= 0 && s.Displacement <= 1000 && s.Midlevel >= 0 && s.Midlevel <= 1) {
		return errors.New("a displacement must be from 0 to 1000 with a midlevel from 0 to 1")
	}
	if s.Displacement > 0 && (s.Parallax > 0 || s.Interior != nil) {
		return errors.New("displacement replaces parallax and interior mapping")
	}
	if s.Interior != nil && s.Trail != nil {
		return errors.New("a facade cannot hold tracks")
	}
	if s.Interior != nil && (s.Triplanar || s.Stochastic || s.Parallax > 0) {
		return errors.New("an interior requires plain UVs")
	}
	widths, err := s.NodeWidths()
	if err != nil {
		return err
	}
	for _, n := range s.Nodes {
		if s.Trail == nil && (n.Op == "track" || n.Op == "track_height") {
			return errors.New("a track leaf without a trail")
		}
		switch n.Op {
		case "field_distance", "field_shadow", "field_ao":
			if s.Field == nil {
				return errors.New("a distance field input requires a surface field")
			}
		case "mask_g", "mask_b", "mask_a", "ao":
			if s.Field != nil {
				return errors.New("the distance field occupies the occlusion texture")
			}
		}
	}
	for k, v := range s.Outputs {
		if v < 1 || v > len(s.Nodes) {
			return errors.New("invalid pixel graph output")
		}
		switch k {
		case "color", "glow", "normal":
			if widths[v] != 3 {
				return errors.New(k + " output requires a vec3")
			}
			if k == "color" && (s.Outputs["red"] != 0 || s.Outputs["green"] != 0 || s.Outputs["blue"] != 0) ||
				k == "glow" && (s.Outputs["glow.red"] != 0 || s.Outputs["glow.green"] != 0 || s.Outputs["glow.blue"] != 0) {
				return errors.New("cannot mix a vector output with its channels")
			}
			continue
		}
		if widths[v] != 1 {
			return errors.New(k + " output requires a scalar")
		}
		switch k {
		case "red", "green", "blue", "occlusion", "metallic", "roughness", "weather_exposure", "wetness", "clearcoat", "sheen", "anisotropy", "glow.red", "glow.green", "glow.blue", "film", "film_thickness":
		case "opacity":
			// All visibility passes have the base UV and material textures.
			// Other branches of the graph can still use view-dependent inputs.
			var use [129]bool
			use[v] = true
			for i := v; i > 0; i-- {
				if !use[i] {
					continue
				}
				n := s.Nodes[i-1]
				if n.SamplesTexture() {
					return errors.New("explicit texture samples are unavailable in opacity passes")
				}
				if len(n.Inputs) == 0 {
					switch n.Op {
					case "parameter", "u", "v", "uv":
					case "base_r", "base_g", "base_b", "height", "metallic_map", "roughness_map", "ao", "normal_x", "normal_y", "mask_g", "mask_b", "mask_a":
						// Those passes cannot repeat the other projections.
						if s.Triplanar || s.Stochastic || s.Parallax > 0 {
							return errors.New("opacity from a map requires plain UVs")
						}
					default:
						return errors.New("opacity requires UV, material map or parameter inputs")
					}
				}
				for _, j := range n.Inputs {
					use[j] = true
				}
			}
		case "glints":
			if s.Glints == nil {
				return errors.New("a glints output without glints")
			}
		default:
			return errors.New("unsupported per-pixel output: " + k)
		}
	}
	return nil
}
