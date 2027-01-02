package bake

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"

	"github.com/trogonengine/trogon/content/assets/bake/bc"
	"github.com/trogonengine/trogon/content/assets/bake/ktx2"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/texcodec"
)

// KTX2Importer imports KTX 2.0 files (package ktx2) as [assets.Texture].
// A file whose format the target samples (BC on a desktop target, ETC2,
// EAC or ASTC on a mobile one, RGBA8 anywhere) keeps its levels as they
// are when the settings leave compression on "auto", its size fits max_size
// and is whole blocks, which the GPU needs. Otherwise, and when the file
// asks for its mip levels to be generated (a level count of 0), its top
// level is decoded and baked under the settings like a .png, so a file
// made for one platform still serves another. Its settings are
// [TextureSettings]; the colour space comes from the file.
type KTX2Importer struct{}

// Name implements [Importer].
func (KTX2Importer) Name() string { return "ktx2" }

// Version implements [Importer]. Bump it whenever the output changes.
func (KTX2Importer) Version() int { return 4 }

// Extensions implements [Importer].
func (KTX2Importer) Extensions() []string { return []string{".ktx2"} }

// Import implements [Importer].
func (KTX2Importer) Import(ctx context.Context, in *ImportContext) error {
	var s TextureSettings
	if err := in.DecodeSettings(&s); err != nil {
		return err
	}
	s.Target = in.Target
	t, warn, err := importKTX2(ctx, in.Path, in.Source, s, in.Limits)
	for _, m := range warn {
		in.warnings = append(in.warnings, Warning{Code: TextureSettingsWarning, Element: "texture", Reason: m, Action: "Review the KTX2 file's format and the compression settings in the sidecar."})
	}
	if err != nil {
		return err
	}
	in.Emit("", t)
	return nil
}

// ImportKTX2 turns a KTX 2.0 file into a baked texture for the settings'
// target (see [KTX2Importer]). A two-channel file (BC5, EAC RG11) is a
// normal map only when the settings say so.
func ImportKTX2(name string, data []byte, s TextureSettings, lim assets.Limits) (*assets.Texture, []string, error) {
	return importKTX2(context.Background(), name, data, s, lim)
}

func importKTX2(ctx context.Context, name string, data []byte, s TextureSettings, lim assets.Limits) (*assets.Texture, []string, error) {
	if isBasis(data) {
		var c codecs
		defer c.close()
		rgba, w, h, err := decodeBasis(ctx, &c, data, lim)
		if err != nil {
			return nil, nil, err
		}
		off := uint64(binary.LittleEndian.Uint32(data[48:]))
		if off+14 >= uint64(len(data)) {
			return nil, nil, corrupt("invalid Basis data format descriptor")
		}
		if s.ColorSpace == "" && data[off+14] == 1 {
			s.ColorSpace = "linear"
		}
		return BakeTexture(name, rgba, w, h, s, lim)
	}
	t, err := ktx2.ReadTexture(name, data, lim)
	if err != nil {
		return nil, nil, err
	}
	maxSize, block := lim.MaxTextureSize, t.Format.BlockSize()
	if s.MaxSize > 0 {
		maxSize = min(maxSize, s.MaxSize)
	}
	fits := len(t.Mips) <= lim.MaxMips && max(t.Width, t.Height) <= maxSize && t.Width%block == 0 && t.Height%block == 0
	suits := keep(t.Format, s)
	generate := binary.LittleEndian.Uint32(data[40:]) == 0 && !s.NoMips
	if suits && fits && !generate {
		if s.NormalMap && (t.Format == assets.TexBC5 || t.Format == assets.TexEACRG11) {
			t.Flags |= assets.TexNormalXY
		}
		if err := t.Validate(lim); err != nil {
			return nil, nil, err
		}
		return t, nil, nil
	}
	// Re-bake from the top level.
	rgba, err := decodeLevel(t.Format, t.Mips[0], int(t.Width), int(t.Height))
	if err != nil {
		return nil, nil, err
	}
	if s.NormalMap && (t.Format == assets.TexBC5 || t.Format == assets.TexEACRG11) {
		fillNormalZ(rgba)
	}
	if s.ColorSpace == "" && !t.Format.SRGB() {
		s.ColorSpace = "linear"
	}
	if s.Compression == "" || s.Compression == "auto" {
		// The file's own kind of compression, in the target's family.
		s.Compression = compressionOf(t.Format)
	}
	out, warn, err := BakeTexture(name, rgba, int(t.Width), int(t.Height), s, lim)
	if err == nil && t.Format.Compressed() && suits {
		warn = append(warn, fmt.Sprintf("%s of %dx%d decoded and stored as %s of %dx%d", t.Format, t.Width, t.Height, out.Format, out.Width, out.Height))
	} else if err == nil && t.Format.Compressed() {
		warn = append(warn, fmt.Sprintf("%s does not suit target %q; decoded and re-encoded", t.Format, s.Target))
	}
	return out, warn, err
}

// fillNormalZ works out the blue channel of a normal map that was stored as
// X and Y only.
func fillNormalZ(rgba []byte) {
	for i := 0; i+3 < len(rgba); i += 4 {
		x, y := float64(rgba[i])/127.5-1, float64(rgba[i+1])/127.5-1
		z := math.Sqrt(max(0, 1-float64(x*x)-float64(y*y)))
		rgba[i+2] = uint8(math.Round(float64(127.5*z) + 127.5))
	}
}

// compressionOf names the setting that bakes as f or its counterpart.
func compressionOf(f assets.TextureFormat) string {
	switch f {
	case assets.TexBC1, assets.TexBC1SRGB, assets.TexETC2RGB8, assets.TexETC2RGB8SRGB:
		return "etc2"
	case assets.TexBC4, assets.TexEACR11:
		return "bc4"
	case assets.TexBC5, assets.TexEACRG11:
		return "bc5"
	case assets.TexBC7, assets.TexBC7SRGB, assets.TexASTC4x4, assets.TexASTC4x4SRGB, assets.TexETC2RGBA8, assets.TexETC2RGBA8SRGB:
		return "astc4x4"
	case assets.TexASTC6x6, assets.TexASTC6x6SRGB:
		return "astc6x6"
	case assets.TexASTC8x8, assets.TexASTC8x8SRGB:
		return "astc8x8"
	}
	return "none"
}

// keep reports whether a file's format can be used as it is.
func keep(f assets.TextureFormat, s TextureSettings) bool {
	if s.Compression != "" && s.Compression != "auto" {
		return false
	}
	if MobileTarget(s.Target) {
		return !f.BC()
	}
	return !f.ETC2() && !f.ASTC()
}

func decodeLevel(f assets.TextureFormat, data []byte, w, h int) ([]byte, error) {
	switch {
	case f.BC():
		return bc.Decode(f, data, w, h)
	case f.Compressed():
		return texcodec.Decode(f.GFX(), w, h, data)
	}
	return data, nil
}
