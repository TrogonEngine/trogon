package assets

import "fmt"

// TextureFormatVersion is the version of the baked texture format.
const TextureFormatVersion = 1

// Texture chunk tags. A texture has one ChunkTextureMip per mip level,
// largest first, each 64-byte aligned so it can be uploaded in place.
var (
	ChunkTextureHeader = TagOf("TEXH")
	ChunkTextureMip    = TagOf("MIPS")
)

// TextureFormat is the texel format of a baked texture.
//
// Decision 0003 (GPU texture compression) is open; this follows its
// working assumption, option A: BC1, BC4 and BC5, plus BC7 encoded in one
// mode only (mode 6). The uncompressed RGBA8 formats stay available,
// chosen per texture by import settings, and a loader can decode BC to
// RGBA8 for a device without BC support, so option B remains a settings
// change rather than a format change.
type TextureFormat uint8

// Texture formats. The values are stored in baked files and never change.
const (
	TexInvalid    TextureFormat = 0
	TexRGBA8      TextureFormat = 1 // 8-bit RGBA, linear
	TexRGBA8SRGB  TextureFormat = 2 // 8-bit RGBA, sRGB colour, linear alpha
	TexBC1        TextureFormat = 3 // BC1 RGB(A), linear
	TexBC1SRGB    TextureFormat = 4 // BC1, sRGB
	TexBC4        TextureFormat = 5 // BC4 single channel (R), unsigned
	TexBC5        TextureFormat = 6 // BC5 two channels (RG), unsigned
	TexBC7        TextureFormat = 7 // BC7 RGBA, linear
	TexBC7SRGB    TextureFormat = 8 // BC7, sRGB
	numTexFormats               = 9
)

// Valid reports whether f is a known format.
func (f TextureFormat) Valid() bool { return f > TexInvalid && f < numTexFormats }

func (f TextureFormat) String() string {
	switch f {
	case TexRGBA8:
		return "rgba8"
	case TexRGBA8SRGB:
		return "rgba8-srgb"
	case TexBC1:
		return "bc1"
	case TexBC1SRGB:
		return "bc1-srgb"
	case TexBC4:
		return "bc4"
	case TexBC5:
		return "bc5"
	case TexBC7:
		return "bc7"
	case TexBC7SRGB:
		return "bc7-srgb"
	}
	return fmt.Sprintf("TextureFormat(%d)", uint8(f))
}

// Compressed reports whether f is a 4x4 block-compressed format.
func (f TextureFormat) Compressed() bool { return f >= TexBC1 && f < numTexFormats }

// SRGB reports whether f stores sRGB-encoded colour.
func (f TextureFormat) SRGB() bool { return f == TexRGBA8SRGB || f == TexBC1SRGB || f == TexBC7SRGB }

// BlockBytes returns the size of one 4x4 block of a compressed format, or
// of one texel of an uncompressed one.
func (f TextureFormat) BlockBytes() int {
	switch f {
	case TexRGBA8, TexRGBA8SRGB:
		return 4
	case TexBC1, TexBC1SRGB, TexBC4:
		return 8
	case TexBC5, TexBC7, TexBC7SRGB:
		return 16
	}
	return 0
}

// MipBytes returns the size of one mip level of w by h texels.
func (f TextureFormat) MipBytes(w, h uint32) int64 {
	if f.Compressed() {
		return int64((w+3)/4) * int64((h+3)/4) * int64(f.BlockBytes())
	}
	return int64(w) * int64(h) * int64(f.BlockBytes())
}

// RowBytes returns the bytes of one row of texels, or of one row of blocks
// for a compressed format: the bytes-per-row of an upload.
func (f TextureFormat) RowBytes(w uint32) int {
	if f.Compressed() {
		return int((w+3)/4) * f.BlockBytes()
	}
	return int(w) * f.BlockBytes()
}

// Uncompressed returns the RGBA8 format a block format decodes to.
func (f TextureFormat) Uncompressed() TextureFormat {
	if f.SRGB() {
		return TexRGBA8SRGB
	}
	return TexRGBA8
}

// TextureFlags describe how a texture's channels are to be read.
type TextureFlags uint8

// Texture flags.
const (
	// TexNormalXY marks a tangent-space normal map that stores only X and Y
	// in R and G, remapped to [0,1]. The shader reconstructs
	// Z = sqrt(1 - x² - y²). BC5 normal maps always carry it.
	TexNormalXY TextureFlags = 1 << iota
	texFlagsEnd
)

// Texture is a baked 2D texture with its mip chain, largest level first.
// Mips are generated at bake time; albedo and emissive maps are sRGB, data
// maps linear (§6, rule U8).
type Texture struct {
	Name   string
	Format TextureFormat
	Flags  TextureFlags
	Width  uint32 // of mip 0
	Height uint32
	Mips   [][]byte
}

// Kind returns [KindTexture].
func (*Texture) Kind() Kind { return KindTexture }

// MipSize returns the dimensions of mip level i.
func (t *Texture) MipSize(i int) (w, h uint32) {
	return max(t.Width>>i, 1), max(t.Height>>i, 1)
}

// GPUBytes returns the size of every mip level, what the texture costs in
// VRAM.
func (t *Texture) GPUBytes() int64 {
	var n int64
	for i := range t.Mips {
		w, h := t.MipSize(i)
		n += t.Format.MipBytes(w, h)
	}
	return n
}

// DropMips returns a texture without its n largest mip levels, keeping at
// least one. The mip data is shared with t. Streaming uses it to stay
// under the VRAM budget (§6).
func (t *Texture) DropMips(n int) *Texture {
	n = min(max(n, 0), len(t.Mips)-1)
	if n <= 0 {
		return t
	}
	c := *t
	c.Width, c.Height = t.MipSize(n)
	c.Mips = t.Mips[n:]
	return &c
}

// MaxMips returns the length of a full mip chain for w by h.
func MaxMips(w, h uint32) int {
	n := 1
	for w > 1 || h > 1 {
		w, h = max(w/2, 1), max(h/2, 1)
		n++
	}
	return n
}

// Validate checks the texture's format, dimensions and mip sizes.
func (t *Texture) Validate(lim Limits) error {
	switch {
	case !t.Format.Valid():
		return fmt.Errorf("%w: texture %q has format %d", ErrCorrupt, t.Name, t.Format)
	case t.Flags >= texFlagsEnd:
		return fmt.Errorf("%w: texture %q has flags %#x", ErrCorrupt, t.Name, t.Flags)
	case t.Width == 0 || t.Height == 0:
		return fmt.Errorf("%w: texture %q is %dx%d", ErrCorrupt, t.Name, t.Width, t.Height)
	case t.Width > lim.MaxTextureSize || t.Height > lim.MaxTextureSize:
		return fmt.Errorf("%w: texture %q is %dx%d (limit %d)", ErrLimit, t.Name, t.Width, t.Height, lim.MaxTextureSize)
	case len(t.Mips) == 0 || len(t.Mips) > min(lim.MaxMips, MaxMips(t.Width, t.Height)):
		return fmt.Errorf("%w: texture %q has %d mips", ErrCorrupt, t.Name, len(t.Mips))
	}
	for i, m := range t.Mips {
		w, h := t.MipSize(i)
		if int64(len(m)) != t.Format.MipBytes(w, h) {
			return fmt.Errorf("%w: texture %q mip %d has %d bytes, want %d", ErrCorrupt, t.Name, i, len(m), t.Format.MipBytes(w, h))
		}
	}
	return nil
}

// EncodeTexture returns the bake container of t under guid.
func EncodeTexture(guid GUID, t *Texture) []byte {
	c := &Container{Kind: KindTexture, FormatVersion: TextureFormatVersion, GUID: guid}
	var h enc
	h.u8(uint8(t.Format))
	h.u8(uint8(t.Flags))
	h.u8(uint8(len(t.Mips)))
	h.u8(0)
	h.u32(t.Width)
	h.u32(t.Height)
	h.str(t.Name)
	c.Add(ChunkTextureHeader, h.b)
	for _, m := range t.Mips {
		c.Add(ChunkTextureMip, m)
	}
	return c.Encode()
}

// DecodeTexture decodes a texture container and validates the texture. The
// mip data aliases b.
func DecodeTexture(b []byte, lim Limits) (GUID, *Texture, error) {
	c, err := decodeKind(b, lim, KindTexture, TextureFormatVersion)
	if err != nil {
		return GUID{}, nil, err
	}
	t, err := textureFromContainer(c, lim)
	return c.GUID, t, err
}

func textureFromContainer(c *Container, lim Limits) (*Texture, error) {
	hb, err := c.MustChunk(ChunkTextureHeader)
	if err != nil {
		return nil, err
	}
	h := dec{b: hb, maxStr: lim.MaxStringBytes}
	t := &Texture{Format: TextureFormat(h.u8()), Flags: TextureFlags(h.u8())}
	mips := int(h.u8())
	h.u8()
	t.Width, t.Height = h.u32(), h.u32()
	t.Name = h.str()
	h.end()
	if h.err != nil {
		return nil, h.err
	}
	for _, ch := range c.Chunks {
		if ch.Tag == ChunkTextureMip {
			t.Mips = append(t.Mips, ch.Data)
		}
	}
	if len(t.Mips) != mips {
		return nil, fmt.Errorf("%w: texture header says %d mips, found %d", ErrCorrupt, mips, len(t.Mips))
	}
	if err := t.Validate(lim); err != nil {
		return nil, err
	}
	return t, nil
}
