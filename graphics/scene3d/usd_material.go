package scene3d

import (
	"fmt"
	"math"
	"strings"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/graphics/scene3d/internal/usd"
)

func usdColor(p *usd.Prim, key string, def Vec3) Vec3 {
	if n := p.Fields[key].Numbers; len(n) >= 3 {
		return usdVec(n)
	}
	return def
}
func usdWrap(name string) gltf.WrappingMode {
	switch name {
	case "clamp", "black":
		return gltf.WrapClampToEdge
	case "mirror":
		return gltf.WrapMirroredRepeat
	}
	return gltf.WrapRepeat
}

func usdLink(l *usdLayer, p *usd.Prim, key string) (*usd.Prim, string) {
	path, out, _ := strings.Cut(p.Text(key+".connect"), ".")
	if path == "" {
		return nil, ""
	}
	return l.Paths[path], out
}
func usdInput(l *usdLayer, p *usd.Prim, key string) string {
	if src, value := usdLink(l, p, key); src != nil {
		return src.Text(value)
	}
	return p.Text(key)
}
func (d *usdReader) texture(l *usdLayer, p *usd.Prim, out string) (textureSource, error) {
	t := textureSource{scale: Vec4{1, 1, 1, 1}, transform: TextureTransform{Scale: Vec2{1, 1}}}
	source, key := p, "inputs:file"
	if src, value := usdLink(l, p, key); src != nil {
		source, key = src, value
	}
	file, err := usdRelative(source.Fields[key].Origin, source.Text(key))
	if err != nil {
		return t, err
	}
	if d.images[file] == nil {
		data, e := d.read(file)
		if e != nil {
			return t, e
		}
		im, e := decodeImageBudget(d.ctx, data, "", 16777216-d.pixels)
		if e != nil {
			return t, fmt.Errorf("USD texture %.128q: %w", file, e)
		}
		d.pixels += im.Rect.Dx() * im.Rect.Dy()
		d.images[file] = im
	}
	t.img = d.images[file]
	if i := strings.Index("rgba", strings.TrimPrefix(out, "outputs:")); i >= 0 && i < 4 {
		t.channel = i
	}
	for i, v := range p.Fields["inputs:scale"].Numbers {
		if i < 4 {
			t.scale[i] = float32(v)
		}
	}
	t.sampler = Sampler{S: usdWrap(p.Text("inputs:wrapS")), T: usdWrap(p.Text("inputs:wrapT"))}
	uv, _ := usdLink(l, p, "inputs:st")
	if uv != nil && uv.Text("info:id") == "UsdTransform2d" {
		transform := TextureTransform{Scale: Vec2{1, 1}, Rotation: float32(uv.Float("inputs:rotation", 0) * math.Pi / 180)}
		if s := uv.Fields["inputs:scale"].Numbers; len(s) == 2 {
			transform.Scale = Vec2{float32(s[0]), float32(s[1])}
		}
		if s := uv.Fields["inputs:translation"].Numbers; len(s) == 2 {
			transform.Offset = Vec2{float32(s[0]), float32(s[1])}
		}
		t.transform = flipTextureTransform(transform)
		uv, _ = usdLink(l, uv, "inputs:in")
	}
	if uv != nil && usdInput(l, uv, "inputs:varname") == "st1" {
		t.set = 1
	}
	return t, nil
}

func (d *usdReader) material(l *usdLayer, path string) (*Material, error) {
	binding := l.Paths[path]
	if binding == nil {
		return nil, fmt.Errorf("unknown material %.128q", path)
	}
	if m := d.materials[binding]; m != nil {
		return m, nil
	}
	s, _ := usdLink(l, binding, "outputs:surface")
	if s == nil {
		for _, child := range binding.Children {
			if child.Text("info:id") == "UsdPreviewSurface" {
				s = child
				break
			}
		}
	}
	if s == nil {
		return white, nil
	}
	m := &Material{Base: usdColor(s, "inputs:diffuseColor", Vec3{.18, .18, .18}).Vec4(float32(s.Float("inputs:opacity", 1))),
		Metallic: float32(s.Float("inputs:metallic", 0)), Roughness: float32(s.Float("inputs:roughness", .5)),
		Emissive: usdColor(s, "inputs:emissiveColor", Vec3{}), AlphaCutoff: float32(s.Float("inputs:opacityThreshold", 0))}
	m.Clearcoat = float32(s.Float("inputs:clearcoat", 0))
	m.CoatRoughness = float32(s.Float("inputs:clearcoatRoughness", .01))
	m.IOR = float32(s.Float("inputs:ior", 1.5))
	var rough, metal, base, opacity textureSource
	for _, field := range []string{"diffuseColor", "normal", "emissiveColor", "occlusion", "opacity", "roughness", "metallic"} {
		link, out := usdLink(l, s, "inputs:"+field)
		if link == nil || link.Text("info:id") != "UsdUVTexture" {
			continue
		}
		t, err := d.texture(l, link, out)
		if err != nil {
			return nil, err
		}
		switch field {
		case "diffuseColor":
			base = t
			copy(m.Base[:3], t.scale[:3])
		case "normal":
			m.NormalMap = t.img
			t.apply(m, MapNormal)
			if b := link.Fields["inputs:bias"].Numbers; len(b) > 0 && b[0] < 0 {
				scale := t.scale[0] * .5
				m.NormalScale = &scale
			}
		case "emissiveColor":
			m.EmissiveMap = t.img
			m.Emissive = t.scale.Vec3()
			t.apply(m, MapEmissive)
		case "occlusion":
			m.OcclusionMap = t.img
			t.apply(m, MapOcclusion)
			strength := t.scale[t.channel]
			m.OcclusionStrength = &strength
		case "opacity":
			opacity = t
			m.Base[3] = t.scale[t.channel]
		case "roughness":
			rough = t
			m.Roughness = t.scale[t.channel]
		case "metallic":
			metal = t
			m.Metallic = t.scale[t.channel]
		}
	}
	m.Blend = (m.Base[3] < 1 || opacity.img != nil) && m.AlphaCutoff == 0
	if err := combineMaterialTextures(d.ctx, &d.pixels, m, base, opacity, rough, metal); err != nil {
		return nil, err
	}
	d.materials[binding] = m
	return m, nil
}
