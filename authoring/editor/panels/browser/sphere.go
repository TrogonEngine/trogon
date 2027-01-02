package browser

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/authoring/editor/panels/material"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Sample the authored image, avoiding a full BC compression pass per slot.
// Keep only a thumbnail in straight alpha, so opaque materials ignore alpha.
func textureSample(ctx context.Context, root *os.Root, item Item) (*image.NRGBA, error) {
	imp, m, err := checkedImporter(root, item)
	if err != nil {
		return nil, err
	}
	ktx := imp.Name() == (bake.KTX2Importer{}).Name()
	if !ktx && imp.Name() != (bake.TextureImporter{}).Name() {
		return nil, fmt.Errorf("%s is not a texture", item.Path)
	}
	lim := assets.DefaultLimits()
	data, err := read(root, item.Path, lim.MaxFileBytes)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var pixels []byte
	var w, h int
	if ktx {
		options := bake.TextureSettings{}
		if len(m.Settings) > 0 {
			if err := json.Unmarshal(m.Settings, &options); err != nil {
				return nil, err
			}
		}
		options.NoMips = true
		tex, err := material.DecodeKTX2(item.Path, data, options)
		if err != nil {
			return nil, err
		}
		pixels, w, h = tex.Mips[0], int(tex.Width), int(tex.Height)
	} else if pixels, w, h, err = bake.DecodeImage(data, lim); err != nil {
		return nil, err
	}
	dst := image.NewNRGBA(image.Rect(0, 0, Size, Size))
	for y := range Size {
		for x := range Size {
			off := 4 * ((2*y+1)*h/(2*Size)*w + (2*x+1)*w/(2*Size))
			copy(dst.Pix[dst.PixOffset(x, y):], pixels[off:off+4])
		}
	}
	return dst, nil
}

type sphereMaps [assets.NumTextureSlots]*image.NRGBA

// MaterialSphere holds at most one material's sampled maps. Use it serially
// on the asset worker and replace it on an explicit source refresh.
type MaterialSphere struct {
	refs [assets.NumTextureSlots]assets.TextureRef
	maps sphereMaps
}

// Render returns a fresh image. The caller may retain previous frames.
func (s *MaterialSphere) Render(ctx context.Context, root *os.Root, mat assets.Material) (*image.RGBA, error) {
	if mat.Textures != s.refs {
		maps, err := sampleMaps(ctx, root, &mat, nil)
		if err != nil {
			return nil, err
		}
		s.maps, s.refs = maps, mat.Textures
	}
	return s.maps.render(ctx, &mat, image.NewRGBA(image.Rect(0, 0, Size, Size)))
}

func sampleMaps(ctx context.Context, root *os.Root, mat *assets.Material, index []Item) (sphereMaps, error) {
	var maps sphereMaps
	cache := make(map[assets.GUID]*image.NRGBA)
	for slot, ref := range mat.Textures {
		if ref.Texture.IsZero() {
			continue
		}
		if err := ctx.Err(); err != nil {
			return sphereMaps{}, err
		}
		if index == nil {
			var err error
			index, err = ListContext(ctx, root)
			if err != nil {
				return sphereMaps{}, err
			}
		}
		if img := cache[ref.Texture]; img != nil {
			maps[slot] = img
			continue
		}
		for _, item := range index {
			if item.ID != ref.Texture {
				continue
			}
			img, err := textureSample(ctx, root, item)
			if err != nil {
				return sphereMaps{}, fmt.Errorf("%s: %w", assets.TextureSlot(slot), err)
			}
			maps[slot] = img
			cache[ref.Texture] = img
			break
		}
		if maps[slot] == nil {
			return sphereMaps{}, fmt.Errorf("missing %s texture %s", assets.TextureSlot(slot), ref.Texture)
		}
	}
	return maps, nil
}

func (maps sphereMaps) render(ctx context.Context, mat *assets.Material, dst *image.RGBA) (*image.RGBA, error) {
	const r = Size/2 - 1
	for y := range Size {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for x := range Size {
			nx, ny := (float64(x)+.5-Size/2)/r, (Size/2-float64(y)-.5)/r
			zz := 1 - nx*nx - ny*ny
			if zz <= 0 {
				continue
			}
			nz := math.Sqrt(zz)
			u := int((.5 + math.Atan2(nx, nz)/(2*math.Pi)) * Size)
			v := int((.5 - math.Asin(ny)/math.Pi) * Size)
			n := mgl32.Vec3{float32(nx), float32(ny), float32(nz)}
			r, g, b, a := maps.shade(mat, n, u, v).RGBA()
			dst.SetRGBA(x, y, color.RGBA{byte(r >> 8), byte(g >> 8), byte(b >> 8), byte(a >> 8)})
		}
	}
	return dst, nil
}

// A single studio light and a broad ambient term approximate the saved
// material. Only base colour and emissive maps are sRGB.
func (maps sphereMaps) shade(m *assets.Material, n mgl32.Vec3, u, v int) color.NRGBA {
	sample := func(slot assets.TextureSlot) color.NRGBA {
		if tex := maps[slot]; tex != nil {
			return tex.NRGBAAt(u, v)
		}
		return color.NRGBA{255, 255, 255, 255}
	}
	base := sample(assets.SlotBaseColor)
	alpha := float32(base.A) / 255 * m.BaseColor[3]
	a := byte(255)
	switch m.AlphaMode {
	case assets.AlphaMask:
		if alpha < m.AlphaCutoff {
			return color.NRGBA{}
		}
	case assets.AlphaBlend:
		a = byte(min(1, max(0, alpha))*255 + .5)
	}
	if maps[assets.SlotNormal] != nil {
		normal := sample(assets.SlotNormal)
		t := mgl32.Vec3{n[2], 0, -n[0]}.Normalize()
		b := n.Cross(t)
		x, y := (float32(normal.R)/127.5-1)*m.NormalScale, (float32(normal.G)/127.5-1)*m.NormalScale
		n = t.Mul(x).Add(b.Mul(y)).Add(n.Mul(float32(normal.B)/127.5 - 1)).Normalize()
	}
	mr := sample(assets.SlotMetallicRoughness)
	metal, rough := m.Metallic*float32(mr.B)/255, m.Roughness*float32(mr.G)/255
	ao := 1 - m.OcclusionStrength*(1-float32(sample(assets.SlotOcclusion).R)/255)
	l := mgl32.Vec3{-.45, .6, .66}.Normalize()
	h := l.Add(mgl32.Vec3{0, 0, 1}).Normalize()
	diffuse := .25*ao + .75*max(0, n.Dot(l))
	spec := float32(math.Pow(float64(max(0, n.Dot(h))), float64(2+96*(1-rough)*(1-rough))))
	channel := func(i int, c, e byte) byte {
		tint := m.BaseColor[i] * material.Linear(c)
		reflected := tint*diffuse*(1-.65*metal) + spec*(.04*(1-metal)+metal*tint)
		return material.SRGB(reflected + m.Emissive[i]*material.Linear(e))
	}
	emit := sample(assets.SlotEmissive)
	return color.NRGBA{channel(0, base.R, emit.R), channel(1, base.G, emit.G), channel(2, base.B, emit.B), a}
}
