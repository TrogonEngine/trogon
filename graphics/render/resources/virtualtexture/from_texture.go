package virtualtexture

import (
	"fmt"
	"image"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/media/bc"
)

// FromTexture pages a baked base-color map. The cache borrows the mip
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

// Extent is the side in level-zero texels of the square that the pages of a
// width x height map cover: the longer edge rounded up to a power of two of
// tiles. It is zero for a map that cannot be paged.
func Extent(width, height uint32, tile int) int {
	if tile < 1 || tile > 2048 || min(width, height) == 0 || uint64(max(width, height)) > uint64(tile)*4096 {
		return 0
	}
	extent := tile
	for extent < int(max(width, height)) {
		extent *= 2
	}
	return extent
}

func textureSource(t *gfx.TextureData, tile int, repeat, srgb bool) (Source, error) {
	if t == nil {
		return nil, fmt.Errorf("virtualtexture: missing source")
	}
	return sourceAt(t, tile, Extent(t.Width, t.Height, tile), repeat, srgb)
}

// sourceAt reads a map stretched over a page grid that is extent texels wide.
func sourceAt(t *gfx.TextureData, tile, extent int, repeat, srgb bool) (Source, error) {
	if extent == 0 || Extent(t.Width, t.Height, tile) == 0 || len(t.Mips) == 0 ||
		t.Format.IsSRGB() != srgb || !(t.Format == gfx.FormatRGBA8UnormSRGB || t.Format == gfx.FormatRGBA8Unorm || t.Format.IsCompressed()) {
		return nil, fmt.Errorf("virtualtexture: expected a tiled map with matching color space")
	}
	for i, m := range t.Mips {
		if uint64(len(m)) != gfx.LevelBytes(t.Format, t.Width, t.Height, uint32(i)) {
			return nil, fmt.Errorf("virtualtexture: invalid mip %d size", i)
		}
	}
	data := *t
	if int(data.Width) != extent || int(data.Height) != extent {
		return stretched(&data, tile, extent, repeat), nil
	}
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

// stretched resamples a map whose size differs from the page grid. An output
// texel blends two taps an axis: neighbours where the map is magnified, and
// the two halves of the footprint where a smaller mip is missing.
func stretched(data *gfx.TextureData, tile, extent int, repeat bool) Source {
	n := 2 * (tile + 2)
	var taps *image.NRGBA
	xs, ys := make([]int, n), make([]int, n)
	xw, yw := make([]float32, n), make([]float32, n)
	return func(p Page, dst *image.NRGBA) error {
		if taps == nil {
			taps = image.NewNRGBA(image.Rect(0, 0, n, n))
		}
		// The smallest mip that still has a texel for each output texel
		// along the longer edge.
		side := extent >> p.Mip
		level := 0
		for level+1 < len(data.Mips) && int(max(data.Width, data.Height))>>(level+1) >= side {
			level++
		}
		w, h := max(1, int(data.Width)>>level), max(1, int(data.Height)>>level)
		stretch(xs, xw, p.X*tile-1, side, w, repeat)
		stretch(ys, yw, p.Y*tile-1, side, h, repeat)
		src := data.Mips[level]
		if data.Format.IsCompressed() {
			if err := bc.SampleRectangle(data.Format, w, h, src, taps, func(i int) int { return xs[i] }, func(i int) int { return ys[i] }); err != nil {
				return err
			}
		} else {
			for j, y := range ys {
				for i, x := range xs {
					copy(taps.Pix[j*taps.Stride+4*i:], src[4*(y*w+x):][:4])
				}
			}
		}
		srgb := data.Format.IsSRGB()
		for j := 0; j < n; j += 2 {
			out := dst.Pix[dst.PixOffset(-1, j/2-1):]
			for i := 0; i < n; i += 2 {
				var sum [4]float32
				for k := range 4 {
					at := taps.Pix[(j+k/2)*taps.Stride+4*(i+k%2):][:4]
					weight := xw[i+k%2] * yw[j+k/2]
					for c, v := range at {
						f := float32(v)
						// Squares are close enough to linear light for
						// blending neighbours.
						if srgb && c < 3 {
							f *= f
						}
						sum[c] += weight * f
					}
				}
				for c, f := range sum {
					if srgb && c < 3 {
						f = float32(math.Sqrt(float64(f)))
					}
					out[2*i+c] = byte(f + .5)
				}
			}
		}
		return nil
	}
}

// stretch lists two source texels and their weights for each output texel
// from start on, in a level of side texels that covers size source texels.
func stretch(at []int, weight []float32, start, side, size int, repeat bool) {
	wrap := func(v, n int) int {
		if repeat {
			return (v + n) % n
		}
		return max(0, min(n-1, v))
	}
	footprint := float64(size) / float64(side)
	for i := 0; i < len(at); i += 2 {
		centre := (float64(wrap(start+i/2, side)) + .5) * footprint
		lo, hi := centre-footprint/4, centre+footprint/4
		part := float32(.5)
		if footprint < 2 {
			lo, hi = centre-.5, centre+.5
			part = float32(lo - math.Floor(lo))
		}
		at[i], at[i+1] = wrap(int(math.Floor(lo)), size), wrap(int(math.Floor(hi)), size)
		weight[i], weight[i+1] = 1-part, part
	}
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
// colour and linear normal XY, roughness G and metallic B maps. Each map has
// its own size and covers the same pages. A detail map loses the levels
// that are finer than the base.
func FromMaterial(t, normal, mr *gfx.TextureData, tile, side int, repeat bool) (*Cache, error) {
	if t == nil {
		return nil, fmt.Errorf("virtualtexture: missing source")
	}
	extent := Extent(t.Width, t.Height, tile)
	base, err := sourceAt(t, tile, extent, repeat, true)
	if err != nil {
		return nil, err
	}
	cfg := Config{Tile: tile, Side: side, Pages: extent / tile, Read: base}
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
		sources[i], err = sourceAt(src, tile, extent, repeat, false)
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
