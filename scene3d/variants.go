package scene3d

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/qmuntal/gltf"
)

const variantsExtension = "KHR_materials_variants"

// MaterialVariants applies a named set of materials to a model in one
// operation. Index zero restores the original materials. Names start at 1.
// The model's geometry, pose and node references remain unchanged.
type MaterialVariants struct {
	names  []string
	active int
	parts  map[*Object]*variantMaterials
}

type variantMaterials struct {
	base    *Material
	choices map[int]*Material
}

func (v *MaterialVariants) Names() []string {
	if v == nil {
		return nil
	}
	return slices.Clone(v.names)
}

func (v *MaterialVariants) Active() int {
	if v == nil {
		return 0
	}
	return v.active
}

// Add appends a variant. Omitted parts use their original material.
// Add the variants before selecting one. The zero value is ready to use.
func (v *MaterialVariants) Add(name string, overrides map[*Object]*Material) error {
	if v == nil || v.active != 0 || name == "" || len(overrides) == 0 {
		return errors.New("scene3d: expected a named material variant in the default state")
	}
	for part, mat := range overrides {
		if part == nil || part.Geometry == nil || mat == nil || mat.secondary != 0 && part.Geometry.uv1 == nil {
			return errors.New("scene3d: invalid variant binding")
		}
	}
	if v.parts == nil {
		v.parts = make(map[*Object]*variantMaterials)
	}
	v.names = append(v.names, name)
	for part, mat := range overrides {
		t := v.parts[part]
		if t == nil {
			t = &variantMaterials{part.Material, make(map[int]*Material)}
		} else {
			t = &variantMaterials{part.Material, maps.Clone(t.choices)}
		}
		t.choices[len(v.names)] = mat
		v.parts[part] = t
	}
	return nil
}

func (t *variantMaterials) at(index int) *Material {
	if m := t.choices[index]; m != nil {
		return m
	}
	return t.base
}

// Preserve edits made by assigning a new material to an individual mesh.
// Instances share the imported table until their first edit.
func (t *variantMaterials) edited(active int, mat *Material) *variantMaterials {
	if t.at(active) == mat {
		return t
	}
	next := *t
	if t.choices[active] == nil {
		next.base = mat
	} else {
		next.choices = maps.Clone(t.choices)
		if mat == nil {
			mat = white
		}
		next.choices[active] = mat
	}
	return &next
}

// Select changes every mapped mesh or leaves the model intact on error.
func (v *MaterialVariants) Select(index int) error {
	if v == nil && index == 0 {
		return nil
	}
	if v == nil || index < 0 || index > len(v.names) {
		return fmt.Errorf("scene3d: invalid material variant %d", index)
	}
	for part, t := range v.parts {
		t = t.edited(v.active, part.Material)
		v.parts[part] = t
		part.Material = t.at(index)
	}
	v.active = index
	return nil
}

type variantName struct {
	Name string `json:"name"`
}
type variantRoot struct {
	Variants []variantName `json:"variants"`
}
type variantMapping struct {
	Material *int  `json:"material"`
	Variants []int `json:"variants"`
}
type variantPrimitive struct {
	Mappings []variantMapping `json:"mappings"`
}

func (d *glbReader) readVariants(root *Object) error {
	ext := d.Extensions[variantsExtension]
	if ext == nil {
		return nil
	}
	var def variantRoot
	if err := unpack(ext, &def); err != nil || len(def.Variants) == 0 {
		return errors.New("scene3d: invalid material variants")
	}
	d.variants = &MaterialVariants{parts: make(map[*Object]*variantMaterials)}
	for _, v := range def.Variants {
		if v.Name == "" {
			return errors.New("scene3d: missing variant name")
		}
		d.variants.names = append(d.variants.names, v.Name)
	}
	d.variantTables = make(map[*gltf.Primitive]*variantMaterials)
	root.Variants = d.variants
	return nil
}

func (d *glbReader) variantTable(p *gltf.Primitive, base *Material) (*variantMaterials, error) {
	ext := p.Extensions[variantsExtension]
	if ext == nil {
		return nil, nil
	}
	if t := d.variantTables[p]; t != nil {
		return t, nil
	}
	var def variantPrimitive
	if d.variants == nil || unpack(ext, &def) != nil || len(def.Mappings) == 0 {
		return nil, errors.New("scene3d: invalid primitive variants")
	}
	t := &variantMaterials{base, make(map[int]*Material)}
	for _, binding := range def.Mappings {
		if binding.Material == nil || len(binding.Variants) == 0 {
			return nil, errors.New("scene3d: incomplete variant mapping")
		}
		mat, err := d.material(binding.Material)
		if err != nil {
			return nil, err
		}
		for slot, img := range mat.mapSlots() {
			if *img == nil {
				continue
			}
			uv := fmt.Sprintf("TEXCOORD_%d", mat.UVSet(slot))
			if _, ok := p.Attributes[uv]; !ok {
				return nil, fmt.Errorf("scene3d: variant missing %s", uv)
			}
		}
		for _, id := range binding.Variants {
			if id < 0 || id >= len(d.variants.names) || t.choices[id+1] != nil {
				return nil, fmt.Errorf("scene3d: invalid or repeated variant index %d", id)
			}
			t.choices[id+1] = mat
		}
	}
	d.variantTables[p] = t
	return t, nil
}

type variantWriter struct {
	root   variantRoot
	parts  map[*Object]*variantMaterials
	offset map[*variantMaterials]int
}

func (w *variantWriter) add(v *MaterialVariants) error {
	if v == nil || len(v.names) == 0 {
		return nil
	}
	if w.parts == nil {
		w.parts = make(map[*Object]*variantMaterials)
		w.offset = make(map[*variantMaterials]int)
	}
	for part, t := range v.parts {
		if w.parts[part] != nil {
			return errors.New("scene3d: overlapping material variant sets")
		}
		t = t.edited(v.active, part.Material)
		w.parts[part] = t
		w.offset[t] = len(w.root.Variants)
	}
	for _, name := range v.names {
		w.root.Variants = append(w.root.Variants, variantName{name})
	}
	return nil
}

func (w *variantWriter) write(doc *gltf.Document, prim *gltf.Primitive, t *variantMaterials, materialID func(*Material) (int, error)) error {
	if t == nil {
		return nil
	}
	if doc.Extensions == nil {
		doc.Extensions = gltf.Extensions{}
	}
	doc.Extensions[variantsExtension] = w.root
	addExtension(doc, variantsExtension)
	var def variantPrimitive
	byMaterial := make(map[int]int)
	for _, idx := range slices.Sorted(maps.Keys(t.choices)) {
		id, err := materialID(t.choices[idx])
		if err != nil {
			return err
		}
		row, ok := byMaterial[id]
		if !ok {
			row = len(def.Mappings)
			byMaterial[id] = row
			def.Mappings = append(def.Mappings, variantMapping{Material: gltf.Index(id)})
		}
		binding := &def.Mappings[row]
		binding.Variants = append(binding.Variants, w.offset[t]+idx-1)
	}
	if prim.Extensions == nil {
		prim.Extensions = gltf.Extensions{}
	}
	prim.Extensions[variantsExtension] = def
	return nil
}
