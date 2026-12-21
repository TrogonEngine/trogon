package bake

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg" // registers the JPEG decoder for image.Decode
	_ "image/png"  // registers the PNG decoder for image.Decode

	"github.com/trogonengine/assets/bake/bc"
	"github.com/trogonengine/core/contracts/assets"
)

// TextureSettings are the import settings of a texture, in its .meta
// "settings" object.
type TextureSettings struct {
	// ColorSpace is "srgb" (albedo, emissive; the default) or "linear"
	// (normal, roughness, metallic, occlusion and other data maps).
	ColorSpace string `json:"color_space,omitempty"`
	// Compression is "auto" (the default), "none", "bc1", "bc4", "bc5" or
	// "bc7". Auto picks BC5 for normal maps and BC7 otherwise (decision
	// 0003, option A).
	Compression string `json:"compression,omitempty"`
	// NormalMap marks a tangent-space normal map: linear, and with auto
	// compression stored as BC5 with Z reconstructed by the shader.
	NormalMap bool `json:"normal_map,omitempty"`
	// NoMips bakes mip 0 only.
	NoMips bool `json:"no_mips,omitempty"`
	// MaxSize halves the image until both edges fit; zero means the
	// limits table's maximum.
	MaxSize uint32 `json:"max_size,omitempty"`
}

// TextureImporter imports PNG and JPEG files as [assets.Texture], and the
// files of Photoshop, Krita, Aseprite and other programs that write
// OpenRaster. Of those it takes the picture with all visible layers; the
// frames of an Aseprite animation lie side by side.
type TextureImporter struct{}

// Name implements [Importer].
func (TextureImporter) Name() string { return "texture" }

// Version implements [Importer]. Bump it whenever the output changes.
func (TextureImporter) Version() int { return 1 }

// Extensions implements [Importer].
func (TextureImporter) Extensions() []string {
	return []string{".png", ".jpg", ".jpeg", ".psd", ".psb", ".kra", ".ora", ".aseprite", ".ase"}
}

// Import implements [Importer].
func (TextureImporter) Import(ctx context.Context, in *ImportContext) error {
	var s TextureSettings
	if err := in.DecodeSettings(&s); err != nil {
		return err
	}
	rgba, w, h, err := DecodeImage(in.Source, in.Limits)
	if err != nil {
		return err
	}
	t, warn, err := BakeTexture(in.Path, rgba, w, h, s, in.Limits)
	for _, m := range warn {
		in.warnings = append(in.warnings, Warning{Code: TextureSettingsWarning, Element: "texture", Reason: m, Action: "Review texture dimensions and compression settings in the sidecar."})
	}
	if err != nil {
		return err
	}
	in.Emit("", t)
	return nil
}

// DecodeImage decodes a PNG, JPEG, Photoshop, Krita, OpenRaster or Aseprite
// image into tightly packed, non-premultiplied RGBA8. It checks the
// dimensions against the limits before decoding the pixels (§15.15).
func DecodeImage(data []byte, lim assets.Limits) (rgba []byte, w, h int, err error) {
	decode := paintFormat(data)
	if decode == nil {
		decode = decodeStandard
	}
	img, err := decode(data, lim)
	if err != nil {
		return nil, 0, 0, err
	}
	return img.Pix, img.Rect.Dx(), img.Rect.Dy(), nil
}

// decodeStandard decodes the formats that package image knows.
func decodeStandard(data []byte, lim assets.Limits) (*image.NRGBA, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		if bytes.HasPrefix(data, []byte("version https://git-lfs")) {
			return nil, fmt.Errorf("%w: a Git LFS pointer, not image data; run git lfs pull", assets.ErrUnsupported)
		}
		return nil, fmt.Errorf("%w: %v", assets.ErrCorrupt, err)
	}
	// Sources may be up to twice the baked limit: bake halves them to fit.
	if err := checkSize(format, cfg.Width, cfg.Height, lim); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", assets.ErrCorrupt, err)
	}
	b := img.Bounds()
	n, ok := img.(*image.NRGBA)
	if !ok || n.Stride != 4*b.Dx() || b.Min != (image.Point{}) {
		n = image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(n, n.Bounds(), img, b.Min, draw.Src)
	}
	return n, nil
}

// BakeTexture builds a baked texture from RGBA8 pixels: scaled to fit,
// with a box-filtered mip chain (averaged in linear light for sRGB), then
// compressed as the settings say. Integer arithmetic only, so the output is
// the same on every CPU. It returns warnings for settings it could not
// honour.
func BakeTexture(name string, rgba []byte, w, h int, s TextureSettings, lim assets.Limits) (*assets.Texture, []string, error) {
	var warn []string
	srgb := s.ColorSpace != "linear" && !s.NormalMap
	if s.ColorSpace != "" && s.ColorSpace != "srgb" && s.ColorSpace != "linear" {
		return nil, nil, fmt.Errorf("%w: color_space %q", assets.ErrUnsupported, s.ColorSpace)
	}
	maxSize := lim.MaxTextureSize
	if s.MaxSize > 0 {
		maxSize = min(maxSize, s.MaxSize)
	}
	for uint32(w) > maxSize || uint32(h) > maxSize {
		rgba, w, h = halve(rgba, w, h, srgb)
	}
	format, err := pickFormat(s, srgb)
	if err != nil {
		return nil, nil, err
	}
	if format.Compressed() && (w%4 != 0 || h%4 != 0) {
		// WebGPU needs a block-compressed texture's size to be whole
		// blocks.
		warn = append(warn, fmt.Sprintf("%dx%d is not a multiple of 4; stored uncompressed", w, h))
		if srgb {
			format = assets.TexRGBA8SRGB
		} else {
			format = assets.TexRGBA8
		}
	}
	t := &assets.Texture{Name: name, Format: format, Width: uint32(w), Height: uint32(h)}
	if format == assets.TexBC5 && s.NormalMap {
		t.Flags |= assets.TexNormalXY
	}
	levels := 1
	if !s.NoMips {
		levels = min(assets.MaxMips(uint32(w), uint32(h)), lim.MaxMips)
	}
	for i := range levels {
		if i > 0 {
			rgba, w, h = halve(rgba, w, h, srgb)
		}
		var mip []byte
		if format.Compressed() {
			if mip, err = bc.Encode(format, rgba, w, h); err != nil {
				return nil, nil, err
			}
		} else {
			mip = append([]byte(nil), rgba...)
		}
		t.Mips = append(t.Mips, mip)
	}
	return t, warn, t.Validate(lim)
}

func pickFormat(s TextureSettings, srgb bool) (assets.TextureFormat, error) {
	switch s.Compression {
	case "", "auto":
		switch {
		case s.NormalMap:
			return assets.TexBC5, nil
		case srgb:
			return assets.TexBC7SRGB, nil
		}
		return assets.TexBC7, nil
	case "none":
		if srgb {
			return assets.TexRGBA8SRGB, nil
		}
		return assets.TexRGBA8, nil
	case "bc1":
		if srgb {
			return assets.TexBC1SRGB, nil
		}
		return assets.TexBC1, nil
	case "bc4":
		return assets.TexBC4, nil
	case "bc5":
		return assets.TexBC5, nil
	case "bc7":
		if srgb {
			return assets.TexBC7SRGB, nil
		}
		return assets.TexBC7, nil
	}
	return 0, fmt.Errorf("%w: compression %q", assets.ErrUnsupported, s.Compression)
}

// halve returns the next mip level: each texel is the average of the 2x2
// texels above it (1x2 or 2x1 at an odd edge). Colour channels of sRGB
// images are averaged in linear light; alpha and linear images directly.
func halve(src []byte, w, h int, srgb bool) ([]byte, int, int) {
	nw, nh := max(w/2, 1), max(h/2, 1)
	dst := make([]byte, 4*nw*nh)
	for y := range nh {
		y0, y1 := min(2*y, h-1), min(2*y+1, h-1)
		for x := range nw {
			x0, x1 := min(2*x, w-1), min(2*x+1, w-1)
			p := [4]int{4 * (y0*w + x0), 4 * (y0*w + x1), 4 * (y1*w + x0), 4 * (y1*w + x1)}
			for c := range 4 {
				if srgb && c < 3 {
					sum := 0
					for _, o := range p {
						sum += toLinear(src[o+c])
					}
					dst[4*(y*nw+x)+c] = toSRGB((sum + 2) / 4)
					continue
				}
				sum := 0
				for _, o := range p {
					sum += int(src[o+c])
				}
				dst[4*(y*nw+x)+c] = byte((sum + 2) / 4)
			}
		}
	}
	return dst, nw, nh
}
