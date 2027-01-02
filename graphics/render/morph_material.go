package render

import (
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// shapeLayouts selects a vertex layout and the matching final bind group
// from the two high feature bits reserved by RegisterMorphMaterial, and
// the extra attributes' layouts from the key's vertex layout 1.
type shapeLayouts struct {
	deform string
	groups [4][]gfx.BindGroupLayoutID
}

// RegisterMorphMaterial registers a custom fragment shader with the same
// vertex stage as the built-in lit shader. Define fs_main with a LitOut
// argument. Both reload APIs take the fragment source alone as well.
// SKINNED and MORPHED are set by the renderer, never by material assets.
func (r *Renderer) RegisterMorphMaterial(name, fragment string, features ...string) error {
	return r.registerShapeProgram(name, fragment, r.lay.material, features...)
}

func (r *Renderer) registerShapeProgram(name, fragment string, material gfx.BindGroupLayoutID, features ...string) error {
	return r.registerDeformation(name, fragment, "", material, features...)
}

func (r *Renderer) registerDeformation(name, fragment, deform string, material gfx.BindGroupLayoutID, features ...string) error {
	if r.closed {
		return gfx.ErrClosed
	}
	if !r.builtins || r.inFrame {
		return fmt.Errorf("render: morph materials require built-ins and registration between frames")
	}
	if len(features) > 30 || slices.Contains(features, "SKINNED") || slices.Contains(features, "MORPHED") {
		return fmt.Errorf("render: shader %q allows 30 features and reserves SKINNED and MORPHED", name)
	}
	if err := r.registerMorphs(); err != nil {
		return err
	}
	p := r.MaterialProgram(name, fragment, features...)
	p.BindGroupLayouts[2] = material
	p.Features = append(slices.Clone(features), "SKINNED", "MORPHED")
	// Layouts 0–3 by the shape bits, then 4–7 the same with the extra
	// attributes (the key's vertex layout 1).
	p.VertexLayouts = [][]gfx.VertexBufferLayout{meshVertexLayout(), skinLayout(LitShader), morphVertexLayout(LitShader, false), morphVertexLayout(LitShader, true)}
	for _, v := range p.VertexLayouts[:4] {
		p.VertexLayouts = append(p.VertexLayouts, extraLayout(v, extraLocation(LitShader, false)))
	}
	layouts := &shapeLayouts{deform: deform}
	layouts.groups[0] = p.BindGroupLayouts
	for i, group := range [...]gfx.BindGroupLayoutID{r.lay.skin, r.lay.morph, r.lay.skinMorph} {
		layouts.groups[i+1] = append(slices.Clone(p.BindGroupLayouts), group)
	}
	if err := r.cache.registerProgram(p, false, layouts); err != nil {
		return err
	}
	if r.morphs.custom == nil {
		r.morphs.custom = map[string]uint32{}
	}
	r.morphs.custom[name] = 1 << len(features)
	return nil
}

func morphVertexLayout(name string, skin bool) []gfx.VertexBufferLayout {
	var layout []gfx.VertexBufferLayout
	if skin {
		layout = skinLayout(name)
	} else {
		layout = programLayout(name)
	}
	if name == motionShader {
		// The previous shape, palette and fade already occupy three
		// lanes of the same 16-byte record. Read them together so that
		// motion can still use the mesh's UV1 and vertex alpha at 14.
		attrs := layout[1].Attributes[:0]
		for _, a := range layout[1].Attributes {
			if a.Location == 14 || skin && a.Location == 12 {
				continue
			}
			if a.Location == 9 {
				a.Format = gfx.VertexUint32x4
			}
			attrs = append(attrs, a)
		}
		layout[1].Attributes = attrs
	}
	layout[1].Attributes = append(layout[1].Attributes, gfx.VertexAttribute{Location: 15, Offset: 96, Format: gfx.VertexUint32})
	return layout
}

// materialShape supplies the vertex variant for a colour or capture batch.
// The other passes have their own built-in shader names.
func (r *Renderer) materialShape(m *mesh, k gfx.PipelineKey, b batch) gfx.PipelineKey {
	if bit := r.morphs.custom[k.Shader]; bit != 0 {
		if m.joints != 0 {
			k.Features |= bit
		}
		if b.morphed {
			k.Features |= bit << 1
		}
		if m.extra {
			k.VertexLayout = 1
		}
		return k
	}
	return r.meshKey(m, k, b)
}

// The implicit vertex include must not shift diagnostics in authored files.
func (l *shapeLayouts) expand(name, wgsl string, include IncludeFunc) (source, error) {
	if l == nil {
		return expand(name, wgsl, include)
	}
	if name == "lit_vertex.wgsl" {
		return source{}, fmt.Errorf("reserved vertex include name")
	}
	where, err := expand(name, "#include \"lit_vertex.wgsl\"\n"+wgsl, include)
	for i, loc := range where.lines {
		if loc.file == name {
			where.lines[i].line--
		}
	}
	if err == nil && l.deform != "" {
		where.text = deformSource(where.text, l.deform)
	}
	return where, err
}
