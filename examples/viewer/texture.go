package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/graphics/scene3d"
)

type textureSpec struct {
	Src                         string
	RGBA                        []byte
	Width, Height               int
	Space, Filter, WrapS, WrapT string
	Scale                       *scene3d.Vec2
	Offset                      scene3d.Vec2
	Rotation                    float32
}

var mapRoles = [scene3d.MapCount]string{
	"base", "metalRough", "normal", "emissive", "occlusion", "clearcoat",
	"coatRoughness", "coatNormal", "transmission", "thickness", "iridescence",
	"filmThickness", "sheenColor", "sheenRoughness", "anisotropy", "specular", "specularColor",
}

func (spec *textureSpec) decode(remaining int) (t scene3d.ShaderTexture, err error) {
	t.SRGB = spec.Space != "linear"
	if t.SRGB && spec.Space != "" && spec.Space != "srgb" {
		return t, errors.New("expected linear or srgb texture space")
	}
	switch spec.Filter {
	case "", "trilinear":
	case "nearest":
		t.Sampler.Mag, t.Sampler.Min = gltf.MagNearest, gltf.MinNearest
	case "linear":
		t.Sampler.Mag, t.Sampler.Min = gltf.MagLinear, gltf.MinLinear
	default:
		return t, errors.New("unknown texture filter")
	}
	for i, name := range []string{spec.WrapS, spec.WrapT} {
		mode := gltf.WrapRepeat
		switch name {
		case "", "repeat":
		case "clamp":
			mode = gltf.WrapClampToEdge
		case "mirror":
			mode = gltf.WrapMirroredRepeat
		default:
			return t, errors.New("unknown texture wrap mode")
		}
		if i == 0 {
			t.Sampler.S = mode
		} else {
			t.Sampler.T = mode
		}
	}
	if spec.Scale != nil || spec.Offset != (scene3d.Vec2{}) || spec.Rotation != 0 {
		t.Transform = &scene3d.TextureTransform{Scale: scene3d.Vec2{1, 1}, Offset: spec.Offset, Rotation: spec.Rotation}
		if spec.Scale != nil {
			t.Transform.Scale = *spec.Scale
		}
	}
	w, h := spec.Width, spec.Height
	var encoded []byte
	if spec.Src != "" {
		prefix, raw, ok := strings.Cut(spec.Src, ",")
		if !ok || (prefix != "data:image/png;base64" && prefix != "data:image/jpeg;base64") ||
			spec.RGBA != nil || w != 0 || h != 0 {
			return t, errors.New("use a PNG or JPEG data URI or raw RGBA pixels")
		}
		encoded, err = base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return t, err
		}
		config, kind, e := image.DecodeConfig(bytes.NewReader(encoded))
		if e != nil || prefix != "data:image/"+kind+";base64" {
			return t, errors.New("invalid texture data or image type")
		}
		w, h = config.Width, config.Height
	}
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 || w*h > remaining {
		return t, errors.New("invalid texture size or texture pixel budget exceeded")
	}
	rect := image.Rect(0, 0, w, h)
	if encoded == nil {
		if len(spec.RGBA) != w*h*4 {
			return t, errors.New("expected four bytes per pixel")
		}
		t.Pixels = &image.NRGBA{Pix: spec.RGBA, Stride: w * 4, Rect: rect}
	} else {
		im, _, e := image.Decode(bytes.NewReader(encoded))
		if e != nil {
			return t, e
		}
		t.Pixels = image.NewNRGBA(rect)
		draw.Draw(t.Pixels, rect, im, im.Bounds().Min, draw.Src)
	}
	return t, nil
}

func decodeStudyTextures(specs []textureSpec) (*scene3d.ShaderTextures, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	if len(specs) > scene3d.ShaderTextureCount {
		return nil, errors.New("use at most 15 study textures")
	}
	var textures scene3d.ShaderTextures
	remaining := 16_777_216
	for i := range specs {
		t, err := specs[i].decode(remaining)
		if err != nil {
			return nil, fmt.Errorf("texture %d: %w", i, err)
		}
		textures[i] = t
		remaining -= t.Pixels.Rect.Dx() * t.Pixels.Rect.Dy()
	}
	return &textures, nil
}
