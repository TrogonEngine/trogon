package bake

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// dequantize reads accessor acr, of comps components a vector, as float32
// vectors. It is the path for the integer attributes KHR_mesh_quantization
// allows: normalised components map to [0, 1] or [-1, 1] as glTF 2.0 §3.11
// says, the others keep their integer value (the node transform or a
// texture transform scales them back).
func (im *gltfImport) dequantize(acr *gltf.Accessor, comps int, what string) ([][4]float32, error) {
	switch acr.ComponentType {
	case gltf.ComponentByte, gltf.ComponentUbyte, gltf.ComponentShort, gltf.ComponentUshort, gltf.ComponentFloat:
	default:
		return nil, corrupt("%s: component type %s", what, acr.ComponentType)
	}
	if acr.Type.Components() != comps {
		return nil, corrupt("%s: accessor type %s, want %d components", what, acr.Type, comps)
	}
	data, err := modeler.ReadAccessor(im.doc, acr, nil)
	if err != nil {
		return nil, corrupt("%s: %v", what, err)
	}
	rv := reflect.ValueOf(data)
	if rv.Kind() != reflect.Slice || rv.Len() != acr.Count {
		return nil, corrupt("%s: %d of %d elements", what, rv.Len(), acr.Count)
	}
	out := make([][4]float32, acr.Count)
	for i := range out {
		el := rv.Index(i)
		if el.Kind() != reflect.Array || el.Len() != comps {
			return nil, corrupt("%s: element %d is not a %d-vector", what, i, comps)
		}
		for k := range comps {
			c := el.Index(k)
			var f float32
			switch c.Kind() {
			case reflect.Float32:
				f = float32(c.Float())
			case reflect.Int8:
				f = float32(c.Int())
				if acr.Normalized {
					f = max(f/math.MaxInt8, -1)
				}
			case reflect.Uint8:
				f = float32(c.Uint())
				if acr.Normalized {
					f /= math.MaxUint8
				}
			case reflect.Int16:
				f = float32(c.Int())
				if acr.Normalized {
					f = max(f/math.MaxInt16, -1)
				}
			case reflect.Uint16:
				f = float32(c.Uint())
				if acr.Normalized {
					f /= math.MaxUint16
				}
			default:
				return nil, corrupt("%s: component kind %s", what, c.Kind())
			}
			if !finite(f) {
				return nil, corrupt("%s %d is not finite", what, i)
			}
			out[i][k] = f
		}
	}
	return out, nil
}

// vec3s reads accessor acr as 3-vectors: floats directly, integers
// dequantized.
func (im *gltfImport) vec3s(acr *gltf.Accessor, what string, read func(*gltf.Document, *gltf.Accessor, [][3]float32) ([][3]float32, error)) ([][3]float32, error) {
	if acr.ComponentType == gltf.ComponentFloat {
		v, err := read(im.doc, acr, nil)
		if err != nil {
			return nil, corrupt("%s: %v", what, err)
		}
		return v, nil
	}
	q, err := im.dequantize(acr, 3, what)
	if err != nil {
		return nil, err
	}
	out := make([][3]float32, len(q))
	for i, v := range q {
		out[i] = [3]float32{v[0], v[1], v[2]}
	}
	return out, nil
}

// color reads COLOR_0, RGB or RGBA, float or normalised, as linear RGBA.
func (im *gltfImport) color(a, n int) ([][4]float32, error) {
	acr, err := im.accessor(a, n)
	if err != nil {
		return nil, err
	}
	if acr.Count != n {
		return nil, corrupt("COLOR_0: %d of %d vertices", acr.Count, n)
	}
	if acr.ComponentType != gltf.ComponentFloat && !acr.Normalized {
		return nil, corrupt("COLOR_0: integer colours must be normalised")
	}
	comps := 4
	if acr.Type == gltf.AccessorVec3 {
		comps = 3
	}
	out, err := im.dequantize(acr, comps, "COLOR_0")
	if err != nil {
		return nil, err
	}
	if comps == 3 {
		for i := range out {
			out[i][3] = 1
		}
	}
	return out, nil
}

// uvTransform is a KHR_texture_transform: uv' = T(offset) R(rotation)
// S(scale) uv. V points down, so a turn counter-clockwise as one sees it is
// u' = cos u + sin v, v' = cos v - sin u. The GLSL in the extension's text
// has the other sign, but Khronos's TextureTransformTest and its renderer
// turn this way.
type uvTransform struct {
	offset   [2]float64
	rotation float64
	scale    [2]float64
}

func identityUV() uvTransform { return uvTransform{scale: [2]float64{1, 1}} }

// textureTransform parses the KHR_texture_transform of a texture binding.
// texCoord is the UV set it overrides the binding's with, or -1.
func textureTransform(ext gltf.Extensions) (t uvTransform, texCoord int, ok bool) {
	t, texCoord = identityUV(), -1
	raw, has := ext["KHR_texture_transform"]
	if !has {
		return t, texCoord, true
	}
	var v struct {
		Offset   *[2]float64 `json:"offset"`
		Rotation float64     `json:"rotation"`
		Scale    *[2]float64 `json:"scale"`
		TexCoord *int        `json:"texCoord"`
	}
	b, isRaw := raw.(json.RawMessage)
	if !isRaw || json.Unmarshal(b, &v) != nil {
		return t, texCoord, false
	}
	if v.Offset != nil {
		t.offset = *v.Offset
	}
	if v.Scale != nil {
		t.scale = *v.Scale
	}
	t.rotation = v.Rotation
	for _, f := range []float64{t.offset[0], t.offset[1], t.rotation, t.scale[0], t.scale[1]} {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return identityUV(), -1, false
		}
	}
	if v.TexCoord != nil {
		texCoord = *v.TexCoord
	}
	return t, texCoord, true
}

// apply transforms uv. Products are rounded one by one (see mul).
func (t uvTransform) apply(uv [2]float32) [2]float32 {
	s, c := math.Sincos(t.rotation)
	u, v := mul(float64(uv[0]), t.scale[0]), mul(float64(uv[1]), t.scale[1])
	return [2]float32{
		float32(mul(c, u) + mul(s, v) + t.offset[0]),
		float32(mul(c, v) - mul(s, u) + t.offset[1]),
	}
}

// materialUV returns the texture transform of each UV set of material mat,
// which the primitives drawn with it bake into their UVs: the baked
// material format has no UV transform. Within a set the first bound slot,
// in slot order, decides; a slot whose transform differs is warned about.
func (im *gltfImport) materialUV(mat int) [2]uvTransform {
	if t, ok := im.uvByMaterial[mat]; ok {
		return t
	}
	out := [2]uvTransform{identityUV(), identityUV()}
	var from [2]string
	m := im.doc.Materials[mat]
	name := fmt.Sprintf("material %q", m.Name)
	for _, b := range materialBindings(m, im.layers[mat]) {
		if b.index == nil {
			continue
		}
		t, set, ok := textureTransform(b.ext)
		if !ok {
			im.warn(name+" "+b.slot, "%s %s: unreadable KHR_texture_transform; not applied", name, b.slot)
		}
		if set < 0 {
			set = b.texCoord
		}
		if set < 0 || set > 1 {
			continue // bind warns
		}
		switch {
		case from[set] == "":
			out[set], from[set] = t, b.slot
		case t != out[set]:
			im.warn(name+" "+b.slot, "%s %s: its KHR_texture_transform differs from that of %s on TEXCOORD_%d; the UVs take the %s one", name, b.slot, from[set], set, from[set])
		}
	}
	im.uvByMaterial[mat] = out
	return out
}

type materialBinding struct {
	slot     string
	index    *int
	texCoord int
	ext      gltf.Extensions
}

// materialBindings lists the textures a material binds, in slot order.
func materialBindings(m *gltf.Material, layers layerMaps) []materialBinding {
	var out []materialBinding
	info := func(slot string, t *gltf.TextureInfo) {
		if t != nil {
			out = append(out, materialBinding{slot, &t.Index, t.TexCoord, t.Extensions})
		}
	}
	if pbr := m.PBRMetallicRoughness; pbr != nil {
		info("base_color", pbr.BaseColorTexture)
		info("metallic_roughness", pbr.MetallicRoughnessTexture)
	}
	if t := m.NormalTexture; t != nil {
		out = append(out, materialBinding{"normal", t.Index, t.TexCoord, t.Extensions})
	}
	if t := m.OcclusionTexture; t != nil {
		out = append(out, materialBinding{"occlusion", t.Index, t.TexCoord, t.Extensions})
	}
	info("emissive", m.EmissiveTexture)
	for _, b := range layers {
		info(b.name, b.info)
	}
	return out
}

// GLTFTextureMapping returns the UV set and coordinate mapping used by
// the material importer. The preview can use it before baking an asset.
// As in materialUV, an unreadable extension leaves the original UVs in place.
func GLTFTextureMapping(ext gltf.Extensions, set int) (int, func([2]float32) [2]float32, bool) {
	transform, override, _ := textureTransform(ext)
	if override < -1 {
		return 0, nil, false
	}
	if override >= 0 {
		set = override
	}
	return set, transform.apply, set >= 0
}
