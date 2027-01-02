package scene3d

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
)

// Collect maps until the whole material is known. Factors and images can
// be authored in either order, and separate images may share one slot.
type mtlMaterial struct {
	*Material
	base, opacity, rough, metal     textureSource
	normal, bump                    mtlMap
	hasRough, hasMetal, hasEmission bool
}

func (src *mtlMaterial) finish(ctx context.Context, d *objReader) error {
	if src == nil {
		return nil
	}
	m := src.Material
	if src.opacity.img != nil {
		m.Blend = true
	}
	if !src.hasMetal && src.metal.img != nil {
		m.Metallic = 1
	}
	if !src.hasRough && src.rough.img != nil {
		m.Roughness = 1
	}
	if !src.hasEmission && m.EmissiveMap != nil {
		m.Emissive = Vec3{1, 1, 1}
	}
	if m.SpecularColor == nil && m.SpecularColorMap != nil {
		m.SpecularColor = &Vec3{1, 1, 1}
	}
	normal := src.normal
	if normal.img == nil && src.bump.img != nil {
		normal = src.bump
		var err error
		normal.img, err = d.bumpNormals(ctx, normal.textureSource)
		if err != nil {
			return err
		}
	}
	if normal.img != nil {
		normal.apply(m, MapNormal)
		m.NormalMap = normal.img
		strength := normal.multiplier
		m.NormalScale = &strength
	}
	return combineMaterialTextures(ctx, &d.pixels, m, src.base, src.opacity, src.rough, src.metal)
}

func (d *objReader) loadMTL(ctx context.Context, name string) error {
	data, err := d.resources.read(ctx, name, false)
	if err != nil {
		return err
	}
	var m *mtlMaterial
	err = modelLines(ctx, data, func(row []string) error {
		key, fields := strings.ToLower(row[0]), row[1:]
		if key == "newmtl" {
			if len(fields) == 0 || len(d.materials) >= 65536 {
				return errors.New("missing name or too many materials")
			}
			if err := m.finish(ctx, d); err != nil {
				return err
			}
			m = &mtlMaterial{Material: Paint(0xffffff)}
			d.materials[strings.Join(fields, " ")] = m.Material
			return nil
		}
		if m == nil {
			return nil
		}
		switch key {
		case "kd":
			return readNumbers(m.Base[:3], fields)
		case "ks":
			var tint Vec3
			if err := readNumbers(tint[:], fields); err != nil {
				return err
			}
			for i, x := range tint {
				tint[i] = min(1, max(0, x))
			}
			m.SpecularColor = &tint
		case "ke":
			m.hasEmission = true
			return readNumbers(m.Emissive[:], fields)
		case "tr", "d", "ns", "pm", "pr", "ni":
			var value [1]float32
			if err := readNumbers(value[:], fields); err != nil {
				return err
			}
			v := min(1, max(0, value[0]))
			switch key {
			case "tr", "d":
				if key == "tr" {
					v = 1 - v
				}
				m.Base[3], m.Blend = v, v < 1
			case "ns":
				m.Roughness = float32(math.Sqrt(2 / (2 + max(0, float64(value[0])))))
				m.hasRough = true
			case "pm":
				m.Metallic, m.hasMetal = v, true
			case "pr":
				m.Roughness, m.hasRough = v, true
			case "ni":
				m.IOR = min(3, max(1, value[0]))
			}
		case "map_kd", "map_ke", "map_ks", "map_d", "map_pr", "map_pm", "norm", "map_bump", "bump":
			t, err := d.readMTLMap(ctx, name, fields)
			if err != nil {
				return fmt.Errorf("%s: %w", row[0], err)
			}
			switch key {
			case "map_kd":
				m.base = t.textureSource
			case "map_ke":
				m.EmissiveMap = t.img
				t.apply(m.Material, MapEmissive)
			case "map_ks":
				m.SpecularColorMap = t.img
				t.apply(m.Material, MapSpecularColor)
			case "map_d":
				m.opacity = t.textureSource
			case "map_pr":
				m.rough = t.textureSource
			case "map_pm":
				m.metal = t.textureSource
			case "norm":
				m.normal = t
			case "bump", "map_bump":
				m.bump = t
			}
		}
		return nil
	})
	if err == nil {
		err = m.finish(ctx, d)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
