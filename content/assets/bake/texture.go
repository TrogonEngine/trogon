package bake

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // registers the JPEG decoder for image.Decode
	_ "image/png"  // registers the PNG decoder for image.Decode
	"strings"

	"github.com/trogonengine/trogon/content/assets/bake/bc"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/texcodec"
)

// TextureSettings are the import settings of a texture, in its .meta
// "settings" object.
type TextureSettings struct {
	// ColorSpace is "srgb" (albedo, emissive; the default) or "linear"
	// (normal, roughness, metallic, occlusion and other data maps).
	ColorSpace string `json:"color_space,omitempty"`
	// Compression is "auto" (the default), "none", one of the desktop
	// formats "bc1", "bc4", "bc5" and "bc7", or one of the mobile formats
	// "etc2", "eac-r11", "eac-rg11", "astc4x4", "astc6x6" and "astc8x8".
	// Auto picks BC5 for normal maps and BC7 otherwise on a desktop target
	// (decision 0003, option A), and on a mobile one ([MobileTarget]) EAC
	// RG11 for normal maps and ASTC 4x4 otherwise, or ETC2 on an "-etc2"
	// target. A format of the other family is baked as its counterpart
	// (bc1 and etc2, bc4 and eac-r11, bc5 and eac-rg11, bc7 and ASTC), so
	// one setting serves every target. BC1 is for opaque images: one with
	// alpha is baked as BC7.
	Compression string `json:"compression,omitempty"`
	// NormalMap marks a tangent-space normal map: linear, and with auto
	// compression stored as BC5 with Z reconstructed by the shader.
	NormalMap bool `json:"normal_map,omitempty"`
	// NoMips bakes mip 0 only.
	NoMips bool `json:"no_mips,omitempty"`
	// MaxSize halves the image until both edges fit; zero means the
	// limits table's maximum.
	MaxSize uint32 `json:"max_size,omitempty"`
	// Target is the delivery profile ([ImportContext.Target]). Importers
	// set it; it is not read from the .meta.
	Target string `json:"-"`
}

// MobileTarget reports whether a delivery profile is for mobile GPUs,
// which sample ETC2, EAC and ASTC instead of BC: "mobile", "android" and
// "ios", alone or followed by "-" and a variant ("android-etc2").
func MobileTarget(target string) bool {
	family, _, _ := strings.Cut(target, "-")
	switch family {
	case "mobile", "android", "ios":
		return true
	}
	return false
}

// etc2Target reports whether a mobile profile prefers ETC2 to ASTC, for
// OpenGL ES 3.0 devices without ASTC.
func etc2Target(target string) bool {
	return MobileTarget(target) && strings.HasSuffix(target, "-etc2")
}

// TextureImporter imports PNG, JPEG and AVIF files as [assets.Texture], and the
// files of Photoshop, Krita, Aseprite and other programs that write
// OpenRaster. Of those it takes the picture with all visible layers; the
// frames of an Aseprite animation lie side by side.
type TextureImporter struct{}

// Name implements [Importer].
func (TextureImporter) Name() string { return "texture" }

// Version implements [Importer]. Bump it whenever the output changes.
func (TextureImporter) Version() int { return 3 }

// Extensions implements [Importer].
func (TextureImporter) Extensions() []string {
	return []string{".png", ".jpg", ".jpeg", ".avif", ".basis", ".psd", ".psb", ".kra", ".ora", ".aseprite", ".ase"}
}

// Import implements [Importer].
func (TextureImporter) Import(ctx context.Context, in *ImportContext) error {
	var s TextureSettings
	if err := in.DecodeSettings(&s); err != nil {
		return err
	}
	s.Target = in.Target
	var c codecs
	defer c.close()
	rgba, w, h, err := decodeImage(ctx, &c, in.Source, in.Limits)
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

// DecodeImage decodes a PNG, JPEG, AVIF, Photoshop, Krita, OpenRaster, Aseprite or Basis
// image into tightly packed, non-premultiplied RGBA8. It checks the
// dimensions against the limits before decoding the pixels (§15.15).
func DecodeImage(data []byte, lim assets.Limits) (rgba []byte, w, h int, err error) {
	var c codecs
	defer c.close()
	return decodeImage(context.Background(), &c, data, lim)
}

func decodeImage(ctx context.Context, c *codecs, data []byte, lim assets.Limits) (rgba []byte, w, h int, err error) {
	if bytes.HasPrefix(data, []byte("sB")) {
		return decodeBasisFile(ctx, c, data, lim)
	}
	if IsAVIF(data) {
		return decodeAVIF(ctx, c, data, lim)
	}
	if isBasis(data) {
		return decodeBasis(ctx, c, data, lim)
	}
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
	if ok && n.Stride == 4*b.Dx() && b.Min == (image.Point{}) {
		return n, nil
	}
	n = image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	// Package draw multiplies by alpha, which loses the colour under
	// transparent texels. Mips and filtering need it.
	switch img := img.(type) {
	case *image.NRGBA64:
		for y := range b.Dy() {
			row := n.Pix[y*n.Stride:][:n.Stride]
			for i := range row {
				row[i] = img.Pix[y*img.Stride+2*i] // the high byte
			}
		}
	case *image.Paletted:
		palette := make([]color.NRGBA, len(img.Palette))
		for i, c := range img.Palette {
			palette[i] = color.NRGBAModel.Convert(c).(color.NRGBA)
		}
		for y := range b.Dy() {
			for x := range b.Dx() {
				n.SetNRGBA(x, y, palette[img.Pix[y*img.Stride+x]])
			}
		}
	default:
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
	format, err := pickFormat(s, srgb, opaque(rgba))
	if err != nil {
		return nil, nil, err
	}
	if b := int(format.BlockSize()); w%b != 0 || h%b != 0 {
		// WebGPU needs a block-compressed texture's size to be whole
		// blocks. ASTC falls back to its 4x4 blocks where they fit.
		fallback := assets.TexRGBA8
		if format.ASTC() && w%4 == 0 && h%4 == 0 {
			fallback = assets.TexASTC4x4
		}
		if srgb {
			fallback = map[assets.TextureFormat]assets.TextureFormat{assets.TexRGBA8: assets.TexRGBA8SRGB, assets.TexASTC4x4: assets.TexASTC4x4SRGB}[fallback]
		}
		stored := "stored uncompressed"
		if fallback.Compressed() {
			stored = "stored as " + fallback.String()
		}
		warn = append(warn, fmt.Sprintf("%dx%d is not a multiple of %d; %s", w, h, b, stored))
		format = fallback
	} else if s.Compression == "bc1" && (format == assets.TexBC7 || format == assets.TexBC7SRGB) {
		warn = append(warn, "bc1 would lose the alpha; stored as "+format.String())
	}
	t := &assets.Texture{Name: name, Format: format, Width: uint32(w), Height: uint32(h)}
	if (format == assets.TexBC5 || format == assets.TexEACRG11) && s.NormalMap {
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
		if format.BC() {
			if mip, err = bc.Encode(format, rgba, w, h); err != nil {
				return nil, nil, err
			}
		} else if format.Compressed() {
			if mip, err = texcodec.Encode(format.GFX(), rgba, w, h); err != nil {
				return nil, nil, err
			}
		} else {
			mip = append([]byte(nil), rgba...)
		}
		t.Mips = append(t.Mips, mip)
	}
	return t, warn, t.Validate(lim)
}

// pickFormat returns the format the settings ask for on their target. An
// opaque image takes ETC2 without alpha, and only an opaque one BC1.
func pickFormat(s TextureSettings, srgb, opaque bool) (assets.TextureFormat, error) {
	pick := func(linear, color assets.TextureFormat) assets.TextureFormat {
		if srgb {
			return color
		}
		return linear
	}
	etc2, bc1 := pick(assets.TexETC2RGBA8, assets.TexETC2RGBA8SRGB), pick(assets.TexBC7, assets.TexBC7SRGB)
	if opaque {
		bc1 = pick(assets.TexBC1, assets.TexBC1SRGB)
		etc2 = pick(assets.TexETC2RGB8, assets.TexETC2RGB8SRGB)
	}
	mobile := MobileTarget(s.Target)
	// Each setting names a desktop and a mobile format.
	var desktop, phone assets.TextureFormat
	switch s.Compression {
	case "", "auto":
		switch {
		case s.NormalMap:
			desktop, phone = assets.TexBC5, assets.TexEACRG11
		case etc2Target(s.Target):
			desktop, phone = pick(assets.TexBC7, assets.TexBC7SRGB), etc2
		default:
			desktop, phone = pick(assets.TexBC7, assets.TexBC7SRGB), pick(assets.TexASTC4x4, assets.TexASTC4x4SRGB)
		}
	case "none":
		desktop = pick(assets.TexRGBA8, assets.TexRGBA8SRGB)
		phone = desktop
	case "bc1", "etc2":
		desktop, phone = bc1, etc2
	case "bc4", "eac-r11":
		desktop, phone = assets.TexBC4, assets.TexEACR11
	case "bc5", "eac-rg11":
		desktop, phone = assets.TexBC5, assets.TexEACRG11
	case "bc7", "astc4x4":
		desktop, phone = pick(assets.TexBC7, assets.TexBC7SRGB), pick(assets.TexASTC4x4, assets.TexASTC4x4SRGB)
	case "astc6x6":
		desktop, phone = pick(assets.TexBC7, assets.TexBC7SRGB), pick(assets.TexASTC6x6, assets.TexASTC6x6SRGB)
	case "astc8x8":
		desktop, phone = pick(assets.TexBC7, assets.TexBC7SRGB), pick(assets.TexASTC8x8, assets.TexASTC8x8SRGB)
	default:
		return 0, fmt.Errorf("%w: compression %q", assets.ErrUnsupported, s.Compression)
	}
	if mobile {
		return phone, nil
	}
	return desktop, nil
}

// opaque reports whether every texel of an RGBA8 image has alpha 255.
func opaque(rgba []byte) bool {
	for i := 3; i < len(rgba); i += 4 {
		if rgba[i] != 255 {
			return false
		}
	}
	return true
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
