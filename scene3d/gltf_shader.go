package scene3d

import (
	"fmt"
	"math/bits"

	"github.com/qmuntal/gltf"
)

// Texture indices refer to the ordinary glTF texture table. Slots are local
// to the graph, so the same image can also serve as a standard material map.
type graphTextureRef struct {
	Slot      *int              `json:"slot"`
	Index     *int              `json:"index"`
	SRGB      bool              `json:"srgb,omitempty"`
	Transform *TextureTransform `json:"transform,omitempty"`
}

type materialExtras struct {
	LineWidth *float32          `json:"lineWidth,omitempty"`
	PointSize *float32          `json:"pointSize,omitempty"`
	Graph     *ShaderGraph      `json:"graph,omitempty"`
	Textures  []graphTextureRef `json:"textures,omitempty"`
}

func (m *Material) writeMaterialExtras(doc *gltf.Document, mat *gltf.Material, images *textureWriter, hierarchy bool) error {
	var x materialExtras
	if m.PointSize != 0 || m.LineWidth != 0 {
		x.PointSize, x.LineWidth = &m.PointSize, &m.LineWidth
	}
	// Only the declarative graph may travel with a model. Never load
	// application-supplied GLSL from a file.
	if hierarchy && m.Graph != nil {
		if err := m.Validate(); err != nil {
			return err
		}
		x.Graph = m.Graph
		for mask := m.Graph.TextureMask() >> MapCount; mask != 0; mask &= mask - 1 {
			i := bits.TrailingZeros32(mask)
			t := m.Textures[i]
			index, err := images.add(doc, textureKey{pixels: t.Pixels, sampler: t.Sampler})
			if err != nil {
				return err
			}
			x.Textures = append(x.Textures, graphTextureRef{Slot: gltf.Index(i), Index: gltf.Index(index), SRGB: t.SRGB, Transform: t.Transform})
		}
	}
	if x.Graph != nil || x.PointSize != nil {
		mat.Extras = map[string]any{"trogon": x}
	}
	return nil
}

func (d *glbReader) readMaterialExtras(m *Material, extras any) error {
	raw, _ := extras.(map[string]any)
	if raw["trogon"] == nil {
		return nil
	}
	var x materialExtras
	if err := unpack(raw["trogon"], &x); err != nil {
		return fmt.Errorf("scene3d: invalid material extras: %w", err)
	}
	if err := x.Graph.Validate(); err != nil {
		return fmt.Errorf("scene3d: invalid shader graph: %w", err)
	}
	if x.PointSize != nil {
		m.PointSize = *x.PointSize
	}
	if x.LineWidth != nil {
		m.LineWidth = *x.LineWidth
	}
	m.Graph = x.Graph
	missing := x.Graph.TextureMask() >> MapCount
	if len(x.Textures) != bits.OnesCount32(missing) {
		return fmt.Errorf("scene3d: shader texture count does not match the graph")
	}
	if missing != 0 {
		m.Textures = &ShaderTextures{}
	}
	for _, ref := range x.Textures {
		if ref.Slot == nil || ref.Index == nil || *ref.Slot < 0 || *ref.Slot >= ShaderTextureCount || missing&(1<<*ref.Slot) == 0 {
			return fmt.Errorf("scene3d: invalid or duplicate shader texture binding")
		}
		missing &^= 1 << *ref.Slot
		sampler, err := d.textureSampler(*ref.Index)
		if err != nil {
			return err
		}
		pixels, err := d.texture(*ref.Index)
		if err != nil {
			return err
		}
		m.Textures[*ref.Slot] = ShaderTexture{Pixels: pixels, Sampler: sampler, SRGB: ref.SRGB, Transform: ref.Transform}
	}
	return nil
}

type gltfShaderInputs struct {
	Time     float32     `json:"time"`
	Paused   bool        `json:"paused"`
	Uniforms [][]float32 `json:"uniforms,omitempty"`
}

// A subtree can share a scene with unrelated graphs. Only serialize
// parameters referenced by an exported material, including its variants.
func (o *Object) writeShaderInputs(sc *gltf.Scene, materials map[*Material]int, programs []*vertexProgram) error {
	state, ok := o.ShaderState()
	if !ok {
		return nil
	}
	var x gltfShaderInputs
	clock := false
	record := func(n ShaderNode) {
		switch n.Op {
		case "time":
			clock = true
			x.Time, x.Paused = state.Time, state.Paused
		case "uniform":
			i := int(n.Value)
			for len(x.Uniforms) <= i {
				x.Uniforms = append(x.Uniforms, make([]float32, 4))
			}
			copy(x.Uniforms[i], state.Uniforms[i][:])
		}
	}
	for m := range materials {
		if m.Graph != nil {
			for _, n := range m.Graph.Nodes {
				record(n)
			}
		}
	}
	for _, p := range programs {
		for _, id := range p.frame {
			record(p.graph.Nodes[id-1])
		}
	}
	if clock || len(x.Uniforms) > 0 {
		if err := state.Validate(); err != nil {
			return err
		}
		sc.Extras = map[string]any{"trogon": map[string]any{"shaderInputs": x}}
	}
	return nil
}

func (o *Object) readShaderInputs(extras any) error {
	raw, _ := extras.(map[string]any)
	meta, _ := raw["trogon"].(map[string]any)
	if meta["shaderInputs"] == nil {
		return nil
	}
	var x gltfShaderInputs
	if err := unpack(meta["shaderInputs"], &x); err != nil {
		return fmt.Errorf("scene3d: invalid shader inputs: %w", err)
	}
	state := &ShaderInputs{Time: x.Time, Paused: x.Paused}
	if len(x.Uniforms) > len(state.Uniforms) {
		return fmt.Errorf("scene3d: too many shader uniforms")
	}
	for i, v := range x.Uniforms {
		if len(v) != 4 {
			return fmt.Errorf("scene3d: shader uniform %d requires four values", i)
		}
		copy(state.Uniforms[i][:], v)
	}
	if err := state.Validate(); err != nil {
		return err
	}
	o.shaderInputs = state
	return nil
}
