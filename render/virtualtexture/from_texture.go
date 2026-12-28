package virtualtexture

import (
	"fmt"
	"image"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/bc"
)

// FromTexture pages a square baked base-color map. The cache borrows the mip
// bytes for its lifetime. Only blocks intersecting the requested tile and
// its filtering border are decoded, even for a single-level source.
func FromTexture(t *gfx.TextureData, tile, side int) (*Cache, error) {
	return fromTexture(t, tile, side, false)
}

// FromRepeatingTexture matches the standard material sampler at texture
// seams. The outer filter border reads from the opposite image edge.
func FromRepeatingTexture(t *gfx.TextureData, tile, side int) (*Cache, error) {
	return fromTexture(t, tile, side, true)
}

func fromTexture(t *gfx.TextureData, tile, side int, repeat bool) (*Cache, error) {
	return FromMaterial(t, nil, nil, tile, side, repeat)
}

func textureSource(t *gfx.TextureData, tile int, repeat, srgb bool) (Source, error) {
	if t == nil || tile < 1 || tile > 2048 || t.Width != t.Height || t.Width == 0 || t.Width%uint32(tile) != 0 || len(t.Mips) == 0 ||
		t.Format.IsSRGB() != srgb || !(t.Format == gfx.FormatRGBA8UnormSRGB || t.Format == gfx.FormatRGBA8Unorm || t.Format.IsCompressed()) {
		return nil, fmt.Errorf("virtualtexture: expected a square tiled map with matching color space")
	}
	for i, m := range t.Mips {
		if uint64(len(m)) != gfx.LevelBytes(t.Format, t.Width, t.Height, uint32(i)) {
			return nil, fmt.Errorf("virtualtexture: invalid mip %d size", i)
		}
	}
	data := *t
	var rows *image.NRGBA
	return func(p Page, dst *image.NRGBA) error {
		level := min(p.Mip, len(data.Mips)-1)
		size := int(data.Width) >> level
		scale := 1 << (p.Mip - level)
		src := data.Mips[level]
		// Only linear detail maps use the four-tap fallback. Authored
		// mips remain exact and sRGB colour keeps its original sampling.
		if !srgb && scale > 1 {
			if rows == nil {
				rows = image.NewNRGBA(image.Rect(0, 0, 2*(tile+2), 2))
			}
			return filterDetail(data.Format, src, size, tile, scale, repeat, p, dst, rows)
		}
		coord := func(page, i int) int {
			x := (page*tile+i)*scale + scale/2
			if repeat {
				return (x + size) % size
			}
			return min(size-1, max(0, x))
		}
		if data.Format.IsCompressed() {
			return bc.SampleGrid(data.Format, size, src, dst, func(i int) int { return coord(p.X, i) }, func(i int) int { return coord(p.Y, i) })
		}
		for y := -1; y <= tile; y++ {
			row := coord(p.Y, y) * size
			for x := -1; x <= tile; x++ {
				s := 4 * (row + coord(p.X, x))
				copy(dst.Pix[dst.PixOffset(x, y):], src[s:s+4])
			}
		}
		return nil
	}, nil
}

// filterDetail averages two symmetric samples on each axis. The first
// missing mip is an exact 2x2 box. Wider footprints keep the same bound
// on work per page, including compressed textures and the pinned root.
// Clamp or wrap before expanding so border samples match adjacent pages.
func filterDetail(format gfx.TextureFormat, src []byte, size, tile, scale int, repeat bool, p Page, dst, rows *image.NRGBA) error {
	if format.IsCompressed() && !format.IsBC() {
		// These codecs decode a whole level. Do that once, not per row.
		decoded, err := bc.Decode(format, uint32(size), uint32(size), src)
		if err != nil {
			return err
		}
		src = decoded
	}
	side := size / scale
	coord := func(i, tap int) int {
		if repeat {
			i = (i + side) % side
		} else {
			i = min(side-1, max(0, i))
		}
		offset := scale / 4
		if tap != 0 {
			offset = scale - 1 - offset
		}
		return i*scale + offset
	}
	xAt := func(x int) int { return coord(p.X*tile+x/2-1, x%2) }
	for y := -1; y <= tile; y++ {
		yAt := func(j int) int { return coord(p.Y*tile+y, j) }
		if format.IsBC() {
			if err := bc.SampleGrid(format, size, src, rows, xAt, yAt); err != nil {
				return err
			}
		} else {
			for j := range 2 {
				row := yAt(j) * size
				for i := range rows.Rect.Dx() {
					off := 4 * (row + xAt(i))
					copy(rows.Pix[j*rows.Stride+4*i:], src[off:off+4])
				}
			}
		}
		for x := -1; x <= tile; x++ {
			top := rows.Pix[8*(x+1):]
			bottom := top[rows.Stride:]
			out := dst.Pix[dst.PixOffset(x, y):]
			for k := range 4 {
				sum := int(top[k]) + int(top[k+4]) + int(bottom[k]) + int(bottom[k+4])
				out[k] = byte((sum + 2) / 4)
			}
		}
	}
	return nil
}

// FromMaterial shares page addresses, borders and evictions across sRGB
// colour and linear normal XY, roughness G and metallic B maps.
func FromMaterial(t, normal, mr *gfx.TextureData, tile, side int, repeat bool) (*Cache, error) {
	base, err := textureSource(t, tile, repeat, true)
	if err != nil {
		return nil, err
	}
	cfg := Config{Tile: tile, Side: side, Pages: int(t.Width) / tile, Read: base}
	if normal == nil && mr == nil {
		c, err := New(cfg)
		if err == nil {
			c.repeat = repeat
		}
		return c, err
	}
	var sources [2]Source
	for i, src := range []*gfx.TextureData{normal, mr} {
		if src == nil {
			continue
		}
		if src.Width != t.Width {
			return nil, fmt.Errorf("virtualtexture: mismatched detail size")
		}
		sources[i], err = textureSource(src, tile, repeat, false)
		if err != nil {
			return nil, err
		}
	}
	packed := image.NewNRGBA(image.Rect(-1, -1, tile+1, tile+1))
	tmp := image.NewNRGBA(packed.Rect)
	cfg.Read = func(p Page, dst *image.NRGBA) error {
		if err := base(p, dst); err != nil {
			return err
		}
		for i := 0; i < len(packed.Pix); i += 4 {
			copy(packed.Pix[i:], []byte{128, 128, 255, 255})
		}
		for k, read := range sources {
			if read == nil {
				continue
			}
			if err := read(p, tmp); err != nil {
				return err
			}
			for i := 0; i < len(tmp.Pix); i += 4 {
				j := i + 2*k
				packed.Pix[j], packed.Pix[j+1] = tmp.Pix[i+k], tmp.Pix[i+k+1]
			}
		}
		return nil
	}
	c, err := New(cfg)
	if err != nil {
		return nil, err
	}
	c.repeat, c.flat = repeat, normal == nil
	c.detailScratch = packed
	c.detail = texture("virtual.detail", int(c.atlas.Width), gfx.FormatRGBA8Unorm)
	c.store(0)
	return c, nil
}
